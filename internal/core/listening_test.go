// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
)

func TestListeningFetchChecksDeviceTokenAndDigest(t *testing.T) {
	asset, message := campus.ID(), campus.ID()
	data := []byte("audio test fixture")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer device-only-token" ||
			r.URL.Path != "/PC-1/listening-audio/"+asset || r.URL.Query().Get("messageId") != message {
			t.Error("unexpected request")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()
	calls := 0
	a := campusTestAgent(t, server.URL, ExecutorFunc(func(id, kind string, payload map[string]any) (bool, string, string, map[string]any) {
		calls++
		if id != message || kind != "PLAY_LISTENING_LOCAL" || str(payload, "wav") == "" {
			t.Error("unexpected playback request")
		}
		return true, "", "", nil
	}))
	payload := map[string]any{"assetId": asset, "sha256": "wrong", "expiresAt": time.Now().Add(time.Minute).UnixMilli()}
	if ok, _, _, _ := a.campus.Execute(message, "PLAY_LISTENING", payload); ok || calls != 0 {
		t.Fatal("unverified audio reached playback")
	}
	payload["sha256"] = fmt.Sprintf("%x", sha256.Sum256(data))
	if ok, _, detail, _ := a.campus.Execute(message, "PLAY_LISTENING", payload); !ok || calls != 1 {
		t.Fatalf("verified audio did not reach playback: %s", detail)
	}
}
