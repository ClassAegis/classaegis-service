// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows

package software

import "errors"

func collectInstalled(bool) (Snapshot, error) {
	return Snapshot{}, errors.New("软件清单需要 Windows")
}
func openInstalled(Item) (bool, string, string, map[string]any) {
	return false, "E_PLATFORM_UNSUPPORTED", "应用启动仅支持 Windows", nil
}
func uninstallInstalled(Item) (bool, string, string, map[string]any) {
	return false, "E_PLATFORM_UNSUPPORTED", "应用卸载仅支持 Windows", nil
}
func hydrateIcons([]Item) {}
