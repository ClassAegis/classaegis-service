// SPDX-License-Identifier: AGPL-3.0-only
package platform

import (
	"os"
	"path/filepath"
)

func DataDir() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = "."
	}
	return filepath.Join(base, "ClassAegis")
}
