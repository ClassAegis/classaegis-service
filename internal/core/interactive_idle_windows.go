// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package core

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	lastInputInfo  = windows.NewLazySystemDLL("user32.dll").NewProc("GetLastInputInfo")
	idleTickCount  = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount")
	consoleSession = windows.NewLazySystemDLL("kernel32.dll").NewProc("WTSGetActiveConsoleSessionId")
)

func interactiveIdleSeconds() (uint32, bool) {
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil || session == 0 {
		return 0, false
	}
	active, _, _ := consoleSession.Call()
	if uint32(active) != session {
		return 0, false
	}
	input := struct{ size, tick uint32 }{size: 8}
	if ok, _, _ := lastInputInfo.Call(uintptr(unsafe.Pointer(&input))); ok == 0 {
		return 0, false
	}
	now, _, _ := idleTickCount.Call()
	idle := uint32(now) - input.tick
	if idle >= 1<<31 {
		return 0, false
	}
	return idle / 1000, true
}
