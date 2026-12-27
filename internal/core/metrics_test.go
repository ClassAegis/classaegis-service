// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"testing"
	"time"
)

func TestProcessMetrics(t *testing.T) {
	m := processMetrics(time.Now().Add(-time.Second))
	for _, key := range []string{"numCPU", "goroutines", "memoryAllocBytes", "uptimeSeconds"} {
		if _, ok := m[key]; !ok { t.Fatalf("missing metric %s", key) }
	}
}
