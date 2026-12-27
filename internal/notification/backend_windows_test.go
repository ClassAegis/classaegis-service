// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package notification

import (
	"os"
	"testing"
	"time"
)

func TestRealWindowsMessageClose(t *testing.T) {
	if os.Getenv("CLASSAEGIS_TEST_ANNOUNCEMENT") != "1" {
		t.Skip("requires opt-in interactive Windows desktop")
	}
	m := New(NewBackend())
	_, err := m.Show("close-test", Spec{Title: "ClassAegis test", Body: "Remote close test", Mode: "normal", TTLSeconds: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Close("close-test"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if m.List()[0].State == "closed" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("message close failed: %v", m.List())
}

// Opt-in real desktop smoke test. Auto-expires; never runs during normal tests.
func TestRealWindowsAnnouncement(t *testing.T) {
	if os.Getenv("CLASSAEGIS_TEST_ANNOUNCEMENT") != "1" {
		t.Skip("requires opt-in interactive Windows desktop")
	}
	for _, mode := range []string{"normal", "marquee", "typewriter", "blink", "fullscreen"} {
		t.Run(mode, func(t *testing.T) {
			m := New(NewBackend())
			s := Spec{Title: "ClassAegis test", Body: "Notification smoke test 🙂 <literal text>", Mode: mode, TTLSeconds: 1}
			item, err := m.Show("test", s)
			if err != nil {
				t.Fatal(err)
			}
			if item.State != "displayed" {
				t.Fatalf("not displayed: %v", item)
			}
			deadline := time.Now().Add(4 * time.Second)
			for time.Now().Before(deadline) {
				if m.List()[0].State == "expired" {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatalf("window did not expire: %v", m.List())
		})
	}
}
