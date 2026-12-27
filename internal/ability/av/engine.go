// SPDX-License-Identifier: AGPL-3.0-only
package av

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// runScan executes one scan to completion. Called synchronously from
// handleScan; progress is posted through prog (throttled in maybeProgress).
func (e *Engine) runScan(run *scanRun, opts scanOptions, prog func(map[string]any)) (map[string]any, bool, string, string) {
	start := time.Now()
	log.Printf("[av] scan %s started: mode=%s roots=%v on_detect=%s", run.id, opts.mode, opts.roots, opts.onDetect)

	if run.ctx.Err() == nil {
		if err := e.client.ping(run.ctx); err != nil {
			run.running.Store(false)
			run.cancel()
			log.Printf("[av] ALERT request=%s size=0 verdict=ERROR virus=- durationMs=%d error=%v", run.id, time.Since(start).Milliseconds(), err)
			return map[string]any{"scanId": run.id, "verdict": "ERROR", "scannedFiles": int64(0)}, false, "E_AV_UNAVAILABLE", "ClamAV 服务不可用，扫描已阻止：" + err.Error()
		}
	}
	files := make(chan string)
	var wg sync.WaitGroup

	// walker: feeds candidate files into the channel
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(files)
		for _, root := range opts.roots {
			root, err := filepath.Abs(root)
			if err != nil || e.excluded(root) {
				log.Printf("[av] request=%s size=-1 verdict=ERROR virus=- durationMs=%d root=%q excluded or invalid", run.id, time.Since(start).Milliseconds(), root)
				run.skippedErrors.Add(1)
				continue
			}
			if run.ctx.Err() != nil {
				return
			}
			_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					log.Printf("[av] request=%s size=-1 verdict=ERROR virus=- durationMs=%d path=%q error=%v", run.id, time.Since(start).Milliseconds(), path, err)
					if d != nil && d.IsDir() {
						run.skippedErrors.Add(1)
						return fs.SkipDir
					}
					run.skippedErrors.Add(1)
					return nil
				}
				if run.ctx.Err() != nil {
					return fs.SkipAll
				}
				if d.IsDir() {
					if e.excluded(path) {
						return fs.SkipDir
					}
					return nil
				}
				if !d.Type().IsRegular() || e.excluded(path) {
					if path == root {
						run.skippedErrors.Add(1)
					}
					return nil
				}
				run.totalSeen.Add(1)
				select {
				case files <- path:
					return nil
				case <-run.ctx.Done():
					return fs.SkipAll
				}
			})
		}
	}()

	// Workers apply backpressure directly to the directory walker.
	for i := 0; i < e.opts.Threads; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-run.ctx.Done():
					return
				case path, ok := <-files:
					if !ok {
						return
					}
					e.inspect(run, path)
					e.maybeProgress(run, prog)
				}
			}
		}()
	}

	wg.Wait()
	cancelled := run.ctx.Err() != nil && !run.backendDown.Load()
	run.running.Store(false)
	run.cancel()
	findings := run.snapshotFindings()
	summary := map[string]any{
		"scanId":            run.id,
		"mode":              opts.mode,
		"roots":             opts.roots,
		"cancelled":         cancelled,
		"scannedFiles":      run.processed.Load(),
		"scannedBytes":      run.bytesHashed.Load(),
		"threatsTotal":      run.threats.Load(),
		"threats":           findings.list,
		"findingsTruncated": findings.truncated,
		"skippedLarge":      run.skippedLarge.Load(),
		"skippedErrors":     run.skippedErrors.Load(),
		"durationMs":        time.Since(start).Milliseconds(),
	}
	log.Printf("[av] scan %s finished: cancelled=%v scanned=%d bytes=%d threats=%d errors=%d duration=%s",
		run.id, cancelled, run.processed.Load(), run.bytesHashed.Load(), run.threats.Load(), run.skippedErrors.Load(), time.Since(start).Round(time.Millisecond))
	summary["verdict"] = "OK"
	if run.threats.Load() > 0 {
		summary["verdict"] = "FOUND"
	}
	if run.backendDown.Load() {
		summary["verdict"] = "ERROR"
		return summary, false, "E_AV_UNAVAILABLE", "ClamAV 服务中断，扫描未完成"
	}
	if cancelled {
		summary["verdict"] = "ERROR"
	} else if run.skippedErrors.Load() > 0 || run.skippedLarge.Load() > 0 || run.processed.Load() == 0 {
		summary["verdict"] = "ERROR"
		return summary, false, "E_AV_INCOMPLETE", fmt.Sprintf("扫描未完整完成，已检查 %d 个，错误 %d 个，超限 %d 个。请查看日志。", run.processed.Load(), run.skippedErrors.Load(), run.skippedLarge.Load())
	}
	return summary, true, "", ""
}

func (e *Engine) inspect(run *scanRun, path string) {
	start := time.Now()
	id := run.id + "-" + newQuarantineID()
	var size int64
	var rule string
	var err error
	verdict := "ERROR"
	defer func() {
		if err != nil {
			run.skippedErrors.Add(1)
			verdict = "ERROR"
		}
		log.Printf("[av] request=%s size=%d verdict=%s virus=%q durationMs=%d path=%q error=%v", id, size, verdict, rule, time.Since(start).Milliseconds(), path, err)
	}()
	info, err := os.Lstat(path)
	if err != nil {
		return
	}
	size = info.Size()
	if !info.Mode().IsRegular() {
		err = errors.New("非普通文件")
		return
	}
	if size > e.client.maxBytes {
		log.Printf("[av] request=%s exceeds MaxFileSize", id)
		run.skippedLarge.Add(1)
		return
	}
	rule, err = e.client.scan(run.ctx, path, info)
	if err != nil {
		if run.ctx.Err() == nil && e.client.ping(run.ctx) != nil {
			log.Printf("[av] ALERT clamd unavailable during scan %s", run.id)
			run.backendDown.Store(true)
			run.cancel()
		}
		return
	}
	severity, category := "high", "ClamAV"
	var sum string
	db := e.db.Load()
	if rule == "" && db != nil {
		sum, _, err = hashFile(path)
		if err != nil {
			return
		}
		if hr, ok := db.LookupHash(sum); ok {
			rule, severity, category = hr.Name, hr.Severity, hr.Category
		} else if size <= patternScanLimit && len(db.Patterns) > 0 {
			var content []byte
			content, err = os.ReadFile(path)
			if err != nil {
				return
			}
			if pr, ok := db.LookupPattern(content); ok {
				rule, severity, category = pr.Name, pr.Severity, pr.Category
			}
		}
	}
	if rule == "" && e.opts.EnableHeuristics && doubleExtension(filepath.Base(path)) {
		rule, severity, category = "Heuristic.DoubleExtension", "medium", "heuristic"
	}
	after, err := os.Lstat(path)
	if err == nil && (!os.SameFile(info, after) || after.Size() != size || !after.ModTime().Equal(info.ModTime())) {
		err = errors.New("扫描期间文件已改变")
	}
	if rule == "" {
		if err == nil {
			run.bytesHashed.Add(size)
			run.processed.Add(1)
			verdict = "OK"
		}
		return
	}
	verdict = "FOUND"
	run.threats.Add(1)
	run.processed.Add(1)
	run.bytesHashed.Add(size)
	fnd := Finding{Path: path, Rule: rule, Severity: severity, Category: category, Action: "quarantine_failed"}
	if err == nil {
		var item *QuarantineItem
		item, err = e.quarantine.store(path, info, sum, rule, severity, category)
		if err == nil {
			fnd.Action = "quarantined"
			fnd.QuarantineID = item.ID
			fnd.Sha256 = item.Sha256
		}
	}
	if err != nil {
		log.Printf("[av] ALERT request=%s verdict=FOUND quarantine_failed=%v", id, err)
	}
	run.mu.Lock()
	if len(run.findings) < maxFindingsInList {
		run.findings = append(run.findings, fnd)
	} else {
		run.findingsTruncated = true
	}
	run.mu.Unlock()
}

// hashFile streams one file through SHA-256 and closes the handle before
// returning, so a later quarantine can move the file (Windows sharing
// rules forbid renaming open files).
func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	closeErr := f.Close()
	if err != nil {
		return "", 0, err
	}
	if closeErr != nil {
		return "", 0, closeErr
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// snapshotFindings returns a copy of the findings list (capped).
type findingList struct {
	list      []Finding
	truncated bool
}

func (r *scanRun) snapshotFindings() findingList {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := make([]Finding, len(r.findings))
	copy(list, r.findings)
	return findingList{list: list, truncated: r.findingsTruncated}
}

// maybeProgress throttles progress events: at most one per 3% or 5s.
func (e *Engine) maybeProgress(run *scanRun, prog func(map[string]any)) {
	if prog == nil {
		return
	}
	total := run.totalSeen.Load()
	if total == 0 {
		return
	}
	percent := int(run.processed.Load() * 100 / total)
	run.pmu.Lock()
	due := percent-run.lastPercent >= 3 || time.Since(run.lastEmit) >= 5*time.Second
	if due {
		run.lastPercent = percent
		run.lastEmit = time.Now()
	}
	run.pmu.Unlock()
	if due && prog != nil {
		prog(map[string]any{
			"type":      "av_scan_progress",
			"scanId":    run.id,
			"percent":   percent,
			"processed": run.processed.Load(),
			"totalSeen": total,
			"threats":   run.threats.Load(),
		})
	}
}

// doubleExtension flags obviously disguised executables, e.g. invoice.pdf.exe.
var doubleExtRe = regexp.MustCompile(`(?i)\.(pdf|doc|docx|xls|xlsx|ppt|pptx|jpg|jpeg|png|gif|txt)\.(exe|scr|com|pif|bat|cmd|js|vbs|wsf|hta)$`)

func doubleExtension(base string) bool {
	return doubleExtRe.MatchString(base)
}

const maxFindingsInList = 100

// excluded reports whether path falls under a configured exclusion prefix.
func (e *Engine) excluded(path string) bool {
	for _, x := range e.opts.Exclusions {
		if exclusionMatch(path, x) {
			return true
		}
	}
	return false
}

// exclusionMatch does a case-insensitive prefix match with a separator
// boundary: C:\Windows must not match C:\WindowsXYZ.
func exclusionMatch(path, prefix string) bool {
	if prefix == "" {
		return false
	}
	p, x := strings.ToLower(path), strings.ToLower(prefix)
	if p == x {
		return true
	}
	if !strings.HasPrefix(p, x) {
		return false
	}
	next := p[len(x)]
	return next == '\\' || next == '/'
}

// newScanID: scan- prefix + UTC timestamp + 4 random bytes (hex).
func newScanID() string {
	return "scan-" + newQuarantineID()
}
