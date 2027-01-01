// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
)

func TestWidgetHandoffSurvivesAcknowledgementLossAndRestart(t *testing.T) {
	var calls atomic.Int32
	msg := campus.ID()
	display := campus.Event{EventID: campus.ID(), MsgID: msg, State: "DISPLAYED", TS: 1}
	closeEvent := campus.Event{EventID: campus.ID(), MsgID: msg, State: "CLOSED", TS: 2}
	started := time.Now().UnixMilli()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Events []campus.Event `json:"events"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Events) != 1 {
			t.Error("unexpected request")
			w.WriteHeader(400)
			return
		}
		item := body.Events[0]
		switch calls.Add(1) {
		case 1:
			if item != display {
				t.Errorf("display must arrive first: %+v", item)
			}
			// Server has accepted the event, but the transport loses its reply.
			c, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = c.Close()
			return
		case 2:
			if item != display {
				t.Errorf("retry changed identity or timestamp: %+v", item)
			}
		case 3:
			if item != closeEvent {
				t.Errorf("wrong terminal event: %+v", item)
			}
		default:
			t.Errorf("event sent again after durable acknowledgement: %+v", item)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": []string{item.EventID}})
	}))
	defer server.Close()
	a := campusTestAgent(t, server.URL, nil)
	root := a.campus.root
	if err := campus.EnqueueWidgetEvent(root, started, 1, display); err != nil {
		t.Fatal(err)
	}
	if err := campus.EnqueueWidgetEvent(root, started, 2, closeEvent); err != nil {
		t.Fatal(err)
	}
	if err := a.campus.flushEvents(); err == nil {
		t.Fatal("missing confirmation treated as success")
	}
	restarted := &campusAgent{agent: a, root: root}
	if err := restarted.flushEvents(); err != nil {
		t.Fatal(err)
	}
	if err := campus.EnqueueWidgetEvent(root, started, 1, display); err != nil {
		t.Fatal(err)
	}
	if err := restarted.flushEvents(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected one retry, got %d requests", calls.Load())
	}
	acks, err := os.ReadDir(filepath.Join(root, "events", "acknowledged"))
	if err != nil || len(acks) != 2 {
		t.Fatalf("lost local receipts: %d %v", len(acks), err)
	}
}

func campusTestAgent(t *testing.T, endpoint string, exec Executor) *Agent {
	t.Helper()
	a := &Agent{cfg: &Config{Device: DeviceConfig{SN: "PC-1", MqttToken: "device-only-token"}, Agent: AgentConfig{CampusURL: endpoint + "/{sn}"}}, receipts: &receiptQueue{}, startedAt: time.Now()}
	a.campus = &campusAgent{agent: a, exec: exec, root: t.TempDir()}
	return a
}
func TestCampusEventResponseLossRetainsStableIdentityAndRequiresExactAck(t *testing.T) {
	requests := []string{}
	fail := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer device-only-token" || r.URL.Path != "/PC-1/notification-events" {
			t.Error("wrong auth or path")
		}
		var body struct {
			Events []campus.Event `json:"events"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		requests = append(requests, body.Events[0].EventID)
		if fail {
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"accepted": []string{body.Events[0].EventID}})
	}))
	defer server.Close()
	a := campusTestAgent(t, server.URL, nil)
	if err := campus.Record(a.campus.root, campus.ID(), "ACKNOWLEDGED", 10); err != nil {
		t.Fatal(err)
	}
	if err := a.campus.flushEvents(); err == nil {
		t.Fatal("network failure hidden")
	}
	// A new instance reads the same durable queue after restart.
	restarted := &campusAgent{agent: a, root: a.campus.root}
	fail = false
	if err := restarted.flushEvents(); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 || requests[0] != requests[1] {
		t.Fatal("retry changed event identity", requests)
	}
	items, _ := campus.Pending(filepath.Join(a.campus.root, "events"), 10)
	if len(items) != 0 {
		t.Fatal("acknowledged item retained")
	}
}
func TestPermanentEventFailureIsIsolatedAndAuthenticationFailureIsRetained(t *testing.T) {
	status := 400
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
	defer server.Close()
	a := campusTestAgent(t, server.URL, nil)
	campus.Record(a.campus.root, campus.ID(), "DISPLAYED", 10)
	if err := a.campus.flushEvents(); err != nil {
		t.Fatal(err)
	}
	review, _ := os.ReadDir(filepath.Join(a.campus.root, "events", "review"))
	if len(review) != 1 {
		t.Fatal("permanent failure discarded")
	}
	status = 401
	campus.Record(a.campus.root, campus.ID(), "DISPLAYED", 10)
	if err := a.campus.flushEvents(); err == nil {
		t.Fatal("auth failure ignored")
	}
	items, _ := campus.Pending(filepath.Join(a.campus.root, "events"), 10)
	if len(items) != 1 {
		t.Fatal("auth failure removed item")
	}
}
func TestCampusConfigurationRecoversRevisionAndConvergesAudioDrift(t *testing.T) {
	revision := int64(0)
	volume := 10
	applies := 0
	reports := []int64{}
	exec := ExecutorFunc(func(_ string, kind string, payload map[string]any) (bool, string, string, map[string]any) {
		if kind == "CONFIGURATION_APPLY" {
			revision = getInt(payload, "revision", -1)
			volume = 65
			applies++
		}
		return true, "", "", map[string]any{"revision": revision, "observed": map[string]any{"audio": map[string]any{"volume": volume, "muted": false}}}
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			AppliedRevision int64 `json:"appliedRevision"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		reports = append(reports, body.AppliedRevision)
		json.NewEncoder(w).Encode(map[string]any{"revision": 1, "desired": map[string]any{"audio": map[string]any{"volume": 65}}})
	}))
	defer server.Close()
	a := campusTestAgent(t, server.URL, exec)
	if err := a.campus.syncConfiguration(); err != nil {
		t.Fatal(err)
	}
	if applies != 1 || revision != 1 || reports[len(reports)-1] != 1 {
		t.Fatal(applies, revision, reports)
	}
	restarted := &campusAgent{agent: a, root: a.campus.root, exec: exec}
	if err := restarted.syncConfiguration(); err != nil {
		t.Fatal(err)
	}
	if applies != 1 {
		t.Fatal("same config reapplied despite matching actual state")
	}
	volume = 20
	if err := restarted.syncConfiguration(); err != nil {
		t.Fatal(err)
	}
	if applies != 2 {
		t.Fatal("actual drift not reconciled")
	}
}
func TestDiagnosticRetryReusesSnapshotAndExpiredNoticeNeverExecutes(t *testing.T) {
	calls := 0
	exec := ExecutorFunc(func(_ string, kind string, payload map[string]any) (bool, string, string, map[string]any) {
		calls++
		return true, "", "", map[string]any{}
	})
	a := campusTestAgent(t, "http://127.0.0.1", exec)
	requestID := campus.ID()
	for i := 0; i < 2; i++ {
		ok, _, message, _ := a.campus.Execute(campus.ID(), "DIAGNOSTICS_COLLECT", map[string]any{"requestId": requestID})
		if !ok {
			t.Fatal(message)
		}
	}
	if calls != 1 {
		t.Fatal("diagnostic retry recollected snapshot")
	}
	items, _ := campus.Pending(filepath.Join(a.campus.root, "reports"), 10)
	if len(items) != 1 {
		t.Fatal("diagnostic duplicated", len(items))
	}
	ok, code, _, _ := a.campus.Execute(campus.ID(), "SEND_MESSAGE", map[string]any{"notificationId": campus.ID(), "expiresAt": time.Now().Add(-time.Second).UnixMilli()})
	if ok || code != "E_NOTIFICATION_EXPIRED" || calls != 1 {
		t.Fatal("expired notice executed")
	}
}
func TestControlRequestDoesNotFollowRedirectWithDeviceCredential(t *testing.T) {
	hit := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer redirect.Close()
	a := campusTestAgent(t, redirect.URL, nil)
	err := a.campus.request("/configuration/sync", map[string]any{}, nil)
	if err == nil || hit || !strings.Contains(err.Error(), "307") {
		t.Fatal("credential-bearing redirect followed", err)
	}
}
