// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/ipc"
)

type uiChangesSignal struct {
	mu     sync.Mutex
	change chan struct{}
}

func (s *uiChangesSignal) subscribe() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.change == nil {
		s.change = make(chan struct{})
	}
	return s.change
}

func (s *uiChangesSignal) notify() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.change != nil {
		close(s.change)
		s.change = nil
	}
}

func (a *Agent) setConnected(value bool) {
	if a.connected.Swap(value) != value {
		a.uiStatusChanged.notify()
	}
}

func uiChanges(q *uiTasks, token string, status func() map[string]any, signal *uiChangesSignal) http.HandlerFunc {
	epoch := campus.ID()
	slots := make(chan struct{}, 8)
	return func(w http.ResponseWriter, r *http.Request) {
		if token == "" || !ipc.CheckToken(r, token) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "too many active subscriptions", http.StatusServiceUnavailable)
			return
		}
		previous := r.URL.Query().Get("cursor")
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		expired := false
		for {
			statusChanged := signal.subscribe()
			q.mu.Lock()
			tasksChanged := q.modified
			tasksVersion := fmt.Sprintf("%s-%x", epoch, q.revision)
			q.mu.Unlock()
			state, _ := json.Marshal(status())
			fingerprint := sha256.Sum256(state)
			cursor := fmt.Sprintf("%s-%x", tasksVersion, fingerprint[:8])
			if previous != cursor || expired {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "no-store")
				info := map[string]any{"cursor": cursor, "tasksVersion": tasksVersion}
				if previous != cursor {
					info["status"] = json.RawMessage(state)
				}
				_ = json.NewEncoder(w).Encode(info)
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-timer.C:
				expired = true
			case <-statusChanged:
			case <-tasksChanged:
			}
		}
	}
}
