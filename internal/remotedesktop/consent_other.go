// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows

package remotedesktop

func ConfirmLocalConsent(int) bool { return false }
