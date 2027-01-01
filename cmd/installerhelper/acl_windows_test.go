// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
