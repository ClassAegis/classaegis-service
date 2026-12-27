// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package windows

import (
	"encoding/binary"
	"fmt"
	"os/exec"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var playSound = windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW")

func (w *Windows) PlayBell(loops int) error {
	const aliasNoFallback = 0x00010002
	alias, err := windows.UTF16PtrFromString("SystemExclamation")
	if err != nil {
		return err
	}
	for i := 0; i < loops; i++ {
		ok, _, _ := playSound.Call(uintptr(unsafe.Pointer(alias)), 0, aliasNoFallback)
		if ok == 0 {
			return fmt.Errorf("Windows system bell could not be played")
		}
	}
	return nil
}

func (w *Windows) PlayBellWAV(data []byte, loops int) error {
	return playPCM(data, loops, 24576)
}

func (w *Windows) PlayListeningWAV(data []byte) error {
	return playPCM(data, 1, 8000*2*300+44)
}

func playPCM(data []byte, loops, limit int) error {
	if len(data) <= 44 || len(data) > limit || len(data)%2 != 0 ||
		string(data[:4]) != "RIFF" || string(data[8:16]) != "WAVEfmt " ||
		binary.LittleEndian.Uint32(data[4:8]) != uint32(len(data)-8) ||
		binary.LittleEndian.Uint32(data[16:20]) != 16 ||
		binary.LittleEndian.Uint32(data[20:24]) != 0x00010001 ||
		binary.LittleEndian.Uint32(data[24:28]) != 8000 ||
		binary.LittleEndian.Uint32(data[28:32]) != 16000 ||
		binary.LittleEndian.Uint32(data[32:36]) != 0x00100002 ||
		string(data[36:40]) != "data" || binary.LittleEndian.Uint32(data[40:44]) != uint32(len(data)-44) {
		return fmt.Errorf("invalid PCM WAV bell")
	}
	const memoryNoFallback = 0x00000006
	for i := 0; i < loops; i++ {
		ok, _, _ := playSound.Call(uintptr(unsafe.Pointer(&data[0])), 0, memoryNoFallback)
		runtime.KeepAlive(data)
		if ok == 0 {
			return fmt.Errorf("Windows custom bell could not be played")
		}
	}
	return nil
}

func (w *Windows) Shutdown() error {
	output, err := exec.Command("shutdown.exe", "/s", "/t", "0").CombinedOutput()
	if err != nil {
		return fmt.Errorf("shutdown failed: %w: %s", err, output)
	}
	return nil
}
