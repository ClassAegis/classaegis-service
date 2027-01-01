// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func writeUICandidate(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestFindUI(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	dev := filepath.Join(bin, "ui", "课佑管家.exe")
	writeUICandidate(t, dev)
	s := &supervisor{dir: bin}
	if got := s.findUI(); got != dev {
		t.Fatalf("development UI = %q, want %q", got, dev)
	}
	legacy := filepath.Join(root, "课佑管家", "课佑管家.exe")
	writeUICandidate(t, legacy)
	if got := s.findUI(); got != legacy {
		t.Fatalf("legacy UI = %q, want %q", got, legacy)
	}
	packaged := filepath.Join(root, "ClassAegisService.exe")
	writeUICandidate(t, packaged)
	if got := s.findUI(); got != packaged {
		t.Fatalf("packaged UI = %q, want %q", got, packaged)
	}

	// A launcher in a flat development layout may not start a program
	// from the parent of that layout.
	flat := filepath.Join(root, "development")
	if err := os.Mkdir(flat, 0755); err != nil {
		t.Fatal(err)
	}
	s.dir = flat
	if got := s.findUI(); got != "" {
		t.Fatalf("found outside flat development directory: %q", got)
	}
}

func TestFindUISkipsDirectoryAndLinkOutsideRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	bin := filepath.Join(root, "BiN")
	dev := filepath.Join(bin, "ui", "课佑管家.exe")
	writeUICandidate(t, dev)
	if err := os.Mkdir(filepath.Join(root, "ClassAegisService.exe"), 0755); err != nil {
		t.Fatal(err)
	}
	writeUICandidate(t, filepath.Join(outside, "ClassAegisService.exe"))
	// A directory junction requires no symlink privilege on Windows.
	cmd := exec.Command("cmd.exe", "/c", "mklink", "/J", filepath.Join(root, "课佑管家"), outside)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create test junction: %v (%s)", err, out)
	}
	t.Cleanup(func() { _ = os.Remove(filepath.Join(root, "课佑管家")) })
	s := &supervisor{dir: bin}
	if got := s.findUI(); got != dev {
		t.Fatalf("UI = %q, want safe fallback %q", got, dev)
	}
}
