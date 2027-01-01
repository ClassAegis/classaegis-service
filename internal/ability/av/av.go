// SPDX-License-Identifier: AGPL-3.0-only
// Package av scans local files via clamd.
package av

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/ClassAegis/classaegis-service/internal/platform"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// Options configures the av ability; zero values apply defaults.
type Options struct {
	DbPath                       string // signature DB JSON file
	QuarantineDir                string // quarantine store directory
	Threads                      int
	MaxFileSizeMB                int
	Deployment                   string
	Address                      string
	Socket                       string
	UpdateMode                   string
	PrivateMirror                string
	DatabaseDir                  string
	BinaryDir                    string
	SharedPaths, AllowRemote     bool
	QueueSeconds, TimeoutSeconds int
	Exclusions                   []string // path prefixes to skip
	EnableHeuristics             bool     // double-extension heuristic
	DefaultOnDetect              string   // legacy option, always quarantines
}

// Engine is the local antivirus engine ability.
type Engine struct {
	opts       Options
	client     *client
	manager    *manager
	dbPath     string
	db         atomic.Pointer[SignatureDB]
	quarantine *Quarantine

	mu   sync.Mutex // guards scan
	scan *scanRun   // current scan; nil when idle
}

func New(opts Options) *Engine {
	if opts.Deployment == "" {
		opts.Deployment = "service"
	}
	if opts.Deployment == "embedded" && opts.Address == "" && opts.Socket == "" && runtime.GOOS != "windows" {
		opts.Socket = filepath.Join(programDataDir(), "clamd.sock")
	}
	if opts.Address == "" {
		opts.Address = "127.0.0.1:3310"
	}
	if opts.UpdateMode == "" {
		opts.UpdateMode = "offline"
	}
	if opts.DatabaseDir == "" {
		opts.DatabaseDir = filepath.Join(programDataDir(), "database")
	}
	if opts.QuarantineDir == "" {
		opts.QuarantineDir = filepath.Join(programDataDir(), "quarantine")
	}
	if opts.MaxFileSizeMB <= 0 || opts.MaxFileSizeMB > 2047 {
		opts.MaxFileSizeMB = 1536
	}
	if opts.Threads <= 0 || opts.Threads > 4 {
		opts.Threads = 2
	}
	if opts.QueueSeconds <= 0 {
		opts.QueueSeconds = 3
	}
	if opts.TimeoutSeconds <= 0 {
		opts.TimeoutSeconds = 600
	}
	opts.DefaultOnDetect = "quarantine"
	if dir, err := filepath.Abs(opts.QuarantineDir); err == nil {
		opts.QuarantineDir = dir
	}
	if dir, err := filepath.Abs(opts.DatabaseDir); err == nil {
		opts.DatabaseDir = dir
	}
	opts.Exclusions = append(opts.Exclusions, programDataDir(), opts.QuarantineDir, opts.DatabaseDir, filepath.Join(platform.DataDir(), "logs"))
	e := &Engine{opts: opts, client: newClient(opts), quarantine: NewQuarantine(opts.QuarantineDir), dbPath: opts.DbPath}
	if opts.Deployment != "embedded" && opts.Deployment != "service" && opts.Deployment != "sidecar" {
		e.client.invalid = errors.New("未知 clamd 部署模式")
	}
	if opts.DbPath != "" {
		db, err := LoadSignatureDB(opts.DbPath)
		if err != nil {
			log.Printf("[av] optional supplemental rules: %v", err)
		} else {
			e.db.Store(db)
		}
	}
	return e
}

func programDataDir() string {

	return filepath.Join(platform.DataDir(), "av")
}

// Name implements ability.Ability.
func (e *Engine) Name() string { return "av" }

// Types implements ability.Ability. The set is documented in
// docs/design-av.md and the protocol spec.
func (e *Engine) Types() []string {
	return []string{
		"AV_SCAN", "AV_STOP_SCAN", "AV_STATUS", "AV_DB_INFO", "AV_DB_UPDATE",
		"AV_QUARANTINE_LIST", "AV_QUARANTINE_RESTORE", "AV_QUARANTINE_DELETE",
	}
}

// Handle routes one AV command. Long operations (scan) run synchronously;
// progress goes through prog (core turns it into PROGRESS receipts).
func (e *Engine) Handle(msgId, msgType string, payload map[string]any, prog func(map[string]any)) (bool, string, string, map[string]any) {
	if (msgType == "AV_QUARANTINE_RESTORE" || msgType == "AV_QUARANTINE_DELETE" || msgType == "AV_DB_UPDATE") && payload["confirmed"] != true {
		return false, "E_CONFIRM_REQUIRED", "请先确认操作", nil
	}
	switch msgType {
	case "AV_SCAN":
		return e.handleScan(msgId, payload, prog)
	case "AV_STOP_SCAN":
		target, _ := payload["targetTaskId"].(string)
		return e.handleStopScan(target)
	case "AV_STATUS":
		return e.handleStatus()
	case "AV_DB_INFO":
		return e.handleDBInfo()
	case "AV_DB_UPDATE":
		return e.handleDBUpdate(payload)
	case "AV_QUARANTINE_LIST":
		return e.handleQuarantineList()
	case "AV_QUARANTINE_RESTORE":
		return e.handleQuarantineRestore(payload)
	case "AV_QUARANTINE_DELETE":
		return e.handleQuarantineDelete(payload)
	default:
		return false, "E_UNSUPPORTED_TYPE", "unknown type: " + msgType, nil
	}
}

// --- payload helpers (values may be string or json.Number) ---

func str(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func num(m map[string]any, key string) int64 {
	if n, ok := m[key].(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			return i
		}
	}
	return 0
}

// --- scan run state ---

// scanRun tracks one running scan; counters are atomic, findings are
// guarded by mu.
type scanRun struct {
	taskID        string
	id            string
	ctx           context.Context
	cancel        context.CancelFunc
	started       time.Time
	backendDown   atomic.Bool
	running       atomic.Bool
	totalSeen     atomic.Int64 // files discovered so far
	processed     atomic.Int64
	bytesHashed   atomic.Int64
	threats       atomic.Int64
	skippedLarge  atomic.Int64
	skippedErrors atomic.Int64

	mu                sync.Mutex
	findings          []Finding
	findingsTruncated bool

	// progress throttle state
	pmu         sync.Mutex
	lastPercent int
	lastEmit    time.Time
}

// scanOptions is the parsed AV_SCAN payload.
type scanOptions struct {
	mode     string // quick | full | custom
	roots    []string
	onDetect string // report | quarantine
}

// Finding is one detection. JSON tags match the receipt result schema.
type Finding struct {
	Path         string `json:"path"`
	Rule         string `json:"rule"`
	Severity     string `json:"severity"`
	Category     string `json:"category"`
	Action       string `json:"action"` // detected | quarantined | quarantine_failed
	QuarantineID string `json:"quarantineId,omitempty"`
	Sha256       string `json:"sha256"`
}

// parseScanPayload validates the AV_SCAN payload.
func parseScanPayload(payload map[string]any, defOnDetect string) (scanOptions, string) {
	mode := str(payload, "mode")
	if mode == "" {
		mode = "quick"
	}
	onDetect := str(payload, "on_detect")
	if onDetect == "" {
		onDetect = defOnDetect
	}
	if onDetect != "report" && onDetect != "quarantine" {
		return scanOptions{}, "on_detect must be report|quarantine"
	}
	opts := scanOptions{mode: mode, onDetect: "quarantine"}
	switch mode {
	case "quick":
		opts.roots = quickScanRoots()
	case "full":
		opts.roots = fullScanRoots()
	case "custom":
		raw, ok := payload["paths"].([]any)
		if !ok || len(raw) == 0 {
			return scanOptions{}, "custom mode requires paths (non-empty array)"
		}
		for _, v := range raw {
			p, ok := v.(string)
			if !ok || p == "" {
				return scanOptions{}, "paths must be strings"
			}
			opts.roots = append(opts.roots, p)
		}
	default:
		return scanOptions{}, "mode must be quick|full|custom"
	}
	return opts, ""
}

// quickScanRoots: user temp, downloads, desktop (常见感染面).
func quickScanRoots() []string {
	var roots []string
	seen := map[string]bool{}
	for _, env := range []string{"TEMP", "TMP", "USERPROFILE"} {
		if v := os.Getenv(env); v != "" {
			switch env {
			case "TEMP", "TMP":
				if !seen[v] {
					roots = append(roots, v)
					seen[v] = true
				}
			case "USERPROFILE":
				for _, sub := range []string{"Downloads", "Desktop"} {
					roots = append(roots, filepath.Join(v, sub))
				}
			}
		}
	}
	return roots
}

// fullScanRoots: all fixed drives (exclusions still apply).
func fullScanRoots() []string {
	var roots []string
	for _, d := range "CDEFGHIJKLMNOPQRSTUVWXYZ" {
		root := string(d) + `:\`
		if _, err := os.Stat(root); err == nil {
			roots = append(roots, root)
		}
	}
	return roots
}
