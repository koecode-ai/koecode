// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// The folder's short 8.3 name and a junction to it name the same engine:
// the pipe is the folder's final path's.
func TestPipeOfFollowsTheFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a folder with a long name")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	want, err := pipeOf(filepath.Join(dir, "engine.sock"))
	if err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(filepath.Dir(dir), "junction")
	if out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", junction, dir).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v %s", err, out)
	}
	paths := []string{junction}
	long, _ := windows.UTF16PtrFromString(dir)
	short := make([]uint16, windows.MAX_PATH)
	if n, err := windows.GetShortPathName(long, &short[0], uint32(len(short))); err == nil && n > 0 {
		if s := windows.UTF16ToString(short[:n]); s != dir {
			paths = append(paths, s)
		} else {
			t.Log("the volume keeps no 8.3 names: only the junction is checked")
		}
	}
	for _, p := range paths {
		got, err := pipeOf(filepath.Join(p, "engine.sock"))
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("pipeOf(%s) = %s, want %s (the folder's own)", p, got, want)
		}
	}
	missing := filepath.Join(dir, "not yet", "engine.sock")
	if got, err := pipeOf(missing); err != nil || got != PipeName(filepath.Join(dir, "not yet", "engine.sock")) {
		t.Errorf("a folder not made yet: %s, %v", got, err)
	}
}
