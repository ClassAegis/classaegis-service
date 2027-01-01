// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"golang.org/x/sys/windows"
)

func TestConfigurationPreserved(t *testing.T) {
	root := filepath.Join(t.TempDir(), "中文 安装")
	if err := initialize(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "conf", "config.toml")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Agent struct {
			Token string `toml:"ipc_token"`
			Local bool   `toml:"local_only"`
		}
	}
	if _, err = toml.Decode(string(original), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Agent.Token) != 64 || !cfg.Agent.Local {
		t.Fatalf("invalid local config: %+v", cfg)
	}
	custom := []byte("# deployment credentials must survive\n" + string(original))
	if err = os.WriteFile(path, custom, 0600); err != nil {
		t.Fatal(err)
	}
	if err = initialize(root); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if string(custom) != string(after) {
		t.Fatal("existing config overwritten")
	}
	other := t.TempDir()
	if err = initialize(other); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(other, "conf", "config.toml"))
	if string(data) == string(original) {
		t.Fatal("credentials reused")
	}
}

func TestIdleFixture(t *testing.T) {
	if os.Getenv("CLASSAEGIS_SETUP_TEST_IDLE") != "1" {
		return
	}
	time.Sleep(time.Minute)
}

func fixture(t *testing.T, path string) *exec.Cmd {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "-test.run=^TestIdleFixture$")
	cmd.Env = append(os.Environ(), "CLASSAEGIS_SETUP_TEST_IDLE=1")
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd
}

func TestLeaseOwnership(t *testing.T) {
	root := t.TempDir()
	owner := uint32(os.Getpid())
	if err := maintenance(root, "prepare", owner); err != nil {
		t.Fatal(err)
	}
	original := readLease(root)
	if !active(original) {
		t.Fatal("new lease inactive")
	}
	child := fixture(t, filepath.Join(t.TempDir(), "owner.exe"))
	// A nested uninstaller inherits its parent's maintenance rather than replacing it.
	if err := maintenance(root, "prepare", uint32(child.Process.Pid)); err != nil {
		t.Fatal(err)
	}
	if readLease(root) != original {
		t.Fatal("nested owner replaced parent")
	}
	if err := maintenance(root, "complete", uint32(child.Process.Pid)); err != nil {
		t.Fatal(err)
	}
	if readLease(root) != original {
		t.Fatal("nested completion cleared parent")
	}
	if err := maintenance(root, "complete", owner); err != nil {
		t.Fatal(err)
	}
	if active(readLease(root)) {
		t.Fatal("lease not released")
	}
	foreignStart, err := processStart(uint32(child.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	foreign := lease{uint32(child.Process.Pid), foreignStart, time.Now().Add(time.Hour).UnixMilli()}
	data, _ := json.Marshal(foreign)
	path := filepath.Join(root, ".classaegis-maintenance.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = maintenance(root, "prepare", owner); err == nil {
		t.Fatal("concurrent installer accepted")
	}
	foreign.Expires = time.Now().Add(-time.Second).UnixMilli()
	data, _ = json.Marshal(foreign)
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = maintenance(root, "prepare", owner); err != nil {
		t.Fatal(err)
	}
	wrong := readLease(root)
	wrong.OwnerStart -= 5000
	if active(wrong) {
		t.Fatal("reused PID accepted")
	}
}

func TestStopOnlyInstallationProcesses(t *testing.T) {
	root := filepath.Join(t.TempDir(), "课佑 安装")
	local := fixture(t, filepath.Join(root, "bin", "ClassAegisCore.exe"))
	outside := fixture(t, filepath.Join(t.TempDir(), "ClassAegisCore.exe"))
	widget := fixture(t, filepath.Join(root, "bin", "widget", "ClassAegisWidget.exe"))
	otherWidget := fixture(t, filepath.Join(t.TempDir(), "bin", "widget", "ClassAegisWidget.exe"))
	fixtureIDs := map[uint32]bool{}
	for _, cmd := range []*exec.Cmd{local, outside, widget, otherWidget} {
		fixtureIDs[uint32(cmd.Process.Pid)] = true
	}
	listFixtures := func() ([]windows.ProcessEntry32, error) {
		entries, err := processes()
		fixtures := entries[:0]
		for _, entry := range entries {
			if fixtureIDs[entry.ProcessID] {
				fixtures = append(fixtures, entry)
			}
		}
		return fixtures, err
	}
	if err := stopProcessesFrom(root, listFixtures); err != nil {
		t.Fatal(err)
	}
	if _, err := processStart(uint32(local.Process.Pid)); err == nil {
		t.Fatal("target still alive")
	}
	if _, err := processStart(uint32(outside.Process.Pid)); err != nil {
		t.Fatalf("outside same-name process stopped: %v", err)
	}
	if _, err := processStart(uint32(widget.Process.Pid)); err == nil {
		t.Fatal("Widget inside target installation still running")
	}
	if _, err := processStart(uint32(otherWidget.Process.Pid)); err != nil {
		t.Fatalf("Widget outside target installation stopped: %v", err)
	}
	if err := stopProcessesFrom(root, listFixtures); err != nil {
		t.Fatalf("repeat stop: %v", err)
	}
}

func TestRejectUnsafeRoot(t *testing.T) {
	for _, root := range []string{"relative", `C:\`, ""} {
		if _, err := normalizeRoot(root); err == nil {
			t.Fatalf("accepted %q", root)
		}
	}
	if root, err := normalizeRoot(`C:\课佑 安装`); err != nil || !strings.Contains(root, "课佑") {
		t.Fatal(root, err)
	}
}
