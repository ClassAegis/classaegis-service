// SPDX-License-Identifier: AGPL-3.0-only
package notification

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type testBackend struct {
	callback func(string)
	fails    bool
}

func (b *testBackend) Start(_ Spec, changed func(string)) (func() error, error) {
	if b.fails {
		return nil, fmt.Errorf("renderer unavailable")
	}
	b.callback = changed
	return func() error { changed("closed"); return nil }, nil
}
func TestMessageValidation(t *testing.T) {
	for _, mode := range []string{"toast", "normal", "marquee", "typewriter", "blink", "fullscreen", "NORMAL"} {
		if _, err := Parse(map[string]any{"body": "消息🙂 <script>not code</script>", "mode": mode, "ttlSeconds": json.Number("15")}); err != nil {
			t.Fatal(err)
		}
	}
	for _, payload := range []map[string]any{{}, {"body": " "}, {"body": "x", "mode": "INVALID"}, {"body": "x", "ttlSeconds": 0}, {"body": "x", "ttlSeconds": 301}, {"body": "x", "ttlSeconds": 1.5}, {"body": "x", "ttlSeconds": "15"}, {"body": strings.Repeat("x", 4001)}, {"body": "x", "title": "a\x00b"}} {
		if _, err := Parse(payload); err == nil {
			t.Fatalf("invalid message accepted: %v", payload)
		}
	}
}
func TestLifecycleAndSingleActiveWindow(t *testing.T) {
	b := &testBackend{}
	m := New(b)
	spec, _ := Parse(map[string]any{"body": "message", "mode": "normal"})
	got, err := m.Show("one", spec)
	if err != nil || got.State != "displayed" {
		t.Fatalf("show: %v %v", got, err)
	}
	if _, err = m.Show("two", spec); err == nil {
		t.Fatal("overlapping announcement allowed")
	}
	b.callback("acknowledged")
	if m.List()[0].State != "acknowledged" {
		t.Fatal("read acknowledgment lost")
	}
	if _, err = m.Show("two", spec); err != nil {
		t.Fatal(err)
	}
	got, err = m.Close("two")
	if err != nil || got.State != "closed" {
		t.Fatalf("close: %v %v", got, err)
	}
	if _, err = m.Close("unknown"); err == nil {
		t.Fatal("unknown message accepted")
	}
	if _, err = m.Show("two", spec); err == nil {
		t.Fatal("duplicate id accepted")
	}
}
func TestFailedRendererDoesNotReportDisplayed(t *testing.T) {
	m := New(&testBackend{fails: true})
	if _, err := m.Show("fail", Spec{}); err == nil {
		t.Fatal("renderer failure hidden")
	}
	if m.List()[0].State != "failed" {
		t.Fatal("failure not recorded")
	}
}
