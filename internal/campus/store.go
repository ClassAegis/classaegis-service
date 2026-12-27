// SPDX-License-Identifier: AGPL-3.0-only
// Package campus contains the local durable state shared by Core and Ability.
// Each queue item is a separate immutable file: Ability produces events and
// Core removes only server-acknowledged items, without rewriting a shared queue.
package campus

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/ClassAegis/classaegis-service/internal/platform"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

var uuidPattern = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func ValidID(id string) bool { return uuidPattern.MatchString(id) }
func ID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func Root() string {

	return filepath.Join(platform.DataDir(), "campus")
}
func Write(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp, path)
}
func Read(path string, value any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 1<<20))
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing or oversized JSON state")
	}
	return nil
}

type Item struct {
	Path string
	Data json.RawMessage
}

func Pending(dir string, limit int) ([]Item, error) {
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Names begin with UTC milliseconds so restart preserves chronological order.
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	var items []Item
	for _, file := range files {
		if len(items) >= limit {
			break
		}
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, file.Name())
		var value json.RawMessage
		if err := Read(path, &value); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			// Keep the original bytes for local inspection instead of deleting them.
			review := filepath.Join(dir, "review")
			if mkErr := os.MkdirAll(review, 0700); mkErr != nil {
				return nil, mkErr
			}
			if moveErr := os.Rename(path, filepath.Join(review, file.Name())); moveErr != nil {
				return nil, moveErr
			}
			continue
		}
		items = append(items, Item{Path: path, Data: value})
	}
	return items, nil
}
func Enqueue(root, kind, id string, value any) error {
	if !ValidID(id) || (kind != "events" && kind != "reports") {
		return fmt.Errorf("invalid queue identity")
	}
	dir := filepath.Join(root, kind)
	files, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(files) >= 1000 {
		return fmt.Errorf("campus %s queue full; pending items retained", kind)
	}
	return Write(filepath.Join(dir, fmt.Sprintf("%013d-%s.json", time.Now().UnixMilli(), id)), value)
}

type Event struct {
	EventID string `json:"eventId"`
	MsgID   string `json:"msgId"`
	State   string `json:"state"`
	TS      int64  `json:"ts"`
}

func Record(root, msgID, state string, ts int64) error {
	if !ValidID(msgID) {
		return fmt.Errorf("invalid message ID")
	}
	id := ID()
	return Enqueue(root, "events", id, Event{EventID: id, MsgID: msgID, State: state, TS: ts})
}
