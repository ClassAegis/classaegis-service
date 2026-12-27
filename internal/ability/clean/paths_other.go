// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows

package clean

import (
	"io/fs"
	"os"
	"path/filepath"
)

func isLinked(_ string, info fs.FileInfo) bool { return info.Mode()&fs.ModeSymlink != 0 }

func removeJunk(path string, expected fs.FileInfo) error {
	if !safeDirectory(filepath.Dir(path)) {
		return fs.ErrPermission
	}
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !current.Mode().IsRegular() || !os.SameFile(current, expected) || current.Size() != expected.Size() ||
		!current.ModTime().Equal(expected.ModTime()) {
		return fs.ErrPermission
	}
	return os.Remove(path)
}
