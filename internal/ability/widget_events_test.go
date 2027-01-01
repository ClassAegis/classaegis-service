// SPDX-License-Identifier: AGPL-3.0-only
package ability

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/notification"
)

func TestWidgetObservationRecoversAfterAbilityRestart(t *testing.T) {
	for _, test := range []struct {
		state, terminal string
		displayed       bool
	}{
		{"acknowledged", "ACKNOWLEDGED", true},
		{"expired", "EXPIRED", false},
		{"closed", "CLOSED", true},
		{"dismissed", "DISMISSED", true},
		{"failed", "FAILED", true},
	} {
		t.Run(test.state, func(t *testing.T) {
			root := t.TempDir()
			first := &desktopAbility{campusRoot: root}
			id := campus.ID()
			path, err := first.trackWidgetMessage("simulated-session", id)
			if err != nil {
				t.Fatal(err)
			}
			var tracked widgetObservation
			if err := campus.Read(path, &tracked); err != nil {
				t.Fatal(err)
			}
			// Ability was down while the Widget rendered and closed the window.
			after := &desktopAbility{campusRoot: root}
			dir := after.observationDir("simulated-session")
			entries, _ := os.ReadDir(dir)
			item := notification.Snapshot{ID: id, State: test.state, CreatedAt: 10, UpdatedAt: 12}
			if test.displayed {
				item.DisplayedAt = 11
			}
			for i := 0; i < 2; i++ {
				if err := after.reconcileWidgetEvents(dir, entries, []notification.Snapshot{item}, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if duplicate, err := after.trackWidgetMessage("simulated-session", id); err != nil || duplicate != "" {
				t.Fatalf("duplicate observation created: %s %v", duplicate, err)
			}
			pending, err := campus.Pending(filepath.Join(root, "events"), 20)
			n := 1
			if test.displayed {
				n = 2
			}
			if err != nil || len(pending) != n {
				t.Fatalf("queue: %d %v", len(pending), err)
			}
			var event campus.Event
			if test.displayed {
				if err := json.Unmarshal(pending[0].Data, &event); err != nil || event.State != "DISPLAYED" || event.EventID != tracked.DisplayEventID || event.TS != 11 {
					t.Fatalf("bad display event: %+v %v", event, err)
				}
			}
			if err := json.Unmarshal(pending[n-1].Data, &event); err != nil || event.State != test.terminal || event.EventID != tracked.TerminalEventID || event.TS != 12 {
				t.Fatalf("bad terminal event: %+v %v", event, err)
			}
		})
	}
}

func TestWidgetEvidenceSurvivesUnavailableEventQueue(t *testing.T) {
	root := t.TempDir()
	first := &desktopAbility{campusRoot: root}
	id := campus.ID()
	if _, err := first.trackWidgetMessage("test", id); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(root, "events")
	if err := os.WriteFile(blocker, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := first.observationDir("test")
	files, _ := os.ReadDir(dir)
	item := notification.Snapshot{ID: id, State: "acknowledged", CreatedAt: 100, DisplayedAt: 101, UpdatedAt: 102}
	if err := first.reconcileWidgetEvents(dir, files, []notification.Snapshot{item}, time.Now()); err == nil {
		t.Fatal("file write failure was hidden")
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	after := &desktopAbility{campusRoot: root}
	if err := after.reconcileWidgetEvents(dir, files, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	pending, err := campus.Pending(blocker, 5)
	if err != nil || len(pending) != 2 {
		t.Fatalf("evidence did not survive: %d %v", len(pending), err)
	}
}
