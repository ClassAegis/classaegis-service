// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows && !linux

package core

import "fmt"

func diagnosticDiskFree(string) (uint64, error) { return 0, fmt.Errorf("disk free metric unavailable") }
