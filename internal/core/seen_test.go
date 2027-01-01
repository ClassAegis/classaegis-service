// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestExecutionIdentity(t *testing.T) {
	for round := 1; round <= 3; round++ {
		t.Setenv("ProgramData", t.TempDir())
		var calls atomic.Int32
		exec := ExecutorFunc(func(id, kind string, p map[string]any) (bool, string, string, map[string]any) {
			if _, ok := p["_execution"]; ok {
				t.Error("metadata leaked")
			}
			calls.Add(1)
			return true, "", "", nil
		})
		open := func() *Dispatcher {
			store, err := newExecutionStore()
			if err != nil {
				t.Fatal(err)
			}
			return NewDispatcher(exec, store, func() string { return "test" }, func(string) {})
		}
		wire := func(msg, device, action string) string {
			p := map[string]any{"_execution": map[string]any{"taskId": "LAB-016", "deviceId": device}}
			ts := NowMillis()
			canonical, err := CanonicalForCommand(msg, action, mustJSON(p), ts)
			if err != nil {
				t.Fatal(err)
			}
			return mustJSON(map[string]any{"msgId": msg, "type": action, "payload": p, "ts": ts, "sig": Sign("test", canonical)})
		}
		check := func(step string, want int32) {
			t.Logf("v%s LAB-016 round=%d %s expected=%d actual=%d", AgentVersion, round, step, want, calls.Load())
			if calls.Load() != want {
				t.Fatal(step)
			}
		}
		d := open()
		first := wire("m1", "A", "LOCK")
		d.OnCommand(strings.Replace(first, `"A"`, `"B"`, 1))
		check("tampered", 0)
		d.OnCommand(first)
		d.OnCommand(wire("m2", "A", "LOCK"))
		check("A LOCK m1/m2", 1)
		d = open()
		d.OnCommand(wire("m3", "A", "LOCK"))
		check("A LOCK restart m3", 1)
		pending := wire("m4", "A", "LOCK")
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"commands":[{"seq":1,"command":%s}]}`, pending)
		}))
		a := &Agent{cfg: &Config{Agent: AgentConfig{PendingCommandsURL: server.URL}}, dispatcher: d}
		a.pullPendingCommands()
		server.Close()
		if a.pendingSeq != 1 {
			t.Fatal("pending not delivered")
		}
		check("A LOCK pending m4", 1)
		d.OnCommand(wire("m5", "B", "LOCK"))
		check("B LOCK", 2)
		var wg sync.WaitGroup
		for i := 0; i < 12; i++ {
			raw := wire(fmt.Sprint("other", i), "A", "UNLOCK")
			wg.Add(1)
			go func() { defer wg.Done(); d.OnCommand(raw) }()
		}
		wg.Wait()
		check("A UNLOCK concurrent", 3)
		d.seen.dir = t.TempDir() + "/missing"
		d.OnCommand(wire("fail", "C", "LOCK"))
		check("storage unavailable", 3)
	}
}
