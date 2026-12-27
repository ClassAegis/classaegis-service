// SPDX-License-Identifier: AGPL-3.0-only
package clean

import (
	"io/fs"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func isLinked(_ string, info fs.FileInfo) bool {
	if info.Mode()&fs.ModeSymlink != 0 {
		return true
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func openCleanupPath(path string, access uint32) (windows.Handle, windows.ByHandleFileInformation, error) {
	var info windows.ByHandleFileInformation
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, info, err
	}
	handle, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, info, err
	}
	if err = windows.GetFileInformationByHandle(handle, &info); err != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		windows.CloseHandle(handle)
		if err == nil {
			err = windows.ERROR_ACCESS_DENIED
		}
		return 0, info, err
	}
	return handle, info, nil
}

// Hold the directory chain against renames while deleting the opened file.
func removeJunk(path string, expected fs.FileInfo) error {
	var parents []string
	for dir := filepath.Dir(path); filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		parents = append(parents, dir)
	}
	for i := len(parents) - 1; i >= 0; i-- {
		handle, info, err := openCleanupPath(parents[i], windows.FILE_READ_ATTRIBUTES)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(handle)
		if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return windows.ERROR_ACCESS_DENIED
		}
	}
	handle, info, err := openCleanupPath(path, windows.DELETE|windows.FILE_READ_ATTRIBUTES)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_READONLY) != 0 ||
		size != expected.Size() || info.LastWriteTime.Nanoseconds() != expected.ModTime().UnixNano() {
		return windows.ERROR_ACCESS_DENIED
	}
	deleteFile := uint32(1)
	return windows.SetFileInformationByHandle(handle, windows.FileDispositionInfo, (*byte)(unsafe.Pointer(&deleteFile)), uint32(unsafe.Sizeof(deleteFile)))
}
