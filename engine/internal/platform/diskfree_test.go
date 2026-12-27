// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux || windows

package platform_test

import (
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/platform"
)

// Two folders of one temporary folder are on the same disk; a path that
// does not exist has no disk.
func TestVolumeID(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	a, err := platform.VolumeID(dir)
	if err != nil || a == "" {
		t.Fatalf("VolumeID(%s) = %q, %v", dir, a, err)
	}
	if b, err := platform.VolumeID(sub); err != nil || b != a {
		t.Fatalf("VolumeID(%s) = %q, %v, want %q", sub, b, err, a)
	}
	if _, err := platform.VolumeID(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("a missing path has a volume")
	}
}

// A temporary folder has some free space, and a missing path has none to
// tell.
func TestFreeSpace(t *testing.T) {
	dir := t.TempDir()
	if n, err := platform.FreeSpace(dir); err != nil || n == 0 {
		t.Fatalf("FreeSpace(%s) = %d, %v", dir, n, err)
	}
	if _, err := platform.FreeSpace(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("a missing path has free space")
	}
}
