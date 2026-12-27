// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package software

import (
	"fmt"
	"golang.org/x/sys/windows/registry"
	"testing"
	"time"
)

func TestRegistryInventoryIncludesBothViewsAndSkipsHidden(t *testing.T) {
	path := fmt.Sprintf(`Software\ClassAegisInventoryTest-%d`, time.Now().UnixNano())
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil {
		t.Skipf("registry writes unavailable in this environment: %v", err)
	}
	key.Close()
	t.Cleanup(func() {
		for _, name := range []string{"visible", "hidden", "update"} {
			registry.DeleteKey(registry.CURRENT_USER, path+`\`+name)
		}
		registry.DeleteKey(registry.CURRENT_USER, path)
	})
	for _, name := range []string{"visible", "hidden", "update"} {
		sub, _, err := registry.CreateKey(registry.CURRENT_USER, path+`\`+name, registry.ALL_ACCESS)
		if err != nil {
			t.Fatal(err)
		}
		if err = sub.SetStringValue("DisplayName", name); err != nil {
			t.Fatal(err)
		}
		switch name {
		case "visible":
			sub.SetStringValue("DisplayVersion", "1.2")
			sub.SetStringValue("InstallDate", "20261112")
			sub.SetDWordValue("EstimatedSize", 42)
		case "hidden":
			sub.SetDWordValue("SystemComponent", 1)
		case "update":
			sub.SetStringValue("ReleaseType", "Security Update")
		}
		sub.Close()
	}
	for _, view := range []uint32{registry.WOW64_32KEY, registry.WOW64_64KEY} {
		items, err := readRegistry(registry.CURRENT_USER, path, view, "loadedUser")
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || items[0].Name != "visible" || items[0].EstimatedSizeBytes == nil || *items[0].EstimatedSizeBytes != 42*1024 {
			t.Fatalf("view %d: %+v", view, items)
		}
	}
}
