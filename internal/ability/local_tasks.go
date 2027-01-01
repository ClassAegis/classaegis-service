// SPDX-License-Identifier: AGPL-3.0-only
package ability

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/ipc"
	"github.com/ClassAegis/classaegis-service/internal/platform"
)

type localExecutions struct {
	mu   sync.Mutex
	dir  string
	live map[string]ipc.LocalExecution
}

func (q *localExecutions) lookup(id string) (ipc.LocalExecution, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if state, ok := q.live[id]; ok {
		if state.State == "finished" && campus.Write(filepath.Join(q.dir, id+".json"), state) == nil {
			delete(q.live, id)
		}
		return state, nil
	}
	var out ipc.LocalExecution
	err := campus.Read(filepath.Join(q.dir, id+".json"), &out)
	if errors.Is(err, os.ErrNotExist) {
		return ipc.LocalExecution{State: "missing"}, nil
	}
	// Only the current process can assert a handler is still live.
	if out.State == "running" {
		out.State = "interrupted"
	}
	return out, err
}

func (q *localExecutions) accept(id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, exists := q.live[id]; exists {
		return errors.New("task already accepted")
	}
	if q.live == nil {
		q.live = make(map[string]ipc.LocalExecution)
	}
	files, err := os.ReadDir(q.dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	count := 0
	for _, file := range files {
		name := file.Name()
		if file.IsDir() || filepath.Ext(name) != ".json" || !ipc.ValidLocalTaskID(name[:len(name)-5]) {
			continue
		}
		if name == id+".json" {
			return errors.New("task already accepted")
		}
		info, err := file.Info()
		if err == nil && time.Since(info.ModTime()) > 7*24*time.Hour {
			if _, active := q.live[name[:len(name)-5]]; !active && os.Remove(filepath.Join(q.dir, name)) == nil {
				continue
			}
		}
		count++
	}
	if count >= 10000 {
		return errors.New("local execution journal is full")
	}
	state := ipc.LocalExecution{State: "running"}
	if err := campus.Write(filepath.Join(q.dir, id+".json"), state); err != nil {
		return err
	}
	q.live[id] = state
	return nil
}

func (q *localExecutions) finish(id string, out ipc.ExecuteResponse) {
	q.mu.Lock()
	defer q.mu.Unlock()
	saved := out
	if data, err := json.Marshal(out.Result); err != nil || len(data) > ipc.LocalTaskDataLimit {
		saved.Result = map[string]any{"truncated": true}
	}
	state := ipc.LocalExecution{State: "finished", Response: &saved}
	if err := campus.Write(filepath.Join(q.dir, id+".json"), state); err != nil {
		// Keep the outcome queryable while Ability is live and retry on lookup.
		q.live[id] = state
		log.Printf("[ability] local task %s outcome save failed: %v", id, err)
		return
	}
	delete(q.live, id)
}

func (h *Host) localExecution(rw http.ResponseWriter, r *http.Request, q *localExecutions) {
	if h.token == "" || !ipc.CheckToken(r, h.token) {
		http.Error(rw, "forbidden", http.StatusForbidden)
		return
	}
	id := r.URL.Query().Get("id")
	if !ipc.ValidLocalTaskID(id) {
		http.Error(rw, "invalid task", http.StatusBadRequest)
		return
	}
	out, err := q.lookup(id)
	if err != nil {
		http.Error(rw, "local execution journal unavailable", http.StatusServiceUnavailable)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(out)
}

func newLocalExecutions() *localExecutions {
	dir := platform.DataDir()
	if cache, err := os.UserCacheDir(); err == nil {
		dir = filepath.Join(cache, "ClassAegis")
	}
	exe, _ := os.Executable()
	scope := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(filepath.Dir(exe)))))
	return &localExecutions{dir: filepath.Join(dir, "ability-ui-executions", fmt.Sprintf("%x", scope[:12]))}
}
