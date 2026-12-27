// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package remotedesktop

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

func ConfirmLocalConsent(maxDurationSeconds int) bool {
	user32 := windows.NewLazySystemDLL("user32.dll")
	messageBox := user32.NewProc("MessageBoxW")
	text, _ := windows.UTF16PtrFromString(fmt.Sprintf("ClassAegis will capture this desktop locally for up to %d seconds. The preview is bound to 127.0.0.1. Start?", maxDurationSeconds))
	title, _ := windows.UTF16PtrFromString("ClassAegis remote desktop preview")
	result, _, _ := messageBox.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x00000004|0x00000030|0x00040000|0x00010000)
	return result == 6
}
