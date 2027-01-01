// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package ability

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ClassAegis/classaegis-service/internal/campus"
	"github.com/ClassAegis/classaegis-service/internal/notification"
)

// Build with go test -c. Run only from an isolated bin directory alongside
// widget/ClassAegisWidget.exe, with an explicit isolated campus data directory.
func TestWidgetLiveCommand(t *testing.T) {
	if os.Getenv("CLASSAEGIS_WIDGET_LIVE") != "1" {
		t.Skip("interactive Widget smoke test")
	}
	root := os.Getenv("CLASSAEGIS_WIDGET_TEST_DATA")
	if root == "" {
		t.Fatal("isolated campus data directory is required")
	}
	var command struct {
		ID      string
		Type    string
		Payload map[string]any
		Watch   string
	}
	if err := json.Unmarshal([]byte(os.Getenv("CLASSAEGIS_WIDGET_TEST_COMMAND")), &command); err != nil {
		t.Fatal(err)
	}
	d := NewDesktopWithBackend(nil, "", notification.NewBackend()).(*desktopAbility)
	d.campusRoot = root
	if !d.messages.UsesWidget() {
		t.Fatal("isolated self-contained Widget deployment was not detected")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.runWidgetObserver(ctx)
	ok, code, message, result := d.Handle(command.ID, command.Type, command.Payload, nil)
	receipt, err := json.Marshal(map[string]any{"ok": ok, "code": code, "message": message, "result": result})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("CLASSAEGIS_RECEIPT=%s\n", receipt)
	if command.Watch != "" && ok {
		until := time.Now().Add(15 * time.Second)
		for time.Now().Before(until) {
			files, err := campus.Pending(filepath.Join(root, "events"), 100)
			if err != nil {
				t.Fatal(err)
			}
			var states []string
			for _, file := range files {
				var event campus.Event
				if err := json.Unmarshal(file.Data, &event); err != nil {
					t.Fatal(err)
				}
				if event.MsgID == command.ID {
					states = append(states, event.State)
				}
			}
			if strings.Join(states, ",") == command.Watch {
				fmt.Printf("CLASSAEGIS_EVENTS=%s\n", command.Watch)
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatalf("message %s did not record %s", command.ID, command.Watch)
	}
}
