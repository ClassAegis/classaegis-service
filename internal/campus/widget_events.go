// SPDX-License-Identifier: AGPL-3.0-only
package campus

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const WidgetObservationLifetime = 7 * 24 * time.Hour

func widgetEventName(started int64, step int, id string) string {
	return fmt.Sprintf("%013d-~widget-%d-%s.json", started, step, id)
}

func IsWidgetEvent(path string) bool {
	return strings.Contains(filepath.Base(path), "-~widget-")
}

func HasWidgetAcknowledgement(root, path string) (bool, error) {
	_, err := os.Stat(filepath.Join(root, "events", "acknowledged", filepath.Base(path)))
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// The file name and event identity stay the same across crash and retry.
// The step orders display before the terminal event for a single message.
func EnqueueWidgetEvent(root string, started int64, step int, event Event) error {
	if !ValidID(event.EventID) || !ValidID(event.MsgID) || started <= 0 || (step != 1 && step != 2) {
		return fmt.Errorf("invalid Widget event identity")
	}
	dir := filepath.Join(root, "events")
	name := widgetEventName(started, step, event.EventID)
	path := filepath.Join(dir, name)
	if acknowledged, err := HasWidgetAcknowledgement(root, path); acknowledged || err != nil {
		return err
	}
	for _, location := range []string{path, filepath.Join(dir, "review", name)} {
		if _, err := os.Stat(location); err == nil {
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(files) >= 1000 {
		return fmt.Errorf("campus events queue full; Widget observations retained")
	}
	return Write(path, event)
}

func AcknowledgeWidgetEvent(root, path string, event Event) error {
	return Write(filepath.Join(root, "events", "acknowledged", filepath.Base(path)), event)
}

func PruneWidgetAcknowledgements(root string, now time.Time) error {
	dir := filepath.Join(root, "events", "acknowledged")
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, file := range files {
		if file.IsDir() || !IsWidgetEvent(file.Name()) {
			continue
		}
		st, err := file.Info()
		if err == nil && st.ModTime().Before(now.Add(-WidgetObservationLifetime-24*time.Hour)) {
			if err := os.Remove(filepath.Join(dir, file.Name())); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}
