// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// A new session of an agent the user saved no default for takes its Auto,
// else bypassPermissions, else default.
func TestNewSessionMode(t *testing.T) {
	d, a, p, b := koewire.PermissionModeDefault, PermissionModeAuto, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions
	for _, c := range []struct {
		modes []koewire.PermissionMode
		want  koewire.PermissionMode
	}{
		{AllPermissionModes(), a},
		{[]koewire.PermissionMode{d, p, a, b}, a},
		{[]koewire.PermissionMode{d, p, b}, b},
		{[]koewire.PermissionMode{d, a}, a},
		{[]koewire.PermissionMode{d}, d},
		{nil, d},
	} {
		if got := NewSessionMode(c.modes); got != c.want {
			t.Errorf("NewSessionMode(%v) = %s, want %s", c.modes, got, c.want)
		}
	}
}
