// SPDX-License-Identifier: AGPL-3.0-only
package wol

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// ParseMAC accepts AA:BB:CC:DD:EE:FF / AA-BB-CC-DD-EE-FF / AABB.CCDD.EEFF.
func parseMAC(s string) (net.HardwareAddr, error) {
	s = strings.TrimSpace(s)
	sep := ""
	switch {
	case strings.Contains(s, ":"):
		sep = ":"
	case strings.Contains(s, "-"):
		sep = "-"
	}
	if sep != "" {
		parts := strings.Split(s, sep)
		if len(parts) != 6 {
			return nil, fmt.Errorf("bad mac: %s", s)
		}
		var out [6]byte
		for i, p := range parts {
			v, err := strconv.ParseUint(p, 16, 8)
			if err != nil {
				return nil, fmt.Errorf("bad mac octet %q: %w", p, err)
			}
			out[i] = byte(v)
		}
		return net.HardwareAddr(out[:]), nil
	}
	// dotted quad of 4 hex groups or 12 hex chars
	clean := strings.ReplaceAll(s, ".", "")
	clean = strings.ReplaceAll(clean, ":", "")
	clean = strings.ReplaceAll(clean, "-", "")
	if len(clean) != 12 {
		return nil, fmt.Errorf("bad mac: %s", s)
	}
	var out [6]byte
	for i := 0; i < 6; i++ {
		v, err := strconv.ParseUint(clean[2*i:2*i+2], 16, 8)
		if err != nil {
			return nil, fmt.Errorf("bad mac: %s", s)
		}
		out[i] = byte(v)
	}
	return net.HardwareAddr(out[:]), nil
}
