// SPDX-License-Identifier: AGPL-3.0-only
package software

import (
	"errors"
	"testing"
)

func TestInventoryNormalizesAndPreservesUnknownSize(t *testing.T) {
	size := int64(8192)
	e := &Engine{collect: func(includeStore bool) (Snapshot, error) {
		if !includeStore {
			t.Error("Store should be included by default")
		}
		return Snapshot{Items: []Item{{Name: " Editor ", Version: "1", Publisher: "Example", Source: "desktop", Scopes: []string{"machine"}, InstallDate: "20261112"}, {Name: "editor", Version: "1", Publisher: "example", Source: "desktop", Scopes: []string{"loadedUser"}, EstimatedSizeBytes: &size}, {Name: "Editor", Version: "2", Source: "desktop"}, {Name: "StoreApp", Source: "store"}, {Name: " "}}, Warnings: []string{"partial source"}}, nil
	}}
	ok, _, _, result := e.Handle("id", "SOFTWARE_LIST", map[string]any{}, nil)
	if !ok || result["count"] != 3 || result["desktopCount"] != 2 || result["storeCount"] != 1 || result["partial"] != true {
		t.Fatalf("invalid result: %#v", result)
	}
	items := result["items"].([]Item)
	var merged *Item
	for i := range items {
		if items[i].Version == "1" {
			merged = &items[i]
		}
	}
	if merged == nil || len(merged.Scopes) != 2 || merged.InstallDate != "2026-11-12" || merged.EstimatedSizeBytes == nil || *merged.EstimatedSizeBytes != 8192 {
		t.Fatalf("bad merge: %+v", merged)
	}
	if result["knownSizeBytes"] != int64(8192) || result["sizeKnownCount"] != 1 {
		t.Fatal("unknown sizes included in totals")
	}
	for _, item := range items {
		if item.Source == "store" && item.EstimatedSizeBytes != nil {
			t.Fatal("missing size must remain unknown")
		}
	}
	if normalize([]Item{items[0]})[0].ID != items[0].ID {
		t.Fatal("unstable inventory ID")
	}
}

func TestInventoryFailureAndPayloadValidation(t *testing.T) {
	called := false
	e := &Engine{collect: func(includeStore bool) (Snapshot, error) {
		called = true
		if includeStore {
			t.Error("includeStore false ignored")
		}
		return Snapshot{}, errors.New("denied")
	}}
	if ok, code, _, _ := e.Handle("id", "SOFTWARE_LIST", map[string]any{"includeStore": "no"}, nil); ok || code != "E_PARAM" || called {
		t.Fatal("invalid payload accepted")
	}
	if ok, code, _, _ := e.Handle("id", "SOFTWARE_LIST", map[string]any{"includeStore": false}, nil); ok || code != "E_FAILED" || !called {
		t.Fatal("collector failure hidden")
	}
	if ok, code, _, _ := e.Handle("id", "SOFTWARE_UNINSTALL", nil, nil); ok || code != "E_PARAM" {
		t.Fatal("uninstall without an app id must be rejected")
	}
}

func TestActionsRevalidateInventoryID(t *testing.T) {
	calls := 0
	e := &Engine{collect: func(bool) (Snapshot, error) {
		calls++
		return Snapshot{Items: []Item{{Name: "Editor", Source: "desktop", Scopes: []string{"machine"}}}}, nil
	}}
	if ok, code, _, _ := e.Handle("id", "SOFTWARE_OPEN", map[string]any{"id": "app-012345678901234567890123"}, nil); ok || code != "E_NOT_FOUND" {
		t.Fatalf("stale app id should not resolve: %s", code)
	}
	if calls != 1 {
		t.Fatalf("action must recollect inventory before resolving id, calls=%d", calls)
	}
}
