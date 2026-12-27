// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package core

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/ability"
	"github.com/ClassAegis/classaegis-service/internal/ability/media"
	"github.com/ClassAegis/classaegis-service/internal/platform/windows"
)

func TestLiveWindowsTeaching(t *testing.T) {
	base := os.Getenv("SP_WINDOWS_TEACHING_URL")
	if base == "" {
		t.Skip("requires the isolated SP Windows teaching test")
	}
	t.Setenv("ProgramData", t.TempDir())
	cfg := &Config{
		Device: DeviceConfig{SN: os.Getenv("SP_CAMPUS_SN"), DeviceSecret: os.Getenv("SP_CAMPUS_DEVICE_SECRET"), MqttToken: os.Getenv("SP_CAMPUS_MQTT_TOKEN")},
		Agent:  AgentConfig{CampusURL: base + "/device-channel/{sn}", PendingCommandsURL: base + "/devices/{sn}/pending-commands"},
	}
	host := ability.NewHost("test-only", nil)
	if err := host.Register(ability.NewDesktop(windows.New())); err != nil {
		t.Fatal(err)
	}
	if err := host.Register(media.New()); err != nil {
		t.Fatal(err)
	}
	exec := ExecutorFunc(func(id, kind string, payload map[string]any) (bool, string, string, map[string]any) {
		switch kind {
		case "PLAY_BELL", "PLAY_LISTENING_LOCAL", "SHOW_COUNTDOWN", "DEVICE_INFO", "AUDIO_LIST_DEVICES":
			ok, code, message, data := host.ExecuteCommand(id, kind, payload)
			t.Logf("%s success=%v code=%s", kind, ok, code)
			return ok, code, message, data
		default:
			return false, "E_TEST_SCOPE", "unexpected test command", nil
		}
	})
	agent, err := NewAgent(cfg, exec, "windows")
	if err != nil {
		t.Fatal(err)
	}
	agent.pullPendingCommands()
	receipts, err := json.Marshal(agent.receipts.items)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("SP_CAMPUS_RECEIPTS"), receipts, 0600); err != nil {
		t.Fatal(err)
	}
	// Give the real desktop countdown time to display and expire.
	time.Sleep(11 * time.Second)
}
