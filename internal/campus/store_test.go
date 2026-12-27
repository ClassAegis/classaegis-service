// SPDX-License-Identifier: AGPL-3.0-only
package campus

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQueueSurvivesRestartAndDoesNotDeleteCorruptEvidence(t *testing.T) {
	root := t.TempDir()
	id := ID()
	if err := Record(root, id, "ACKNOWLEDGED", 100); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "events")
	if err := os.WriteFile(filepath.Join(dir, "0000000000000-corrupt.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := Pending(dir, 100)
	if err != nil || len(items) != 1 {
		t.Fatalf("restore: %v %#v", err, items)
	}
	var event Event
	if err := Read(items[0].Path, &event); err != nil || event.MsgID != id || event.State != "ACKNOWLEDGED" {
		t.Fatalf("lost lifecycle identity: %+v %v", event, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "review", "0000000000000-corrupt.json")); err != nil {
		t.Fatal("corrupt evidence discarded", err)
	}
	again, err := Pending(dir, 100)
	if err != nil || string(again[0].Data) != string(items[0].Data) {
		t.Fatal("retry changed request identity")
	}
}
func TestFailedAtomicWriteAndInvalidIdentityAreReported(t *testing.T) {
	root := t.TempDir()
	block := filepath.Join(root, "block")
	if err := os.WriteFile(block, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Write(filepath.Join(block, "value.json"), map[string]any{"x": 1}); err == nil {
		t.Fatal("storage failure hidden")
	}
	if err := Record(root, "../escape", "DISPLAYED", 1); err == nil {
		t.Fatal("unsafe ID accepted")
	}
}
func TestQuietHoursAndConfigurationValidation(t *testing.T) {
	n := NotificationPolicy{TimeZone: "Asia/Shanghai", QuietHours: []Window{{Start: "22:00", End: "07:00"}}}
	at, _ := time.Parse(time.RFC3339, "2026-11-13T15:00:00Z")
	if !n.Quiet(at) || n.Quiet(at.Add(9*time.Hour)) {
		t.Fatal("overnight policy timezone wrong")
	}
	for _, value := range []any{map[string]any{"reboot": true}, map[string]any{"audio": map[string]any{"volume": 101}}, map[string]any{"notifications": map[string]any{"quietHours": []Window{{Start: "25:00", End: "07:00"}}}}} {
		if _, err := ParseConfiguration(value); err == nil {
			t.Fatalf("invalid configuration accepted: %#v", value)
		}
	}
}
func TestDiagnosticRedaction(t *testing.T) {
	value := Redact("Authorization: Bearer private-token\nCookie: session=private\n{\"mqttToken\":\"abc\",\"password\":\"xyz\"}\nhttps://sp/?access_token=secret&ok=1")
	for _, secret := range []string{"private-token", "session=private", "abc", "xyz", "=secret"} {
		if strings.Contains(value, secret) {
			t.Fatalf("secret leaked: %s", value)
		}
	}
	if !strings.Contains(value, "ok=1") {
		t.Fatal("unrelated query lost")
	}
}
