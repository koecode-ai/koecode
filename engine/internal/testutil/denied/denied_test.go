// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package denied_test

import (
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil/denied"
)

// TestWrites: the folder takes no new file and gives none of its own up,
// a file of its own is still written in place, and it is all the test's
// again at its end (the temporary folder goes).
func TestWrites(t *testing.T) {
	dir := t.TempDir()
	kept := filepath.Join(dir, "kept")
	if err := os.WriteFile(kept, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A private file (the engine's rule): on Windows a DACL of its own,
	// which inherits nothing from the folder.
	if err := platform.Secure(kept); err != nil {
		t.Fatal(err)
	}
	t.Run("denied", func(t *testing.T) {
		denied.Writes(t, dir)
		if err := os.WriteFile(filepath.Join(dir, "new"), nil, 0o600); err == nil {
			t.Error("a new file was made")
		}
		if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err == nil {
			t.Error("a new folder was made")
		}
		if err := os.Remove(kept); err == nil {
			t.Fatal("a file was removed")
		}
		if err := os.Rename(kept, filepath.Join(dir, "moved")); err == nil {
			t.Error("a file was renamed")
		}
		if err := os.WriteFile(kept, []byte("b"), 0o600); err != nil {
			t.Errorf("writing a file in place: %v", err)
		}
	})
	if err := os.WriteFile(filepath.Join(dir, "new"), nil, 0o600); err != nil {
		t.Errorf("after the test: %v", err)
	}
	undo := denied.Writes(t, dir)
	undo()
	if err := os.Remove(kept); err != nil {
		t.Errorf("after undo: %v", err)
	}
}

// TestReads: neither the file nor the folder can be read, and both can
// once the test ends.
func TestReads(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Run("denied", func(t *testing.T) {
		denied.Reads(t, file)
		denied.Reads(t, sub)
		if _, err := os.ReadFile(file); err == nil {
			t.Error("the file was read")
		}
		if _, err := os.ReadDir(sub); err == nil {
			t.Error("the folder was read")
		}
	})
	if _, err := os.ReadFile(file); err != nil {
		t.Errorf("after the test: %v", err)
	}
	if _, err := os.ReadDir(sub); err != nil {
		t.Errorf("after the test: %v", err)
	}
}
