// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows

package core

func interactiveIdleSeconds() (uint32, bool) { return 0, false }
