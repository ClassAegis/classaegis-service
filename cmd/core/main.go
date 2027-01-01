// SPDX-License-Identifier: AGPL-3.0-only
// core is the core process of ClassAegis agent (课佑管家).
// It is the ONLY component with external network access:
// MQTT to the intranet server, loopback IPC to the ability process and ui.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/core"
	"github.com/ClassAegis/classaegis-service/internal/core/logx"
	"golang.org/x/sys/windows/svc"
)

func main() {
	configPath := flag.String("config", "conf/config.toml", "path to config.toml")
	asService := flag.Bool("service", false, "run under Windows Service Control Manager")
	flag.Parse()
	if *asService {
		if err := os.Chdir(filepath.Dir(filepath.Dir(*configPath))); err != nil {
			log.Fatal(err)
		}
		if err := svc.Run(core.ServiceName, coreService{*configPath}); err != nil {
			log.Fatal(err)
		}
		return
	}
	runCore(*configPath, nil)
}

type coreService struct{ config string }

func (s coreService) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}
	if err := core.ImportServiceCredentials(); err != nil {
		log.Printf("credential migration failed: %v", err)
		return true, 1
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { defer close(done); runCore(s.config, stop) }()
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case <-done:
			return false, 0
		case req := <-requests:
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending, WaitHint: 10000}
				close(stop)
				select {
				case <-done:
				case <-time.After(8 * time.Second):
				}
				return false, 0
			}
		}
	}
}

func runCore(configPath string, stop <-chan struct{}) {

	if err := logx.Setup("core"); err != nil {
		log.Printf("file log disabled: %v", err)
	}

	cfg, err := core.LoadConfig(configPath)
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}
	if err := core.PrepareCredentials(cfg); err != nil {
		log.Fatalf("prepare device credentials failed: %v", err)
	}

	executor := core.NewIPCExecutor(ipcToken(cfg))
	agent, err := core.NewAgent(cfg, executor, "windows")
	if err != nil {
		log.Fatalf("new agent failed: %v", err)
	}
	go func() {
		if err := agent.ServeIPC(ipcToken(cfg)); err != nil {
			log.Fatalf("[core] ipc server stopped: %v", err)
		}
	}()

	if cfg.Agent.VersionURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		version, versionErr := agent.CheckVersion(ctx)
		cancel()
		if errors.Is(versionErr, core.ErrVersionUnsupported) || (versionErr != nil && version != nil) {
			log.Fatalf("agent version negotiation failed: %v", versionErr)
		}
		if versionErr != nil {
			log.Printf("[core] version endpoint unavailable; continuing: %v", versionErr)
		}
		if version != nil && version.Required {
			log.Fatalf("agent upgrade is required: %s", version.UpgradeURL)
		}
	}

	go func() {
		quit := make(chan os.Signal, 1)
		signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
		select {
		case <-quit:
		case <-stop:
		}
		agent.Stop()
	}()

	log.Printf("[core] started, sn=%s school=%s", cfg.Device.SN, cfg.Device.SchoolCode)
	if err := agent.Run(); err != nil {
		log.Fatalf("agent run failed: %v", err)
	}
}

func ipcToken(cfg *core.Config) string {
	if cfg.Agent.IPCToken != "" {
		return cfg.Agent.IPCToken
	}
	return "ocm-" + cfg.Device.MqttToken
}
