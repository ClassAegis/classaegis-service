// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
)

const listeningLimit = 8000*2*300 + 44

func (c *campusAgent) playListening(msgID string, payload map[string]any) (bool, string, string, map[string]any) {
	asset := str(payload, "assetId")
	if c.agent.cfg.Agent.CampusURL == "" || c.agent.cfg.Agent.LocalOnly {
		return false, "E_NOT_CONFIGURED", "campus_url is required", nil
	}
	if !campus.ValidID(asset) || !campus.ValidID(msgID) {
		return false, "E_PARAM", "invalid listening asset or message ID", nil
	}
	deadline := time.UnixMilli(num(payload, "expiresAt"))
	if !time.Now().Before(deadline) {
		return false, "E_EXPIRED", "playback deadline passed", nil
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	endpoint := c.endpoint("/listening-audio/" + asset + "?" + url.Values{"messageId": {msgID}}.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, "E_DOWNLOAD", "invalid listening endpoint", nil
	}
	req.Header.Set("Authorization", "Bearer "+c.agent.credentialsSnapshot().MqttToken)
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return false, "E_DOWNLOAD", "listening audio unavailable", nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, "E_DOWNLOAD", fmt.Sprintf("listening download returned HTTP %d", res.StatusCode), nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, listeningLimit+1))
	digest := sha256.Sum256(data)
	if err != nil || len(data) > listeningLimit || hex.EncodeToString(digest[:]) != str(payload, "sha256") {
		return false, "E_DOWNLOAD", "listening audio integrity check failed", nil
	}
	return c.exec.Execute(msgID, "PLAY_LISTENING_LOCAL", map[string]any{
		"wav": base64.StdEncoding.EncodeToString(data), "expiresAt": deadline.UnixMilli(),
	})
}
