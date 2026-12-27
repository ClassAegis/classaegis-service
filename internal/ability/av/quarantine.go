// SPDX-License-Identifier: AGPL-3.0-only
package av

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ErrQuarantineNotFound / ErrTargetExists are quarantine errors surfaced in
// receipts as E_QUAR_NOT_FOUND / E_TARGET_EXISTS.
var (
	ErrQuarantineNotFound = errors.New("quarantine item not found")
	ErrTargetExists       = errors.New("restore target already exists")
)

// Quarantine is the local quarantine store: detected files are moved out of
// their original location and renamed <id>.quar, with an <id>.json sidecar
// recording the original path and detection metadata.
type Quarantine struct {
	dir string
	mu  sync.Mutex
}

// QuarantineItem is one entry of the quarantine store (list result).
type QuarantineItem struct {
	ID            string `json:"id"`
	QuarantinedAt string `json:"quarantinedAt"`
	OriginalPath  string `json:"originalPath"`
	Sha256        string `json:"sha256"`
	Rule          string `json:"rule"`
	Severity      string `json:"severity"`
	Category      string `json:"category"`
	SizeBytes     int64  `json:"sizeBytes"`
}

// NewQuarantine prepares the store directory (created lazily on first use).
func NewQuarantine(dir string) *Quarantine {
	return &Quarantine{dir: dir}
}

// Dir returns the store directory path.
func (q *Quarantine) Dir() string { return q.dir }

func (q *Quarantine) prepare() error {
	if err := os.MkdirAll(q.dir, 0700); err != nil {
		return err
	}
	st, err := os.Lstat(q.dir)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || filepath.Dir(q.dir) == q.dir {
		return errors.New("隔离目录无效")
	}
	return securePath(q.dir, true)
}
func (q *Quarantine) store(src string, info os.FileInfo, expected, rule, severity, category string) (*QuarantineItem, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := q.prepare(); err != nil {
		return nil, err
	}
	id := newQuarantineID()
	dst := filepath.Join(q.dir, id+".quar")
	sha256Hex, err := copyVerified(src, dst, expected)
	if err != nil {
		return nil, err
	}
	size := info.Size()
	item := &QuarantineItem{
		ID:            id,
		QuarantinedAt: time.Now().UTC().Format(time.RFC3339),
		OriginalPath:  src,
		Sha256:        sha256Hex,
		Rule:          rule,
		Severity:      severity,
		Category:      category,
		SizeBytes:     size,
	}
	meta, err := json.Marshal(item)
	if err != nil {
		return nil, err
	}
	index := q.metaPath(id)
	if err = writeExclusive(index, meta); err != nil {
		os.Remove(dst)
		return nil, err
	}
	current, err := os.Lstat(src)
	if err != nil || !os.SameFile(info, current) || current.Size() != size || !current.ModTime().Equal(info.ModTime()) {
		return nil, errors.New("隔离期间源文件发生变化，已保留隔离副本")
	}
	if err = os.Remove(src); err != nil {
		return nil, err
	}
	log.Printf("[av] quarantined %s -> %s (rule=%s)", src, dst, rule)
	return item, nil
}

// List returns all items; unreadable sidecars are skipped silently.
func (q *Quarantine) List() ([]QuarantineItem, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	entries, err := os.ReadDir(q.dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var items []QuarantineItem
	for _, ent := range entries {
		if !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(q.dir, ent.Name()))
		if err != nil {
			continue
		}
		var it QuarantineItem
		if json.Unmarshal(raw, &it) == nil && validID(it.ID) && ent.Name() == it.ID+".json" {
			items = append(items, it)
		}
	}
	return items, nil
}

// Restore moves a quarantined file back to its recorded original path.
func (q *Quarantine) Restore(id string) (*QuarantineItem, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	it, err := q.get(id)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(it.OriginalPath), 0o755); err != nil {
		return nil, err
	}
	if _, err := os.Stat(it.OriginalPath); err == nil {
		return nil, fmt.Errorf("%w: %s", ErrTargetExists, it.OriginalPath)
	}
	if _, err := copyVerified(q.fileOf(it), it.OriginalPath, it.Sha256); err != nil {
		return nil, err
	}
	if err := os.Remove(q.fileOf(it)); err != nil {
		return nil, err
	}
	if err := os.Remove(q.metaOf(it)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	log.Printf("[av] restored %s -> %s", it.ID, it.OriginalPath)
	return it, nil
}

// Delete removes a quarantined file and its metadata permanently.
func (q *Quarantine) Delete(id string) (*QuarantineItem, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	it, err := q.get(id)
	if err != nil {
		return nil, err
	}
	if err := os.Remove(q.fileOf(it)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := os.Remove(q.metaOf(it)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	log.Printf("[av] deleted quarantine item %s", it.ID)
	return it, nil
}

// get loads one sidecar meta. The id is server-supplied, so it is strictly
// validated ([0-9A-Za-z-]) to prevent path traversal.
func (q *Quarantine) get(id string) (*QuarantineItem, error) {
	if !validID(id) {
		return nil, ErrQuarantineNotFound
	}
	raw, err := os.ReadFile(q.metaPath(id))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrQuarantineNotFound
		}
		return nil, err
	}
	var it QuarantineItem
	if err := json.Unmarshal(raw, &it); err != nil || it.ID != id {
		return nil, ErrQuarantineNotFound
	}
	return &it, nil
}

func (q *Quarantine) metaPath(id string) string {
	return filepath.Join(q.dir, id+".json")
}

func (q *Quarantine) fileOf(it *QuarantineItem) string {
	return filepath.Join(q.dir, it.ID+".quar")
}

func (q *Quarantine) metaOf(it *QuarantineItem) string {
	return filepath.Join(q.dir, it.ID+".json")
}

// validID allows only [0-9A-Za-z-] ids.
func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		ok := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') || r == '-'
		if !ok {
			return false
		}
	}
	return true
}

// newQuarantineID: UTC timestamp + 4 random bytes (hex), filesystem-safe.
func newQuarantineID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(b)
}

func writeExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		os.Remove(path)
	}
	return err
}

func copyVerified(src, dst, expected string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), in)
	err = errors.Join(err, out.Sync(), out.Close())
	sum := hex.EncodeToString(h.Sum(nil))
	if expected != "" && sum != expected {
		err = errors.New("文件哈希校验失败")
	}
	if err != nil {
		os.Remove(dst)
		return "", err
	}
	return sum, nil
}
