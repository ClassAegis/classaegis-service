// SPDX-License-Identifier: AGPL-3.0-only
package ability

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/notification"
)

func (d *desktopAbility) campusConfiguration(kind string, payload map[string]any) (bool, string, string, map[string]any) {
	d.configMu.Lock()
	defer d.configMu.Unlock()
	path := filepath.Join(d.campusRoot, "configuration.json")
	var saved campus.ConfigurationState
	if err := campus.Read(path, &saved); err != nil && !os.IsNotExist(err) {
		return false, "E_CONFIG_STORAGE", err.Error(), nil
	}
	if kind == "CONFIGURATION_APPLY" {
		config, err := campus.ParseConfiguration(payload["desired"])
		revision := fieldInt(payload, "revision", -1)
		if err != nil || revision < 0 {
			return false, "E_PARAM", "invalid configuration or revision", nil
		}
		if revision < saved.Revision {
			return false, "E_CONFIG_STALE", "configuration revision regressed", nil
		}
		if revision == saved.Revision && revision > 0 {
			a, _ := json.Marshal(saved.Desired)
			b, _ := json.Marshal(config)
			if string(a) != string(b) {
				return false, "E_CONFIG_STALE", "same revision has different content", nil
			}
		}
		if config.Audio != nil {
			if config.Audio.Volume != nil {
				if err = d.p.SetVolume(*config.Audio.Volume); err != nil {
					return false, "E_AUDIO_APPLY", err.Error(), nil
				}
			}
			if config.Audio.Muted != nil {
				if err = d.p.SetAudioMute("render", *config.Audio.Muted); err != nil {
					return false, "E_AUDIO_APPLY", err.Error(), nil
				}
			}
		}
		saved = campus.ConfigurationState{Revision: revision, Desired: config}
		if err = campus.Write(path, saved); err != nil {
			return false, "E_CONFIG_STORAGE", err.Error(), nil
		}
	}
	observed := map[string]any{}
	// Actual volume comes from the endpoint, never from the last requested value.
	if audio, ok := d.p.(interface{ AudioState() (int, bool, error) }); ok {
		volume, muted, err := audio.AudioState()
		if err == nil {
			observed["audio"] = map[string]any{"volume": volume, "muted": muted}
		} else {
			return false, "E_AUDIO_OBSERVE", err.Error(), map[string]any{"revision": saved.Revision, "observed": observed}
		}
	} else if saved.Desired.Audio != nil {
		return false, "E_PLATFORM_UNSUPPORTED", "actual audio state unavailable", map[string]any{"revision": saved.Revision, "observed": observed}
	}
	return true, "", "", map[string]any{"revision": saved.Revision, "observed": observed}
}
func (d *desktopAbility) messagePolicy(payload map[string]any) error {
	if expires := fieldInt(payload, "expiresAt", 0); expires > 0 && time.Now().UnixMilli() >= expires {
		return fmt.Errorf("E_NOTIFICATION_EXPIRED")
	}
	d.configMu.Lock()
	defer d.configMu.Unlock()
	var state campus.ConfigurationState
	err := campus.Read(filepath.Join(d.campusRoot, "configuration.json"), &state)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("E_CONFIG_STORAGE")
	}
	if n := state.Desired.Notifications; n != nil {
		override, _ := payload["quietOverride"].(bool)
		if n.Quiet(time.Now()) && !override {
			return fmt.Errorf("E_QUIET_HOURS")
		}
		if _, ok := payload["mode"]; !ok && n.DefaultMode != "" {
			payload["mode"] = n.DefaultMode
		}
		if _, ok := payload["ttlSeconds"]; !ok && n.TTLSeconds > 0 {
			payload["ttlSeconds"] = n.TTLSeconds
		}
	}
	return nil
}
func (d *desktopAbility) messageObserver(msgID string, payload map[string]any) func(notification.Snapshot) error {
	if !campus.ValidID(fieldStr(payload, "notificationId")) {
		return nil
	}
	displayed := false
	return func(snapshot notification.Snapshot) error {
		state := ""
		switch snapshot.State {
		case "displayed":
			displayed = true
			state = "DISPLAYED"
		case "acknowledged":
			state = "ACKNOWLEDGED"
		case "dismissed":
			state = "DISMISSED"
		case "expired":
			state = "EXPIRED"
		case "closed":
			state = "CLOSED"
		case "failed":
			// A Widget failure can occur after the queue accepted delivery.
			if !displayed && !d.messages.UsesWidget() {
				return nil
			}
			state = "FAILED"
		default:
			return nil
		}
		return campus.Record(d.campusRoot, msgID, state, snapshot.UpdatedAt)
	}
}
