// SPDX-License-Identifier: AGPL-3.0-only
// screenserver is the first local remote-desktop component. It exposes a
// loopback-only MJPEG preview for the current interactive Windows session.
// Remote authorization and WebRTC transport are intentionally separate work.
package main

import (
	"flag"
	"log"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/remotedesktop"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:39819", "loopback listen address")
	fps := flag.Int("fps", 5, "capture frames per second")
	width := flag.Int("width", 1280, "output width")
	quality := flag.Int("quality", 55, "JPEG quality")
	maxSeconds := flag.Int("max-seconds", 600, "maximum capture duration")
	flag.Parse()
	if *maxSeconds < 1 || *maxSeconds > 600 {
		log.Fatal("max-seconds must be 1..600")
	}
	if !remotedesktop.ConfirmLocalConsent(*maxSeconds) {
		log.Fatal("local user consent is required")
	}
	s := remotedesktop.NewServer(remotedesktop.Config{Listen: *listen, FPS: *fps, Width: *width, Quality: *quality, MaxDuration: time.Duration(*maxSeconds) * time.Second}, remotedesktop.NewCapturer())
	log.Printf("screenserver listening on http://%s/stream.mjpg", *listen)
	if err := s.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
