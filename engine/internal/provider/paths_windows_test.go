// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import "testing"

// On Windows a path rooted without a drive is on the agent's folder's
// drive, not under the folder, and one with a drive but no root is no
// path the engine can tell: a plan agent may use neither to leave its
// worktree.
func TestAgentPathWindows(t *testing.T) {
	for _, c := range []struct{ dir, path, want string }{
		{`D:\work\proj`, `\Windows\x`, `D:\Windows\x`},
		{`D:\work\proj`, `/`, `D:/`},
		{`D:\work\proj`, `C:x`, ""},
		{"", `\x`, ""},
		{`D:\work\proj`, `\\server\share\x`, `\\server\share\x`},
	} {
		if got := AgentPath(c.dir, c.path); got != c.want {
			t.Errorf("AgentPath(%q, %q) = %q, want %q", c.dir, c.path, got, c.want)
		}
	}
	p := PlanPolicy{Dir: `D:\work\proj`}
	for _, path := range []string{`\work\proj\..\other`, `/Windows/x`, `D:x`} {
		if p.AllowPath(path, true) {
			t.Errorf("AllowPath(%q) = true, outside the worktree", path)
		}
	}
	if !p.AllowPath(`\work\proj\main.go`, true) {
		t.Errorf("AllowPath of the worktree's file by its rooted path = false")
	}
}

// A changed file inside the session's folder is named with /, as git names
// it and as on Unix; one outside by its absolute clean path.
func TestRelPathWindows(t *testing.T) {
	for path, want := range map[string]string{
		`D:\work\proj\src\main.go`: "src/main.go",
		`D:\work\proj/new/out.txt`: "new/out.txt",
		`D:\Work\Proj\x.go`:        "x.go",
		`src\main.go`:              "src/main.go",
		`D:\work\other\x.go`:       `D:\work\other\x.go`,
		`D:\work\projx\x.go`:       `D:\work\projx\x.go`,
		`..\..\x`:                  `D:\x`,
		`a\..\..\x`:                `D:\work\x`,
		`D:\work\proj\..\other/x`:  `D:\work\other\x`,
		`\Windows\x`:               `D:\Windows\x`,
		`C:\Windows\System32\x`:    `C:\Windows\System32\x`,
		`C:x`:                      "",
		`\\server\share\x`:         `\\server\share\x`,
	} {
		if got := RelPath(`D:\work\proj`, path); got != want {
			t.Errorf("RelPath(%q) = %q, want %q", path, got, want)
		}
	}
}
