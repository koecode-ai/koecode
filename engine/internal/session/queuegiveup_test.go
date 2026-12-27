// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/turngate"
)

// A session that the user stopped with the engine («quit and stop sessions»),
// or that the next start does not reopen (the app's «Restore sessions on
// launch» off, a reopening that failed), may never run again. The queue
// follows the manager's one mark of what is open (Manager.IsOpen): it keeps
// the entries of a session stopped with the engine, delivered once it is
// reopened, and drops them, reported, once the engine closes it (ForgetOpen).
func TestQueueOfASessionNotReopenedIsDropped(t *testing.T) {
	dir := t.TempDir()
	gate := turngate.New()
	e1 := openGatedEngine(t, dir, gate)
	rec, err := e1.m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	// The drain holds the delivery, untyped, so the engine stops with the
	// entry queued.
	gate.Drain()
	e1.running(t, id)
	waitGate(t, e1.m, id, "started", canTake)
	const entryID = "0e000000-0000-4000-8000-000000000001"
	if r := e1.msgs.Post(messages.Entry{ID: entryID, Target: id, Text: drainNotice, Kind: messages.KindNotice, Origin: provenance.Plan("p")}); r.Outcome != messages.Queued {
		t.Fatalf("post %+v", r)
	}
	testutil.Eventually(t, "the delivery held by the drain", 5*time.Second, func() bool { return gate.Held() == 1 })
	e1.stop()

	e2 := openGatedEngine(t, dir, turngate.New())
	if !e2.m.IsOpen(id) {
		t.Fatal("a session stopped with the engine is not open")
	}
	if n := e2.msgs.Pending(id); n != 1 {
		t.Fatalf("%d entries while the engine reopens the session, want 1", n)
	}
	report, cancel := e2.msgs.Await(entryID)
	defer cancel()
	// The start reopens no session.
	e2.m.ForgetOpen()
	select {
	case r := <-report:
		if r.Delivered || r.Cause != messages.CauseStopped {
			t.Fatalf("report %+v, want dropped as stopped", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the queue of a session given up still holds %d entries", e2.msgs.Pending(id))
	}
	if n := e2.msgs.Pending(id); n != 0 {
		t.Fatalf("%d entries left", n)
	}
}

// The user's stop of a running session drops its queue, reported: the
// session reads stopped before its stop closes it (setOpen), and the
// close's change signal drops what waited.
func TestQueueOfASessionTheUserStopsIsDropped(t *testing.T) {
	e := openFirstPromptEngine(t, t.TempDir())
	rec, err := e.m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	// Its folder-trust dialog holds the entry, queued.
	e.atFolderTrust(t, id)
	const entryID = "0e000000-0000-4000-8000-000000000002"
	report, cancel := e.msgs.Await(entryID)
	defer cancel()
	if r := e.msgs.Post(messages.Entry{ID: entryID, Target: id, Text: drainNotice, Kind: messages.KindNotice, Origin: provenance.Plan("p")}); r.Outcome != messages.Queued {
		t.Fatalf("post %+v", r)
	}
	if err := e.m.Close(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-report:
		if r.Delivered || r.Cause != messages.CauseStopped {
			t.Fatalf("report %+v, want dropped as stopped", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the queue of a session the user stopped still holds %d entries", e.msgs.Pending(id))
	}
	if e.m.IsOpen(id) {
		t.Fatal("a session the user stopped is still open")
	}
}
