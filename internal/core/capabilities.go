// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"github.com/ClassAegis/classaegis-service/internal/ipc"
	"slices"
	"time"
)

// SetInventorySource connects the in-process host before Run.
func (a *Agent) SetInventorySource(source func() ipc.RegisterRequest) {
	a.inventorySource = source
}

func (a *Agent) registerAbility(reg ipc.RegisterRequest) {
	a.abMu.Lock()
	changed := time.Since(a.registeredAt) >= 90*time.Second || !slices.Equal(reg.Capabilities, a.registered.Capabilities) || reg.Version != a.registered.Version
	a.registered = reg
	a.registeredAt = time.Now()
	a.abMu.Unlock()
	if changed && a.connected.Load() {
		select {
		case a.inventoryChanged <- struct{}{}:
		default:
		}
	}
}

func (a *Agent) inventory() (ipc.RegisterRequest, bool) {
	var reg ipc.RegisterRequest
	if a.inventorySource != nil {
		reg = a.inventorySource()
	} else {
		a.abMu.RLock()
		if time.Since(a.registeredAt) < 90*time.Second {
			reg = a.registered
		}
		a.abMu.RUnlock()
	}
	alive := reg.Capabilities != nil
	campus := a.cfg.Agent.CampusURL != "" && !a.cfg.Agent.LocalOnly
	commands := make([]string, 0, len(reg.Capabilities)+3)
	for _, command := range reg.Capabilities {
		switch command {
		case "CONFIGURATION_APPLY", "CONFIGURATION_STATUS", "":
			continue
		case "PLAY_LISTENING_LOCAL":
			if !campus {
				continue
			}
			command = "PLAY_LISTENING"
		}
		commands = append(commands, command)
	}
	if campus {
		commands = append(commands, "CACHE_RESOURCE", "DIAGNOSTICS_COLLECT")
		if slices.Contains(commands, "SEND_MESSAGE") {
			commands = append(commands, "NOTIFICATION_EVENTS")
		}
	}
	slices.Sort(commands)
	reg.Capabilities = slices.Compact(commands)
	return reg, alive
}
