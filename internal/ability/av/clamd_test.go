// SPDX-License-Identifier: AGPL-3.0-only
package av

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func listenTest(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}
func mockClamd(t *testing.T) string {
	l := listenTest(t)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				r := bufio.NewReader(conn)
				cmd, _ := r.ReadString(0)
				switch cmd {
				case "zPING\x00":
					io.WriteString(conn, "PONG\x00")
				case "zINSTREAM\x00":
					for {
						var n uint32
						if binary.Read(r, binary.BigEndian, &n) != nil {
							return
						}
						if n == 0 {
							break
						}
						if _, err := io.CopyN(io.Discard, r, int64(n)); err != nil {
							return
						}
					}
					io.WriteString(conn, "stream: OK\x00")
				}
			}()
		}
	}()
	return l.Addr().String()
}

func TestClamdBounds(t *testing.T) {
	l := listenTest(t)
	c := New(Options{Address: l.Addr().String(), Threads: 2}).client
	c.wait = 100 * time.Millisecond
	c.timeout = 500 * time.Millisecond
	var active, peak, failed atomic.Int32
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				n := active.Add(1)
				defer active.Add(-1)
				for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
				}
				io.Copy(io.Discard, conn)
			}()
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c.ping(context.Background()) != nil {
				failed.Add(1)
			}
		}()
	}
	wg.Wait()
	if peak.Load() != 2 || failed.Load() != 64 {
		t.Fatalf("peak=%d failed=%d", peak.Load(), failed.Load())
	}
}

func TestRealClamd(t *testing.T) {
	bin := os.Getenv("CLAMAV_TEST_BIN")
	if bin == "" {
		t.Skip("set CLAMAV_TEST_BIN and CLAMAV_TEST_DB")
	}
	l := listenTest(t)
	addr := l.Addr().String()
	l.Close()
	dir := t.TempDir()
	e := New(Options{Deployment: "embedded", BinaryDir: bin, DatabaseDir: filepath.Join(dir, "database"), Address: addr, QuarantineDir: filepath.Join(dir, "quarantine")})
	if err := os.MkdirAll(e.opts.DatabaseDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"daily.cvd", "main.cvd", "bytecode.cvd"} {
		if _, err := copyVerified(filepath.Join(os.Getenv("CLAMAV_TEST_DB"), file), filepath.Join(e.opts.DatabaseDir, file), ""); err != nil {
			t.Fatal(err)
		}
	}
	sample := fixtureBytes()
	if os.Getenv("CLAMAV_EICAR_FILE") == "1" {
		sample = eicarBytes()
	} else {
		rule := fmt.Sprintf("%s:%d:ClassAegis.Test\n", hashOf(t, sample), len(sample))
		if err := os.WriteFile(filepath.Join(e.opts.DatabaseDir, "fixture.hsb"), []byte(rule), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("CLAMAV_PRIVATE_TEST") == "1" {
		e.opts.UpdateMode = "private"
		e.opts.PrivateMirror = "127.0.0.1:1"
	}
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	for e.client.ping(ctx) != nil {
		if ctx.Err() != nil {
			t.Fatal("clamd not ready")
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Log(e.databaseStatus())
	reply, err := e.client.request(ctx, "INSTREAM", bytes.NewReader(eicarBytes()))
	t.Log(reply, err)
	if err != nil || !strings.HasSuffix(reply, " FOUND") {
		t.Fatal("EICAR detection failed")
	}
	t.Run("ConcurrentStreams", func(t *testing.T) {
		var wg sync.WaitGroup
		for i := 0; i < 64; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				reply, err := e.client.request(ctx, "INSTREAM", strings.NewReader("ClassAegis concurrent test"))
				if err != nil || reply != "stream: OK" {
					t.Errorf("response %q, err %v", reply, err)
				}
			}()
		}
		wg.Wait()
		if err := e.client.ping(ctx); err != nil {
			t.Fatal(err)
		}
	})
	for _, local := range []bool{true, false} {
		e.client.localPath = local
		path := filepath.Join(dir, "sample.com")
		if err := os.WriteFile(path, sample, 0600); err != nil {
			t.Fatal(err)
		}
		ok, code, msg, res := e.Handle("real", "AV_SCAN", map[string]any{"mode": "custom", "paths": []any{path}, "on_detect": "report"}, nil)
		if !ok || res["verdict"] != "FOUND" || res["threats"].([]Finding)[0].Action != "quarantined" {
			t.Fatal(code, msg, res)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("source still present")
		}
	}
	if os.Getenv("CLAMAV_LARGE") == "1" {
		path := filepath.Join(dir, "large.bin")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = f.Truncate(1025 << 20); err != nil {
			t.Fatal(err)
		}
		f.Close()
		ok, code, msg, res := e.Handle("large", "AV_SCAN", map[string]any{"mode": "custom", "paths": []any{path}}, nil)
		if !ok || res["verdict"] != "OK" {
			t.Fatal(code, msg, res)
		}
	}
	if err := e.reload(ctx); err != nil {
		t.Fatal(err)
	}
	e.Close()
	ok, code, _, res := e.Handle("down", "AV_SCAN", map[string]any{"mode": "custom", "paths": []any{dir}}, nil)
	if ok || code != "E_AV_UNAVAILABLE" || res["verdict"] != "ERROR" {
		t.Fatal(code, res)
	}
}

func TestDeniedOperations(t *testing.T) {
	e := New(Options{QuarantineDir: t.TempDir()})
	for _, op := range []string{"AV_QUARANTINE_RESTORE", "AV_QUARANTINE_DELETE", "AV_DB_UPDATE"} {
		ok, code, _, _ := e.Handle("test", op, map[string]any{"id": "sample"}, nil)
		if ok || code != "E_CONFIRM_REQUIRED" {
			t.Fatal(op, code)
		}
	}
	for _, opts := range []Options{
		{Deployment: "service", Address: "10.1.2.3:3310"},
		{Deployment: "sidecar", AllowRemote: true, Address: "10.1.2.3:3310"},
		{Deployment: "service", AllowRemote: true, Address: "8.8.8.8:3310"},
	} {
		if New(opts).client.invalid == nil {
			t.Fatal(opts)
		}
	}
}
func TestErrorReplies(t *testing.T) {
	for _, response := range []string{"stream: Access denied ERROR\x00", "stream: OK", "other: OK\x00", "stream: Heuristics.Limits.Exceeded.MaxScanTime FOUND\x00", "stream:  FOUND\x00"} {
		l := listenTest(t)
		c := New(Options{Address: l.Addr().String()}).client
		go func() {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			io.CopyN(io.Discard, conn, int64(len("zINSTREAM\x00")+4))
			io.WriteString(conn, response)
		}()
		path := filepath.Join(t.TempDir(), "empty")
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.scan(context.Background(), path, info); err == nil {
			t.Fatal(response)
		}
	}
}

func TestDatabaseHealthRequiresLoadedVersion(t *testing.T) {
	for _, raw := range []string{"ClamAV 1.4.7", "ClamAV 1.4.7/0/Sat Dec 26 14:27:06 2026", "ClamAV 1.4.7/28222/invalid", "ClamAV /28222/Sat Dec 26 14:27:06 2026"} {
		if _, _, valid := parseDatabaseVersion(raw); valid {
			t.Fatal(raw)
		}
	}
	if n, _, valid := parseDatabaseVersion("ClamAV 1.4.7/28222/Sat Dec 26 14:27:06 2026"); !valid || n != "28222" {
		t.Fatal(n)
	}
	status := New(Options{Address: mockClamd(t)}).databaseStatus()
	t.Log(status)
	if status["reachable"] != true || status["loaded"] != false || status["reason"] == nil {
		t.Fatal(status)
	}
}
