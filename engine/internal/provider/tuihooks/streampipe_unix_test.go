// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package tuihooks

import (
	"os"
	"syscall"
	"testing"
)

// openAsAgent opens the pipe's write end as the agent does: for writing,
// without blocking, which a FIFO with no reader refuses.
func openAsAgent(t *testing.T, path string) *os.File {
	t.Helper()
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("the agent cannot open the stream: %v", err)
	}
	if err := syscall.SetNonblock(fd, false); err != nil {
		t.Fatal(err)
	}
	return os.NewFile(uintptr(fd), path)
}

// checkStreamFile checks the stream's file the agent is told: the FIFO at
// path, 0600.
func checkStreamFile(t *testing.T, told, path string) {
	t.Helper()
	if told != path {
		t.Errorf("the agent is told %s, want %s", told, path)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeNamedPipe == 0 || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want a FIFO 0600", fi.Mode())
	}
}
