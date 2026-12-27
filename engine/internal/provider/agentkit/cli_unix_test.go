// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package agentkit

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A CLI found in its installer's folder is not kept: the one that appears on
// the PATH later is used, and kept.
func TestCLIInTheInstallersFolderGivesWay(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Join(home, "tools")+":/usr/bin:/bin")
	t.Setenv("ENV", "")
	put := func(dir string) string {
		t.Helper()
		exe := filepath.Join(home, dir, "codex")
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return exe
	}
	cli := &CLI{Name: "codex", Shell: "/bin/sh", NotFound: errors.New("not found")}
	want := func(exe string) {
		t.Helper()
		if got, err := cli.Path(t.Context()); err != nil || got != exe {
			t.Fatalf("Path = %q (%v), want %q", got, err, exe)
		}
	}
	installed := put(".local/bin")
	want(installed)
	onPath := put("tools")
	want(onPath)
	if err := os.Remove(onPath); err != nil {
		t.Fatal(err)
	}
	want(onPath)
}
