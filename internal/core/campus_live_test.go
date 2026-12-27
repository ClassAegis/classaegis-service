// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/ability"
	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/notification"
)

// Invoked by the SP's MySQL integration suite. The HTTP server, Java signatures,
// Go Dispatcher, Ability handlers and durable queues are real. Only the desktop
// renderer and audio hardware are replaced; no physical user acknowledgement
// or real endpoint volume change is claimed by this test.
type liveCampusPlatform struct {
	mu     sync.Mutex
	volume int
	muted  bool
}

func (*liveCampusPlatform) Name() string                     { return "contract-test" }
func (*liveCampusPlatform) Lock() error                      { return nil }
func (*liveCampusPlatform) Unlock() error                    { return nil }
func (*liveCampusPlatform) Notify(string, string, int) error { return nil }
func (p *liveCampusPlatform) SetVolume(v int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.volume = v
	return nil
}
func (p *liveCampusPlatform) SetAudioVolume(_ string, v int) error { return p.SetVolume(v) }
func (p *liveCampusPlatform) SetAudioMute(_ string, v bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.muted = v
	return nil
}
func (p *liveCampusPlatform) AudioState() (int, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.volume, p.muted, nil
}
func (*liveCampusPlatform) SetDisplayResolution(string, int, int, int) error { return nil }
func (*liveCampusPlatform) LaunchApplication(string) error                   { return nil }
func (*liveCampusPlatform) RecordVoiceMessage(int) (string, int64, error)    { return "", 0, nil }
func (*liveCampusPlatform) Reboot() error                                    { return nil }

type liveCampusRenderer struct{ done chan struct{} }

func (b liveCampusRenderer) Start(_ notification.Spec, changed func(string)) (func() error, error) {
	go func() { time.Sleep(20 * time.Millisecond); changed("acknowledged"); close(b.done) }()
	return func() error { changed("closed"); return nil }, nil
}
func TestLiveCampusSP(t *testing.T) {
	base := os.Getenv("SP_CAMPUS_TEST_URL")
	if base == "" {
		t.Skip("run from SP CampusOperationsIT with SP_GO_CONTRACT=true")
	}
	t.Setenv("ProgramData", t.TempDir())
	cfg := &Config{
		Device: DeviceConfig{SN: os.Getenv("SP_CAMPUS_SN"), SchoolCode: "demo", DeviceSecret: os.Getenv("SP_CAMPUS_DEVICE_SECRET"), MqttToken: os.Getenv("SP_CAMPUS_MQTT_TOKEN")},
		Agent:  AgentConfig{CampusURL: base + "/device-channel/{sn}", PendingCommandsURL: base + "/devices/{sn}/pending-commands"},
	}
	done := make(chan struct{})
	host := ability.NewHost("test-only", nil)
	if err := host.Register(ability.NewDesktopWithBackend(&liveCampusPlatform{}, "", liveCampusRenderer{done})); err != nil {
		t.Fatal(err)
	}
	exec := ExecutorFunc(host.ExecuteCommand)
	agent, err := NewAgent(cfg, exec, "windows-contract-test")
	if err != nil {
		t.Fatal(err)
	}
	if err = agent.campus.syncConfiguration(); err != nil {
		t.Fatal("initial configuration", err)
	}
	agent.pullPendingCommands()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("signed message never reached renderer")
	}
	// Response acknowledgements are required before removing either queue.
	if err = agent.campus.flushEvents(); err != nil {
		t.Fatal("notification upload", err)
	}
	if err = agent.campus.flushReports(); err != nil {
		t.Fatal("diagnostic upload", err)
	}
	restarted, err := NewAgent(cfg, exec, "windows-contract-test")
	if err != nil {
		t.Fatal(err)
	}
	if err = restarted.campus.syncConfiguration(); err != nil {
		t.Fatal("configuration after restart", err)
	}
	if err = restarted.campus.flushEvents(); err != nil {
		t.Fatal(err)
	}
	if err = restarted.campus.flushReports(); err != nil {
		t.Fatal(err)
	}
	// MQTT is intentionally absent in this contract test. Pass the real Core
	// receipts back to Java's production receipt handler for final assertions.
	data, err := json.Marshal(restarted.receipts.items)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(os.Getenv("SP_CAMPUS_RECEIPTS"), data, 0600); err != nil {
		t.Fatal(err)
	}
	items, _ := campus.Pending(filepath.Join(campus.Root(), "events"), 100)
	if len(items) != 0 {
		t.Fatal("acknowledged notifications still queued")
	}
}
