// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package notification

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type widgetBackend struct {
	path string
	mu   sync.Mutex
}

var (
	pipeServerPID    = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetNamedPipeServerProcessId")
	openInputDesktop = windows.NewLazySystemDLL("user32.dll").NewProc("OpenInputDesktop")
	getDesktopInfo   = windows.NewLazySystemDLL("user32.dll").NewProc("GetUserObjectInformationW")
	closeDesktop     = windows.NewLazySystemDLL("user32.dll").NewProc("CloseDesktop")
	wtsQuerySession  = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSQuerySessionInformationW")
	wtsFreeMemory    = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSFreeMemory")
)

func (*widgetBackend) Start(Spec, func(string)) (func() error, error) {
	return nil, errors.New("Widget notifications require a message ID")
}

func interactiveWidgetDesktop(session uint32) bool {
	var info *uint32
	var size uint32
	ret, _, _ := wtsQuerySession.Call(0, uintptr(session), 8, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&size)))
	if ret == 0 || info == nil {
		return false
	}
	stateOK := size >= 4 && *info == 0 // WTSActive
	wtsFreeMemory.Call(uintptr(unsafe.Pointer(info)))
	if !stateOK {
		return false
	}
	desktop, _, _ := openInputDesktop.Call(0, 0, 1) // DESKTOP_READOBJECTS
	if desktop == 0 {
		return false
	}
	defer closeDesktop.Call(desktop)
	var name [128]uint16
	ret, _, _ = getDesktopInfo.Call(desktop, 2, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2), uintptr(unsafe.Pointer(&size))) // UOI_NAME
	return ret != 0 && strings.EqualFold(windows.UTF16ToString(name[:]), "Default")
}

func widgetPipeName(path, sid string, session uint32) string {
	dir := strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, filepath.Dir(path))
	digest := sha256.Sum256([]byte(dir))
	return fmt.Sprintf(`\\.\pipe\ClassAegis.Widget.v1.%d.%s.%x`, session, sid, digest[:12])
}

func (w *widgetBackend) widgetScope() (string, error) {
	var session uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) != nil || session == 0 {
		return "", &WidgetError{"E_NO_INTERACTIVE_DESKTOP", "当前会话没有可用的交互桌面"}
	}
	token, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(widgetPipeName(w.path, token.User.Sid.String(), session), `\\.\pipe\ClassAegis.Widget.v1.`), nil
}

func (w *widgetBackend) widgetReceipts(scope string) ([]Snapshot, error) {
	current, err := w.widgetScope()
	if err != nil {
		return nil, err
	}
	if current != scope {
		return nil, errors.New("Widget journal is outside this session")
	}
	return readWidgetReceipts(scope)
}

func (w *widgetBackend) widgetCall(op, id string, spec *Spec, start bool) (widgetResponse, error) {
	response, err := w.call(op, id, spec, start)
	var appErr *WidgetError
	if err != nil && !errors.As(err, &appErr) {
		err = &WidgetError{"E_WIDGET_UNAVAILABLE", fmt.Sprintf("桌面通知服务不可用：%v", err)}
	}
	return response, err
}

func (w *widgetBackend) call(op, id string, spec *Spec, start bool) (response widgetResponse, err error) {
	var session uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) != nil || session == 0 ||
		(op == "show" && !interactiveWidgetDesktop(session)) {
		return response, &WidgetError{"E_NO_INTERACTIVE_DESKTOP", "当前会话没有可用的交互桌面"}
	}
	token, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return response, err
	}
	frame, err := json.Marshal(struct {
		Op   string `json:"op"`
		ID   string `json:"id,omitempty"`
		Spec *Spec  `json:"spec,omitempty"`
	}{op, id, spec})
	if err != nil {
		return response, err
	}
	if len(frame) > 49152 {
		return response, &WidgetError{"E_PARAM", "桌面通知请求过长"}
	}
	path := windows.StringToUTF16Ptr(widgetPipeName(w.path, token.User.Sid.String(), session))
	connect := func() (windows.Handle, error) {
		return windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	}
	pipe, err := connect()
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && start {
		pipe, err = w.startAndConnect(connect, session)
	}
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && (op == "list" || op == "get") {
		scope := strings.TrimPrefix(windows.UTF16PtrToString(path), `\\.\pipe\ClassAegis.Widget.v1.`)
		return readWidgetHistory(scope, op, id)
	}
	for until := time.Now().Add(900 * time.Millisecond); errors.Is(err, windows.ERROR_PIPE_BUSY) && time.Now().Before(until); {
		time.Sleep(25 * time.Millisecond)
		pipe, err = connect()
	}
	if err != nil {
		return response, err
	}
	defer windows.CloseHandle(pipe)
	if err = w.checkServer(pipe, session); err != nil {
		return response, err
	}

	packet := make([]byte, len(frame)+4)
	binary.LittleEndian.PutUint32(packet, uint32(len(frame)))
	copy(packet[4:], frame)
	deadline := time.Now().Add(3 * time.Second)
	if err = transferWidget(pipe, packet, true, deadline); err != nil {
		return response, err
	}
	var header [4]byte
	if err = transferWidget(pipe, header[:], false, deadline); err != nil {
		return response, err
	}
	n := binary.LittleEndian.Uint32(header[:])
	if n == 0 || n > 65536 {
		return response, errors.New("invalid Widget response length")
	}
	frame = make([]byte, n)
	if err = transferWidget(pipe, frame, false, deadline); err != nil {
		return response, err
	}
	if err = json.Unmarshal(frame, &response); err != nil {
		return response, err
	}
	if response.Code != "" {
		return response, &WidgetError{response.Code, response.Error}
	}
	if (op == "show" || op == "get" || op == "close") && response.Item.ID != id {
		return response, errors.New("invalid Widget receipt ID")
	}
	return response, nil
}

func readWidgetHistory(scope, op, id string) (widgetResponse, error) {
	response := widgetResponse{Items: []Snapshot{}}
	items, err := readWidgetReceipts(scope)
	if errors.Is(err, os.ErrNotExist) && op == "list" {
		return response, nil
	}
	if err != nil {
		return response, err
	}
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		if item.State == "starting" || item.State == "displayed" {
			item.State = "failed"
		}
		if op == "get" && item.ID == id {
			response.Item = item
			return response, nil
		}
		if op == "list" && len(response.Items) < 50 {
			response.Items = append(response.Items, item)
		}
	}
	if op == "get" {
		return response, &WidgetError{"E_NOTIFICATION_NOT_FOUND", "找不到通知"}
	}
	return response, nil
}

func readWidgetReceipts(scope string) ([]Snapshot, error) {
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(local, "ClassAegis", "Widget", scope, "notifications.json")
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var persisted struct {
		Messages []struct {
			Receipt Snapshot `json:"receipt"`
		} `json:"messages"`
	}
	if err = json.NewDecoder(io.LimitReader(file, 4<<20)).Decode(&persisted); err != nil {
		return nil, err
	}
	items := make([]Snapshot, 0, len(persisted.Messages))
	for _, item := range persisted.Messages {
		items = append(items, item.Receipt)
	}
	return items, nil
}

func (w *widgetBackend) startAndConnect(connect func() (windows.Handle, error), session uint32) (windows.Handle, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	pipe, err := connect()
	if !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return pipe, err
	}
	if !interactiveWidgetDesktop(session) {
		return 0, &WidgetError{"E_NO_INTERACTIVE_DESKTOP", "当前会话没有可用的交互桌面"}
	}
	cmd := exec.Command(w.path)
	cmd.Dir = filepath.Dir(w.path)
	// Keep the Widget independent of the Ability console.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if err = cmd.Start(); err != nil {
		return 0, err
	}
	go func() { _ = cmd.Wait() }()
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		pipe, err = connect()
		if !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return pipe, err
		}
		time.Sleep(30 * time.Millisecond)
	}
	return 0, errors.New("Widget pipe did not start")
}

func (w *widgetBackend) checkServer(pipe windows.Handle, session uint32) error {
	var pid, actual uint32
	if ret, _, err := pipeServerPID.Call(uintptr(pipe), uintptr(unsafe.Pointer(&pid))); ret == 0 {
		return err
	}
	if err := windows.ProcessIdToSessionId(pid, &actual); err != nil || actual != session {
		return errors.New("Widget server session mismatch")
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	var image [32768]uint16
	size := uint32(len(image))
	if err = windows.QueryFullProcessImageName(process, 0, &image[0], &size); err != nil {
		return err
	}
	expected, err := os.Stat(w.path)
	if err != nil {
		return err
	}
	actualImage, err := os.Stat(windows.UTF16ToString(image[:size]))
	if err != nil || !os.SameFile(expected, actualImage) {
		return errors.New("Widget server executable mismatch")
	}
	return nil
}

func transferWidget(pipe windows.Handle, data []byte, write bool, deadline time.Time) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	for len(data) > 0 {
		left := time.Until(deadline)
		if left <= 0 {
			return os.ErrDeadlineExceeded
		}
		over := &windows.Overlapped{HEvent: event}
		var done uint32
		if write {
			err = windows.WriteFile(pipe, data, &done, over)
		} else {
			err = windows.ReadFile(pipe, data, &done, over)
		}
		if errors.Is(err, windows.ERROR_IO_PENDING) {
			status, waitErr := windows.WaitForSingleObject(event, uint32(left/time.Millisecond)+1)
			if status == windows.WAIT_OBJECT_0 && waitErr == nil {
				err = windows.GetOverlappedResult(pipe, over, &done, false)
			} else {
				_ = windows.CancelIoEx(pipe, over)
				_ = windows.GetOverlappedResult(pipe, over, &done, true)
				err = os.ErrDeadlineExceeded
				if waitErr != nil {
					err = waitErr
				}
			}
		}
		runtime.KeepAlive(data)
		if err != nil {
			return err
		}
		if done == 0 {
			return io.ErrUnexpectedEOF
		}
		data = data[done:]
	}
	return nil
}
