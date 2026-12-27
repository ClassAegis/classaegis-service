// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package core

import "golang.org/x/sys/windows"

func diagnosticDiskFree(path string) (uint64, error) {
	value, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var available, total, free uint64
	err = windows.GetDiskFreeSpaceEx(value, &available, &total, &free)
	return available, err
}
