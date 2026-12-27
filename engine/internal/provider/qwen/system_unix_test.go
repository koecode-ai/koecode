// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package qwen

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// openStream opens session s's dual output as the CLI does: the FIFO in
// the session's folder, write only and without blocking.
func openStream(t *testing.T, s *session) *os.File {
	t.Helper()
	path := filepath.Join(hookInstall.Folder(s.Config.StateDir, s.Config.SessionID), streamFile)
	f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// launchHas reports whether session s's launch gives the CLI words, one
// after the other: quoted words of the login shell's line.
func launchHas(s *session, words ...string) bool {
	return strings.Contains(strings.Join(s.Spec.Args, " "), "'"+strings.Join(words, "' '")+"'")
}
