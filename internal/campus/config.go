// SPDX-License-Identifier: AGPL-3.0-only
package campus

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"time"
	_ "time/tzdata"
)

type Audio struct {
	Volume *int  `json:"volume,omitempty"`
	Muted  *bool `json:"muted,omitempty"`
}
type Window struct {
	Start string `json:"start"`
	End   string `json:"end"`
}
type NotificationPolicy struct {
	DefaultMode string   `json:"defaultMode,omitempty"`
	TTLSeconds  int      `json:"ttlSeconds,omitempty"`
	TimeZone    string   `json:"timeZone,omitempty"`
	QuietHours  []Window `json:"quietHours,omitempty"`
}
type Configuration struct {
	Audio         *Audio              `json:"audio,omitempty"`
	Notifications *NotificationPolicy `json:"notifications,omitempty"`
}
type ConfigurationState struct {
	Revision int64         `json:"revision"`
	Desired  Configuration `json:"desired"`
}

func ParseConfiguration(value any) (Configuration, error) {
	var config Configuration
	data, err := json.Marshal(value)
	if err != nil {
		return config, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&config); err != nil {
		return config, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return config, fmt.Errorf("invalid configuration")
	}
	if config.Audio != nil && config.Audio.Volume != nil && (*config.Audio.Volume < 0 || *config.Audio.Volume > 100) {
		return config, fmt.Errorf("volume must be 0..100")
	}
	if n := config.Notifications; n != nil {
		switch n.DefaultMode {
		case "", "toast", "normal", "marquee", "typewriter", "blink", "fullscreen":
		default:
			return config, fmt.Errorf("invalid notification mode")
		}
		if n.TTLSeconds < 0 || n.TTLSeconds > 300 {
			return config, fmt.Errorf("invalid notification ttl")
		}
		if _, err = n.location(); err != nil {
			return config, err
		}
		if len(n.QuietHours) > 12 {
			return config, fmt.Errorf("too many quiet hours")
		}
		for _, window := range n.QuietHours {
			start, e1 := time.Parse("15:04", window.Start)
			end, e2 := time.Parse("15:04", window.End)
			if e1 != nil || e2 != nil || start == end || len(window.Start) != 5 || len(window.End) != 5 {
				return config, fmt.Errorf("invalid quiet hours")
			}
		}
	}
	return config, nil
}
func (n *NotificationPolicy) location() (*time.Location, error) {
	zone := n.TimeZone
	if zone == "" {
		zone = "Asia/Shanghai"
	}
	return time.LoadLocation(zone)
}
func (n *NotificationPolicy) Quiet(now time.Time) bool {
	if n == nil {
		return false
	}
	location, err := n.location()
	if err != nil {
		return true
	}
	hhmm := now.In(location).Format("15:04")
	for _, window := range n.QuietHours {
		if window.Start < window.End {
			if hhmm >= window.Start && hhmm < window.End {
				return true
			}
		} else if hhmm >= window.Start || hhmm < window.End {
			return true
		}
	}
	return false
}
