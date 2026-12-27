// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package fswatch

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A root that is a named pipe is refused at once: FSEvents opens its roots,
// and opening a pipe with no writer blocks.
func TestWatchRefusesPipeRoot(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatal(err)
	}
	w := New(Options{})
	t.Cleanup(w.Close)
	done := make(chan error, 1)
	go func() {
		wt, err := w.Watch(Spec{Roots: []string{t.TempDir(), pipe}})
		if err == nil {
			wt.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a pipe root was watched")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Watch of a pipe root blocked")
	}
}
