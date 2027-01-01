// SPDX-License-Identifier: AGPL-3.0-only
package legacyinstall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadLocalConfigWithoutCampusCredentials(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	path := filepath.Join(t.TempDir(), "config.toml")
	text := "[device]\nschool_code='local'\nsn='local-test'\n[agent]\nlocal_only=true\nipc_token='" + strings.Repeat("a", 64) + "'\n"
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err != nil {
		t.Fatal(err)
	}
	for _, replacement := range []string{strings.Replace(text, "local_only=true", "local_only=false", 1), strings.Replace(text, strings.Repeat("a", 64), "short", 1)} {
		if err := os.WriteFile(path, []byte(replacement), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil {
			t.Fatal("invalid local token / missing cloud credentials accepted")
		}
	}
}
