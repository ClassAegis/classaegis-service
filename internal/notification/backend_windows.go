// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package notification

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
)

//go:embed announcement.ps1
var announcementScript string

type windowsBackend struct{}

func NewBackend() Backend {
	if exe, err := os.Executable(); err == nil {
		path := filepath.Join(filepath.Dir(exe), "widget", "ClassAegisWidget.exe")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return &widgetBackend{path: path}
		}
	}
	return windowsBackend{}
}
func (windowsBackend) Start(s Spec, changed func(string)) (func() error, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	encoded := utf16.Encode([]rune(announcementScript))
	raw := make([]byte, len(encoded)*2)
	for i, ch := range encoded {
		binary.LittleEndian.PutUint16(raw[i*2:], ch)
	}
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		systemRoot = `C:\Windows`
	}
	cmd := exec.Command(filepath.Join(systemRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoLogo", "-NoProfile", "-NonInteractive", "-STA", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdin = bytes.NewReader(append([]byte(base64.StdEncoding.EncodeToString(data)), '\n'))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	ready := make(chan struct{}, 1)
	done := make(chan error, 1)
	var mu sync.Mutex
	final := "dismissed"
	forced := false
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			switch scanner.Text() {
			case "READY":
				select {
				case ready <- struct{}{}:
				default:
				}
			case "ACKNOWLEDGED", "EXPIRED", "DISMISSED":
				mu.Lock()
				switch scanner.Text() {
				case "ACKNOWLEDGED":
					final = "acknowledged"
				case "EXPIRED":
					final = "expired"
				default:
					final = "dismissed"
				}
				mu.Unlock()
			}
		}
		err := cmd.Wait()
		mu.Lock()
		state := final
		intentional := forced
		mu.Unlock()
		if err != nil && !intentional {
			state = "failed"
		}
		changed(state)
		done <- err
	}()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-ready:
	case err := <-done:
		return nil, fmt.Errorf("announcement window did not render: %v", err)
	case <-timer.C:
		_ = cmd.Process.Kill()
		<-done
		return nil, fmt.Errorf("announcement window startup timed out")
	}
	// A separate watchdog bounds lifetime even if the WPF dispatcher stalls.
	go func() {
		select {
		case <-done:
		case <-time.After(time.Duration(s.TTLSeconds+5) * time.Second):
			mu.Lock()
			final = "expired"
			forced = true
			mu.Unlock()
			_ = cmd.Process.Kill()
		}
	}()
	return func() error {
		mu.Lock()
		forced = true
		final = "closed"
		mu.Unlock()
		err := cmd.Process.Kill()
		if errors.Is(err, os.ErrProcessDone) {
			return nil
		}
		return err
	}, nil
}
