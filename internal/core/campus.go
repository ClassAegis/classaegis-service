// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/ipc"
)

type campusAgent struct {
	agent                *Agent
	exec                 Executor
	root                 string
	mu                   sync.Mutex
	diagnosticMu         sync.Mutex
	nextWidgetAckCleanup time.Time
}
type diagnosticReport struct {
	ReportID  string `json:"reportId"`
	RequestID string `json:"requestId"`
	Summary   string `json:"summary"`
	Report    string `json:"report"`
}

func (c *campusAgent) localExecution(id string) (ipc.LocalExecution, error) {
	if reader, ok := c.exec.(localExecutionReader); ok {
		return reader.localExecution(id)
	}
	return ipc.LocalExecution{State: "missing"}, nil
}

func (c *campusAgent) Execute(msgID, kind string, payload map[string]any) (bool, string, string, map[string]any) {
	if kind == "PLAY_LISTENING_LOCAL" {
		return false, "E_INTERNAL_ONLY", "local playback requires a verified download", nil
	}
	if kind == "PLAY_LISTENING" {
		return c.playListening(msgID, payload)
	}
	if kind == "CACHE_RESOURCE" {
		return c.cacheResource(msgID, payload)
	}
	if kind == "CONFIGURATION_APPLY" || kind == "CONFIGURATION_STATUS" {
		return false, "E_INTERNAL_ONLY", "configuration operations use the authenticated sync channel", nil
	}
	if kind == "DIAGNOSTICS_COLLECT" {
		if c.agent.cfg.Agent.CampusURL == "" {
			return false, "E_NOT_CONFIGURED", "campus_url is required", nil
		}
		requestID, _ := payload["requestId"].(string)
		if !campus.ValidID(requestID) {
			return false, "E_PARAM", "invalid diagnostic request ID", nil
		}
		c.diagnosticMu.Lock()
		defer c.diagnosticMu.Unlock()
		// Stable report identity survives command redelivery and restart.
		path := filepath.Join(c.root, "diagnostics", requestID+".json")
		var report diagnosticReport
		if err := campus.Read(path, &report); err != nil {
			if !os.IsNotExist(err) {
				return false, "E_DIAGNOSTIC_STORAGE", err.Error(), nil
			}
			report = diagnosticReport{ReportID: requestID, RequestID: requestID, Summary: "Core and Ability diagnostic snapshot", Report: c.diagnosticSnapshot()}
			if err = campus.Write(path, report); err != nil {
				return false, "E_DIAGNOSTIC_STORAGE", err.Error(), nil
			}
		}
		// Re-enqueue on retry only if no pending copy exists; server also deduplicates.
		pending, err := campus.Pending(filepath.Join(c.root, "reports"), 1000)
		if err != nil {
			return false, "E_DIAGNOSTIC_STORAGE", err.Error(), nil
		}
		found := false
		for _, item := range pending {
			var queued diagnosticReport
			if json.Unmarshal(item.Data, &queued) == nil && queued.ReportID == report.ReportID {
				found = true
			}
		}
		if !found {
			if err = campus.Enqueue(c.root, "reports", report.ReportID, report); err != nil {
				return false, "E_DIAGNOSTIC_STORAGE", err.Error(), nil
			}
		}
		return true, "", "", map[string]any{"reportId": report.ReportID, "queued": true}
	}
	managed := kind == "SEND_MESSAGE" && campus.ValidID(str(payload, "notificationId"))
	if managed && c.agent.cfg.Agent.CampusURL == "" {
		return false, "E_NOTIFICATION_CHECK", "未配置校园服务端，无法核验通知目标", nil
	}
	if managed {
		if expires := getInt(payload, "expiresAt", 0); expires <= time.Now().UnixMilli() {
			if err := campus.Record(c.root, msgID, "EXPIRED", time.Now().UnixMilli()); err != nil {
				return false, "E_NOTIFICATION_STORAGE", err.Error(), nil
			}
			return false, "E_NOTIFICATION_EXPIRED", "notification expired before display", nil
		}
		if err := campus.Record(c.root, msgID, "RECEIVED", time.Now().UnixMilli()); err != nil {
			return false, "E_NOTIFICATION_STORAGE", err.Error(), nil
		}
		var check struct {
			Allowed bool `json:"allowed"`
		}
		err := c.request("/notification-check", map[string]string{"msgId": msgID, "notificationId": str(payload, "notificationId")}, &check)
		if err != nil || !check.Allowed {
			if recordErr := campus.Record(c.root, msgID, "FAILED", time.Now().UnixMilli()); recordErr != nil {
				return false, "E_NOTIFICATION_STORAGE", recordErr.Error(), nil
			}
			if err != nil {
				return false, "E_NOTIFICATION_CHECK", "无法核验通知目标，请检查校园服务端连接及版本", nil
			}
			return false, "E_NOTIFICATION_REVOKED", "通知已撤销、过期或目标已变更", nil
		}
	}
	ok, code, message, result := c.exec.Execute(msgID, kind, payload)
	if managed {
		state := ""
		if !ok && code == "E_NOTIFICATION_EXPIRED" {
			state = "EXPIRED"
		} else if !ok && code != "E_WIDGET_UNAVAILABLE" && code != "E_WIDGET_RENDER" &&
			code != "E_ABILITY_OFFLINE" && code != "E_TIMEOUT" && code != "E_EXECUTION_UNCERTAIN" {
			state = "FAILED"
		} else if delivery, _ := result["delivery"].(string); delivery == "submitted_to_windows" {
			state = "SUBMITTED"
		}
		if state != "" {
			if err := campus.Record(c.root, msgID, state, time.Now().UnixMilli()); err != nil {
				log.Printf("[campus] persist notification outcome: %v", err)
			}
		}
	}
	return ok, code, message, result
}
func (a *Agent) campusLoop() {
	if a.cfg.Agent.CampusURL == "" || a.cfg.Agent.LocalOnly {
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		a.campus.cycle()
		select {
		case <-ticker.C:
		case <-a.stopCh:
			return
		}
	}
}
func (c *campusAgent) endpoint(suffix string) string {
	return strings.TrimRight(strings.ReplaceAll(c.agent.cfg.Agent.CampusURL, "{sn}", url.PathEscape(c.agent.cfg.Device.SN)), "/") + suffix
}
func (c *campusAgent) request(suffix string, body, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.agent.controlRequest(ctx, http.MethodPost, c.endpoint(suffix), body, c.agent.credentialsSnapshot().MqttToken, out)
}
func (c *campusAgent) cycle() {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Independent lanes: a configuration error does not block lifecycle uploads.
	if err := c.syncConfiguration(); err != nil {
		log.Printf("[campus] configuration sync: %v", err)
	}
	if err := c.flushEvents(); err != nil {
		log.Printf("[campus] notification events: %v", err)
	}
	if time.Now().After(c.nextWidgetAckCleanup) {
		if err := campus.PruneWidgetAcknowledgements(c.root, time.Now()); err != nil {
			log.Printf("[campus] Widget acknowledgement cleanup: %v", err)
		}
		c.nextWidgetAckCleanup = time.Now().Add(time.Hour)
	}
	if err := c.flushReports(); err != nil {
		log.Printf("[campus] diagnostic reports: %v", err)
	}
	c.cleanupDiagnosticSnapshots()
}
func (c *campusAgent) syncConfiguration() error {
	statePath := filepath.Join(c.root, "sync.json")
	var state struct {
		AppliedRevision int64 `json:"appliedRevision"`
	}
	if err := campus.Read(statePath, &state); err != nil && !os.IsNotExist(err) {
		return err
	}
	ok, code, _, actual := c.exec.Execute("campus-status", "CONFIGURATION_STATUS", map[string]any{})
	observed := map[string]any{}
	errorCode := ""
	if !ok {
		errorCode = code
	} else {
		if value, exists := actual["observed"]; exists {
			observed, _ = value.(map[string]any)
			if observed == nil {
				observed = map[string]any{}
			}
		}
		// Ability's persisted version is authoritative after Core restarts.
		if revision := getInt(actual, "revision", -1); revision >= 0 {
			state.AppliedRevision = revision
		}
	}
	body := map[string]any{"appliedRevision": state.AppliedRevision, "observed": observed, "ts": time.Now().UnixMilli()}
	if errorCode != "" {
		body["error"] = errorCode
	}
	var desired struct {
		Revision int64           `json:"revision"`
		Desired  json.RawMessage `json:"desired"`
	}
	if err := c.request("/configuration/sync", body, &desired); err != nil {
		return err
	}
	config, err := ParseLoose(string(desired.Desired))
	if err != nil {
		return err
	}
	if desired.Revision < state.AppliedRevision {
		return fmt.Errorf("server configuration revision regressed")
	}
	if desired.Revision == state.AppliedRevision && !audioDrift(config, observed) {
		return nil
	}
	ok, code, _, actual = c.exec.Execute("campus-apply", "CONFIGURATION_APPLY", map[string]any{"revision": desired.Revision, "desired": config})
	if !ok {
		body["error"] = code
		body["ts"] = time.Now().UnixMilli()
		var ignored any
		if err := c.request("/configuration/sync", body, &ignored); err != nil {
			return err
		}
		return fmt.Errorf("configuration apply: %s", code)
	}
	state.AppliedRevision = desired.Revision
	if err := campus.Write(statePath, state); err != nil {
		return err
	}
	body = map[string]any{"appliedRevision": state.AppliedRevision, "observed": actual["observed"], "ts": time.Now().UnixMilli()}
	var ignored any
	return c.request("/configuration/sync", body, &ignored)
}
func audioDrift(desired, observed map[string]any) bool {
	want, err := campus.ParseConfiguration(desired)
	if err != nil || want.Audio == nil {
		return false
	}
	have, err := campus.ParseConfiguration(observed)
	if err != nil || have.Audio == nil {
		return true
	}
	if want.Audio.Volume != nil && (have.Audio.Volume == nil || *want.Audio.Volume != *have.Audio.Volume) {
		return true
	}
	if want.Audio.Muted != nil && (have.Audio.Muted == nil || *want.Audio.Muted != *have.Audio.Muted) {
		return true
	}
	return false
}
func (c *campusAgent) quarantine(item campus.Item, kind string, status int) error {
	dir := filepath.Join(c.root, kind, "review")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := os.Rename(item.Path, filepath.Join(dir, filepath.Base(item.Path))); err != nil {
		return err
	}
	log.Printf("[campus] isolated %s item after permanent HTTP %d; original retained", kind, status)
	return nil
}
func (c *campusAgent) flushEvents() error {
	items, err := campus.Pending(filepath.Join(c.root, "events"), 100)
	if err != nil || len(items) == 0 {
		return err
	}
	// Send individually so one rejected event cannot block unrelated messages.
	for _, item := range items {
		var event campus.Event
		if err = json.Unmarshal(item.Data, &event); err != nil || !campus.ValidID(event.EventID) || !campus.ValidID(event.MsgID) {
			if err = c.quarantine(item, "events", 400); err != nil {
				return err
			}
			continue
		}
		tracked := campus.IsWidgetEvent(item.Path)
		if tracked {
			acknowledged, err := campus.HasWidgetAcknowledgement(c.root, item.Path)
			if err != nil {
				return err
			}
			if acknowledged {
				if err = os.Remove(item.Path); err != nil {
					return err
				}
				continue
			}
		}
		var ack struct {
			Accepted []string `json:"accepted"`
		}
		err = c.request("/notification-events", map[string]any{"events": []campus.Event{event}}, &ack)
		if err != nil {
			if status, ok := err.(*controlPlaneHTTPError); ok && permanent(status.Status) {
				if err = c.quarantine(item, "events", status.Status); err != nil {
					return err
				}
				continue
			}
			return err
		}
		if len(ack.Accepted) != 1 || ack.Accepted[0] != event.EventID {
			return fmt.Errorf("unexpected notification acknowledgement")
		}
		if tracked {
			if err = campus.AcknowledgeWidgetEvent(c.root, item.Path, event); err != nil {
				return err
			}
		}
		if err = os.Remove(item.Path); err != nil {
			return err
		}
	}
	return nil
}
func permanent(status int) bool {
	return status >= 400 && status < 500 && status != 401 && status != 403 && status != 408 && status != 429
}
func (c *campusAgent) flushReports() error {
	items, err := campus.Pending(filepath.Join(c.root, "reports"), 10)
	if err != nil {
		return err
	}
	for _, item := range items {
		var report diagnosticReport
		if err = json.Unmarshal(item.Data, &report); err != nil || !campus.ValidID(report.ReportID) || !campus.ValidID(report.RequestID) {
			if err = c.quarantine(item, "reports", 400); err != nil {
				return err
			}
			continue
		}
		var ack struct {
			Accepted bool   `json:"accepted"`
			ReportID string `json:"reportId"`
		}
		if err = c.request("/diagnostic-reports", report, &ack); err != nil {
			if status, ok := err.(*controlPlaneHTTPError); ok && permanent(status.Status) {
				if err = c.quarantine(item, "reports", status.Status); err != nil {
					return err
				}
				continue
			}
			return err
		}
		if !ack.Accepted || ack.ReportID != report.ReportID {
			return fmt.Errorf("unexpected diagnostic acknowledgement")
		}
		if err = os.Remove(item.Path); err != nil {
			return err
		}
	}
	return nil
}
func (c *campusAgent) diagnosticSnapshot() string {
	a := c.agent
	reg, _ := a.inventory()
	version, capabilities := reg.Version, reg.Capabilities
	a.receiptMu.Lock()
	pending := len(a.receipts.items)
	a.receiptMu.Unlock()
	ok, code, _, ability := c.exec.Execute("campus-diagnostic", "CONFIGURATION_STATUS", map[string]any{})
	value := map[string]any{"agentVersion": AgentVersion, "abilityVersion": version, "os": a.osName, "capabilities": capabilities, "metrics": processMetrics(a.startedAt), "pendingReceipts": pending, "abilityReady": ok, "abilityError": code, "configuration": ability, "logs": map[string]string{}}
	value["mqttConnected"] = a.connected.Load()
	if free, err := diagnosticDiskFree(filepath.Dir(c.root)); err == nil {
		value["storageFreeBytes"] = free
	}
	logs := value["logs"].(map[string]string)
	for _, name := range []string{"core.log", "ability.log"} {
		path := filepath.Join(filepath.Dir(c.root), "logs", name)
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		info, err := file.Stat()
		if err == nil {
			offset := info.Size() - 48*1024
			if offset < 0 {
				offset = 0
			}
			if _, err = file.Seek(offset, io.SeekStart); err == nil {
				data, _ := io.ReadAll(io.LimitReader(file, 48*1024))
				logs[name] = campus.Redact(string(data))
			}
		}
		file.Close()
	}
	data, _ := json.Marshal(value)
	return campus.Redact(string(data))
}
func (c *campusAgent) cleanupDiagnosticSnapshots() {
	dir := filepath.Join(c.root, "diagnostics")
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		info, err := file.Info()
		if err == nil && time.Since(info.ModTime()) > 14*24*time.Hour {
			_ = os.Remove(filepath.Join(dir, file.Name()))
		}
	}
}
