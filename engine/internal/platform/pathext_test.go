// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

func TestHasExecutableExt(t *testing.T) {
	for _, c := range []struct {
		name, pathExt string
		want          bool
	}{
		{`C:\bin\claude.exe`, "", true},
		{`C:\bin\claude.EXE`, ".COM;.EXE", true},
		{`C:\bin\codex.cmd`, "", true},
		{`C:\bin\codex.ps1`, "", false},
		{`C:\bin\codex.ps1`, ".COM;.EXE;.PS1", true},
		{`C:\bin\claude`, "", false},
		{`C:\bin\tool.exe`, ".COM; .Exe ;", true},
		{`C:\bin.d\tool`, "", false},
	} {
		if got := HasExecutableExt(c.name, c.pathExt); got != c.want {
			t.Errorf("HasExecutableExt(%q, %q) = %v, want %v", c.name, c.pathExt, got, c.want)
		}
	}
}
