// SPDX-License-Identifier: AGPL-3.0-only
//go:build linux

package core

import "syscall"

func diagnosticDiskFree(path string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}
