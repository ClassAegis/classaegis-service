// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"fmt"

	"os"
	"path/filepath"
	"time"
	"unsafe"

	"github.com/ClassAegis/classaegis-service/internal/legacyinstall"
	"github.com/ClassAegis/classaegis-service/internal/platform"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Only install a boot service when ordinary users cannot replace the
// executable or redirect the service using a writable configuration.
func trustedOwner(sid *windows.SID) bool {
	return sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) ||
		sid.String() == "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464" // TrustedInstaller
}

func checkServicePath(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
		return fmt.Errorf("unsafe service path %s", path)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !trustedOwner(owner) {
		return fmt.Errorf("untrusted owner: %s", path)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return fmt.Errorf("missing DACL: %s", path)
	}
	const modify = windows.GENERIC_ALL | windows.GENERIC_WRITE | windows.WRITE_DAC | windows.WRITE_OWNER | windows.DELETE | windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_ATTRIBUTES | windows.FILE_WRITE_EA | 0x40 // FILE_DELETE_CHILD
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || (ace.Mask&modify != 0 && (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String() != coreSID && !trustedOwner((*windows.SID)(unsafe.Pointer(&ace.SidStart)))) {
			return fmt.Errorf("writable service path: %s", path)
		}
	}
	return nil
}

func stopCoreService(s *mgr.Service) error {
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		state, err := s.Query()
		if err != nil {
			return err
		}
		switch state.State {
		case svc.Stopped:
			return nil
		case svc.Running:
			if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
				return err
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("Core service stop timed out")
}

// Core must be able to acknowledge events written by interactive sessions
// and atomically replace the previous installation's queue files.
func grantCoreState() error {
	sid, _, _, err := windows.LookupSID("", "NT SERVICE\\ClassAegisCore")
	if err != nil {
		return err
	}
	root := platform.DataDir()
	for _, name := range []string{"", "campus", "campus\\events", "receipts.json", "pending-seq.json", "campus\\sync.json"} {
		path := filepath.Join(root, name)
		dir := filepath.Ext(name) == ""
		if dir {
			if err := os.Mkdir(path, 0755); err != nil && !os.IsExist(err) {
				return err
			}
		}
		info, err := os.Lstat(path)
		if !dir && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() != dir {
			return fmt.Errorf("invalid Core state path %s", path)
		}
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return err
		}
		acl, _, err := sd.DACL()
		if err != nil || acl == nil {
			return fmt.Errorf("cannot read ACL for %s", path)
		}
		entry := windows.EXPLICIT_ACCESS{
			AccessMode:        windows.GRANT_ACCESS,
			AccessPermissions: windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE | windows.DELETE,
			Trustee:           windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeValue: windows.TrusteeValueFromSID(sid)},
		}
		if dir {
			entry.AccessPermissions = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE | windows.FILE_TRAVERSE
			if name == "campus\\events" {
				entry.AccessPermissions |= 0x40 // FILE_DELETE_CHILD
				entry.Inheritance = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE
			}
		}
		updated, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{entry}, acl)
		if err != nil {
			return err
		}
		if err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, updated, nil); err != nil {
			return err
		}
	}
	private := filepath.Join(root, "core-private")
	if err := os.Mkdir(private, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if err := protectPath(private, false); err != nil {
		return err
	}
	ackDir := filepath.Join(root, "campus", "events", "acknowledged")
	if err := os.Mkdir(ackDir, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	// Ability can read Core's acknowledgement journal, but cannot create acknowledgements.
	if err := protectPath(ackDir, true); err != nil {
		return err
	}
	return nil
}

func maintainCore(root, action string) error {
	bin := filepath.Join(root, "bin")
	exe := filepath.Join(bin, "ClassAegisCore.exe")
	conf := filepath.Join(root, "conf", "config.toml")
	installed := legacyinstall.ServiceInstalled(bin)
	if !installed && action != "install-service" {
		return nil
	}
	if action == "install-service" {
		if err := repairACL(root); err != nil {
			return err
		}
		for _, p := range []string{root, bin, exe, filepath.Dir(conf), conf} {
			if err := checkServicePath(p); err != nil {
				return err
			}
		}
		if !installed {
			if err := legacyinstall.StageLegacyCredentials(func(path string) error { return protectPath(path, false) }); err != nil {
				return err
			}
		}
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	var service *mgr.Service
	if installed {
		service, err = manager.OpenService(legacyinstall.ServiceName)
	} else {
		cfg := mgr.Config{StartType: mgr.StartAutomatic, DisplayName: "课佑核心服务", ServiceStartName: "NT SERVICE\\ClassAegisCore", ErrorControl: mgr.ErrorNormal}
		service, err = manager.CreateService(legacyinstall.ServiceName, exe, cfg, "-service", "-config", conf)
	}
	if err != nil {
		return err
	}
	defer service.Close()
	switch action {
	case "stop-service":
		return stopCoreService(service)
	case "remove-service":
		if err := stopCoreService(service); err != nil {
			return err
		}
		return service.Delete()
	case "install-service":
		if err := grantCoreState(); err != nil {
			if !installed {
				_ = service.Delete()
			}
			return err
		}
		dir := filepath.Join(platform.DataDir(), "executions")
		if err = os.MkdirAll(dir, 0700); err == nil {
			err = protectPath(dir, false)
		}
		if err != nil {
			if !installed {
				_ = service.Delete()
			}
			return err
		}
		err = service.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 15 * time.Second}}, 86400)
		if err == nil {
			err = service.Start()
			if err == nil {
				deadline := time.Now().Add(25 * time.Second)
				for {
					state, queryErr := service.Query()
					if queryErr != nil {
						err = queryErr
						break
					}
					if state.State == svc.Running {
						break
					}
					if state.State == svc.Stopped || time.Now().After(deadline) {
						err = errors.New("Core failed to enter running state")
						break
					}
					time.Sleep(200 * time.Millisecond)
				}
			}
		}
		if err != nil && !installed {
			_ = service.Delete()
		}
		return err
	case "start-service":
		if err := service.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return err
		}
	}
	return nil
}
