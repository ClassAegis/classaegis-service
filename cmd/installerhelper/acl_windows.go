// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// sc.exe showsid ClassAegisCore, valid before SCM registration.
const coreSID = "S-1-5-80-4050093494-510516246-2702723982-3976995981-3254762198"

// Identify installations using the pre-Widget package layout. New components
// are required by the incoming manifest, which is verified separately.
var installedManifestBaseline = []string{
	`bin\clamav\clamd.exe`, `bin\clamav\freshclam.exe`, `bin\ClassAegisLauncher.exe`,
	`bin\ClassAegisCore.exe`, `bin\ClassAegisAbility.exe`, `bin\ClassAegisDebug.exe`,
	`bin\ClassAegisCtl.exe`, `bin\ClassAegisScreen.exe`, `bin\mpv.exe`, `bin\ClassAegisSetup.exe`,
}

func rejectLink(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attr, err := windows.GetFileAttributes(p)
	if err != nil {
		return err
	}
	if attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("unsupported link %s", path)
	}
	if attr&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		var info windows.ByHandleFileInformation
		if err = windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
			return err
		}
		if info.NumberOfLinks != 1 {
			return fmt.Errorf("shared file %s", path)
		}
	}
	return nil
}

func protectPath(path string, public bool) error {
	if err := rejectLink(path); err != nil {
		return err
	}
	spec := "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;" + coreSID + ")"
	if public {
		spec += "(A;OICI;0x1200a9;;;BU)"
	}
	sd, err := windows.SecurityDescriptorFromString(spec)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, owner, nil, acl, nil)
	if err != nil {
		return fmt.Errorf("protect %s: %w", path, err)
	}
	return checkServicePath(path)
}

func repairACL(root string) error {
	root, err := normalizeRoot(root)
	if err != nil {
		return err
	}
	if err = validateInstallRoot(root); err != nil {
		return err
	}
	return filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return protectPath(path, true)
	})
}

func validateInstallRoot(root string) error {
	if len(filepath.VolumeName(root)) != 2 {
		return fmt.Errorf("select a dedicated local NTFS directory")
	}
	for path := root; path != filepath.Dir(path); path = filepath.Dir(path) {
		if err := rejectLink(path); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		for _, entry := range entries {
			switch strings.ToLower(entry.Name()) {
			case "bin", "conf", "docs", "licenses", "classaegisservice.exe", "components.json", "uninstall.exe", "maintenance-classaegis.ps1", "start-classaegis.ps1", ".classaegis-maintenance.json", backupDir:
			default:
				name := strings.ToLower(entry.Name())
				if !strings.HasPrefix(name, "classaegisservice-") || !strings.HasSuffix(name, ".exe.bak") {
					return fmt.Errorf("unrelated item %s; select a dedicated directory", name)
				}
			}
		}
	}
	// Validate the full tree before opening the manifest or applying rights.
	if err = filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return rejectLink(path)
	}); err != nil {
		return err
	}
	if len(entries) > 0 {
		if _, err := os.Stat(filepath.Join(root, backupDir)); os.IsNotExist(err) {
			if _, err := readManifest(filepath.Join(root, "components.json"), installedManifestBaseline); err != nil {
				return fmt.Errorf("expected empty directory or existing installation: %w", err)
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}
