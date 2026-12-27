// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package selfcmd

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// The folder first on the agent's PATH holds the engine's binary alone:
// a binary beside other programs gets a folder of its own with a link to
// it (or a copy), renewed when the binary changes, and whatever else
// lands in it is removed.
func TestSoloDir(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "koecode.exe")
	write := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(self, "engine v1")
	if !holdsOnly(dir, "koecode.exe") {
		t.Fatal("a folder with the binary alone is not taken as it is")
	}
	write(filepath.Join(dir, "koe-conn-bridge.exe"), "the app's bridge")
	write(filepath.Join(dir, "sherpa-onnx.dll"), "a library")
	if holdsOnly(dir, "koecode.exe") {
		t.Fatal("a folder with other programs is taken")
	}
	solo := filepath.Join(dir, soloDirName)
	check := func(want string) {
		t.Helper()
		if err := soloDir(solo, self, "koecode.exe"); err != nil {
			t.Fatal(err)
		}
		if !holdsOnly(solo, "koecode.exe") {
			t.Fatalf("%s holds more than the binary", solo)
		}
		if data, err := os.ReadFile(filepath.Join(solo, "koecode.exe")); err != nil || string(data) != want {
			t.Fatalf("the binary there: %q, %v; want %q", data, err, want)
		}
	}
	check("engine v1")
	write(filepath.Join(solo, "stray.dll"), "dropped here")
	check("engine v1")
	// An update writes a new file over the binary (beside it, and renamed).
	next := filepath.Join(dir, "koecode.exe.new")
	write(next, "engine v2")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(next, later, later); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, self); err != nil {
		t.Fatal(err)
	}
	check("engine v2")
}

// Two processes of the engine may renew the folder at once (the engine and
// a `koecode` command, each with its own lock): neither fails, and the
// folder ends with the binary alone.
func TestSoloDirAtOnce(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "koecode.exe")
	if err := os.WriteFile(self, []byte("engine"), 0o700); err != nil {
		t.Fatal(err)
	}
	solo := filepath.Join(dir, soloDirName)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() { errs[i] = soloDir(solo, self, "koecode.exe") })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("call %d: %v", i, err)
		}
	}
	if err := soloDir(solo, self, "koecode.exe"); err != nil || !holdsOnly(solo, "koecode.exe") || !sameBinary(filepath.Join(solo, "koecode.exe"), self) {
		t.Errorf("after: %v; it holds the binary alone: %v", err, holdsOnly(solo, "koecode.exe"))
	}
}
