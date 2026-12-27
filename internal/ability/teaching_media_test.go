// SPDX-License-Identifier: AGPL-3.0-only
package ability

import (
	"strings"
	"testing"
	"time"
)

func TestCountdownUsesCampusDate(t *testing.T) {
	now := time.Date(2026, 11, 21, 17, 0, 0, 0, time.UTC)
	payload := map[string]any{
		"zone": "Asia/Shanghai", "date": "2026-11-22", "title": "考试", "ttlSeconds": 60,
		"expiresAt": now.Add(time.Minute).UnixMilli(),
	}
	msg, err := countdownMessage(payload, now)
	if err != nil || !strings.HasPrefix(fieldStr(msg, "body"), "就在今天") {
		t.Fatalf("message = %v, error = %v", msg, err)
	}
	if _, err := countdownMessage(payload, now.Add(time.Minute)); err == nil {
		t.Fatal("expired countdown accepted")
	}
}
