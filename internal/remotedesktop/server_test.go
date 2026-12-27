// SPDX-License-Identifier: AGPL-3.0-only
package remotedesktop

import (
	"image"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fakeCapturer struct{}

func (fakeCapturer) Capture(int, int) ([]byte, image.Point, error) {
	return []byte("jpeg"), image.Point{X: 320}, nil
}

func TestHandlerRoutes(t *testing.T) {
	s := NewServer(Config{FPS: 1, Width: 320, Quality: 50}, fakeCapturer{})
	r := httptest.NewRequest("GET", "/status", nil)
	w := httptest.NewRecorder()
	s.started = time.Now()
	s.status(w, r)
	if w.Code != 200 {
		t.Fatalf("status code=%d", w.Code)
	}
}

func TestPreviewPageAndStopMethod(t *testing.T) {
	s := NewServer(Config{}, fakeCapturer{})
	page := httptest.NewRecorder()
	s.Handler().ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	if page.Code != http.StatusOK || page.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("preview response: status=%d content-type=%q", page.Code, page.Header().Get("Content-Type"))
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/stop", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /stop status=%d, want 405", w.Code)
	}
}

func TestRejectNonLoopbackListenAddress(t *testing.T) {
	s := NewServer(Config{Listen: "0.0.0.0:39819"}, fakeCapturer{})
	if err := s.ListenAndServe(); err == nil {
		t.Fatal("expected non-loopback bind to be rejected")
	}
}
