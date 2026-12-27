// SPDX-License-Identifier: AGPL-3.0-only
package remotedesktop

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type Config struct {
	Listen      string
	FPS         int
	Width       int
	Quality     int
	MaxDuration time.Duration
}

type Server struct {
	cfg     Config
	capture Capturer
	mu      sync.RWMutex
	latest  []byte
	seq     uint64
	frames  uint64
	started time.Time
	stop    context.CancelFunc
	done    chan struct{}
	running atomic.Bool
}

func NewServer(cfg Config, capture Capturer) *Server {
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:39819"
	}
	if cfg.FPS <= 0 {
		cfg.FPS = 5
	}
	if cfg.FPS > 15 {
		cfg.FPS = 15
	}
	if cfg.Width <= 0 {
		cfg.Width = 1280
	}
	if cfg.Width < 320 {
		cfg.Width = 320
	}
	if cfg.Width > 1920 {
		cfg.Width = 1920
	}
	if cfg.Quality <= 0 {
		cfg.Quality = 55
	}
	if cfg.Quality < 20 {
		cfg.Quality = 20
	}
	if cfg.Quality > 90 {
		cfg.Quality = 90
	}
	if cfg.MaxDuration <= 0 || cfg.MaxDuration > 10*time.Minute {
		cfg.MaxDuration = 10 * time.Minute
	}
	return &Server{cfg: cfg, capture: capture}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.preview)
	mux.HandleFunc("/status", s.status)
	mux.HandleFunc("/stream.mjpg", s.stream)
	mux.HandleFunc("/stop", s.stopHandler)
	return mux
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>ClassAegis 本地桌面预览</title><style>body{margin:0;background:#151718;color:#e9eeee;font:14px system-ui}header{height:52px;display:flex;align-items:center;justify-content:space-between;padding:0 18px;border-bottom:1px solid #363a3b}main{padding:16px;max-width:1200px;margin:auto}.bar{display:flex;gap:14px;align-items:center;color:#b7c0c0}button{background:#ba3b32;color:#fff;border:0;padding:9px 14px;border-radius:4px;cursor:pointer}img{display:block;width:100%;height:calc(100vh - 125px);object-fit:contain;background:#090a0a;margin-top:12px}</style></head><body><header><strong>ClassAegis · 本地桌面预览</strong><button id="stop">停止采集</button></header><main><div class="bar"><span id="state">正在连接采集服务…</span><span>仅本机可访问</span></div><img src="/stream.mjpg" alt="当前桌面画面"></main><script>const state=document.querySelector('#state');async function poll(){try{const r=await fetch('/status',{cache:'no-store'});const s=await r.json();state.textContent=s.active?('采集中 · '+s.frames+' 帧 · 最长 '+s.maxDurationSeconds+' 秒'):'采集已停止'}catch{state.textContent='采集服务已停止'}}setInterval(poll,1000);poll();document.querySelector('#stop').onclick=async()=>{await fetch('/stop',{method:'POST'});poll()}</script></body></html>`))
}

func (s *Server) ListenAndServe() error {
	host, _, err := net.SplitHostPort(s.cfg.Listen)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("screenserver must listen on a loopback IP")
	}
	ln, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	s.started = time.Now()
	s.done = make(chan struct{})
	s.running.Store(true)
	go s.captureLoop(ctx)
	server := &http.Server{Handler: s.Handler()}
	errCh := make(chan error, 1)
	go func() { errCh <- server.Serve(ln) }()
	timer := time.NewTimer(s.cfg.MaxDuration)
	defer timer.Stop()
	select {
	case err = <-errCh:
	case <-ctx.Done():
		err = nil
	case <-timer.C:
		err = nil
	}
	s.running.Store(false)
	cancel()
	_ = server.Shutdown(context.Background())
	close(s.done)
	return err
}

func (s *Server) captureLoop(ctx context.Context) {
	t := time.NewTicker(time.Second / time.Duration(s.cfg.FPS))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			frame, _, err := s.capture.Capture(s.cfg.Width, s.cfg.Quality)
			if err != nil {
				continue
			}
			s.mu.Lock()
			s.latest = frame
			s.mu.Unlock()
			atomic.AddUint64(&s.seq, 1)
			atomic.AddUint64(&s.frames, 1)
		}
	}
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	hasFrame := len(s.latest) > 0
	s.mu.RUnlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"active": s.running.Load(), "listen": s.cfg.Listen, "fps": s.cfg.FPS, "width": s.cfg.Width, "quality": s.cfg.Quality, "maxDurationSeconds": int(s.cfg.MaxDuration.Seconds()), "frames": atomic.LoadUint64(&s.frames), "sequence": atomic.LoadUint64(&s.seq), "hasFrame": hasFrame, "startedAt": s.started.UTC().Format(time.RFC3339)})
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store")
	flush, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "stream unsupported", 500)
		return
	}
	last := uint64(0)
	for {
		select {
		case <-r.Context().Done():
			return
		default:
		}
		seq := atomic.LoadUint64(&s.seq)
		if seq == last {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		s.mu.RLock()
		frame := append([]byte(nil), s.latest...)
		s.mu.RUnlock()
		if len(frame) == 0 {
			continue
		}
		fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %s\r\n\r\n", strconv.Itoa(len(frame)))
		_, _ = w.Write(frame)
		_, _ = w.Write([]byte("\r\n"))
		flush.Flush()
		last = seq
	}
}

func (s *Server) stopHandler(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if s.stop != nil {
		s.stop()
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"stopped": true})
}
