// SPDX-License-Identifier: AGPL-3.0-only
package ability

import (
	"encoding/json"
	"errors"
	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/notification"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type campusPlatform struct {
	desktopPlatformStub
	volume int
	muted  bool
	sets   int
}

func (p *campusPlatform) SetVolume(value int) error               { p.volume = value; p.sets++; return nil }
func (p *campusPlatform) SetAudioMute(_ string, value bool) error { p.muted = value; return nil }
func (p *campusPlatform) AudioState() (int, bool, error)          { return p.volume, p.muted, nil }
func TestConfigurationPersistsRevisionAndReadsActualAudio(t *testing.T) {
	root := t.TempDir()
	p := &campusPlatform{}
	d := NewDesktop(p).(*desktopAbility)
	d.campusRoot = root
	desired := map[string]any{"audio": map[string]any{"volume": 35, "muted": true}}
	ok, _, message, _ := d.campusConfiguration("CONFIGURATION_APPLY", map[string]any{"revision": int64(2), "desired": desired})
	if !ok || p.volume != 35 || !p.muted {
		t.Fatal("configuration failed", message)
	}
	// Ability restart keeps revision; actual value is independently observed.
	p.volume = 12
	restarted := NewDesktop(p).(*desktopAbility)
	restarted.campusRoot = root
	ok, _, _, actual := restarted.campusConfiguration("CONFIGURATION_STATUS", nil)
	if !ok || actual["revision"] != int64(2) || actual["observed"].(map[string]any)["audio"].(map[string]any)["volume"] != 12 {
		t.Fatalf("fabricated actual state: %#v", actual)
	}
	ok, code, _, _ := restarted.campusConfiguration("CONFIGURATION_APPLY", map[string]any{"revision": int64(1), "desired": desired})
	if ok || code != "E_CONFIG_STALE" {
		t.Fatal("old configuration accepted")
	}
	ok, _, _, _ = restarted.campusConfiguration("CONFIGURATION_APPLY", map[string]any{"revision": int64(2), "desired": map[string]any{"audio": map[string]any{"volume": 36}}})
	if ok {
		t.Fatal("same revision changed content")
	}
}
func TestMessagePolicyBlocksExpiredAndQuietMessages(t *testing.T) {
	d := NewDesktop(&campusPlatform{}).(*desktopAbility)
	d.campusRoot = t.TempDir()
	if err := d.messagePolicy(map[string]any{"expiresAt": time.Now().Add(-time.Minute).UnixMilli()}); err == nil {
		t.Fatal("expired message displayed")
	}
	n := campus.NotificationPolicy{TimeZone: "UTC", QuietHours: []campus.Window{{Start: "00:00", End: "12:00"}, {Start: "12:00", End: "00:00"}}}
	if err := campus.Write(filepath.Join(d.campusRoot, "configuration.json"), campus.ConfigurationState{Revision: 1, Desired: campus.Configuration{Notifications: &n}}); err != nil {
		t.Fatal(err)
	}
	if err := d.messagePolicy(map[string]any{}); err == nil {
		t.Fatal("quiet hours ignored")
	}
	if err := d.messagePolicy(map[string]any{"quietOverride": true}); err != nil {
		t.Fatal(err)
	}
}
func TestNotificationObserverPersistsActualHumanAcknowledgement(t *testing.T) {
	d := NewDesktop(&campusPlatform{}).(*desktopAbility)
	d.campusRoot = t.TempDir()
	msg := campus.ID()
	observe := d.messageObserver(msg, map[string]any{"notificationId": campus.ID()})
	if err := observe(notification.Snapshot{ID: msg, State: "acknowledged", UpdatedAt: 10}); err != nil {
		t.Fatal(err)
	}
	items, err := campus.Pending(filepath.Join(d.campusRoot, "events"), 10)
	if err != nil || len(items) != 1 {
		t.Fatal(err, len(items))
	}
	var event campus.Event
	json.Unmarshal(items[0].Data, &event)
	if event.MsgID != msg || event.State != "ACKNOWLEDGED" {
		t.Fatalf("bad human event: %+v", event)
	}
}

type audioProbe struct {
	campusPlatform
	missing bool
}

func (p *audioProbe) AudioState() (int, bool, error) {
	if p.missing {
		return 0, false, errors.New("no output")
	}
	return 50, false, nil
}

func TestAudioInventoryRecovers(t *testing.T) {
	p := &audioProbe{}
	host := NewHost("", nil)
	if err := host.Register(NewDesktop(p)); err != nil {
		t.Fatal(err)
	}
	for _, missing := range []bool{false, true, false} {
		p.missing = missing
		inv := host.Inventory()
		t.Log("missing", missing, inv.Health["audio"], inv.Unavailable["AUDIO_SET_VOLUME"])
		if slices.Contains(inv.Capabilities, "AUDIO_SET_VOLUME") == missing || (inv.Health["audio"] != "") == missing || (inv.Unavailable["AUDIO_SET_VOLUME"] != "") != missing || !slices.Contains(inv.Capabilities, "SEND_MESSAGE") {
			t.Fatal(inv)
		}
	}
}
