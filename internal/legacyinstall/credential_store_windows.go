// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package legacyinstall

import (
	"encoding/json"
	"errors"
	"github.com/ClassAegis/classaegis-service/internal/platform"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func protectCredentials(data []byte) ([]byte, error) {
	return sealCredentials(data, windows.CRYPTPROTECT_UI_FORBIDDEN)
}
func sealCredentials(data []byte, flags uint32) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty credentials")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, flags, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// Only the original activating account can stage the DPAPI handoff.
// The service replaces the machine-scope envelope with its own user-scope blob.
func StageLegacyCredentials(restrict func(string) error) error {
	c, err := readCredentials()
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || c.DeviceSecret == "" || c.MqttToken == "" {
		return errors.New("run setup under the original activation account")
	}
	dir := filepath.Join(platform.DataDir(), "core-private")
	if err = os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if err = restrict(dir); err != nil {
		return err
	}
	plain, err := json.Marshal(c)
	if err != nil {
		return err
	}
	defer clear(plain)
	sealed, err := sealCredentials(plain, windows.CRYPTPROTECT_UI_FORBIDDEN|windows.CRYPTPROTECT_LOCAL_MACHINE)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".handoff-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(sealed)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, "handoff.bin"))
}

func ImportServiceCredentials() error {
	dir := filepath.Join(platform.DataDir(), "core-private")
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	serviceCredentialDir = dir
	path := filepath.Join(dir, "handoff.bin")
	sealed, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	plain, err := unprotectCredentials(sealed)
	if err != nil {
		return err
	}
	defer clear(plain)
	var c DeviceCredentials
	if json.Unmarshal(plain, &c) != nil || c.DeviceSecret == "" || c.MqttToken == "" {
		return errors.New("invalid handoff")
	}
	if err = persistCredentials(c); err != nil {
		return err
	}
	if saved, err := readCredentials(); err != nil || saved != c {
		return errors.New("service credential verification failed")
	}
	return os.Remove(path)
}

func unprotectCredentials(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty credentials")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
