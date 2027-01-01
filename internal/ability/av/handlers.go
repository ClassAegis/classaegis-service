// SPDX-License-Identifier: AGPL-3.0-only
package av

import (
	"context"
	"errors"
	"github.com/ClassAegis/classaegis-service/internal/ipc"
	"log"
	"strconv"
	"strings"
	"time"
)

// handleScan validates the payload, registers a scan run and executes it
// synchronously; core's loopback window for AV_SCAN is 4h
// (ipc.CommandTimeout). Progress is posted through prog, the terminal
// receipt carries the scan summary as result.
func (e *Engine) handleScan(msgId string, payload map[string]any, prog func(map[string]any)) (bool, string, string, map[string]any) {
	opts, perr := parseScanPayload(payload, e.opts.DefaultOnDetect)
	if perr != "" {
		return false, "E_PARAM", perr, nil
	}
	e.mu.Lock()
	if e.scan != nil && e.scan.running.Load() {
		e.mu.Unlock()
		return false, "E_SCAN_RUNNING", "a scan is already running", nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &scanRun{
		taskID:  msgId,
		id:      newScanID(),
		ctx:     ctx,
		cancel:  cancel,
		started: time.Now(),
	}
	run.running.Store(true)
	e.scan = run
	e.mu.Unlock()

	result, ok, code, message := e.runScan(run, opts, prog)
	e.mu.Lock()
	if e.scan == run {
		e.scan = nil
	}
	e.mu.Unlock()
	return ok, code, message, result
}

// handleStopScan cancels the running scan; the scan's own /execute call
// then returns with cancelled=true in its summary.
func (e *Engine) handleStopScan(target string) (bool, string, string, map[string]any) {
	e.mu.Lock()
	run := e.scan
	e.mu.Unlock()
	if run == nil || !run.running.Load() || (target != "" && run.taskID != target) {
		return false, "E_NO_SCAN", "no scan is running", nil
	}
	run.cancel()
	log.Printf("[av] stop requested for scan %s", run.id)
	return true, "", "", map[string]any{"stopRequested": true}
}

// handleStatus reports scan state, db info and quarantine count.
func (e *Engine) handleStatus() (bool, string, string, map[string]any) {
	e.mu.Lock()
	run := e.scan
	e.mu.Unlock()
	var scanState map[string]any
	if run != nil && run.running.Load() {
		scanState = map[string]any{
			"scanId":      run.id,
			"started":     run.started.UTC().Format(time.RFC3339),
			"totalSeen":   run.totalSeen.Load(),
			"processed":   run.processed.Load(),
			"bytesHashed": run.bytesHashed.Load(),
			"threats":     run.threats.Load(),
		}
	}
	items, _ := e.quarantine.List()
	return true, "", "", map[string]any{
		"scanning":   scanState != nil,
		"scan":       scanState,
		"db":         e.databaseStatus(),
		"quarantine": map[string]any{"dir": e.quarantine.Dir(), "count": len(items)},
	}
}

// dbInfo summarizes a signature DB for receipts.
func dbInfo(db *SignatureDB) map[string]any {
	if db == nil {
		return map[string]any{"loaded": false}
	}
	return map[string]any{
		"loaded":   true,
		"version":  db.Version,
		"updated":  db.Updated,
		"source":   db.Source,
		"hashes":   len(db.Hashes),
		"patterns": len(db.Patterns),
	}
}

func (e *Engine) databaseStatus() map[string]any {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return e.probeDatabase(ctx)
}

func (e *Engine) probeDatabase(ctx context.Context) map[string]any {
	status := map[string]any{"loaded": false, "reachable": false, "mode": e.opts.UpdateMode, "deployment": e.opts.Deployment, "maxFileSizeMB": e.opts.MaxFileSizeMB}
	if e.client.ping(ctx) != nil {
		status["reason"] = "ClamAV 服务不可达，请检查服务状态"
		return status
	}
	version, err := e.client.request(ctx, "VERSION", nil)
	status["reachable"] = true
	number, updated, valid := parseDatabaseVersion(version)
	if err != nil || !valid {
		status["reason"] = "ClamAV 可达，无法确认已加载的病毒库"
		return status
	}
	status["databaseVersion"] = number
	status["updated"] = updated.Format(time.RFC3339)
	status["loaded"] = true
	status["version"] = version
	return status
}
func (e *Engine) handleDBInfo() (bool, string, string, map[string]any) {
	return true, "", "", e.databaseStatus()
}
func (e *Engine) handleDBUpdate(payload map[string]any) (bool, string, string, map[string]any) {
	path := str(payload, "path")
	if path == "" {
		var err error
		switch str(payload, "action") {
		case "reload":
			err = e.reload(context.Background())
		case "update":
			err = e.update()
		default:
			return false, "E_PARAM", "请选择更新或重载", nil
		}
		if err != nil {
			return false, "E_AV_UPDATE", err.Error(), nil
		}
		return true, "", "", map[string]any{"action": "已请求重载，请稍后刷新版本"}
	}
	if e.dbPath == "" {
		return false, "E_PARAM", "未启用附加规则", nil
	}
	db, err := LoadSignatureDB(path)
	if err != nil {
		log.Printf("[av] db update rejected: %v", err)
		return false, "E_DB_FORMAT", "invalid signature db: " + err.Error(), nil
	}
	if err := db.Save(e.dbPath); err != nil {
		return false, "E_FAILED", err.Error(), nil
	}
	e.db.Store(db)
	log.Printf("[av] signature db updated from %s: version=%d hashes=%d patterns=%d", path, db.Version, len(db.Hashes), len(db.Patterns))
	return true, "", "", dbInfo(db)
}

// handleQuarantineList returns the quarantine store listing.
func (e *Engine) handleQuarantineList() (bool, string, string, map[string]any) {
	items, err := e.quarantine.List()
	if err != nil {
		return false, "E_FAILED", err.Error(), nil
	}
	if items == nil {
		items = []QuarantineItem{}
	}
	return true, "", "", map[string]any{"items": items, "count": len(items)}
}

// handleQuarantineRestore restores one item by id.
func (e *Engine) handleQuarantineRestore(payload map[string]any) (bool, string, string, map[string]any) {
	id := str(payload, "id")
	if id == "" {
		return false, "E_PARAM", "id is required", nil
	}
	it, err := e.quarantine.Restore(id)
	if err != nil {
		if errors.Is(err, ErrQuarantineNotFound) {
			return false, "E_QUAR_NOT_FOUND", "no such quarantine item: " + id, nil
		}
		if errors.Is(err, ErrTargetExists) {
			return false, "E_TARGET_EXISTS", err.Error(), nil
		}
		return false, "E_FAILED", err.Error(), nil
	}
	log.Printf("[av] quarantine restore ok: %s -> %s", it.ID, it.OriginalPath)
	return true, "", "", map[string]any{"id": it.ID, "restored": it.OriginalPath}
}

// handleQuarantineDelete removes one item permanently.
func (e *Engine) handleQuarantineDelete(payload map[string]any) (bool, string, string, map[string]any) {
	id := str(payload, "id")
	if id == "" {
		return false, "E_PARAM", "id is required", nil
	}
	it, err := e.quarantine.Delete(id)
	if err != nil {
		if errors.Is(err, ErrQuarantineNotFound) {
			return false, "E_QUAR_NOT_FOUND", "no such quarantine item: " + id, nil
		}
		return false, "E_FAILED", err.Error(), nil
	}
	return true, "", "", map[string]any{"deleted": it.ID}
}

func parseDatabaseVersion(raw string) (string, time.Time, bool) {
	parts := strings.SplitN(raw, "/", 3)
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "ClamAV ") || strings.TrimSpace(parts[0][7:]) == "" {
		return "", time.Time{}, false
	}
	n, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil || n == 0 {
		return "", time.Time{}, false
	}
	date, err := time.ParseInLocation(time.ANSIC, strings.TrimSpace(parts[2]), time.Local)
	return parts[1], date, err == nil
}

func (e *Engine) CheckHealth(reg *ipc.RegisterRequest) {
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	status := e.probeDatabase(ctx)
	if reason, ok := status["reason"].(string); ok {
		reg.Unavailable["AV_SCAN"] = reason
		return
	}
	reg.Health["clamav"] = status["version"].(string)
}
