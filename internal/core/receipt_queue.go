// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"encoding/json"
	"github.com/ClassAegis/classaegis-service/internal/platform"
	"os"
	"path/filepath"
)

type receiptQueue struct {
	path  string
	max   int
	items []string
}

func newReceiptQueue(max int) *receiptQueue {

	return newReceiptQueueAt(filepath.Join(platform.DataDir(), "receipts.json"), max)
}

func newReceiptQueueAt(path string, max int) *receiptQueue {
	q := &receiptQueue{path: path, max: max}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &q.items)
	}
	return q
}

func (q *receiptQueue) append(item string) bool {
	if len(q.items) >= q.max {
		return false
	}
	q.items = append(q.items, item)
	q.save()
	return true
}

func (q *receiptQueue) save() {
	_ = os.MkdirAll(filepath.Dir(q.path), 0o755)
	b, err := json.Marshal(q.items)
	if err != nil {
		return
	}
	tmp := q.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		_ = os.Rename(tmp, q.path)
	}
}

func (q *receiptQueue) replace(items []string) {
	q.items = items
	q.save()
}
