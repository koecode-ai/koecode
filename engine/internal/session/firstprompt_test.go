// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// lockedBuffer is a log sink safe for the queue's goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// firstPromptEngine is a manager and its messages service over one state
// folder and one queue file, as the engine runs them.
type firstPromptEngine struct {
	m    *session.Manager
	p    *stubProvider
	msgs *messages.Service
	log  *lockedBuffer
}

func openFirstPromptEngine(t *testing.T, dir string) *firstPromptEngine {
	t.Helper()
	e := &firstPromptEngine{p: newStubProvider(), log: &lockedBuffer{}}
	m, err := session.NewManager(session.Config{StateDir: dir, Providers: []provider.Provider{e.p}, Grace: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	e.m = m
	e.msgs, err = messages.New(messages.Config{Sessions: m, Input: m, Events: m, Deliver: m.DeliverMessage, Held: m,
		Path: filepath.Join(dir, messages.DirName, messages.FileName), Log: slog.New(slog.NewTextHandler(e.log, nil))})
	if err != nil {
		t.Fatal(err)
	}
	e.msgs.Start()
	t.Cleanup(e.stop)
	return e
}

// stop closes the queue, then stops the sessions, as the engine's stop
// does (closers run last-first).
func (e *firstPromptEngine) stop() {
	e.msgs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = e.m.Shutdown(ctx)
}

// atFolderTrust starts session id, whose agent shows its folder-trust
// dialog first.
func (e *firstPromptEngine) atFolderTrust(t *testing.T, id string) *stubSession {
	t.Helper()
	if err := e.m.Resume(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	stub := e.p.session(id)
	stub.emit(provider.Event{Kind: provider.EvDialog, Dialog: provider.DialogFolderTrust})
	waitGate(t, e.m, id, "the folder-trust dialog", func(h session.InputHolds) bool { return h.Has(session.HoldStartupDialog) })
	return stub
}

const firstPromptText = "build the login page"

// A first prompt create_session queued behind the agent's
// folder-trust dialog survives a restart of the engine (the manager and
// the messages service over the same store and queue file), and is
// delivered once the user trusts the folder, with the provenance it was
// queued with, exactly once.
func TestFirstPromptBehindFolderTrustAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	e1 := openFirstPromptEngine(t, dir)
	rec, err := e1.m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	stub1 := e1.atFolderTrust(t, id)
	sender := "0c000000-0000-4000-8000-0000000000c1"
	origin := provenance.Session(sender, "caller")
	if r := e1.msgs.Post(messages.Entry{Target: id, Text: firstPromptText, Kind: messages.KindFirstPrompt, Origin: origin}); r.Outcome != messages.Queued {
		t.Fatalf("post %+v", r)
	}
	e1.msgs.Settle()
	if got := stubPrompts(stub1); len(got) != 0 {
		t.Fatalf("typed behind the folder's trust: %q", got)
	}
	e1.stop()

	e2 := openFirstPromptEngine(t, dir)
	if n := e2.msgs.Pending(id); n != 1 {
		t.Fatalf("%d entries after the restart, want the first prompt", n)
	}
	stub2 := e2.atFolderTrust(t, id)
	e2.msgs.Settle()
	if got := stubPrompts(stub2); len(got) != 0 {
		t.Fatalf("typed behind the folder's trust after the restart: %q", got)
	}
	// The user trusts the folder: the dialog closes and the agent runs.
	stub2.emit(provider.Event{Kind: provider.EvDialog})
	stub2.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent-2"})
	testutil.Eventually(t, "the first prompt delivered", 5*time.Second, func() bool {
		return len(stubPrompts(stub2)) > 0
	})
	e2.msgs.Settle()
	got := stubPrompts(stub2)
	if len(got) != 1 || !strings.Contains(got[0], firstPromptText) {
		t.Fatalf("agent got %q, want the first prompt once", got)
	}
	if n := e2.msgs.Pending(id); n != 0 {
		t.Fatalf("%d entries left", n)
	}
	items := chatItems(t, e2.m, id)
	if !slices.ContainsFunc(items, func(it koewire.ChatItem) bool {
		return it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindSession && it.Peer.SessionName != nil && *it.Peer.SessionName == "caller" &&
			strings.Contains(it.Peer.Text, firstPromptText)
	}) {
		t.Fatalf("no peer item from the caller: %+v", items)
	}
}

// The user declines the folder's trust (the agent stops): the
// queued first prompt is dropped, never typed, with a log line naming the
// session.
func TestFirstPromptDroppedWhenTrustDeclined(t *testing.T) {
	e := openFirstPromptEngine(t, t.TempDir())
	rec, err := e.m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	stub := e.atFolderTrust(t, id)
	entry := messages.Entry{ID: "0c000000-0000-4000-8000-0000000000d1", Target: id, Text: firstPromptText, Kind: messages.KindFirstPrompt}
	out, forget := e.msgs.Await(entry.ID)
	defer forget()
	if r := e.msgs.Post(entry); r.Outcome != messages.Queued {
		t.Fatalf("post %+v", r)
	}
	stub.end()
	select {
	case r := <-out:
		if r.Delivered || r.Cause != messages.CauseStopped {
			t.Fatalf("report %+v, want dropped for the stop", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stop did not drop the first prompt")
	}
	if got := stubPrompts(stub); len(got) != 0 {
		t.Fatalf("typed into a declined session: %q", got)
	}
	if log := e.log.String(); !strings.Contains(log, "messages: dropped") || !strings.Contains(log, id) {
		t.Fatalf("no log line naming the session: %s", log)
	}
}
