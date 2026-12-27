// SPDX-License-Identifier: AGPL-3.0-only
package media

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/cpu"
	"golang.org/x/sys/windows"
)

var (
	createDXGIFactory = windows.NewLazySystemDLL("dxgi.dll").NewProc("CreateDXGIFactory1")
	getFirmwareType   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetFirmwareType")
)

type dxgiDescription struct {
	Name                                [128]uint16
	Vendor, Device, Subsystem, Revision uint32
	Dedicated, DedicatedSystem, Shared  uintptr
	LUID                                [2]uint32
	Flags                               uint32
}

type dxgiMode struct {
	Width, Height, Numerator, Denominator uint32
	Format, Scanline, Scaling             uint32
}

// DXGI is a COM interface with a fixed vtable, not an Automation object.
func dxgiMethod(object *uintptr, method int) uintptr {
	table := *(**[32]uintptr)(unsafe.Pointer(object))
	return table[method]
}

func releaseDXGI(object *uintptr) {
	syscall.SyscallN(dxgiMethod(object, 2), uintptr(unsafe.Pointer(object)))
}

func enumerateDXGI(object *uintptr, method int, index uintptr) *uintptr {
	var child *uintptr
	status, _, _ := syscall.SyscallN(dxgiMethod(object, method), uintptr(unsafe.Pointer(object)), index, uintptr(unsafe.Pointer(&child)))
	if status != 0 {
		return nil
	}
	return child
}

func getDXGIModes(output *uintptr, count *uint32, modes *dxgiMode) uintptr {
	status, _, _ := syscall.SyscallN(dxgiMethod(output, 8), uintptr(unsafe.Pointer(output)), 28, 0, uintptr(unsafe.Pointer(count)), uintptr(unsafe.Pointer(modes)))
	return status
}

func displayModes(adapter *uintptr, width, height uint32) []string {
	var modes []string
	for n := uintptr(0); n < 32; n++ {
		output := enumerateDXGI(adapter, 7, n)
		if output == nil {
			break
		}
		var count uint32
		// DXGI_FORMAT_R8G8B8A8_UNORM. A zero-length call reports the required size.
		if getDXGIModes(output, &count, nil) == 0 && count > 0 && count <= 4096 {
			items := make([]dxgiMode, count)
			if getDXGIModes(output, &count, &items[0]) == 0 && count <= uint32(len(items)) {
				for i := int(count) - 1; i >= 0 && len(modes) < 24; i-- {
					mode := items[i]
					if mode.Width < 800 || mode.Height < 600 || mode.Denominator == 0 ||
						(width > 0 && mode.Width > width) || (height > 0 && mode.Height > height) {
						continue
					}
					label := fmt.Sprintf("%d×%d @ %.0f Hz", mode.Width, mode.Height, float64(mode.Numerator)/float64(mode.Denominator))
					if !slices.Contains(modes, label) {
						modes = append(modes, label)
					}
				}
			}
		}
		releaseDXGI(output)
	}
	return modes
}

func enrichGraphics(result map[string]any) {
	if createDXGIFactory.Find() != nil {
		return
	}
	graphics, _ := result["graphics"].([]any)
	guid := windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var factory *uintptr
	status, _, _ := createDXGIFactory.Call(uintptr(unsafe.Pointer(&guid)), uintptr(unsafe.Pointer(&factory)))
	if status != 0 || factory == nil {
		return
	}
	defer releaseDXGI(factory)
	for i := uintptr(0); i < 32; i++ {
		adapter := enumerateDXGI(factory, 12, i)
		if adapter == nil {
			break
		}
		var description dxgiDescription
		status, _, _ := syscall.SyscallN(dxgiMethod(adapter, 10), uintptr(unsafe.Pointer(adapter)), uintptr(unsafe.Pointer(&description)))
		if status == 0 && description.Flags&2 == 0 {
			name := strings.TrimSpace(windows.UTF16ToString(description.Name[:]))
			for _, value := range graphics {
				device, ok := value.(map[string]any)
				deviceName, _ := device["Name"].(string)
				if !ok || !strings.EqualFold(strings.TrimSpace(deviceName), name) || device["MemorySource"] != nil {
					continue
				}
				device["DedicatedBytes"] = description.Dedicated
				device["SharedBytes"] = description.Shared
				device["MemorySource"] = "DXGI"
				width, _ := device["CurrentHorizontalResolution"].(float64)
				height, _ := device["CurrentVerticalResolution"].(float64)
				device["DisplayModes"] = displayModes(adapter, uint32(width), uint32(height))
				break
			}
		}
		releaseDXGI(adapter)
	}
}

func enrichHardware(result map[string]any) {
	if getFirmwareType.Find() == nil {
		var firmware uint32
		ok, _, _ := getFirmwareType.Call(uintptr(unsafe.Pointer(&firmware)))
		if ok != 0 && (firmware == 1 || firmware == 2) {
			result["firmware"] = map[uint32]string{1: "Legacy BIOS", 2: "UEFI"}[firmware]
			result["firmwareEvidence"] = "Windows GetFirmwareType"
		}
	}
	var features []string
	for _, feature := range []struct {
		name      string
		supported bool
	}{
		{"SSE2", cpu.X86.HasSSE2}, {"SSE3", cpu.X86.HasSSE3}, {"SSSE3", cpu.X86.HasSSSE3},
		{"SSE4.1", cpu.X86.HasSSE41}, {"SSE4.2", cpu.X86.HasSSE42}, {"AVX", cpu.X86.HasAVX},
		{"AVX2", cpu.X86.HasAVX2}, {"FMA", cpu.X86.HasFMA}, {"AES", cpu.X86.HasAES},
	} {
		if feature.supported {
			features = append(features, feature.name)
		}
	}
	result["cpuFeatures"] = features
	enrichGraphics(result)
}
