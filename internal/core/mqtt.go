// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/ipc"
	"github.com/ClassAegis/classaegis-service/internal/platform"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

// Agent wires config, executor, dedup set, dispatcher and MQTT client.
type Agent struct {
	cfg              *Config
	osName           string
	seen             *executionStore
	client           paho.Client
	dispatcher       *Dispatcher
	heartbeat        *time.Ticker
	heartbeatMu      sync.Mutex
	heartbeatStop    chan struct{}
	receiptMu        sync.Mutex
	receipts         *receiptQueue
	pullMu           sync.Mutex
	pendingSeq       int64
	seqPath          string
	stopOnce         sync.Once
	stopCh           chan struct{}
	credentialsMu    sync.RWMutex
	abMu             sync.RWMutex
	registered       ipc.RegisterRequest
	registeredAt     time.Time
	inventorySource  func() ipc.RegisterRequest
	remoteInventory  bool
	inventoryChanged chan struct{}
	connected        atomic.Bool
	uiStatusChanged  uiChangesSignal
	clientMu         sync.Mutex
	startedAt        time.Time
	campus           *campusAgent
}

func NewAgent(cfg *Config, exec Executor, osName string) (*Agent, error) {
	seen, err := newExecutionStore()
	if err != nil {
		return nil, err
	}

	seqPath := filepath.Join(platform.DataDir(), "pending-seq.json")
	a := &Agent{cfg: cfg, osName: osName, seen: seen, receipts: newReceiptQueue(500), seqPath: seqPath, stopCh: make(chan struct{}), inventoryChanged: make(chan struct{}, 1), startedAt: time.Now()}
	if b, err := os.ReadFile(seqPath); err == nil {
		var n int64
		if json.Unmarshal(b, &n) == nil {
			a.pendingSeq = n
		}
	}
	if ipcExec, ok := exec.(*IPCExecutor); ok {
		a.SetInventorySource(ipcExec.inventory)
		a.remoteInventory = true
	}
	a.campus = &campusAgent{agent: a, exec: exec, root: campus.Root()}
	a.dispatcher = NewDispatcher(a.campus, seen, func() string { return a.credentialsSnapshot().DeviceSecret }, a.publishReceipt)
	return a, nil
}

func (a *Agent) topics() (down, up, hb, lwt string) {
	base := fmt.Sprintf("classaegis/%s/%s", a.cfg.Device.SchoolCode, a.cfg.Device.SN)
	return base + "/cmd/down", base + "/cmd/up", base + "/hb", base + "/lwt"
}

// Run connects and blocks forever (console mode). Stop from another goroutine.
func (a *Agent) Run() error {
	if a.cfg.Agent.LocalOnly {
		log.Printf("[core] local-only mode: local IPC enabled; cloud connection disabled")
		<-a.stopCh
		return nil
	}
	down, _, hb, lwt := a.topics()
	scheme := "tcp"
	if a.cfg.Broker.TLS {
		scheme = "ssl"
	}
	addr := fmt.Sprintf("%s://%s:%d", scheme, a.cfg.Broker.Host, a.cfg.Broker.Port)

	lwtPayload := `{"msgId":null,"status":"OFFLINE","ts":0}`

	opts := paho.NewClientOptions().
		AddBroker(addr).
		SetClientID(a.cfg.Device.SN).
		SetCleanSession(false).
		SetKeepAlive(30*time.Second).
		SetAutoReconnect(true).
		SetConnectTimeout(8*time.Second).
		SetMaxReconnectInterval(30*time.Second).
		SetOrderMatters(false).
		SetWriteTimeout(5*time.Second).
		SetWill(lwt, lwtPayload, 1, false)
	opts.SetCredentialsProvider(func() (string, string) { return a.cfg.Device.SN, a.credentialsSnapshot().MqttToken })
	if a.cfg.Broker.TLS {
		tlsCfg, err := mqttTLSConfig(a.cfg.Broker)
		if err != nil {
			return err
		}
		opts.SetTLSConfig(tlsCfg)
	}

	handle := func(_ paho.Client, m paho.Message) { a.dispatcher.OnCommand(string(m.Payload())) }
	opts.SetDefaultPublishHandler(func(c paho.Client, m paho.Message) {
		if m.Topic() == down {
			handle(c, m)
		}
	})
	var subscription sync.Mutex
	opts.SetOnConnectHandler(func(c paho.Client) {
		subscription.Lock()
		defer subscription.Unlock()
		if a.connected.Load() {
			return
		}
		log.Printf("[agent] connected, subscribing %s", down)
		for c.IsConnectionOpen() {
			select {
			case <-a.stopCh:
				return
			default:
			}
			tok := c.Subscribe(down, 1, handle)
			if tok.WaitTimeout(10*time.Second) && tok.Error() == nil {
				if qos, exists := tok.(*paho.SubscribeToken).Result()[down]; exists && qos <= 1 {
					if !c.IsConnectionOpen() {
						return
					}
					a.setConnected(true)
					a.startHeartbeat(hb)
					break
				}
			}
			log.Printf("[agent] subscription unavailable; retrying")
			select {
			case <-a.stopCh:
				return
			case <-time.After(5 * time.Second):
			}
		}
		if !a.connected.Load() {
			return
		}
		go a.flushReceipts()
		go a.pullPendingCommands()
	})

	opts.SetConnectionLostHandler(func(_ paho.Client, err error) {
		log.Printf("[agent] connection lost: %v", err)
		a.setConnected(false)
		a.stopHeartbeat()
	})

	client := paho.NewClient(opts)
	a.clientMu.Lock()
	a.client = client
	a.clientMu.Unlock()
	for delay := time.Second; ; delay = min(delay*2, 30*time.Second) {
		tok := client.Connect()
		select {
		case <-a.stopCh:
			return nil
		case <-tok.Done():
		}
		if tok.Error() == nil {
			break
		}
		log.Printf("[agent] broker unavailable: %v; retry in %s", tok.Error(), delay)
		select {
		case <-a.stopCh:
			return nil
		case <-time.After(delay):
		}
	}
	log.Printf("[agent] running, broker=%s sn=%s", addr, a.cfg.Device.SN)
	go a.campusLoop()
	if a.cfg.Agent.CredentialRotateURL != "" {
		go a.rotateCredentialsLoop()
	}

	<-a.stopCh
	return nil
}

func (a *Agent) credentialsSnapshot() DeviceCredentials {
	a.credentialsMu.RLock()
	defer a.credentialsMu.RUnlock()
	return DeviceCredentials{DeviceSecret: a.cfg.Device.DeviceSecret, MqttToken: a.cfg.Device.MqttToken}
}

func (a *Agent) rotateCredentialsLoop() {
	hours := a.cfg.Agent.CredentialRotateHours
	if hours <= 0 {
		hours = 720
	}
	ticker := time.NewTicker(time.Duration(hours) * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			rotated, err := a.RotateCredentials(ctx, "")
			cancel()
			if err != nil {
				log.Printf("[core] credential rotation failed: %v", err)
				continue
			}
			creds := DeviceCredentials{DeviceSecret: rotated.DeviceSecret, MqttToken: rotated.MqttToken}
			if err := persistCredentials(creds); err != nil {
				log.Printf("[core] persist rotated credentials failed: %v", err)
				continue
			}
			a.credentialsMu.Lock()
			a.cfg.Device.DeviceSecret, a.cfg.Device.MqttToken = creds.DeviceSecret, creds.MqttToken
			a.credentialsMu.Unlock()
			log.Printf("[core] device credentials rotated; new MQTT token applies on reconnect")
		case <-a.stopCh:
			return
		}
	}
}

func (a *Agent) publishReceipt(jsonStr string) {
	a.receiptMu.Lock()
	defer a.receiptMu.Unlock()
	if !a.connected.Load() || len(a.receipts.items) > 0 {
		if !a.receipts.append(jsonStr) {
			log.Printf("[core] receipt queue full; receipt not persisted")
		}
		return
	}
	if err := a.publishReceiptNow(jsonStr); err != nil {
		log.Printf("[agent] receipt publish failed: %v", err)
		if !a.receipts.append(jsonStr) {
			log.Printf("[core] receipt queue full; receipt not persisted")
		}
	}
}

func (a *Agent) publishReceiptNow(jsonStr string) error {
	_, up, _, _ := a.topics()
	tok := a.client.Publish(up, 1, false, jsonStr)
	if !tok.WaitTimeout(8 * time.Second) {
		return fmt.Errorf("receipt acknowledgement timed out")
	}
	return tok.Error()
}

func (a *Agent) flushReceipts() {
	a.receiptMu.Lock()
	defer a.receiptMu.Unlock()
	for len(a.receipts.items) > 0 {
		if err := a.publishReceiptNow(a.receipts.items[0]); err != nil {
			return
		}
		a.receipts.replace(a.receipts.items[1:])
	}
}

// PublishProgress publishes a non-terminal PROGRESS receipt for a running
// command (used by the all-in-one debug mode; the multi-process mode goes
// through core POST /event instead).
func (a *Agent) PublishProgress(msgId string, result map[string]any) {
	jsonStr, err := BuildReceipt(msgId, "PROGRESS", result, "", "")
	if err != nil {
		log.Printf("[agent] progress marshal failed: %v", err)
		return
	}
	a.publishReceipt(jsonStr)
}

func (a *Agent) startHeartbeat(topic string) {
	a.stopHeartbeat()
	seconds := a.cfg.Agent.HeartbeatSeconds
	if seconds <= 0 {
		seconds = 60
	}
	ticker := time.NewTicker(time.Duration(seconds) * time.Second)
	stop := make(chan struct{})
	a.heartbeatMu.Lock()
	a.heartbeat, a.heartbeatStop = ticker, stop
	a.heartbeatMu.Unlock()
	go func() {
		defer ticker.Stop()
		a.publishHeartbeat(topic)
		for {
			select {
			case <-ticker.C:
				a.publishHeartbeat(topic)
				go a.flushReceipts()
			case <-a.inventoryChanged:
				a.publishHeartbeat(topic)
			case <-stop:
				return
			}
		}
	}()
}

func (a *Agent) publishHeartbeat(topic string) {
	reg, alive := a.inventory()
	metrics := processMetrics(a.startedAt)
	metrics["os"] = a.osName
	metrics["abilityAlive"] = alive
	metrics["unavailable"] = reg.Unavailable
	metrics["health"] = reg.Health
	if idle, ok := interactiveIdleSeconds(); ok {
		metrics["interactiveIdleSeconds"] = idle
	}
	m := map[string]any{
		"msgId":           nil,
		"sn":              a.cfg.Device.SN,
		"protocolVersion": "0.1",
		"agentVersion":    AgentVersion,
		"capabilities":    reg.Capabilities,
		"ability":         map[string]any{"alive": alive, "version": reg.Version},
		"status":          "ONLINE",
		"metrics":         metrics,
		"ts":              NowMillis(),
	}
	payload, err := MarshalCanonical(m)
	if err != nil {
		return
	}
	tok := a.client.Publish(topic, 0, false, payload)
	_ = tok
}

func (a *Agent) stopHeartbeat() {
	a.heartbeatMu.Lock()
	defer a.heartbeatMu.Unlock()
	if a.heartbeatStop != nil {
		close(a.heartbeatStop)
		a.heartbeatStop = nil
	}
	if a.heartbeat != nil {
		a.heartbeat.Stop()
		a.heartbeat = nil
	}
}

func (a *Agent) Stop() {
	a.stopOnce.Do(func() { close(a.stopCh) })
	a.setConnected(false)
	a.stopHeartbeat()
	a.clientMu.Lock()
	defer a.clientMu.Unlock()
	if a.client != nil && a.client.IsConnectionOpen() {
		a.client.Disconnect(1000)
	}
}

func (a *Agent) savePendingSeq() {
	_ = os.MkdirAll(filepath.Dir(a.seqPath), 0o755)
	b, _ := json.Marshal(a.pendingSeq)
	_ = os.WriteFile(a.seqPath, b, 0o600)
}

func mqttTLSConfig(cfg BrokerConfig) (*tls.Config, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read broker.ca_file: %w", err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("broker.ca_file contains no certificates")
		}
	}
	tlsCfg := &tls.Config{RootCAs: pool, ServerName: cfg.ServerName, MinVersion: tls.VersionTLS12}
	if cfg.ClientCertFile != "" {
		cert, err := tls.LoadX509KeyPair(cfg.ClientCertFile, cfg.ClientKeyFile)
		if err != nil {
			return nil, fmt.Errorf("load MQTT client certificate: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	return tlsCfg, nil
}
