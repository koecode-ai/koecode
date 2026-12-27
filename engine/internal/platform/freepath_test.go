// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestFreePath(t *testing.T) {
	dir := t.TempDir()
	numbered := func(n int) string { return filepath.Join(dir, strconv.Itoa(n)) }
	for n := range 2 {
		if err := os.WriteFile(numbered(n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := FreePath(numbered); err != nil || got != numbered(2) {
		t.Errorf("FreePath = %q, %v; want %q", got, err, numbered(2))
	}
	// Names the file system does not take: none can be looked at.
	long := func(n int) string { return numbered(n) + strings.Repeat("n", 300) }
	if got, err := FreePath(long); err == nil {
		t.Errorf("FreePath = %q, want an error", got)
	}
}
