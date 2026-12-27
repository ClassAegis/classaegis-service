// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"github.com/ClassAegis/classaegis-service/internal/ipc"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReceiptQueuePersistsFIFOAndRejectsOverflow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipts.json")
	q := newReceiptQueueAt(path, 2)
	if !q.append("first") || !q.append("second") {
		t.Fatal("failed to enqueue within capacity")
	}
	if q.append("third") {
		t.Fatal("queue should reject overflow instead of dropping pending receipts")
	}
	q = newReceiptQueueAt(path, 2)
	if len(q.items) != 2 || q.items[0] != "first" || q.items[1] != "second" {
		t.Fatalf("unexpected restored queue: %#v", q.items)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultCapabilitiesAreSortedAndUnique(t *testing.T) {
	a := &Agent{cfg: &Config{}}
	a.registerAbility(ipc.RegisterRequest{Capabilities: []string{"X", "B", "X", "CONFIGURATION_STATUS", "PLAY_LISTENING_LOCAL"}})
	reg, alive := a.inventory()
	got := reg.Capabilities
	if !alive || len(got) != 2 {
		t.Fatal(reg)
	}
	a.registeredAt = time.Time{}
	if stale, live := a.inventory(); live || len(stale.Capabilities) > 0 {
		t.Fatal(stale)
	}
	seen := map[string]bool{}
	for i, item := range got {
		if seen[item] {
			t.Fatalf("duplicate capability %q", item)
		}
		seen[item] = true
		if i > 0 && got[i-1] > item {
			t.Fatalf("capabilities not sorted: %q before %q", got[i-1], item)
		}
	}
}
