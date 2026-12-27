// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/ability"
	"github.com/ClassAegis/classaegis-service/internal/ability/av"
	"github.com/ClassAegis/classaegis-service/internal/ipc"
)

func uiRequest(h http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set(ipc.TokenHeader, token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func waitUITask(t *testing.T, q *uiTasks, id string) uiTask {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		q.mu.Lock()
		task := *q.tasks[id]
		q.mu.Unlock()
		if terminalUI(task.Status) {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task did not finish")
	return uiTask{}
}

func TestUIAuthAllowlistConfirmation(t *testing.T) {
	q := newUITasks(ExecutorFunc(func(string, string, map[string]any) (bool, string, string, map[string]any) { return true, "", "", nil }))
	mux := http.NewServeMux()
	q.register(mux, "secret")
	for _, tc := range []struct {
		body, token string
		want        int
	}{
		{`{"type":"AV_STATUS","payload":{}}`, "", 403},
		{`{"type":"REBOOT","payload":{}}`, "secret", 400},
		{`{"type":"CLEAN_RUN","payload":{}}`, "secret", 400},
		{`{"type":"AV_STATUS","payload":{}}`, "secret", 202},
	} {
		w := uiRequest(mux, "POST", "/ui/tasks", tc.body, tc.token)
		if w.Code != tc.want {
			t.Fatalf("%s: status=%d body=%s", tc.body, w.Code, w.Body.String())
		}
	}
	if !q.progress("ui-expired", map[string]any{}) {
		t.Fatal("UI progress must not leak into MQTT receipts")
	}
	if q.progress("sp-command", map[string]any{}) {
		t.Fatal("SP progress must not be consumed by UI")
	}
}

func TestUISoftwareInventoryAndConfirmedActions(t *testing.T) {
	q := newUITasks(ExecutorFunc(func(_ string, kind string, payload map[string]any) (bool, string, string, map[string]any) {
		if kind == "SOFTWARE_LIST" {
			if payload["includeStore"] != false {
				t.Errorf("unexpected inventory request %#v", payload)
			}
			return true, "", "", map[string]any{"items": []any{map[string]any{"name": "Example App"}}, "count": 1}
		}
		if (kind != "SOFTWARE_OPEN" && kind != "SOFTWARE_UNINSTALL") || payload["id"] != "app-012345678901234567890123" {
			t.Errorf("unexpected software action %s %#v", kind, payload)
		}
		return true, "", "", map[string]any{"id": payload["id"], "started": true}
	}))
	mux := http.NewServeMux()
	q.register(mux, "secret")
	const body = `{"type":"SOFTWARE_LIST","payload":{"includeStore":false},"confirmed":false}`
	if w := uiRequest(mux, "POST", "/ui/tasks", body, ""); w.Code != 403 {
		t.Fatal("inventory accepted unauthenticated request")
	}
	w := uiRequest(mux, "POST", "/ui/tasks", body, "secret")
	if w.Code != 202 {
		t.Fatalf("inventory rejected: %s", w.Body.String())
	}
	var submitted uiTask
	if err := json.Unmarshal(w.Body.Bytes(), &submitted); err != nil {
		t.Fatal(err)
	}
	if task := waitUITask(t, q, submitted.ID); task.Status != "SUCCESS" || task.Result["count"] != 1 {
		t.Fatalf("inventory not routed: %#v", task)
	}
	const action = `{"type":"SOFTWARE_UNINSTALL","payload":{"id":"app-012345678901234567890123"},"confirmed":true}`
	if w := uiRequest(mux, "POST", "/ui/tasks", strings.Replace(action, `"confirmed":true`, `"confirmed":false`, 1), "secret"); w.Code != 400 {
		t.Fatal("uninstall accepted without confirmation")
	}
	w = uiRequest(mux, "POST", "/ui/tasks", action, "secret")
	if w.Code != 202 {
		t.Fatalf("confirmed uninstall rejected: %s", w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &submitted); err != nil {
		t.Fatal(err)
	}
	if task := waitUITask(t, q, submitted.ID); task.Status != "SUCCESS" || task.Result["started"] != true {
		t.Fatalf("uninstall did not route: %#v", task)
	}
}

func TestUITaskProgressCancellationAndConflict(t *testing.T) {
	started, stop := make(chan struct{}), make(chan struct{})
	var q *uiTasks
	q = newUITasks(ExecutorFunc(func(id, typ string, p map[string]any) (bool, string, string, map[string]any) {
		if typ == "AV_STOP_SCAN" {
			close(stop)
			return true, "", "", nil
		}
		q.progress(id, map[string]any{"percent": 12})
		close(started)
		<-stop
		if p["on_detect"] != "quarantine" {
			t.Error("UI scan must quarantine")
		}
		return true, "", "", map[string]any{"cancelled": true}
	}))
	task, err := q.start("AV_SCAN", map[string]any{"mode": "quick", "on_detect": "quarantine"}, false)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err = q.start("AV_SCAN", map[string]any{}, false); err == nil {
		t.Fatal("duplicate active scan accepted")
	}
	q.mu.Lock()
	pct := q.tasks[task.ID].Progress["percent"]
	q.mu.Unlock()
	if pct != 12 {
		t.Fatalf("progress=%v", pct)
	}
	if err = q.cancel(task.ID); err != nil {
		t.Fatal(err)
	}
	if got := waitUITask(t, q, task.ID); got.Status != "CANCELLED" {
		t.Fatalf("status=%s", got.Status)
	}
}

func TestUIHTTPRunsRealAbilityScan(t *testing.T) {
	var q *uiTasks
	host := ability.NewHost("", func(id string, result map[string]any) { q.progress(id, result) })
	if err := host.Register(av.New(av.Options{Address: "invalid", QuarantineDir: t.TempDir()})); err != nil {
		t.Fatal(err)
	}
	q = newUITasks(ExecutorFunc(host.ExecuteCommand))
	mux := http.NewServeMux()
	q.register(mux, "secret")
	body, _ := json.Marshal(map[string]any{"type": "AV_SCAN", "payload": map[string]any{"mode": "custom", "paths": []string{t.TempDir()}}})
	w := uiRequest(mux, "POST", "/ui/tasks", string(body), "secret")
	if w.Code != 202 {
		t.Fatalf("submit: %s", w.Body.String())
	}
	var submitted uiTask
	if err := json.Unmarshal(w.Body.Bytes(), &submitted); err != nil {
		t.Fatal(err)
	}
	task := waitUITask(t, q, submitted.ID)
	if task.Status != "FAILED" || task.Code != "E_AV_UNAVAILABLE" {
		t.Fatalf("real scan result=%+v", task)
	}
	list := uiRequest(mux, "GET", "/ui/tasks", "", "secret")
	if list.Code != 200 || !strings.Contains(list.Body.String(), submitted.ID) {
		t.Fatalf("list=%s", list.Body.String())
	}
}
