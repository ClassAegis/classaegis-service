// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package notification

import (
	"testing"
)

func TestWidgetPipeScopeSeparatesUserSessionAndInstall(t *testing.T) {
	const (
		install = `C:\课佑 QA\bin\widget\ClassAegisWidget.exe`
		user    = "S-1-5-21-100-200-300-1001"
		session = 3
	)
	base := widgetPipeName(install, user, session)
	if got := widgetPipeName(`c:\课佑 qa\BIN\Widget\ClassAegisWidget.exe`, user, session); got != base {
		t.Fatalf("ASCII path casing changed pipe: %q, want %q", got, base)
	}
	cases := map[string]string{
		"separate session": widgetPipeName(install, user, session+1),
		"separate user":    widgetPipeName(install, "S-1-5-21-100-200-300-1002", session),
		"separate install": widgetPipeName(`C:\课佑 Lab\bin\widget\ClassAegisWidget.exe`, user, session),
	}
	seen := map[string]bool{base: true}
	for name, pipe := range cases {
		if seen[pipe] {
			t.Errorf("%s unexpectedly shares pipe scope %q", name, pipe)
		}
		seen[pipe] = true
	}
}
