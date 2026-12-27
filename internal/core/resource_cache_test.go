// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
)

func TestLiveResourceDistribution(t *testing.T) {
	base := os.Getenv("SP_FILE_URL")
	if base == "" {
		t.Skip("run from SP OperationsIT")
	}
	t.Setenv("ProgramData", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	cfg := &Config{
		Device: DeviceConfig{SN: os.Getenv("SP_FILE_SN"), SchoolCode: "demo", DeviceSecret: os.Getenv("SP_FILE_SECRET"), MqttToken: os.Getenv("SP_FILE_TOKEN")},
		Agent:  AgentConfig{CampusURL: base + "/device-channel/{sn}", PendingCommandsURL: base + "/devices/{sn}/pending-commands"},
	}
	agent, err := NewAgent(cfg, nil, "file-distribution-test")
	if err != nil {
		t.Fatal(err)
	}
	agent.campus.root = t.TempDir()
	hash := os.Getenv("SP_FILE_HASH")
	data := []byte("ClassAegis resource contract fixture")
	dir := filepath.Join(agent.campus.root, "resource-cache")
	if os.Getenv("SP_FILE_RESUME") == "true" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, hash+".part"), data[:7], 0600); err != nil {
			t.Fatal(err)
		}
	}
	receipts := make(chan string, 4)
	agent.dispatcher = NewDispatcher(agent.campus, agent.dispatcher.seen, func() string { return cfg.Device.DeviceSecret },
		func(raw string) { receipts <- raw })
	agent.pullPendingCommands()
	var results []string
	for range 2 {
		select {
		case raw := <-receipts:
			results = append(results, raw)
		case <-time.After(8 * time.Second):
			t.Fatal("file receipt timed out")
		}
	}
	if !resourceMatches(filepath.Join(dir, hash), hash, int64(len(data))) {
		t.Fatalf("file not verified, receipts: %v", results)
	}
	raw, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("SP_FILE_RECEIPTS"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCacheResourceResumesAndVerifiesBeforePublishing(t *testing.T) {
	data := []byte("cache test fixture")
	hash, message := fmt.Sprintf("%x", sha256.Sum256(data)), campus.ID()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/PC-1/resource-cache/"+hash || r.URL.Query().Get("messageId") != message ||
			r.Header.Get("Authorization") != "Bearer device-only-token" ||
			r.Header.Get("Range") != "bytes=4-" || r.Header.Get("If-Range") != fmt.Sprintf("%q", hash) {
			t.Error("unexpected download request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 4-%d/%d", len(data)-1, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[4:])
	}))
	defer server.Close()
	agent := campusTestAgent(t, server.URL, nil)
	dir := filepath.Join(agent.campus.root, "resource-cache")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, hash+".part"), data[:4], 0600); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"sha256": hash, "size": int64(len(data))}
	if ok, _, detail, _ := agent.campus.Execute(message, "CACHE_RESOURCE", payload); !ok {
		t.Fatal(detail)
	}
	if !resourceMatches(filepath.Join(dir, hash), hash, int64(len(data))) {
		t.Fatal("download was not published with the signed digest")
	}
}

func TestCacheResourceKeepsPartialDownloadAfterConnectionLoss(t *testing.T) {
	data := []byte("interrupted download fixture")
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	const prefix = 7
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Range") {
		case "":
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			_, _ = w.Write(data[:prefix])
		case "bytes=7-":
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", prefix, len(data)-1, len(data)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[prefix:])
		default:
			t.Error("unexpected download range")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	agent := campusTestAgent(t, server.URL, nil)
	dir := filepath.Join(agent.campus.root, "resource-cache")
	payload := map[string]any{"sha256": hash, "size": int64(len(data))}
	if ok, _, _, _ := agent.campus.Execute(campus.ID(), "CACHE_RESOURCE", payload); ok {
		t.Fatal("truncated response was accepted")
	}
	part, err := os.ReadFile(filepath.Join(dir, hash+".part"))
	if err != nil || string(part) != string(data[:prefix]) {
		t.Fatalf("partial download was not saved: %q, %v", part, err)
	}
	if ok, _, detail, _ := agent.campus.Execute(campus.ID(), "CACHE_RESOURCE", payload); !ok {
		t.Fatal(detail)
	}
	if !resourceMatches(filepath.Join(dir, hash), hash, int64(len(data))) {
		t.Fatal("resumed download failed digest verification")
	}
}
