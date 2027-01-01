// SPDX-License-Identifier: AGPL-3.0-only
package legacyinstall

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"path/filepath"
	"strings"
)

const ServiceName = "ClassAegisCore"

// The interactive launcher needs only read access, including for a standard user.
func ServiceInstalled(bin string) bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+ServiceName, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	value, _, err := key.GetStringValue("ImagePath")
	if err != nil {
		return false
	}
	args, err := windows.DecomposeCommandLine(value)
	return err == nil && len(args) >= 2 && args[1] == "-service" && strings.EqualFold(filepath.Clean(args[0]), filepath.Join(bin, "ClassAegisCore.exe"))
}
