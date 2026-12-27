// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows

package av

import (
	"os"
	"os/exec"
)

func securePath(path string, dir bool) error {
	if dir {
		return os.Chmod(path, 0700)
	}
	return os.Chmod(path, 0600)
}
func runChild(cmd *exec.Cmd) error { return cmd.Run() }
