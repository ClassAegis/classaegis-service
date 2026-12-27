package platform

import (
	"path/filepath"
	"testing"
)

func TestDataDirUsesClassAegis(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ProgramData", base)
	if got := DataDir(); got != filepath.Join(base, "ClassAegis") {
		t.Fatalf("new installation uses %q", got)
	}
}
