// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestMaintenanceLease(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	marker := filepath.Join(root, ".classaegis-maintenance.json")
	if maintenanceActive(bin) {
		t.Fatal("missing lease is active")
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &created, &exited, &kernel, &user); err != nil {
		t.Fatal(err)
	}
	lease := maintenanceLease{uint32(os.Getpid()), time.Unix(0, created.Nanoseconds()).UnixMilli(), time.Now().Add(time.Hour).UnixMilli()}
	write := func() {
		data, _ := json.Marshal(lease)
		if err := os.WriteFile(marker, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	if !maintenanceActive(bin) {
		t.Fatal("live installer lease is inactive")
	}
	// A maintenance request must prevent even an explicitly requested child start.
	s := &supervisor{dir: bin}
	c := &child{name: "must-not-start.exe"}
	s.start(c)
	if c.running {
		t.Fatal("maintenance started a child")
	}
	lease.OwnerStart -= 1000
	write()
	if maintenanceActive(bin) {
		t.Fatal("PID with a different start time accepted")
	}
	lease.OwnerStart += 1000
	lease.Expires = time.Now().Add(-time.Second).UnixMilli()
	write()
	if maintenanceActive(bin) {
		t.Fatal("expired lease accepted")
	}
	if err := os.WriteFile(marker, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if maintenanceActive(bin) {
		t.Fatal("invalid lease accepted")
	}
}

func TestDeadInstallerDoesNotBlockStartup(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/c", "exit", "0")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	data, _ := json.Marshal(maintenanceLease{uint32(cmd.Process.Pid), 0, time.Now().Add(time.Hour).UnixMilli()})
	if err := os.WriteFile(filepath.Join(root, ".classaegis-maintenance.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if maintenanceActive(filepath.Join(root, "bin")) {
		t.Fatal("dead installer blocks startup")
	}
}
