// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/ipc"
)

type localExecutionReader interface {
	localExecution(string) (ipc.LocalExecution, error)
}

type uiTaskRecord struct {
	Version int    `json:"version"`
	Task    uiTask `json:"task"`
}

func openUITasks(exec Executor, dir string) (*uiTasks, error) {
	q := newUITasks(exec)
	q.dir = dir
	files, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return q, err
	}
	for _, file := range files {
		name := file.Name()
		if file.IsDir() || filepath.Ext(name) != ".json" {
			continue
		}
		id := name[:len(name)-5]
		if !ipc.ValidLocalTaskID(id) {
			continue
		}
		var record uiTaskRecord
		if err := campus.Read(q.path(id), &record); err != nil || record.Version != 1 || record.Task.ID != id {
			return q, fmt.Errorf("任务记录 %s 无法读取，原文件已保留: %v", id, err)
		}
		task := &record.Task
		q.tasks[id] = task
		q.order = append(q.order, id)
		if !terminalUI(task.Status) {
			task.Status = "RECOVERING"
			q.recovery[id] = time.Now().Add(5 * time.Second)
		}
	}
	sort.Slice(q.order, func(i, j int) bool {
		left, right := q.tasks[q.order[i]], q.tasks[q.order[j]]
		if left.CreatedAt == right.CreatedAt {
			return left.ID < right.ID
		}
		return left.CreatedAt < right.CreatedAt
	})
	return q, nil
}

func (q *uiTasks) path(id string) string { return filepath.Join(q.dir, id+".json") }

// All mutation helpers below require q.mu.
func (q *uiTasks) save(task *uiTask) error {
	if q.dir == "" {
		return nil
	}
	snapshot := *task
	if data, err := json.Marshal(snapshot.Result); err != nil || len(data) > ipc.LocalTaskDataLimit {
		snapshot.ResultTruncated, snapshot.Result = true, nil
	}
	return campus.Write(q.path(task.ID), uiTaskRecord{Version: 1, Task: snapshot})
}

func (q *uiTasks) evict() bool {
	for i, id := range q.order {
		if !terminalUI(q.tasks[id].Status) || q.dirty[id] {
			continue
		}
		if q.dir != "" {
			if err := os.Remove(q.path(id)); err != nil && !os.IsNotExist(err) {
				return false
			}
		}
		delete(q.tasks, id)
		q.order = append(q.order[:i], q.order[i+1:]...)
		q.notify()
		return true
	}
	return false
}

func (q *uiTasks) notify() {
	q.revision++
	close(q.modified)
	q.modified = make(chan struct{})
}

func (q *uiTasks) commit(task *uiTask) {
	if err := q.save(task); err != nil {
		q.dirty[task.ID] = true
		if q.storageError == "" {
			log.Printf("[ui] task journal save failed: %v", err)
		}
		q.storageError = "任务记录暂时无法保存，Core 将重试"
	} else {
		delete(q.dirty, task.ID)
		if len(q.dirty) == 0 {
			q.storageError = ""
		}
	}
	q.notify()
}

func (q *uiTasks) uncertain(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	task := q.tasks[id]
	if _, ok := q.exec.(localExecutionReader); !ok {
		q.interrupt(task)
		return
	}
	task.Status = "RECOVERING"
	q.recovery[id] = time.Now().Add(5 * time.Second)
	q.commit(task)
}

func (q *uiTasks) interrupt(task *uiTask) {
	task.Status, task.Code, task.Message = "INTERRUPTED", "E_EXECUTION_UNCERTAIN", "未能确认任务结果，可能部分执行。请核对实际状态后再操作。"
	task.UpdatedAt = NowMillis()
	delete(q.recovery, task.ID)
	q.commit(task)
}

func (q *uiTasks) maintain(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	defer q.flushTaskChanges()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			q.flushTaskChanges()
			q.reconcileTasks()
		}
	}
}

func (q *uiTasks) flushTaskChanges() {
	q.mu.Lock()
	defer q.mu.Unlock()
	old := q.storageError
	for id := range q.dirty {
		if err := q.save(q.tasks[id]); err != nil {
			if q.storageError == "" {
				log.Printf("[ui] task checkpoint failed: %v", err)
			}
			q.storageError = "任务记录暂时无法保存，Core 将重试"
			break
		}
		delete(q.dirty, id)
	}
	if len(q.dirty) == 0 {
		q.storageError = ""
	}
	if old != q.storageError {
		q.notify()
	}
}

func (q *uiTasks) reconcileTasks() {
	q.mu.Lock()
	ids := make([]string, 0, len(q.recovery))
	for id := range q.recovery {
		ids = append(ids, id)
	}
	q.mu.Unlock()
	var group sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, id := range ids {
		slots <- struct{}{}
		group.Add(1)
		go func() {
			defer group.Done()
			defer func() { <-slots }()
			q.reconcileTask(id)
		}()
	}
	group.Wait()
}

func (q *uiTasks) reconcileTask(id string) {
	reader, ok := q.exec.(localExecutionReader)
	var state ipc.LocalExecution
	var err error
	if ok {
		state, err = reader.localExecution(id)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	until, pending := q.recovery[id]
	if !pending {
		return
	}
	task := q.tasks[id]
	if !ok {
		q.interrupt(task)
		return
	}
	if err != nil {
		if task.Status != "RECOVERING" {
			task.Status = "RECOVERING"
			q.commit(task)
		}
		return
	}
	switch state.State {
	case "running":
		if task.Status != "EXECUTING" {
			task.Status, task.UpdatedAt = "EXECUTING", NowMillis()
			q.commit(task)
		}
	case "finished":
		if state.Response != nil && state.Response.Code != "E_EXECUTION_UNCERTAIN" {
			resp := state.Response
			q.finishLocked(id, resp.OK, resp.Code, resp.Message, resp.Result)
		} else {
			q.interrupt(task)
		}
	case "interrupted":
		q.interrupt(task)
	case "missing":
		if time.Now().After(until) {
			q.interrupt(task)
		}
	}
}
