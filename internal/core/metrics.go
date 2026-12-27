// SPDX-License-Identifier: AGPL-3.0-only
package core

import (
	"runtime"
	"time"
)

func processMetrics(startedAt time.Time) map[string]any {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	return map[string]any{
		"numCPU":          runtime.NumCPU(),
		"goroutines":      runtime.NumGoroutine(),
		"memoryAllocBytes": mem.Alloc,
		"memorySysBytes":   mem.Sys,
		"uptimeSeconds":    int64(time.Since(startedAt).Seconds()),
	}
}
