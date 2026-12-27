// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type pendingCommand struct {
	Seq     int64           `json:"seq"`
	Command json.RawMessage `json:"command"`
}

type pendingResponse struct {
	Commands     []pendingCommand `json:"commands"`
	NextSeq      int64            `json:"nextSeq"`
	PendingCount int              `json:"pendingCount"`
}

// pullPendingCommands drains the SP offline queue after MQTT reconnect.
// The endpoint is optional and intentionally configured by URL so the server
// implementation can be added later without changing the device protocol.
func (a *Agent) pullPendingCommands() {
	if a.cfg.Agent.PendingCommandsURL == "" {
		return
	}
	a.pullMu.Lock()
	defer a.pullMu.Unlock()
	after := a.pendingSeq
	for i := 0; i < 100; i++ {
		endpoint, err := url.Parse(strings.ReplaceAll(a.cfg.Agent.PendingCommandsURL, "{sn}", url.PathEscape(a.cfg.Device.SN)))
		if err != nil {
			log.Printf("[core] pending command URL invalid: %v", err)
			return
		}
		q := endpoint.Query()
		q.Set("afterSeq", strconv.FormatInt(after, 10))
		q.Set("limit", "100")
		endpoint.RawQuery = q.Encode()
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint.String(), nil)
		if err != nil {
			log.Printf("[core] pending request failed: %v", err)
			return
		}
		req.Header.Set("Authorization", "Bearer "+a.credentialsSnapshot().MqttToken)
		resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
		if err != nil {
			log.Printf("[core] pending pull failed: %v", err)
			return
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			log.Printf("[core] pending pull returned HTTP %d: %v", resp.StatusCode, readErr)
			return
		}
		var out pendingResponse
		if err := json.Unmarshal(body, &out); err != nil {
			log.Printf("[core] pending response invalid: %v", err)
			return
		}
		if len(out.Commands) == 0 {
			return
		}
		lastSeq := after
		for _, item := range out.Commands {
			if len(item.Command) == 0 || item.Seq <= lastSeq {
				log.Printf("[core] invalid offline command sequence/payload at seq %d", item.Seq)
				return
			}
			lastSeq = item.Seq
		}
		for _, item := range out.Commands {
			a.dispatcher.OnCommand(string(item.Command))
			after = item.Seq
		}
		a.pendingSeq = after
		a.savePendingSeq()
		if len(out.Commands) < 100 {
			return
		}
	}
}
