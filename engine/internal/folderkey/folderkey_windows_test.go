// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package folderkey

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestResolvedSpelling: on Windows a folder given in another case is named
// as it is on disk, drive letter in capitals, so the folder an agent is
// started in and its key in the agent's files are one spelling, however
// the user typed it: Claude Code keys a folder by the spelling it was
// started in (measured on CLI 2.1.346).
func TestResolvedSpelling(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(real, "Orbit Docs")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Resolved(strings.ToLower(dir)); got != dir {
		t.Errorf("Resolved(lower case) = %q, want %q", got, dir)
	}
	if got, want := ClaudeProject(strings.ToLower(dir)), filepath.ToSlash(dir); got != want || !strings.HasPrefix(got, strings.ToUpper(got[:2])) {
		t.Errorf("ClaudeProject(lower case) = %q, want %q", got, want)
	}
}
