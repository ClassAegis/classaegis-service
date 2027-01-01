// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestValidateInstallRoot(t *testing.T) {
	// Required manifest entries from the pre-Widget 0.1.17 package.
	legacy := []component{}
	for _, path := range []string{
		"bin/clamav/clamd.exe", "bin/clamav/freshclam.exe", "bin/ClassAegisLauncher.exe",
		"bin/ClassAegisCore.exe", "bin/ClassAegisAbility.exe", "bin/ClassAegisDebug.exe",
		"bin/ClassAegisCtl.exe", "bin/ClassAegisScreen.exe", "bin/mpv.exe", "bin/ClassAegisSetup.exe",
	} {
		legacy = append(legacy, component{path, 1, strings.Repeat("0", 64)})
	}
	current := append(append([]component(nil), legacy...), component{"bin/widget/ClassAegisWidget.exe", 1, strings.Repeat("0", 64)})

	for _, tt := range []struct {
		name    string
		items   []component
		extra   string
		link    string
		wantErr string
	}{
		{name: "empty"},
		{name: "0.1.17 without Widget", items: legacy},
		{name: "current", items: current},
		{name: "missing baseline", items: current[1:], wantErr: "missing component"},
		{name: "missing manifest", extra: "ClassAegisService.exe", wantErr: "expected empty directory or existing installation"},
		{name: "unrelated item", items: legacy, extra: "notes.txt", wantErr: "unrelated item"},
		{name: "hard link", items: legacy, link: "ClassAegisService.exe", wantErr: "shared file"},
		{name: "directory junction", items: legacy, link: "conf", wantErr: "unsupported link"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if tt.items != nil {
				data, err := json.Marshal(tt.items)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "components.json"), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tt.extra != "" {
				if err := os.WriteFile(filepath.Join(root, tt.extra), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tt.link == "conf" {
				out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", filepath.Join(root, tt.link), t.TempDir()).CombinedOutput()
				if err != nil {
					t.Fatalf("mklink /J: %v: %s", err, out)
				}
			} else if tt.link != "" {
				src := filepath.Join(t.TempDir(), "elsewhere.exe")
				if err := os.WriteFile(src, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(src, filepath.Join(root, tt.link)); err != nil {
					t.Fatal(err)
				}
			}
			err := validateInstallRoot(root)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("validateInstallRoot: got %v, want %q", err, tt.wantErr)
			}
		})
	}
	t.Run("incoming package still requires Widget", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "components.json")
		data, err := json.Marshal(legacy)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := replacementSet(path); err == nil || !strings.Contains(err.Error(), "ClassAegisWidget.exe") {
			t.Fatalf("replacementSet: expected missing Widget error, got %v", err)
		}
	})
}

func TestInstallACL(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("administrator required for owner assignment")
	}
	root := filepath.Join(t.TempDir(), "课佑 D")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(root, 0700))
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;WD)")
	must(err)
	acl, _, err := sd.DACL()
	must(err)
	must(windows.SetNamedSecurityInfo(root, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil))
	if err := checkServicePath(root); err == nil {
		t.Fatal("Everyone:F accepted")
	} else {
		t.Log("before Everyone:F", err)
	}
	must(repairACL(root))
	for _, path := range []string{root, filepath.Join(root, "test.exe")} {
		if path != root {
			must(os.WriteFile(path, nil, 0600))
		}
		must(checkServicePath(path))
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
		must(err)
		s := sd.String()
		t.Log("after", path, s)
		if strings.Contains(s, ";;;WD)") || !strings.Contains(s, coreSID) || !strings.Contains(s, ";;;BU)") {
			t.Fatal(s)
		}
	}
	if repairACL(root) == nil {
		t.Fatal("unrelated directory accepted")
	}
}
