// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestServeBlockedFolder(t *testing.T) {
	t.Run("release", func(t *testing.T) { blockedFolder(t, false) })
	t.Run("shutdown", func(t *testing.T) { blockedFolder(t, true) })
}

func blockedFolder(t *testing.T, shutdown bool) {
	data, slow, fast := t.TempDir(), t.TempDir(), t.TempDir()
	r := startServeAt(t, data, fast, script.Script{}, nil)
	startAllOnLaunch(t, r)
	c := r.dialKoeWire(t)

	made := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{
		Name: "Project", RootDirectory: slow, MainSession: &koewire.ProjectMainSession{Start: ptrTo(true)},
	}))
	waitState(t, r, made.Session.ID, "ready")
	second := rpctest.Decode[koewire.SessionCreateResult](t, c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: made.Project.ID, Cwd: &fast, Name: ptrTo("Other")})).Session.ID
	waitState(t, r, second, "ready")
	c.Close()
	r.stopServe(t)

	// A reader opening this session's configuration cannot finish until
	// the writer closes. An open writer also proves the reader got there.
	pipe := filepath.Join(slow, ".mcp.json")
	if err := syscall.Mkfifo(pipe, 0600); err != nil {
		t.Fatal(err)
	}
	r = startServeAt(t, data, fast, script.Script{}, func(h *serveHooks) { h.reopenGap = 100 * time.Millisecond })
	var writer *os.File
	testutil.Eventually(t, "session reading its configuration", 5*time.Second, func() bool {
		var err error
		writer, err = os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		return err == nil
	})
	defer writer.Close()
	r.dialKoeWire(t).Close()
	waitState(t, r, second, "ready")
	if !shutdown {
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		waitState(t, r, made.Session.ID, "ready")
		return
	}
	// Keep the first read blocked through shutdown. Its sibling must
	// stop cleanly without a writer completing the configuration.
	r.stopServe(t)
	if running := r.engine.mgr.Running(); len(running) != 0 {
		t.Fatalf("still running after shutdown: %v", running)
	}
}
