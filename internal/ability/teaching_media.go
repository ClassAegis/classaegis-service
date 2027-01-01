// SPDX-License-Identifier: AGPL-3.0-only
package ability

import (
	"encoding/base64"
	"fmt"
	"time"
)

func (d *desktopAbility) playListening(payload map[string]any) (bool, string, string, map[string]any) {
	player, ok := d.p.(interface{ PlayListeningWAV([]byte) error })
	if !ok {
		return false, "E_PLATFORM_UNSUPPORTED", "listening playback unavailable", nil
	}
	encoded := fieldStr(payload, "wav")
	if len(encoded) > base64.StdEncoding.EncodedLen(8000*2*300+44) {
		return false, "E_PARAM", "listening audio exceeds the size limit", nil
	}
	wav, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(wav) <= 44 {
		return false, "E_PARAM", "invalid listening audio", nil
	}
	if fieldInt(payload, "expiresAt", 0) <= time.Now().UnixMilli() {
		return false, "E_EXPIRED", "playback deadline passed", nil
	}
	if err := player.PlayListeningWAV(wav); err != nil {
		return false, "E_FAILED", err.Error(), nil
	}
	return true, "", "", nil
}

func countdownMessage(payload map[string]any, now time.Time) (map[string]any, error) {
	zoneName := fieldStr(payload, "zone")
	if zoneName == "" || zoneName == "Local" {
		return nil, fmt.Errorf("invalid countdown time zone")
	}
	zone, err := time.LoadLocation(zoneName)
	if err != nil {
		return nil, fmt.Errorf("invalid countdown time zone")
	}
	date, err := time.Parse(time.DateOnly, fieldStr(payload, "date"))
	if err != nil || date.Year() < 1 {
		return nil, fmt.Errorf("invalid countdown date")
	}
	if fieldInt(payload, "expiresAt", 0) <= now.UnixMilli() {
		return nil, fmt.Errorf("countdown deadline passed")
	}
	y, m, d := now.In(zone).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	days := (date.Unix() - today.Unix()) / 86400
	body := fmt.Sprintf("还有 %d 天", days)
	if days == 0 {
		body = "就在今天"
	} else if days < 0 {
		body = fmt.Sprintf("已过去 %d 天", -days)
	}
	result := map[string]any{
		"title": fieldStr(payload, "title"), "body": body + " · " + date.Format(time.DateOnly),
		"mode": "normal", "ttlSeconds": fieldInt(payload, "ttlSeconds", 0), "expiresAt": fieldInt(payload, "expiresAt", 0),
	}
	if display, exists := payload["display"]; exists {
		result["display"] = display
	}
	return result, nil
}
