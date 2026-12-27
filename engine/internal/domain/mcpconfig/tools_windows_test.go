// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"slices"
	"testing"
)

// A stdio server's definition that sets PATH replaces the engine's Path:
// Windows compares the names ignoring case, and two of them would leave
// the server one of them, not the definition's for sure. A key that is
// empty sets nothing.
func TestServerEnvReplacesPathAsWindowsNamesIt(t *testing.T) {
	got := withEnv([]string{`Path=C:\engine`, "Other=1"}, map[string]string{"PATH": `C:\definition`, "": "x"})
	if want := []string{"Other=1", `PATH=C:\definition`}; !slices.Equal(got, want) {
		t.Fatalf("env %q, want %q", got, want)
	}
}
