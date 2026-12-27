// SPDX-License-Identifier: AGPL-3.0-only
// Package notification manages bounded, visible classroom announcements.
package notification

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Spec struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	Mode       string `json:"mode"`
	TTLSeconds int    `json:"ttlSeconds"`
}

func Parse(payload map[string]any) (Spec, error) {
	s := Spec{Title: "课佑消息", Mode: "toast", TTLSeconds: 10}
	for key, target := range map[string]*string{"title": &s.Title, "body": &s.Body, "mode": &s.Mode} {
		if value, exists := payload[key]; exists {
			text, ok := value.(string)
			if !ok {
				return s, fmt.Errorf("%s must be a string", key)
			}
			*target = text
		}
	}
	s.Title = strings.TrimSpace(s.Title)
	s.Mode = strings.ToLower(s.Mode)
	if s.Title == "" {
		s.Title = "课佑消息"
	}
	if strings.TrimSpace(s.Body) == "" || !utf8.ValidString(s.Body) || utf8.RuneCountInString(s.Body) > 4000 || strings.ContainsRune(s.Body, 0) {
		return s, fmt.Errorf("body must contain 1..4000 valid characters without NUL")
	}
	if !utf8.ValidString(s.Title) || utf8.RuneCountInString(s.Title) > 120 || strings.ContainsRune(s.Title, 0) {
		return s, fmt.Errorf("title must contain at most 120 valid characters without NUL")
	}
	switch s.Mode {
	case "toast", "normal", "marquee", "typewriter", "blink", "fullscreen":
	default:
		return s, fmt.Errorf("unsupported message mode")
	}
	if value, exists := payload["ttlSeconds"]; exists {
		var n float64
		switch v := value.(type) {
		case int:
			n = float64(v)
		case int64:
			n = float64(v)
		case float64:
			n = v
		case json.Number:
			var err error
			n, err = v.Float64()
			if err != nil {
				return s, fmt.Errorf("invalid ttlSeconds")
			}
		default:
			return s, fmt.Errorf("ttlSeconds must be an integer")
		}
		if math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || n < 1 || n > 300 {
			return s, fmt.Errorf("ttlSeconds must be 1..300")
		}
		s.TTLSeconds = int(n)
	}
	return s, nil
}

type Snapshot struct {
	ID         string `json:"id"`
	Mode       string `json:"mode"`
	State      string `json:"state"`
	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
	TTLSeconds int    `json:"ttlSeconds"`
}
type Backend interface {
	Start(Spec, func(string)) (func() error, error)
}
type entry struct {
	Snapshot
	stop    func() error
	observe func(Snapshot) error
}
type Manager struct {
	mu      sync.Mutex
	backend Backend
	entries map[string]*entry
	order   []string
}

func New(backend Backend) *Manager { return &Manager{backend: backend, entries: map[string]*entry{}} }
func active(state string) bool {
	return state == "starting" || state == "displayed" || state == "closing"
}
func (m *Manager) Show(id string, s Spec) (Snapshot, error) {
	return m.ShowObserved(id, s, nil)
}

// ShowObserved records actual renderer state transitions separately from the
// command's SUCCESS receipt. The observer must persist without using the network.
func (m *Manager) ShowObserved(id string, s Spec, observe func(Snapshot) error) (Snapshot, error) {
	m.mu.Lock()
	if _, ok := m.entries[id]; ok {
		m.mu.Unlock()
		return Snapshot{}, fmt.Errorf("message id already exists")
	}
	for _, e := range m.entries {
		if active(e.State) {
			m.mu.Unlock()
			return Snapshot{}, fmt.Errorf("another announcement is active; close it first")
		}
	}
	if len(m.order) >= 50 {
		delete(m.entries, m.order[0])
		m.order = m.order[1:]
	}
	e := &entry{Snapshot: Snapshot{ID: id, Mode: s.Mode, State: "starting", CreatedAt: time.Now().UnixMilli(), UpdatedAt: time.Now().UnixMilli(), TTLSeconds: s.TTLSeconds}, observe: observe}
	m.entries[id] = e
	m.order = append(m.order, id)
	m.mu.Unlock()
	stop, err := m.backend.Start(s, func(state string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if active(e.State) {
			e.State = state
			e.UpdatedAt = time.Now().UnixMilli()
			if e.observe != nil {
				if err := e.observe(e.Snapshot); err != nil {
					log.Printf("[notification] persist lifecycle failed: %v", err)
				}
			}
		}
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		e.State = "failed"
		e.UpdatedAt = time.Now().UnixMilli()
		if e.observe != nil {
			if persistErr := e.observe(e.Snapshot); persistErr != nil {
				log.Printf("[notification] persist failure state: %v", persistErr)
			}
		}
		return e.Snapshot, err
	}
	e.stop = stop
	if e.State == "starting" {
		e.State = "displayed"
		e.UpdatedAt = time.Now().UnixMilli()
		if e.observe != nil {
			if err := e.observe(e.Snapshot); err != nil {
				return e.Snapshot, fmt.Errorf("persist displayed state: %w", err)
			}
		}
	}
	return e.Snapshot, nil
}
func (m *Manager) List() []Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Snapshot, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		out = append(out, m.entries[m.order[i]].Snapshot)
	}
	return out
}
func (m *Manager) Close(id string) (Snapshot, error) {
	m.mu.Lock()
	e, ok := m.entries[id]
	if !ok {
		m.mu.Unlock()
		return Snapshot{}, fmt.Errorf("message not found")
	}
	if !active(e.State) {
		s := e.Snapshot
		m.mu.Unlock()
		return s, nil
	}
	if e.stop == nil {
		s := e.Snapshot
		m.mu.Unlock()
		return s, fmt.Errorf("message is still starting")
	}
	e.State = "closing"
	stop := e.stop
	m.mu.Unlock()
	err := stop()
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil && e.State == "closing" {
		e.State = "displayed"
	}
	e.UpdatedAt = time.Now().UnixMilli()
	return e.Snapshot, err
}
