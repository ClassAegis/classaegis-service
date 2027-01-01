// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/ipc"
)

type recoveryExecutor struct {
	ExecutorFunc
	query func(string) (ipc.LocalExecution, error)
}

func (e recoveryExecutor) localExecution(id string) (ipc.LocalExecution, error) { return e.query(id) }

func TestLocalTaskRecoveryNeverReexecutes(t *testing.T) {
	dir := t.TempDir()
	id := "ui-00000000000000000000000000000001"
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	stage := "offline"
	exec := recoveryExecutor{
		ExecutorFunc: func(got, kind string, _ map[string]any) (bool, string, string, map[string]any) {
			calls.Add(1)
			if got != id || kind != "CLEAN_RUN" {
				t.Errorf("unexpected execution: %s %s", got, kind)
			}
			if _, err := os.Stat(filepath.Join(dir, id+".json")); err != nil {
				t.Errorf("execution before persistence: %v", err)
			}
			close(started)
			<-release
			return true, "", "", nil
		},
		query: func(got string) (ipc.LocalExecution, error) {
			if got != id {
				t.Errorf("queried wrong ID %s", got)
			}
			switch stage {
			case "offline":
				return ipc.LocalExecution{}, errors.New("offline")
			case "running":
				return ipc.LocalExecution{State: "running"}, nil
			default:
				return ipc.LocalExecution{State: "finished", Response: &ipc.ExecuteResponse{OK: true, Result: map[string]any{"deletedFiles": 3}}}, nil
			}
		},
	}
	q, err := openUITasks(exec, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.startWithID("CLEAN_RUN", map[string]any{}, true, id); err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(release)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			q.mu.Lock()
			finished := q.tasks[id].Status == "SUCCESS"
			q.mu.Unlock()
			if finished {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Error("original executor did not finish")
	}()
	<-started
	q.progress(id, map[string]any{"percent": 34})
	q.flushTaskChanges()
	restartDir := t.TempDir()
	record, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restartDir, id+".json"), record, 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := openUITasks(exec, restartDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.tasks[id]; got.Status != "RECOVERING" || got.Progress["percent"] != float64(34) {
		t.Fatalf("restarted task: %+v", got)
	}
	if repeat, err := reopened.startWithID("CLEAN_RUN", map[string]any{}, true, id); err != nil || repeat.ID != id {
		t.Fatalf("duplicate request: %+v %v", repeat, err)
	}
	reopened.reconcileTasks()
	if reopened.tasks[id].Status != "RECOVERING" {
		t.Fatal("offline outcome was guessed")
	}
	if err := reopened.cancel(id); err == nil {
		t.Fatal("cancel accepted without execution evidence")
	}
	stage = "running"
	reopened.reconcileTasks()
	if reopened.tasks[id].Status != "EXECUTING" {
		t.Fatal("live execution not found")
	}
	stage = "finished"
	reopened.reconcileTasks()
	if got := reopened.tasks[id]; got.Status != "SUCCESS" || got.Result["deletedFiles"] != 3 {
		t.Fatalf("result: +%v", got)
	}
	again, err := openUITasks(exec, restartDir)
	if err != nil || again.tasks[id].Status != "SUCCESS" || calls.Load() != 1 {
		t.Fatalf("final restart err=%v executions=%d", err, calls.Load())
	}
	t.Log("same task ID recovered through offline, running and completed states; one executor invocation")
}

func TestLocalTaskWriteFailureAndInterruptedRecovery(t *testing.T) {
	parent := t.TempDir()
	notDir := filepath.Join(parent, "unavailable")
	if err := os.WriteFile(notDir, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	exec := recoveryExecutor{
		ExecutorFunc: func(string, string, map[string]any) (bool, string, string, map[string]any) {
			calls.Add(1)
			return false, "E_TIMEOUT", "", nil
		},
		query: func(string) (ipc.LocalExecution, error) { return ipc.LocalExecution{State: "interrupted"}, nil },
	}
	q := newUITasks(exec)
	q.dir = filepath.Join(notDir, "tasks")
	if _, err := q.start("SOFTWARE_UNINSTALL", map[string]any{}, true); err == nil || calls.Load() != 0 {
		t.Fatal("side effect permitted when writing failed")
	}
	q.dir = filepath.Join(parent, "tasks")
	task, err := q.start("SOFTWARE_UNINSTALL", map[string]any{}, true)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		q.reconcileTasks()
		q.mu.Lock()
		done := q.tasks[task.ID].Status == "INTERRUPTED"
		q.mu.Unlock()
		if done {
			if calls.Load() != 1 {
				t.Fatal("interrupted operation executed again")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("Ability restart did not mark task interrupted")
}

func TestUIChangesDeliversWakeupAndNewEpoch(t *testing.T) {
	q := newUITasks(nil)
	signal := &uiChangesSignal{}
	var connected atomic.Bool
	status := func() map[string]any { return map[string]any{"connected": connected.Load()} }
	server := httptest.NewServer(uiChanges(q, "token", status, signal))
	defer server.Close()
	fetch := func(ctx context.Context, url, cursor string) (map[string]any, error) {
		req, _ := http.NewRequestWithContext(ctx, "GET", url+"?cursor="+cursor, nil)
		req.Header.Set(ipc.TokenHeader, "token")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		var snapshot map[string]any
		err = json.NewDecoder(resp.Body).Decode(&snapshot)
		return snapshot, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	initial, err := fetch(ctx, server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	readNext := make(chan error, 1)
	go func() {
		update, err := fetch(ctx, server.URL, initial["cursor"].(string))
		if err == nil && (update["tasksVersion"] == initial["tasksVersion"] || update["status"].(map[string]any)["connected"] != true) {
			err = errors.New("task revision or service status did not update")
		}
		readNext <- err
	}()
	// Allow the subscription to block before a task or service change.
	time.Sleep(30 * time.Millisecond)
	q.mu.Lock()
	connected.Store(true)
	q.notify()
	q.mu.Unlock()
	if err := <-readNext; err != nil {
		t.Fatal(err)
	}
	restarted := httptest.NewServer(uiChanges(newUITasks(nil), "token", status, signal))
	defer restarted.Close()
	update, err := fetch(ctx, restarted.URL, initial["cursor"].(string))
	if err != nil || update["status"] == nil || update["tasksVersion"] == initial["tasksVersion"] {
		t.Fatalf("reconnect did not return a fresh snapshot: %v %v", update, err)
	}
	res, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("unauthenticated subscription: %d", res.StatusCode)
	}
}
