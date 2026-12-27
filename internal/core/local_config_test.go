// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalConfigurationNeedsNoCloudCredentials(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	path := filepath.Join(t.TempDir(), "config.toml")
	text := "[device]\nschool_code='local'\nsn='local-test'\n[agent]\nlocal_only=true\nipc_token='" + strings.Repeat("a", 64) + "'\n"
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := PrepareCredentials(cfg); err != nil {
		t.Fatal(err)
	}
	a, err := NewAgent(cfg, nil, "windows")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- a.Run() }()
	select {
	case err := <-done:
		t.Fatalf("local Core exited before Stop: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	a.Stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("local Core failed to stop")
	}
	if a.client != nil {
		t.Fatal("local-only mode created MQTT client")
	}
	for _, replacement := range []string{strings.Replace(text, "local_only=true", "local_only=false", 1), strings.Replace(text, strings.Repeat("a", 64), "short", 1)} {
		if err := os.WriteFile(path, []byte(replacement), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil {
			t.Fatal("invalid local token / missing cloud credentials accepted")
		}
	}
}
