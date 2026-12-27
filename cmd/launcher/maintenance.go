// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

type maintenanceLease struct {
	OwnerPID   uint32 `json:"ownerPid"`
	OwnerStart int64  `json:"ownerStartUnixMs"`
	Expires    int64  `json:"expiresUnixMs"`
}

func maintenanceRoot(binDir string) string {
	if strings.EqualFold(filepath.Base(binDir), "bin") {
		return filepath.Dir(binDir)
	}
	return binDir
}

func maintenanceActive(binDir string) bool {
	data, err := os.ReadFile(filepath.Join(maintenanceRoot(binDir), ".classaegis-maintenance.json"))
	if err != nil {
		return false
	}
	var lease maintenanceLease
	if json.Unmarshal(data, &lease) != nil || lease.OwnerPID == 0 || lease.Expires <= time.Now().UnixMilli() {
		return false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, lease.OwnerPID)
	if err != nil {
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(handle)
	var exitCode uint32
	if windows.GetExitCodeProcess(handle, &exitCode) != nil || exitCode != 259 {
		return false
	}
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(handle, &created, &exited, &kernel, &user) != nil {
		return true
	}
	difference := time.Unix(0, created.Nanoseconds()).UnixMilli() - lease.OwnerStart
	return difference >= -1 && difference <= 1
}
