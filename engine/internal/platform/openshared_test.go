// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// A file open with OpenShared can be deleted, and a new one written at its
// path: the handle goes on reading the file it opened. (A rename over it,
// MoveFileEx with MOVEFILE_REPLACE_EXISTING, is still refused on Windows
// while it is open, whatever it shares: measured on Windows 11.)
func TestOpenSharedLetsDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := OpenShared(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.Remove(path); err != nil {
		t.Fatalf("delete the open file: %v", err)
	}
	if err := os.WriteFile(path, []byte("new\n"), 0o600); err != nil {
		t.Fatalf("a new file at its path: %v", err)
	}
	if data, err := io.ReadAll(f); err != nil || string(data) != "old\n" {
		t.Fatalf("the open handle reads %q, %v", data, err)
	}
	if _, err := OpenShared(filepath.Join(t.TempDir(), "missing")); !os.IsNotExist(err) {
		t.Fatalf("a missing file: %v", err)
	}
}
