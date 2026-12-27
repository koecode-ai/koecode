// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The limit is the system's: a socket at exactly MaxSocketPath listens, one
// byte more fails, and CheckSocketPath says why before the system does, as
// with a long --data-dir.
func TestCheckSocketPathMatchesTheSystem(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ks")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	at := func(n int) string {
		base := dir + string(filepath.Separator)
		return base + strings.Repeat("s", n-len(base))
	}

	fits := at(MaxSocketPath())
	if err := CheckSocketPath(fits); err != nil {
		t.Fatalf("CheckSocketPath(%d bytes): %v", len(fits), err)
	}
	l, err := net.Listen("unix", fits)
	if err != nil {
		t.Fatalf("listen on %d bytes: %v", len(fits), err)
	}
	l.Close()

	long := at(MaxSocketPath() + 1)
	if _, err := net.Listen("unix", long); err == nil {
		t.Errorf("the system took a socket of %d bytes: MaxSocketPath is too small", len(long))
	}
	err = CheckSocketPath(long)
	if err == nil || !strings.Contains(err.Error(), "--socket") || !strings.Contains(err.Error(), long) {
		t.Errorf("CheckSocketPath(%d bytes) = %v, want an error naming the path and --socket", len(long), err)
	}
}
