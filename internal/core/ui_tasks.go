// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/ipc"
)

// UI tasks are authenticated local actions, distinct from signed SP commands.
// They never accept arbitrary executable paths, shell commands or remote URLs.
var uiActions = map[string]bool{
	"SEND_MESSAGE": true, "MESSAGE_STATUS": false, "MESSAGE_CLOSE": true,
	"AV_STATUS": false, "AV_DB_INFO": false, "AV_SCAN": false,
	"AV_DB_UPDATE": true, "AV_QUARANTINE_LIST": false,
	"AV_QUARANTINE_RESTORE": true, "AV_QUARANTINE_DELETE": true,
	"CLEAN_STATUS": false, "CLEAN_SCAN": false, "CLEAN_RUN": true,
	"POPUP_STATUS": false, "POPUP_SET_ENABLED": true,
	"POPUP_RULES_UPDATE": true, "POPUP_GET_EVENTS": false,
	"PROC_LIST": false, "PROC_SPEEDUP": true, "PROC_USAGE_STATUS": false,
	"DEVICE_INFO": false, "DISPLAY_LIST": false, "DISPLAY_EDID": false,
	"DISPLAY_ADAPTERS": false, "AUDIO_LIST_DEVICES": false, "CAMERA_LIST": false,
	"WOL_ARP": false, "WOL_WAKE": true,
	"SOFTWARE_LIST": false,
	"SOFTWARE_OPEN": false, "SOFTWARE_UNINSTALL": true,
}

type uiTask struct {
	ID              string         `json:"id"`
	Type            string         `json:"type"`
	Status          string         `json:"status"`
	CreatedAt       int64          `json:"createdAt"`
	UpdatedAt       int64          `json:"updatedAt"`
	Progress        map[string]any `json:"progress,omitempty"`
	Result          map[string]any `json:"result,omitempty"`
	Code            string         `json:"code,omitempty"`
	Message         string         `json:"message,omitempty"`
	CancelRequested bool           `json:"cancelRequested"`
	ResultTruncated bool           `json:"resultTruncated,omitempty"`
}

type uiTasks struct {
	inventory    func() (ipc.RegisterRequest, bool)
	mu           sync.Mutex
	tasks        map[string]*uiTask
	order        []string
	exec         Executor
	dir          string
	dirty        map[string]bool
	recovery     map[string]time.Time
	modified     chan struct{}
	revision     uint64
	storageError string
	readOnly     bool
}

func newUITasks(exec Executor) *uiTasks {
	return &uiTasks{tasks: map[string]*uiTask{}, exec: exec, dirty: map[string]bool{}, recovery: map[string]time.Time{}, modified: make(chan struct{})}
}

func terminalUI(status string) bool {
	return status == "SUCCESS" || status == "FAILED" || status == "CANCELLED" || status == "INTERRUPTED"
}
func uiFamily(typ string) string {
	if typ == "AV_SCAN" {
		return "av"
	}
	if typ == "CLEAN_SCAN" || typ == "CLEAN_RUN" {
		return "clean"
	}
	return ""
}

func (q *uiTasks) start(typ string, payload map[string]any, confirmed bool) (*uiTask, error) {
	return q.startWithID(typ, payload, confirmed, "")
}

func (q *uiTasks) startWithID(typ string, payload map[string]any, confirmed bool, id string) (*uiTask, error) {
	if q.readOnly {
		return nil, fmt.Errorf("E_TASK_STORAGE: 任务历史无法读取")
	}
	danger, ok := uiActions[typ]
	if !ok {
		return nil, fmt.Errorf("E_UNSUPPORTED_TYPE: 此操作尚未接入桌面程序")
	}
	if danger && !confirmed {
		return nil, fmt.Errorf("E_CONFIRM_REQUIRED: 请先确认操作")
	}
	if id != "" && !ipc.ValidLocalTaskID(id) {
		return nil, fmt.Errorf("E_PARAM: 任务编号格式错误")
	}
	if id != "" {
		q.mu.Lock()
		old, err := q.sameRequest(id, typ)
		q.mu.Unlock()
		if old != nil || err != nil {
			return old, err
		}
	}
	if q.inventory != nil {
		reg, alive := q.inventory()
		if !alive {
			return nil, fmt.Errorf("E_ABILITY_OFFLINE: 能力服务暂不可用")
		}
		if !slices.Contains(reg.Capabilities, typ) {
			if reason := reg.Unavailable[typ]; reason != "" {
				return nil, fmt.Errorf("E_UNAVAILABLE: %s", reason)
			}
			return nil, fmt.Errorf("E_UNSUPPORTED_TYPE: 本机未启用此功能")
		}
	}
	if danger && strings.HasPrefix(typ, "AV_") {
		payload["confirmed"] = true
	}
	if typ == "AV_SCAN" {
		payload["on_detect"] = "quarantine"
	}
	if typ == "POPUP_GET_EVENTS" {
		payload["clear"] = false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if old, err := q.sameRequest(id, typ); old != nil || err != nil {
		return old, err
	}
	for _, task := range q.tasks {
		if !terminalUI(task.Status) && (task.Type == typ || (uiFamily(typ) != "" && uiFamily(task.Type) == uiFamily(typ))) {
			return nil, fmt.Errorf("E_DEVICE_BUSY: 同类任务正在执行，请等待或取消")
		}
	}
	if len(q.tasks) >= 100 && !q.evict() {
		return nil, fmt.Errorf("E_DEVICE_BUSY: 本地任务队列已满或无法清理历史")
	}
	if id == "" {
		var idBytes [16]byte
		if _, err := rand.Read(idBytes[:]); err != nil {
			return nil, err
		}
		id = "ui-" + hex.EncodeToString(idBytes[:])
	}
	task := &uiTask{ID: id, Type: typ, Status: "EXECUTING", CreatedAt: NowMillis(), UpdatedAt: NowMillis()}
	if err := q.save(task); err != nil {
		return nil, fmt.Errorf("E_TASK_STORAGE: 无法保存任务，未启动执行: %w", err)
	}
	q.tasks[id] = task
	q.order = append(q.order, id)
	q.notify()
	snapshot := *task
	log.Printf("[ui] task=%s type=%s accepted confirmed=%v", id, typ, confirmed)
	go q.run(id, typ, payload)
	return &snapshot, nil
}

func (q *uiTasks) sameRequest(id, typ string) (*uiTask, error) {
	if task := q.tasks[id]; task != nil {
		if task.Type != typ {
			return nil, fmt.Errorf("E_PARAM: 任务编号已用于其他操作")
		}
		copy := *task
		return &copy, nil
	}
	return nil, nil
}

func (q *uiTasks) run(id, typ string, payload map[string]any) {
	defer func() {
		if recover() != nil {
			q.uncertain(id)
		}
	}()
	ok, code, message, result := q.exec.Execute(id, typ, payload)
	if _, recoverable := q.exec.(localExecutionReader); !ok && recoverable &&
		(code == "E_TIMEOUT" || code == "E_ABILITY_OFFLINE" || code == "E_EXECUTION_UNCERTAIN") {
		q.uncertain(id)
		return
	}
	q.finish(id, ok, code, message, result)
}

func (q *uiTasks) finish(id string, ok bool, code, message string, result map[string]any) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.finishLocked(id, ok, code, message, result)
}

func (q *uiTasks) finishLocked(id string, ok bool, code, message string, result map[string]any) {
	task := q.tasks[id]
	task.Status = "FAILED"
	if ok {
		task.Status = "SUCCESS"
	}
	if ok && result["cancelled"] == true {
		task.Status = "CANCELLED"
	}
	task.Code, task.Message, task.Result, task.UpdatedAt = code, message, result, NowMillis()
	if result["truncated"] == true {
		task.ResultTruncated = true
		task.Result = nil
	}
	delete(q.recovery, id)
	q.commit(task)
	log.Printf("[ui] task=%s type=%s status=%s code=%s", id, task.Type, task.Status, code)
}

// progress consumes UI events locally so they are not misreported as SP receipts.
func (q *uiTasks) progress(id string, result map[string]any) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	task, ok := q.tasks[id]
	if ok && !terminalUI(task.Status) {
		if data, err := json.Marshal(result); err == nil && len(data) <= 8<<10 {
			task.Progress, task.UpdatedAt = result, NowMillis()
			if q.dir != "" {
				q.dirty[id] = true
			}
			q.notify()
		}
	}
	return ok || strings.HasPrefix(id, "ui-")
}

func (q *uiTasks) cancel(id string) error {
	if q.readOnly {
		return fmt.Errorf("E_TASK_STORAGE: 任务历史无法读取")
	}
	q.mu.Lock()
	task, ok := q.tasks[id]
	if !ok {
		q.mu.Unlock()
		return fmt.Errorf("E_TASK_NOT_FOUND: 任务不存在或已从历史清理")
	}
	if terminalUI(task.Status) {
		q.mu.Unlock()
		return nil
	}
	if task.Status == "RECOVERING" {
		q.mu.Unlock()
		return fmt.Errorf("E_TASK_UNCONFIRMED: 正在确认执行状态")
	}
	var stopType string
	switch uiFamily(task.Type) {
	case "av":
		stopType = "AV_STOP_SCAN"
	case "clean":
		stopType = "CLEAN_STOP"
	}
	if stopType == "" {
		q.mu.Unlock()
		return fmt.Errorf("E_CANCEL_UNSUPPORTED: 此操作不能中途取消")
	}
	if task.CancelRequested {
		q.mu.Unlock()
		return nil
	}
	task.CancelRequested = true
	q.commit(task)
	q.mu.Unlock()
	ok, code, message, _ := q.exec.Execute(id+"-cancel", stopType, map[string]any{"targetTaskId": id})
	if !ok {
		q.mu.Lock()
		task.CancelRequested = false
		q.commit(task)
		q.mu.Unlock()
		return fmt.Errorf("%s: %s", code, message)
	}
	return nil
}

func (q *uiTasks) register(mux *http.ServeMux, token string) {
	resourceSample := make(chan struct{}, 1)
	mux.HandleFunc("/ui/hardware/usage", func(w http.ResponseWriter, r *http.Request) {
		if !ipc.CheckToken(r, token) || token == "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		select {
		case resourceSample <- struct{}{}:
			defer func() { <-resourceSample }()
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "资源占用正在读取"})
			return
		}
		ok, _, message, result := q.exec.Execute(fmt.Sprintf("ui-usage-%d", NowMillis()), "DEVICE_INFO", map[string]any{"resourceUsage": true})
		if !ok || result["capturedAt"] == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			if message == "" {
				message = "核心服务未返回资源占用"
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
			return
		}
		_ = json.NewEncoder(w).Encode(result)
	})
	mux.HandleFunc("/ui/tasks", func(w http.ResponseWriter, r *http.Request) {
		if !ipc.CheckToken(r, token) || token == "" {
			http.Error(w, "forbidden", 403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			q.mu.Lock()
			items := make([]uiTask, 0, len(q.order))
			for i := len(q.order) - 1; i >= 0; i-- {
				items = append(items, *q.tasks[q.order[i]])
			}
			storageError := q.storageError
			q.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"tasks": items, "storageError": storageError})
		case http.MethodPost:
			var req struct {
				Type      string         `json:"type"`
				Payload   map[string]any `json:"payload"`
				Confirmed bool           `json:"confirmed"`
				RequestID string         `json:"requestId"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || req.Payload == nil {
				http.Error(w, "invalid request", 400)
				return
			}
			task, err := q.startWithID(req.Type, req.Payload, req.Confirmed, req.RequestID)
			if err != nil {
				w.WriteHeader(400)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(task)
		default:
			http.Error(w, "method not allowed", 405)
		}
	})
	mux.HandleFunc("/ui/tasks/cancel", func(w http.ResponseWriter, r *http.Request) {
		if !ipc.CheckToken(r, token) || token == "" {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", 405)
			return
		}
		var req struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := q.cancel(req.ID); err != nil {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"cancelRequested": true})
	})
}
