// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/platform"
)

type executionKey struct {
	TaskID   string
	DeviceID string
	Action   string
}

type outcome struct {
	Status  string
	Code    string
	Message string
	Result  map[string]any
}

type executionStore struct{ dir string }

func newExecutionStore() (*executionStore, error) {
	dir := filepath.Join(platform.DataDir(), "executions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &executionStore{dir}, nil
}

// An atomic link arbitrates MQTT, pending pulls and overlapping processes.
// Never release a claim on failure: the executor may already have had side effects.
func (s *executionStore) claim(key executionKey) (string, *outcome, error) {
	if key.TaskID == "" || key.DeviceID == "" || key.Action == "" {
		return "", nil, errors.New("missing signed task identity")
	}
	data, err := json.Marshal(key)
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(s.dir, fmt.Sprintf("%x.json", sha256.Sum256(data)))
	f, err := os.CreateTemp(s.dir, ".claim-*")
	if err != nil {
		return "", nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(`{"Status":"EXECUTING"}`)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return "", nil, err
	}
	if closeErr != nil {
		return "", nil, closeErr
	}
	err = os.Link(f.Name(), path)
	if errors.Is(err, os.ErrExist) {
		var saved outcome
		if err := campus.Read(path, &saved); err != nil {
			// Empty or interrupted records are never evidence of success.
			return "", nil, fmt.Errorf("unresolved execution claim: %w", err)
		}
		if saved.Status != "SUCCESS" && saved.Status != "FAILED" && saved.Status != "EXECUTING" {
			return "", nil, errors.New("invalid execution record")
		}
		return path, &saved, nil
	}
	return path, nil, err

}
