// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package git

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/workspacetest"
	"koecode.ai/engine/internal/wire/koewire"
)

// The working version of a named pipe is no content, and does not block
// (an open for reading of a pipe with no writer waits forever).
func TestContentWorkingPipe(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTest(t, root)
	done := make(chan struct{})
	go func() {
		defer close(done)
		res, err := s.content(call(0), &koewire.GitContentParams{SessionID: ptr(sid), RepoRoot: root, Path: "pipe", Kind: koewire.GitContentKindWorking})
		if err != nil || res.Content != nil || res.TooLarge != nil {
			t.Errorf("working of a pipe = %+v, %v; want no content", res, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("git.content working of a pipe blocked")
	}
}

// A .git that is a named pipe (git.repos counts it as a marker) does not
// block git.watch, which answers that it cannot watch it: the watcher
// reads a .git file only when it is a regular one (it reads it with its
// lock held), and fswatch refuses a root that is a pipe (FSEvents would
// open it).
func TestWatchGitPipe(t *testing.T) {
	s, _, _ := newSystemTest(t)
	ws := filepath.Join(t.TempDir(), "ws")
	repo := filepath.Join(ws, "piped")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(repo, ".git"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.deps.Resolver = workspacetest.Resolver{Sessions: map[string]koewire.Session{sid: {ID: sid, FullPath: ws}}}
	c, _ := conn("c")
	done := make(chan error, 1)
	go func() {
		_, err := s.gitWatch(c, &koewire.GitWatchParams{SessionID: ptr(sid), RepoRoot: repo})
		done <- err
	}()
	select {
	case err := <-done:
		if rpc.Code(err) != koewire.RPCErrorCodeUnavailable {
			t.Fatalf("git.watch of a repository whose .git is a pipe: %v, want unavailable", err)
		}
		if n := s.watches.Observers(); n != 0 {
			t.Fatalf("%d observers after a refused watch", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("git.watch of a repository whose .git is a pipe blocked")
	}
}
