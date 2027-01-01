// SPDX-License-Identifier: AGPL-3.0-only
package ability

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/notification"
)

type widgetObservation struct {
	MsgID           string `json:"msgId"`
	Started         int64  `json:"started"`
	DisplayEventID  string `json:"displayEventId"`
	TerminalEventID string `json:"terminalEventId"`
	DisplayQueued   bool   `json:"displayQueued"`
	Evidence        *notification.Snapshot `json:"evidence,omitempty"`
}

func (d *desktopAbility) observationDir(scope string) string {
	return filepath.Join(d.campusRoot, "widget-observations", scope)
}

// Reserve the event identities before calling the Widget, so an Ability crash
// or an ambiguous pipe reply cannot lose a notification the Widget accepted.
func (d *desktopAbility) trackWidgetMessage(scope, id string) (string, error) {
	if !campus.ValidID(id) {
		return "", fmt.Errorf("invalid campus message ID")
	}
	d.observationMu.Lock()
	defer d.observationMu.Unlock()
	dir := d.observationDir(scope)
	path := filepath.Join(dir, id+".json")
	for _, location := range []string{path, filepath.Join(dir, "handed-off", id+".json")} {
		if _, err := os.Stat(location); err == nil {
			return "", nil
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if len(files) >= 4096 {
		return "", fmt.Errorf("Widget observation journal full")
	}
	record := widgetObservation{
		MsgID: id, Started: time.Now().UnixMilli(),
		DisplayEventID: campus.ID(), TerminalEventID: campus.ID(),
	}
	if err := campus.Write(path, record); err != nil {
		return "", err
	}
	return path, nil
}

func (d *desktopAbility) runWidgetObserver(ctx context.Context) {
	scope, err := d.messages.WidgetScope()
	if err != nil {
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var lastError string
	var nextCleanup time.Time
	for {
		if err := d.syncWidgetEvents(scope); err != nil {
			if err.Error() != lastError {
				log.Printf("[ability] Widget observations waiting: %v", err)
			}
			lastError = err.Error()
		} else {
			lastError = ""
		}
		if time.Now().After(nextCleanup) {
			if err := d.pruneWidgetObservations(scope, time.Now()); err != nil {
				log.Printf("[ability] Widget observation cleanup: %v", err)
			}
			nextCleanup = time.Now().Add(time.Hour)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (d *desktopAbility) pruneWidgetObservations(scope string, now time.Time) error {
	d.observationMu.Lock()
	defer d.observationMu.Unlock()
	dir := filepath.Join(d.observationDir(scope), "handed-off")
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		info, err := file.Info()
		if err == nil && now.Sub(info.ModTime()) >= campus.WidgetObservationLifetime+24*time.Hour {
			if err := os.Remove(filepath.Join(dir, file.Name())); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

func (d *desktopAbility) syncWidgetEvents(scope string) error {
	dir := d.observationDir(scope)
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	pending := false
	for _, file := range files {
		if !file.IsDir() && filepath.Ext(file.Name()) == ".json" {
			pending = true
			break
		}
	}
	if !pending {
		return nil
	}
	receipts, err := d.messages.WidgetReceipts(scope)
	if reconcileErr := d.reconcileWidgetEvents(dir, files, receipts, time.Now()); reconcileErr != nil { return reconcileErr }
	if !os.IsNotExist(err) { return err }
	return nil
}

func (d *desktopAbility) reconcileWidgetEvents(dir string, files []os.DirEntry, receipts []notification.Snapshot, now time.Time) error {
	items := make(map[string]notification.Snapshot, len(receipts))
	for _, item := range receipts {
		items[item.ID] = item
	}
	d.observationMu.Lock()
	defer d.observationMu.Unlock()
	var firstErr error
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, file.Name())
		var rec widgetObservation
		err := campus.Read(path, &rec)
		if os.IsNotExist(err) {
			continue
		}
		if err == nil && (rec.MsgID+".json" != file.Name() || !campus.ValidID(rec.MsgID) || rec.Started <= 0) {
			err = fmt.Errorf("invalid Widget observation: %s", file.Name())
		}
		if err == nil {
			item, ok := items[rec.MsgID]
			if ok && item.CreatedAt > 0 && (item.DisplayedAt > 0 || widgetTerminalState(item.State) != "") &&
				(rec.Evidence == nil || (widgetTerminalState(rec.Evidence.State) == "" && *rec.Evidence != item)) {
				rec.Evidence = &item
				err = campus.Write(path, rec)
			}
			if err == nil && rec.Evidence != nil {
				err = d.queueWidgetEvents(path, rec, *rec.Evidence)
			}
			// Keep originals for inspection when no authoritative terminal state
			// survived. Do not manufacture a dismissal, acknowledgement or expiry.
			if err == nil && now.UnixMilli()-rec.Started >= campus.WidgetObservationLifetime.Milliseconds() {
				if _, statErr := os.Stat(path); statErr == nil {
					review := filepath.Join(dir, "review")
					if err = os.MkdirAll(review, 0700); err == nil {
						err = os.Rename(path, filepath.Join(review, file.Name()))
					}
				}
			}
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (d *desktopAbility) queueWidgetEvents(path string, rec widgetObservation, item notification.Snapshot) error {
	if item.DisplayedAt > 0 && !rec.DisplayQueued {
		event := campus.Event{EventID: rec.DisplayEventID, MsgID: rec.MsgID, State: "DISPLAYED", TS: item.DisplayedAt}
		if err := campus.EnqueueWidgetEvent(d.campusRoot, rec.Started, 1, event); err != nil {
			return err
		}
		rec.DisplayQueued = true
		if err := campus.Write(path, rec); err != nil {
			return err
		}
	}
	state := widgetTerminalState(item.State)
	if state == "" || item.UpdatedAt <= 0 {
		return nil
	}
	if state == "ACKNOWLEDGED" && item.DisplayedAt <= 0 {
		return fmt.Errorf("Widget acknowledgement missing display evidence: %s", rec.MsgID)
	}
	event := campus.Event{EventID: rec.TerminalEventID, MsgID: rec.MsgID, State: state, TS: item.UpdatedAt}
	if err := campus.EnqueueWidgetEvent(d.campusRoot, rec.Started, 2, event); err != nil {
		return err
	}
	done := filepath.Join(filepath.Dir(path), "handed-off")
	if err := os.MkdirAll(done, 0700); err != nil {
		return err
	}
	// Refresh retention even if the pending record was first created days ago.
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(done, filepath.Base(path)))
}

func widgetTerminalState(state string) string {
	switch state {
	case "acknowledged":
		return "ACKNOWLEDGED"
	case "dismissed":
		return "DISMISSED"
	case "expired":
		return "EXPIRED"
	case "closed":
		return "CLOSED"
	case "failed":
		return "FAILED"
	}
	return ""
}
