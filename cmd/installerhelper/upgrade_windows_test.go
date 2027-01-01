// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradeRecovery(t *testing.T) {
	const widgetPath = `bin\widget\ClassAegisWidget.exe`
	root := t.TempDir()
	source := filepath.Join(t.TempDir(), "components.json")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	put := func(name, value string) {
		path := filepath.Join(root, name)
		must(os.MkdirAll(filepath.Dir(path), 0755))
		must(os.WriteFile(path, []byte(value), 0600))
	}
	check := func(name, want string) {
		data, err := os.ReadFile(filepath.Join(root, name))
		must(err)
		if string(data) != want {
			t.Fatalf("%s: %q", name, data)
		}
	}
	var items []component
	for _, name := range components {
		if name != widgetPath {
			put(name, "old")
		}
		if name != "ClassAegisService.exe" {
			items = append(items, component{name, 3, fmt.Sprintf("%x", sha256.Sum256([]byte("new")))})
		}
	}
	data, err := json.Marshal(items)
	must(err)
	must(os.WriteFile(source, data, 0600))
	put("conf/config.toml", "existing identity")
	must(backup(root, source))
	for _, name := range components {
		put(name, "new")
	}
	put(components[0], "bad")
	if verify(root, source) == nil {
		t.Fatal("corrupt component accepted")
	}
	must(rollback(root, source))
	for _, name := range components {
		if name != widgetPath {
			check(name, "old")
		}
	}
	if _, err := os.Stat(filepath.Join(root, widgetPath)); !os.IsNotExist(err) {
		t.Fatalf("rollback should remove the newly introduced Widget, got %v", err)
	}
	check("conf/config.toml", "existing identity")
	must(backup(root, source))
	put(components[0], "interrupted")
	must(backup(root, source))
	must(rollback(root, source))
	check(components[0], "old")
	must(backup(root, source))
	for _, name := range components {
		put(name, "new")
	}
	exe, err := os.Executable()
	must(err)
	binary, err := os.ReadFile(exe)
	must(err)
	must(os.WriteFile(filepath.Join(root, "ClassAegisService.exe"), binary, 0600))
	put("components.json", string(data))
	must(verify(root, source))
	must(commit(root, source))
	check(components[0], "new")
	check(widgetPath, "new")
	check("conf/config.toml", "existing identity")
}
