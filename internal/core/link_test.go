// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"encoding/json"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/ability"
	"github.com/ClassAegis/classaegis-service/internal/notification"
	"github.com/eclipse/paho.mqtt.golang/packets"
)

type testDisplay struct{}

func (testDisplay) Start(notification.Spec, func(string)) (func() error, error) {
	return func() error { return nil }, nil
}

// Exercise the MQTT client and the actual desktop notification handler
// without a foreground WebView or a physical classroom display.
func TestReconnectAndBackgroundNotification(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(err)
	defer listener.Close()
	must(listener.SetDeadline(time.Now().Add(15 * time.Second)))
	cfg := &Config{Broker: BrokerConfig{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}, Device: DeviceConfig{SchoolCode: "school", SN: "class", DeviceSecret: "test-key", MqttToken: "test-token"}}
	host := ability.NewHost("", nil)
	must(host.Register(ability.NewDesktopWithBackend(nil, "", testDisplay{})))
	agent, err := NewAgent(cfg, ExecutorFunc(host.ExecuteCommand), "windows")
	must(err)
	agent.SetInventorySource(host.Inventory)
	done := make(chan error, 1)
	go func() { done <- agent.Run() }()
	defer func() { agent.Stop(); must(<-done) }()
	first, err := listener.Accept()
	must(err)
	first.Close()
	// Paho retries the legacy protocol before returning a failed Connect token.
	fallback, err := listener.Accept()
	must(err)
	fallback.Close()
	down, up, hb, _ := agent.topics()
	for round := 0; round < 2; round++ {
		conn, err := listener.Accept()
		must(err)
		defer conn.Close()
		must(conn.SetDeadline(time.Now().Add(8 * time.Second)))
		read := func() packets.ControlPacket { t.Helper(); p, err := packets.ReadPacket(conn); must(err); return p }
		if _, ok := read().(*packets.ConnectPacket); !ok {
			t.Fatal("missing CONNECT")
		}
		must(packets.NewControlPacket(packets.Connack).Write(conn))
		sub := read().(*packets.SubscribePacket)
		if !slices.Contains(sub.Topics, down) {
			t.Fatal(sub.Topics)
		}
		ack := packets.NewControlPacket(packets.Suback).(*packets.SubackPacket)
		ack.MessageID = sub.MessageID
		ack.ReturnCodes = []byte{1}
		must(ack.Write(conn))
		heartbeat := read().(*packets.PublishPacket)
		var state struct{ Capabilities []string }
		must(json.Unmarshal(heartbeat.Payload, &state))
		if heartbeat.TopicName != hb || !slices.Contains(state.Capabilities, "SEND_MESSAGE") {
			t.Fatal(state)
		}
		if round == 0 {
			conn.Close()
			continue
		}
		msg := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
		msg.TopicName = down
		ts := NowMillis()
		payload := map[string]any{"_execution": map[string]any{"taskId": "link-task", "deviceId": "link-pc"}, "body": "测试通知", "mode": "normal"}
		canonical, err := CanonicalForCommand("test-message", "SEND_MESSAGE", mustJSON(payload), ts)
		must(err)
		msg.Payload = []byte(mustJSON(map[string]any{"msgId": "test-message", "type": "SEND_MESSAGE", "payload": payload, "ts": ts, "sig": Sign(cfg.Device.DeviceSecret, canonical)}))
		must(msg.Write(conn))
		for _, expected := range []string{"EXECUTING", "SUCCESS"} {
			p := read().(*packets.PublishPacket)
			receipt, err := ParseLoose(string(p.Payload))
			must(err)
			if p.TopicName != up || receipt["status"] != expected || receipt["msgId"] != "test-message" {
				t.Fatal(receipt)
			}
			if expected == "SUCCESS" && receipt["result"].(map[string]any)["delivery"] != "displayed" {
				t.Fatal(receipt)
			}
			ack := packets.NewControlPacket(packets.Puback).(*packets.PubackPacket)
			ack.MessageID = p.MessageID
			must(ack.Write(conn))
		}
		agent.receiptMu.Lock()
		queued := len(agent.receipts.items)
		agent.receiptMu.Unlock()
		if queued != 0 {
			t.Fatal("acknowledged receipt still pending")
		}
		agent.Stop()
	}
}
