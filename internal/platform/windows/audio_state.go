// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package windows

import (
	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"runtime"
	"unsafe"
)

// AudioState reads the default output endpoint; values are actual OS state.
func (w *Windows) AudioState() (int, bool, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		return 0, false, err
	}
	defer ole.CoUninitialize()
	var enumerator *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &enumerator); err != nil {
		return 0, false, err
	}
	defer enumerator.Release()
	var device *wca.IMMDevice
	if err := enumerator.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &device); err != nil {
		return 0, false, err
	}
	defer device.Release()
	var endpoint *wca.IAudioEndpointVolume
	if err := device.Activate(wca.IID_IAudioEndpointVolume, wca.CLSCTX_ALL, unsafe.Pointer(nil), &endpoint); err != nil {
		return 0, false, err
	}
	defer endpoint.Release()
	var level float32
	var muted bool
	if err := endpoint.GetMasterVolumeLevelScalar(&level); err != nil {
		return 0, false, err
	}
	if err := endpoint.GetMute(&muted); err != nil {
		return 0, false, err
	}
	return int(level*100 + 0.5), muted, nil
}
