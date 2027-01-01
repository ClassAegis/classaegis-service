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
	Display    string `json:"display,omitempty"`
	ExpiresAt  int64  `json:"expiresAt,omitempty"`
}

func Parse(payload map[string]any) (Spec, error) {
	s := Spec{Title: "课佑消息", Mode: "toast", TTLSeconds: 10}
	for key, target := range map[string]*string{"title": &s.Title, "body": &s.Body, "mode": &s.Mode, "display": &s.Display} {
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
	if !utf8.ValidString(s.Display) || len(s.Display) > 128 || strings.ContainsAny(s.Display, "\x00\r\n") {
		return s, fmt.Errorf("invalid display")
	}
	if value, exists := payload["ttlSeconds"]; exists {
		n, ok := integer(value)
		if !ok || n < 1 || n > 300 {
			return s, fmt.Errorf("ttlSeconds must be 1..300")
		}
		s.TTLSeconds = int(n)
	}
	if value, exists := payload["expiresAt"]; exists {
		n, ok := integer(value)
		if !ok || n < 0 {
			return s, fmt.Errorf("expiresAt must be a nonnegative Unix timestamp in milliseconds")
		}
		s.ExpiresAt = n
	}
	return s, nil
}

func integer(value any) (int64, bool) {
	switch n := value.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case float64:
		if n >= -0x1p63 && n < 0x1p63 && n == math.Trunc(n) {
			return int64(n), true
		}
	}
	return 0, false
}

type Snapshot struct {
	ID          string `json:"id"`
	Mode        string `json:"mode"`
	State       string `json:"state"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
	TTLSeconds  int    `json:"ttlSeconds"`
	DisplayedAt int64  `json:"displayedAt,omitempty"`
}
type Backend interface {
	Start(Spec, func(string)) (func() error, error)
}
type managedBackend interface {
	widgetCall(op, id string, spec *Spec, start bool) (widgetResponse, error)
}

type widgetResponse struct {
	Item  Snapshot   `json:"item"`
	Items []Snapshot `json:"items"`
	Code  string     `json:"code"`
	Error string     `json:"error"`
}

type WidgetError struct {
	Code, Message string
}

func (err *WidgetError) Error() string { return err.Message }

type entry struct {
	Snapshot
	stop    func() error
	observe func(Snapshot) error
}
type Manager struct {
	mu       sync.Mutex
	backend  Backend
	entries  map[string]*entry
	order    []string
	watching map[string]bool
}

func New(backend Backend) *Manager {
	return &Manager{backend: backend, entries: map[string]*entry{}, watching: map[string]bool{}}
}
func (m *Manager) UsesWidget() bool {
	_, ok := m.backend.(managedBackend)
	return ok
}

type widgetJournal interface {
	widgetScope() (string, error)
	widgetReceipts(scope string) ([]Snapshot, error)
}

// WidgetScope confines recovery to the current installation and desktop session.
func (m *Manager) WidgetScope() (string, error) {
	if journal, ok := m.backend.(widgetJournal); ok {
		return journal.widgetScope()
	}
	return "", fmt.Errorf("Widget journal unavailable")
}

func (m *Manager) WidgetReceipts(scope string) ([]Snapshot, error) {
	if journal, ok := m.backend.(widgetJournal); ok {
		return journal.widgetReceipts(scope)
	}
	return nil, fmt.Errorf("Widget journal unavailable")
}
func active(state string) bool {
	return state == "starting" || state == "displayed" || state == "closing"
}
func (m *Manager) Show(id string, s Spec) (Snapshot, error) {
	return m.ShowObserved(id, s, nil)
}

// ShowObserved records actual renderer state transitions separately from the
// command's SUCCESS receipt. The observer must persist without using the network.
func (m *Manager) ShowObserved(id string, s Spec, observe func(Snapshot) error) (Snapshot, error) {
	if widget, ok := m.backend.(managedBackend); ok {
		response, err := widget.widgetCall("show", id, &s, true)
		if err != nil {
			return Snapshot{}, err
		}
		if observe != nil {
			m.mu.Lock()
			alreadyWatched := m.watching[id]
			if !alreadyWatched {
				m.watching[id] = true
			}
			m.mu.Unlock()
			if !alreadyWatched {
				go func() {
					watchWidget(widget, response.Item, observe)
					m.mu.Lock()
					delete(m.watching, id)
					m.mu.Unlock()
				}()
			}
		}
		return response.Item, nil
	}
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
	if e.State == "failed" {
		return e.Snapshot, fmt.Errorf("announcement renderer failed during startup")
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

func observeWidget(observe func(Snapshot) error, item Snapshot, displayed *bool) bool {
	if !*displayed && item.DisplayedAt != 0 {
		event := item
		event.State, event.UpdatedAt = "displayed", item.DisplayedAt
		if err := observe(event); err != nil {
			log.Printf("[notification] persist displayed state: %v", err)
			return false
		}
		*displayed = true
	}
	switch item.State {
	case "queued", "starting", "displayed":
		return false
	default:
		if err := observe(item); err != nil {
			log.Printf("[notification] persist lifecycle: %v", err)
			return false
		}
		return true
	}
}

func watchWidget(widget managedBackend, item Snapshot, observe func(Snapshot) error) {
	// Pending delivery and visible lifetime are each capped at five minutes.
	displayed := false
	until := time.Now().Add(11 * time.Minute)
	for time.Now().Before(until) {
		if observeWidget(observe, item, &displayed) {
			return
		}
		time.Sleep(time.Second)
		if response, err := widget.widgetCall("get", item.ID, nil, false); err == nil {
			item = response.Item
		}
	}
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
func (m *Manager) Status() ([]Snapshot, error) {
	if widget, ok := m.backend.(managedBackend); ok {
		response, err := widget.widgetCall("list", "", nil, false)
		return response.Items, err
	}
	return m.List(), nil
}
func (m *Manager) Close(id string) (Snapshot, error) {
	if widget, ok := m.backend.(managedBackend); ok {
		response, err := widget.widgetCall("close", id, nil, true)
		return response.Item, err
	}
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
