// SPDX-License-Identifier: AGPL-3.0-only
package legacyinstall

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSyntheticCredentialHandoff(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	defer func() { serviceCredentialDir = "" }()
	c := DeviceCredentials{"lab", "lab-token"}
	old := credentialStorePath()
	if err := persistCredentials(c); err != nil {
		t.Fatal(err)
	}
	if err := StageLegacyCredentials(func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := ImportServiceCredentials(); err != nil {
		t.Fatal(err)
	}
	if got, err := readCredentials(); got != c || err != nil || old == credentialStorePath() {
		t.Fatal("migration failed")
	}
	if _, err := os.Stat(filepath.Join(serviceCredentialDir, "handoff.bin")); !os.IsNotExist(err) {
		t.Fatal("handoff retained")
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
}
