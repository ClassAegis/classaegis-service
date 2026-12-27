// SPDX-License-Identifier: AGPL-3.0-only
package av

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type manager struct {
	ctx                  context.Context
	cancel               context.CancelFunc
	wg                   sync.WaitGroup
	updating             atomic.Bool
	clamdConf, freshConf string
}

func (e *Engine) Start() (startErr error) {
	defer func() {
		if startErr != nil {
			e.client.invalid = startErr
		}
	}()
	if e.client.invalid != nil {
		return e.client.invalid
	}
	if err := e.quarantine.prepare(); err != nil {
		return err
	}
	entries, err := os.ReadDir(e.opts.QuarantineDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && (strings.HasSuffix(entry.Name(), ".quar") || strings.HasSuffix(entry.Name(), ".json")) {
			if err := securePath(filepath.Join(e.opts.QuarantineDir, entry.Name()), false); err != nil {
				return err
			}
		}
	}
	if e.opts.Deployment != "embedded" {
		return nil
	}
	if e.opts.BinaryDir == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		e.opts.BinaryDir = filepath.Join(filepath.Dir(exe), "clamav")
	}
	e.opts.Exclusions = append(e.opts.Exclusions, e.opts.BinaryDir)
	o := e.opts
	if strings.ContainsAny(o.DatabaseDir+o.Socket+o.PrivateMirror, "\r\n\"") || !filepath.IsAbs(o.DatabaseDir) {
		return errors.New("ClamAV 配置路径无效")
	}
	if err := os.MkdirAll(o.DatabaseDir, 0700); err != nil {
		return err
	}
	dir := filepath.Dir(o.DatabaseDir)
	listen := ""
	if o.Socket != "" {
		listen = fmt.Sprintf("LocalSocket \"%s\"\nLocalSocketMode 600", o.Socket)
	} else {
		host, port, err := net.SplitHostPort(o.Address)
		if err != nil || host != "127.0.0.1" {
			return errors.New("嵌入式 clamd 仅允许 127.0.0.1")
		}
		probe, err := net.Listen("tcp", o.Address)
		if err != nil {
			return fmt.Errorf("clamd 监听地址已占用: %w", err)
		}
		probe.Close()
		listen = "TCPAddr 127.0.0.1\nTCPSocket " + port
	}
	common := fmt.Sprintf("DatabaseDirectory \"%s\"\n", o.DatabaseDir)
	daemon := common + listen + fmt.Sprintf("\nForeground yes\nLogTime yes\nMaxThreads 4\nMaxQueue 16\nMaxScanTime 540000\nStreamMaxLength %dM\nMaxFileSize %dM\nMaxScanSize 2047M\nAlertExceedsMax yes\nConcurrentDatabaseReload no\n", o.MaxFileSizeMB, o.MaxFileSizeMB)
	fresh := common + "MaxAttempts 2\n"
	switch o.UpdateMode {
	case "online":
		fresh += "DatabaseMirror database.clamav.net\n"
	case "private":
		if strings.TrimSpace(o.PrivateMirror) == "" {
			return errors.New("缺少 PrivateMirror")
		}
		fresh += "PrivateMirror " + o.PrivateMirror + "\n"
	case "offline":
	default:
		return errors.New("未知病毒库更新方式")
	}
	m := &manager{clamdConf: filepath.Join(dir, "clamd.conf"), freshConf: filepath.Join(dir, "freshclam.conf")}
	if err := os.WriteFile(m.clamdConf, []byte(daemon), 0600); err != nil {
		return err
	}
	if o.UpdateMode != "offline" {
		if err := os.WriteFile(m.freshConf, []byte(fresh), 0600); err != nil {
			return err
		}
	}
	for _, name := range []string{"main", "daily", "bytecode"} {
		src := filepath.Join(o.BinaryDir, "database", name+".cvd")
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(o.DatabaseDir, name+".cld")); !os.IsNotExist(err) {
			continue
		}
		dst := filepath.Join(o.DatabaseDir, name+".cvd")
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			continue
		}
		tmp := dst + ".import-" + newQuarantineID()
		if _, err := copyVerified(src, tmp, ""); err != nil {
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			return err
		}
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	e.manager = m
	m.wg.Add(1)
	go e.supervise()
	if o.UpdateMode != "offline" {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			ticker := time.NewTicker(2 * time.Hour)
			defer ticker.Stop()
			for {
				if err := e.update(); err != nil {
					log.Printf("[av] ALERT freshclam: %v", err)
				}
				select {
				case <-m.ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	return nil
}

func (e *Engine) Close() {
	if m := e.manager; m != nil {
		m.cancel()
		m.wg.Wait()
	}
}

func (e *Engine) runTool(ctx context.Context, name, conf string, args ...string) error {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.CommandContext(ctx, filepath.Join(e.opts.BinaryDir, name), append([]string{"--config-file=" + conf}, args...)...)
	cmd.Dir = e.opts.BinaryDir
	cmd.Stdout = toolLog(name)
	cmd.Stderr = cmd.Stdout
	return runChild(cmd)
}

type toolLog string

func (name toolLog) Write(p []byte) (int, error) {
	log.Printf("[%s] %s", name, strings.TrimSpace(string(p)))
	return len(p), nil
}

func (e *Engine) supervise() {
	m := e.manager
	defer m.wg.Done()
	for m.ctx.Err() == nil {
		err := e.runTool(m.ctx, "clamd", m.clamdConf)
		if m.ctx.Err() != nil {
			return
		}
		log.Printf("[av] ALERT clamd exited: %v, retry in 15s", err)
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
}

func (e *Engine) reload(ctx context.Context) error {
	reply, err := e.client.request(ctx, "RELOAD", nil)
	if err != nil {
		return err
	}
	if reply != "RELOADING" {
		return fmt.Errorf("clamd RELOAD: %q", reply)
	}
	return nil
}

func (e *Engine) update() error {
	m := e.manager
	if m == nil || e.opts.UpdateMode == "offline" {
		return errors.New("请在守护进程所在主机投放病毒库后重载")
	}
	if !m.updating.CompareAndSwap(false, true) {
		return errors.New("正在更新病毒库")
	}
	defer m.updating.Store(false)
	ctx, cancel := context.WithTimeout(m.ctx, 9*time.Minute)
	defer cancel()
	if err := e.runTool(ctx, "freshclam", m.freshConf, "--stdout", "--quiet"); err != nil {
		return err
	}
	// Initial database loading can outlast a no-op freshclam check.
	ready, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	for e.client.ping(ready) != nil {
		select {
		case <-ready.Done():
			return ready.Err()
		case <-time.After(time.Second):
		}
	}
	return e.reload(ctx)
}
