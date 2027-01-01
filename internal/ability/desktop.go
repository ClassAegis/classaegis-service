// SPDX-License-Identifier: AGPL-3.0-only
package ability

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/ipc"
	"github.com/ClassAegis/classaegis-service/internal/notification"

	"github.com/ClassAegis/classaegis-service/internal/platform"
)

// desktopAbility is the built-in desktop capability module: the five M0
// commands executed via the platform adapter.
type desktopAbility struct {
	p             platform.Platform
	stream        *streamPlayer
	messages      *notification.Manager
	configMu      sync.Mutex
	observationMu sync.Mutex
	campusRoot    string
}

// NewDesktop returns the built-in desktop ability backed by a platform.
func NewDesktop(p platform.Platform) Ability {
	return NewDesktopWithMpv(p, "")
}

func NewDesktopWithMpv(p platform.Platform, mpvPath string) Ability {
	return NewDesktopWithBackend(p, mpvPath, notification.NewBackend())
}

// NewDesktopWithBackend allows platform renderers to share the same command,
// persistence and lifecycle logic.
func NewDesktopWithBackend(p platform.Platform, mpvPath string, backend notification.Backend) Ability {
	return &desktopAbility{p: p, stream: newStreamPlayer(mpvPath), messages: notification.New(backend), campusRoot: campus.Root()}
}

func (d *desktopAbility) CheckHealth(reg *ipc.RegisterRequest) {
	reason := "无法检测默认音频输出"
	if audio, ok := d.p.(interface{ AudioState() (int, bool, error) }); ok {
		if _, _, err := audio.AudioState(); err == nil {
			reg.Health["audio"] = "默认音频输出可用"
			return
		}
		reason = "默认音频输出不可用，请检查音箱连接及 Windows 音频服务"
	}
	for _, command := range []string{"SET_VOLUME", "AUDIO_SET_VOLUME", "AUDIO_SET_MUTE", "AUDIO_VOICE_MESSAGE", "PLAY_BELL", "PLAY_LISTENING_LOCAL"} {
		reg.Unavailable[command] = reason
	}
}

func (d *desktopAbility) Name() string { return "desktop" }

func (d *desktopAbility) Types() []string {
	return []string{"LOCK_SCREEN", "UNLOCK_SCREEN", "SEND_MESSAGE", "MESSAGE_STATUS", "MESSAGE_CLOSE", "SET_VOLUME", "REBOOT", "SHUTDOWN", "PLAY_BELL", "PLAY_LISTENING_LOCAL", "SHOW_COUNTDOWN", "AUDIO_SET_VOLUME", "AUDIO_SET_MUTE", "AUDIO_VOICE_MESSAGE", "CAMERA_CAPTURE_START", "CAMERA_CAPTURE_STOP", "CAMERA_STATUS", "DISPLAY_SET_MODE", "APP_LAUNCH", "STREAM_START", "STREAM_STOP", "STREAM_STATUS", "CONFIGURATION_APPLY", "CONFIGURATION_STATUS"}
}

func notificationFailure(err error) (bool, string, string, map[string]any) {
	var widgetErr *notification.WidgetError
	if errors.As(err, &widgetErr) {
		return false, widgetErr.Code, widgetErr.Message, nil
	}
	return false, "E_FAILED", err.Error(), nil
}

func (d *desktopAbility) sendMessage(id string, payload map[string]any, countdown bool) (bool, string, string, map[string]any) {
	// Do not change the signed payload in place.
	fields := make(map[string]any, len(payload))
	for key, value := range payload {
		fields[key] = value
	}
	if err := d.messagePolicy(fields); err != nil {
		return false, err.Error(), "notification blocked by expiry or policy", nil
	}
	spec, err := notification.Parse(fields)
	if err != nil {
		return false, "E_PARAM", err.Error(), nil
	}
	if countdown {
		spec.Mode = "countdown"
	}
	if spec.Mode != "toast" || d.messages.UsesWidget() {
		var observer func(notification.Snapshot) error
		var observation string
		if campus.ValidID(fieldStr(fields, "notificationId")) {
			if d.messages.UsesWidget() && campus.ValidID(id) {
				scope, err := d.messages.WidgetScope()
				if err != nil {
					return notificationFailure(err)
				}
				observation, err = d.trackWidgetMessage(scope, id)
				if err != nil {
					return false, "E_NOTIFICATION_STORAGE", err.Error(), nil
				}
			} else {
				observer = d.messageObserver(id, fields)
			}
		}
		item, err := d.messages.ShowObserved(id, spec, observer)
		if err != nil {
			var widgetErr *notification.WidgetError
			if observation != "" && errors.As(err, &widgetErr) {
				switch widgetErr.Code {
				case "E_PARAM", "E_NO_INTERACTIVE_DESKTOP", "E_NOTIFICATION_EXPIRED", "E_NOTIFICATION_QUEUE_FULL":
					d.observationMu.Lock()
					_ = os.Remove(observation)
					d.observationMu.Unlock()
				}
			}
			return notificationFailure(err)
		}
		result := map[string]any{"notification": item, "delivery": item.State, "readConfirmed": item.State == "acknowledged"}
		if item.State == "failed" {
			return false, "E_WIDGET_RENDER", "桌面通知未能展示或已中断", result
		}
		return true, "", "", result
	}
	if err := d.p.Notify(spec.Title, spec.Body, spec.TTLSeconds); err != nil {
		return false, "E_PLATFORM_UNSUPPORTED", err.Error(), nil
	}
	return true, "", "", map[string]any{"delivery": "submitted_to_windows", "readConfirmed": false}
}

// Handle executes one of the five desktop commands via the platform.
func (d *desktopAbility) Handle(msgId, msgType string, payload map[string]any, prog func(map[string]any)) (ok bool, code string, message string, result map[string]any) {
	switch msgType {
	case "PLAY_LISTENING_LOCAL":
		return d.playListening(payload)
	case "SHOW_COUNTDOWN":
		display, err := countdownMessage(payload, time.Now())
		if err != nil {
			return false, "E_PARAM", err.Error(), nil
		}
		return d.sendMessage(msgId, display, d.messages.UsesWidget())
	case "CONFIGURATION_APPLY", "CONFIGURATION_STATUS":
		return d.campusConfiguration(msgType, payload)
	case "STREAM_START":
		result, code, err := d.stream.start(payload)
		if err != nil {
			return false, code, err.Error(), nil
		}
		return true, "", "", result
	case "STREAM_STOP":
		result, code, err := d.stream.stop()
		if err != nil {
			return false, code, err.Error(), nil
		}
		return true, "", "", result
	case "STREAM_STATUS":
		return true, "", "", d.stream.status()
	case "LOCK_SCREEN":
		if err := d.p.Lock(); err != nil {
			return false, "E_PLATFORM_UNSUPPORTED", err.Error(), nil
		}
	case "UNLOCK_SCREEN":
		if err := d.p.Unlock(); err != nil {
			return false, "E_FAILED", err.Error(), nil
		}
	case "SEND_MESSAGE":
		return d.sendMessage(msgId, payload, false)
	case "MESSAGE_STATUS":
		items, err := d.messages.Status()
		if err != nil {
			return notificationFailure(err)
		}
		return true, "", "", map[string]any{"items": items}
	case "MESSAGE_CLOSE":
		id := fieldStr(payload, "id")
		if id == "" {
			return false, "E_PARAM", "id is required", nil
		}
		item, err := d.messages.Close(id)
		if err != nil {
			return notificationFailure(err)
		}
		return true, "", "", map[string]any{"notification": item}
	case "SET_VOLUME":
		vol := int(fieldInt(payload, "volume", 50))
		if err := d.p.SetVolume(vol); err != nil {
			return false, "E_FAILED", err.Error(), nil
		}
	case "AUDIO_SET_VOLUME":
		flow := fieldStr(payload, "flow")
		if flow == "" {
			flow = "render"
		}
		vol := int(fieldInt(payload, "volume", -1))
		if vol < 0 || vol > 100 || (flow != "render" && flow != "capture") {
			return false, "E_PARAM", "flow must be render|capture and volume 0..100", nil
		}
		if err := d.p.SetAudioVolume(flow, vol); err != nil {
			return false, "E_FAILED", err.Error(), nil
		}
	case "AUDIO_SET_MUTE":
		flow := fieldStr(payload, "flow")
		if flow == "" {
			flow = "render"
		}
		mute, ok := payload["mute"].(bool)
		if !ok || (flow != "render" && flow != "capture") {
			return false, "E_PARAM", "flow must be render|capture and mute must be boolean", nil
		}
		if err := d.p.SetAudioMute(flow, mute); err != nil {
			return false, "E_FAILED", err.Error(), nil
		}
	case "AUDIO_VOICE_MESSAGE":
		duration := int(fieldInt(payload, "durationSeconds", 0))
		if duration < 1 || duration > 60 {
			return false, "E_PARAM", "durationSeconds must be 1..60", nil
		}
		if consent, ok := payload["consent"].(bool); !ok || !consent {
			return false, "E_USER_CONSENT_REQUIRED", "consent=true is required; a local confirmation dialog will also be shown", nil
		}
		path, size, err := d.p.RecordVoiceMessage(duration)
		if err != nil {
			if len(err.Error()) >= len("E_USER_CONSENT_REQUIRED") && err.Error()[:len("E_USER_CONSENT_REQUIRED")] == "E_USER_CONSENT_REQUIRED" {
				return false, "E_USER_CONSENT_REQUIRED", err.Error(), nil
			}
			return false, "E_FAILED", err.Error(), nil
		}
		return true, "", "", map[string]any{"file": path, "bytes": size, "durationSeconds": duration}
	case "CAMERA_CAPTURE_START":
		return false, "E_PLATFORM_UNSUPPORTED", "DirectShow/Media Foundation camera capture backend is not included in this build", nil
	case "CAMERA_CAPTURE_STOP", "CAMERA_STATUS":
		return true, "", "", map[string]any{"active": false}
	case "DISPLAY_SET_MODE":
		width, height := int(fieldInt(payload, "width", -1)), int(fieldInt(payload, "height", -1))
		refresh := int(fieldInt(payload, "refreshRate", 0))
		if width < 640 || height < 480 {
			return false, "E_PARAM", "width/height are required", nil
		}
		if err := d.p.SetDisplayResolution(fieldStr(payload, "device"), width, height, refresh); err != nil {
			return false, "E_FAILED", err.Error(), nil
		}
	case "APP_LAUNCH":
		app := fieldStr(payload, "app")
		if app == "" {
			return false, "E_PARAM", "app is required", nil
		}
		if err := d.p.LaunchApplication(app); err != nil {
			return false, "E_FAILED", err.Error(), nil
		}
	case "REBOOT":
		if err := d.p.Reboot(); err != nil {
			return false, "E_PLATFORM_UNSUPPORTED", err.Error(), nil
		}
	case "SHUTDOWN":
		p, ok := d.p.(interface{ Shutdown() error })
		if !ok {
			return false, "E_PLATFORM_UNSUPPORTED", "shutdown unavailable", nil
		}
		if err := p.Shutdown(); err != nil {
			return false, "E_FAILED", err.Error(), nil
		}
	case "PLAY_BELL":
		if fieldInt(payload, "expiresAt", 0) <= time.Now().UnixMilli() {
			return false, "E_EXPIRED", "bell deadline passed", nil
		}
		p, ok := d.p.(interface{ PlayBell(int) error })
		if !ok {
			return false, "E_PLATFORM_UNSUPPORTED", "bell unavailable", nil
		}
		loops := fieldInt(payload, "loops", 0)
		if loops < 1 || loops > 10 {
			return false, "E_PARAM", "loops must be between 1 and 10", nil
		}
		if value, exists := payload["wav"]; exists {
			wav, ok := value.(string)
			if !ok || len(wav) > 32768 {
				return false, "E_PARAM", "invalid bell audio", nil
			}
			data, err := base64.StdEncoding.DecodeString(wav)
			if err != nil || len(data) < 44 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
				return false, "E_PARAM", "invalid bell audio", nil
			}
			player, ok := d.p.(interface{ PlayBellWAV([]byte, int) error })
			if !ok {
				return false, "E_PLATFORM_UNSUPPORTED", "custom bell unavailable", nil
			}
			if err := player.PlayBellWAV(data, int(loops)); err != nil {
				return false, "E_FAILED", err.Error(), nil
			}
			return true, "", "", nil
		}
		if err := p.PlayBell(int(loops)); err != nil {
			return false, "E_FAILED", err.Error(), nil
		}
	}
	return true, "", "", nil
}

// --- payload field helpers (values may be string or json.Number) ---

func fieldStr(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func fieldInt(m map[string]any, key string, def int64) int64 {
	switch v := m[key].(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
	case float64:
		return int64(v)
	case float32:
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	case int32:
		return int64(v)
	}
	return def
}
