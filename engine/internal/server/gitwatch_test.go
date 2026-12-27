// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The git watcher through the server: git.watch and git.changed for a KoeWire client, and the release of the watches
// when the connection closes or the session is removed.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/git"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func waitObservers(t *testing.T, area *git.Area, want int, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for area.Observers() != want {
		if time.Now().After(deadline) {
			t.Fatalf("%d observers after %v, want %d", area.Observers(), within, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Closing the connection, or removing the session, releases the watches;
// with none left the observer stops within 1 s.
func TestGitWatchReleased(t *testing.T) {
	o := newOpsFixture(t)
	repos, err := koewire.RPCGitRepos.ParseResult(o.c.Call(koewire.MethodGitRepos, &koewire.GitReposParams{SessionID: &o.sid}))
	if err != nil {
		t.Fatal(err)
	}
	root := repos.Repos[0].Root
	watch := func(c *testclient.KoeWire) {
		t.Helper()
		if res := c.Call(koewire.MethodGitWatch, &koewire.GitWatchParams{SessionID: &o.sid, RepoRoot: root}); res.Error != nil {
			t.Fatalf("git.watch: %+v", res.Error)
		}
	}

	// Two connections: closing one keeps the other's watch.
	other := testclient.ConnectKoeWire(t, o.dialLocal(t), true)
	for _, c := range []*testclient.KoeWire{o.c, other} {
		watch(c)
	}
	if n := o.area.Observers(); n != 1 {
		t.Fatalf("%d observers for one repository, want 1", n)
	}
	_ = other.Close()
	time.Sleep(200 * time.Millisecond)
	if n := o.area.Observers(); n != 1 {
		t.Fatalf("%d observers with a watch left, want 1", n)
	}
	_ = o.c.Close()
	waitObservers(t, o.area, 0, time.Second)

	// The session is removed: its watches go.
	watch(testclient.ConnectKoeWire(t, o.dialLocal(t), true))
	if n := o.area.Observers(); n != 1 {
		t.Fatalf("%d observers, want 1", n)
	}
	if err := o.m.Delete(ctxT(t), o.sid); err != nil {
		t.Fatal(err)
	}
	waitObservers(t, o.area, 0, time.Second)
}

// git.watch and git.changed in KoeWire: the event has a seq and goes on the
// scope's topic.
func TestKoeWireGitWatch(t *testing.T) {
	o := newOpsFixture(t)
	a := testclient.ConnectKoeWire(t, o.dialLocal(t), true)
	sid := strings.ToLower(o.sid)

	res := a.Call(koewire.MethodGitRepos, &koewire.GitReposParams{SessionID: &sid})
	repos, err := koewire.RPCGitRepos.ParseResult(res)
	if err != nil || len(repos.Repos) != 1 {
		t.Fatalf("git.repos %+v %v", res, err)
	}
	root := repos.Repos[0].Root
	if res := a.Call(koewire.MethodGitWatch, &koewire.GitWatchParams{SessionID: &sid, RepoRoot: root}); res.Error != nil {
		t.Fatalf("git.watch: %+v", res.Error)
	}
	time.Sleep(600 * time.Millisecond)

	writeIn(t, filepath.Join(o.dir, "f.txt"), "koewire\n")
	ev, fr := testclient.ExpectKoeWire[koewire.GitChanged](t, a, nil)
	if ev.SessionID == nil || *ev.SessionID != sid || ev.ProjectID != nil || ev.RepoRoot != root {
		t.Fatalf("git.changed %+v, want session %s, repo %s", ev, sid, root)
	}
	if fr.Seq == nil {
		t.Fatal("git.changed without seq: it is a KoeWire event")
	}

	if res := a.Call(koewire.MethodGitUnwatch, &koewire.GitUnwatchParams{SessionID: &sid, RepoRoot: root}); res.Error != nil {
		t.Fatalf("git.unwatch: %+v", res.Error)
	}
	if n := o.area.Observers(); n != 0 {
		t.Fatalf("%d observers after git.unwatch", n)
	}
}
