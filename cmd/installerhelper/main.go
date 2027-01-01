// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

// Native installer maintenance and bootstrap; no script host is required.
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"golang.org/x/sys/windows"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type lease struct {
	OwnerPID   uint32 `json:"ownerPid"`
	OwnerStart int64  `json:"ownerStartUnixMs"`
	Expires    int64  `json:"expiresUnixMs"`
}

var components = []string{`bin\clamav\clamd.exe`, `bin\clamav\freshclam.exe`, `bin\ClassAegisLauncher.exe`, `ClassAegisService.exe`, `bin\ClassAegisCore.exe`, `bin\ClassAegisAbility.exe`, `bin\ClassAegisDebug.exe`, `bin\ClassAegisCtl.exe`, `bin\ClassAegisScreen.exe`, `bin\mpv.exe`, `bin\ClassAegisSetup.exe`, `bin\widget\ClassAegisWidget.exe`}

func processStart(pid uint32) (int64, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err = windows.GetExitCodeProcess(h, &code); err != nil {
		return 0, err
	}
	if code != 259 {
		return 0, os.ErrNotExist
	}
	var c, e, k, u windows.Filetime
	if err = windows.GetProcessTimes(h, &c, &e, &k, &u); err != nil {
		return 0, err
	}
	return time.Unix(0, c.Nanoseconds()).UnixMilli(), nil
}
func active(l lease) bool {
	if l.OwnerPID == 0 || l.Expires <= time.Now().UnixMilli() {
		return false
	}
	start, err := processStart(l.OwnerPID)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return true
	}
	return err == nil && start >= l.OwnerStart-1 && start <= l.OwnerStart+1
}
func readLease(root string) lease {
	var l lease
	data, _ := os.ReadFile(filepath.Join(root, ".classaegis-maintenance.json"))
	_ = json.Unmarshal(data, &l)
	return l
}
func processes() ([]windows.ProcessEntry32, error) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	p := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	var result []windows.ProcessEntry32
	err = windows.Process32First(h, &p)
	for err == nil {
		result = append(result, p)
		err = windows.Process32Next(h, &p)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return result, nil
}
func ancestor(owner, child uint32) bool {
	ps, err := processes()
	if err != nil {
		return false
	}
	for n := 0; n < 32 && child != 0; n++ {
		if child == owner {
			return true
		}
		parent := uint32(0)
		for _, p := range ps {
			if p.ProcessID == child {
				parent = p.ParentProcessID
				break
			}
		}
		child = parent
	}
	return false
}
func maintenance(root, action string, owner uint32) error {
	path := filepath.Join(root, ".classaegis-maintenance.json")
	hash := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(root))))
	name := windows.StringToUTF16Ptr(fmt.Sprintf(`Global\ClassAegis.Setup.%x`, hash))
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	defer windows.CloseHandle(h)
	wait, err := windows.WaitForSingleObject(h, 10000)
	if err != nil {
		return err
	}
	if wait != windows.WAIT_OBJECT_0 && wait != windows.WAIT_ABANDONED {
		return fmt.Errorf("maintenance mutex timeout")
	}
	defer windows.ReleaseMutex(h)
	old := readLease(root)
	if action == "complete" {
		if active(old) && old.OwnerPID != owner {
			return nil
		}
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if active(old) {
		if old.OwnerPID == owner || ancestor(old.OwnerPID, owner) {
			return nil
		}
		return fmt.Errorf("another installer owns maintenance: PID %d", old.OwnerPID)
	}
	start, err := processStart(owner)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0755); err != nil {
		return err
	}
	data, _ := json.Marshal(lease{owner, start, time.Now().Add(2 * time.Hour).UnixMilli()})
	return os.WriteFile(path, data, 0600)
}
func normalizeRoot(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("absolute install directory required")
	}
	root = filepath.Clean(root)
	if root == filepath.VolumeName(root)+`\` {
		return "", fmt.Errorf("volume root is not an installation directory")
	}
	return root, nil
}
func stopProcesses(root string) error {
	return stopProcessesFrom(root, processes)
}
func stopProcessesFrom(root string, listProcesses func() ([]windows.ProcessEntry32, error)) error {
	time.Sleep(600 * time.Millisecond)
	targets := make([]string, len(components))
	for i, rel := range components {
		targets[i] = filepath.Join(root, rel)
	}
	for round := 0; round < 5; round++ {
		ps, err := listProcesses()
		if err != nil {
			return err
		}
		stopped := 0
		for _, target := range targets {
			for _, p := range ps {
				if p.ProcessID == uint32(os.Getpid()) || !strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), filepath.Base(target)) {
					continue
				}
				// Validate and terminate through the same handle, protecting against PID reuse.
				h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, p.ProcessID)
				if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
					continue
				}
				if err != nil {
					return fmt.Errorf("query PID %d: %w", p.ProcessID, err)
				}
				buf := make([]uint16, 32768)
				size := uint32(len(buf))
				err = windows.QueryFullProcessImageName(h, 0, &buf[0], &size)
				if err != nil {
					var code uint32
					exited := windows.GetExitCodeProcess(h, &code) == nil && code != 259
					windows.CloseHandle(h)
					if exited {
						continue
					}
					return fmt.Errorf("image PID %d: %w", p.ProcessID, err)
				}
				if !strings.EqualFold(filepath.Clean(windows.UTF16ToString(buf[:size])), target) {
					windows.CloseHandle(h)
					continue
				}
				log.Printf("Stopping %s PID %d", target, p.ProcessID)
				err = windows.TerminateProcess(h, 0)
				wait, waitErr := windows.WaitForSingleObject(h, 10000)
				windows.CloseHandle(h)
				if waitErr != nil || wait != windows.WAIT_OBJECT_0 {
					return fmt.Errorf("stop PID %d: %v; wait %d: %v", p.ProcessID, err, wait, waitErr)
				}
				stopped++
			}
		}
		if stopped == 0 {
			for _, file := range append(targets, filepath.Join(root, `bin\d3dcompiler_43.dll`), filepath.Join(root, `bin\vulkan-1.dll`)) {
				for retry := 0; ; retry++ {
					h, err := windows.CreateFile(windows.StringToUTF16Ptr(file), windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
					if err == nil {
						windows.CloseHandle(h)
						break
					}
					if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
						break
					}
					if retry >= 19 {
						return fmt.Errorf("file locked: %s: %w", file, err)
					}
					time.Sleep(250 * time.Millisecond)
				}
			}
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("installation processes keep restarting")
}
func initialize(root string) error {
	path := filepath.Join(root, "conf", "config.toml")
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	token := make([]byte, 32)
	sn := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return err
	}
	if _, err := rand.Read(sn); err != nil {
		return err
	}
	content := fmt.Sprintf("[device]\r\nschool_code = \"local\"\r\nsn = \"local-%x\"\r\n\r\n[agent]\r\nlocal_only = true\r\nipc_token = \"%x\"\r\nheartbeat_seconds = 60\r\n\r\n[popup]\r\nenabled = false\r\n\r\n[av]\r\ndeployment = \"embedded\"\r\nupdate_mode = \"online\"\r\ndefault_on_detect = \"quarantine\"\r\n", sn, token)
	// Publish a complete config atomically without replacing existing credentials.
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.WriteString(content)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	err = windows.MoveFile(windows.StringToUTF16Ptr(f.Name()), windows.StringToUTF16Ptr(path))
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
		return nil
	}
	return err
}
func start(root string, backendOnly bool) error {
	if active(readLease(root)) {
		log.Print("Maintenance active; skipping startup")
		return nil
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		args := "-action start -backend-only -root " + syscall.EscapeArg(root)
		if err := windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), windows.StringToUTF16Ptr(exe), windows.StringToUTF16Ptr(args), windows.StringToUTF16Ptr(root), windows.SW_HIDE); err != nil {
			return err
		}
	} else {
		if err := initialize(root); err != nil {
			return err
		}
		cmd := exec.Command(filepath.Join(root, `bin\ClassAegisLauncher.exe`), "-config", filepath.Join(root, `conf\config.toml`))
		cmd.Dir = root
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err != nil {
			return err
		}
		_ = cmd.Process.Release()
	}
	if !backendOnly {
		cmd := exec.Command(filepath.Join(root, "ClassAegisService.exe"))
		cmd.Dir = root
		if err := cmd.Start(); err != nil {
			return err
		}
		_ = cmd.Process.Release()
	}
	return nil
}
func main() {
	root := flag.String("root", "", "installation root")
	action := flag.String("action", "start", "prepare, complete, initialize, start")
	owner := flag.Uint("owner", uint(os.Getpid()), "installer PID")
	backend := flag.Bool("backend-only", false, "start backend only")
	flag.Parse()
	logFile := filepath.Join(os.TempDir(), fmt.Sprintf("ClassAegis-maintenance-%d.log", *owner))
	if f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
		defer f.Close()
		log.SetOutput(f)
	}
	log.Printf("Native setup action=%s owner=%d", *action, *owner)
	if *root == "" {
		exe, _ := os.Executable()
		*root = filepath.Dir(filepath.Dir(exe))
	}
	normalized, err := normalizeRoot(*root)
	if err == nil {
		switch *action {
		case "repair-acl":
			err = repairACL(normalized)
		case "prepare":
			err = maintenance(normalized, *action, uint32(*owner))
			if err == nil {
				err = maintainCore(normalized, "stop-service")
			}
			if err == nil {
				err = stopProcesses(normalized)
			}
		case "complete":
			err = maintenance(normalized, *action, uint32(*owner))
			if err == nil && !active(readLease(normalized)) {
				err = maintainCore(normalized, "start-service")
			}
		case "install-service", "remove-service", "stop-service":
			current := readLease(normalized)
			if !active(current) || (current.OwnerPID != uint32(*owner) && !ancestor(current.OwnerPID, uint32(*owner))) {
				err = errors.New("installer lease required")
				break
			}
			err = maintainCore(normalized, *action)
		case "backup", "rollback", "verify", "commit":
			current := readLease(normalized)
			if !active(current) || current.OwnerPID != uint32(*owner) {
				err = errors.New("installer lease required")
				break
			}
			exe, exeErr := os.Executable()
			if exeErr != nil {
				err = exeErr
				break
			}
			source := filepath.Join(filepath.Dir(exe), "components.json")
			switch *action {
			case "backup":
				err = backup(normalized, source)
			case "rollback":
				err = rollback(normalized, source)
			case "verify":
				err = verify(normalized, source)
			case "commit":
				err = commit(normalized, source)
			}
		case "initialize":
			err = initialize(normalized)
		case "start":
			err = start(normalized, *backend)
		default:
			err = fmt.Errorf("unknown action: %s", *action)
		}
	}
	if err != nil {
		log.Printf("ERROR: %v", err)
		os.Exit(1)
	}
	log.Print("Completed")
}
