// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Koe's memory is read only from a regular file of its own, and at most
// MaxKoeMemory of it: a link (to a key, say) is refused.
func TestReadKoeMemory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.md")
	big := bytes.Repeat([]byte("a"), MaxKoeMemory+10)
	if err := os.WriteFile(path, big, 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := readKoeMemory(path); err != nil || len(data) != MaxKoeMemory {
		t.Fatalf("regular file: %d bytes, %v", len(data), err)
	}
	secret := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(secret, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "linked.md")
	if err := os.Symlink(secret, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if data, err := readKoeMemory(link); !errors.Is(err, errKoeMemoryNotFile) || len(data) != 0 {
		t.Fatalf("link: %q, %v", data, err)
	}
	if _, err := readKoeMemory(dir); !errors.Is(err, errKoeMemoryNotFile) {
		t.Fatalf("folder: %v", err)
	}
	if _, err := readKoeMemory(filepath.Join(dir, "missing.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
}
