// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// clock is a settable Config.Now.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

// awaitingFixture is a running stub session with the changes of its
// awaiting_reply_since that KoeWire clients saw (nil: cleared).
type awaitingFixture struct {
	m     *session.Manager
	p     *stubProvider
	id    string
	clock *clock

	mu   sync.Mutex
	msgs []*int64

	marks int // handled's markers
}

func newAwaitingFixture(t *testing.T, orchestrator bool) *awaitingFixture {
	t.Helper()
	return newAwaitingFixtureWith(t, orchestrator, nil)
}

// newAwaitingFixtureWith is newAwaitingFixture with its provider changed
// by configure first.
func newAwaitingFixtureWith(t *testing.T, orchestrator bool, configure func(*stubProvider)) *awaitingFixture {
	t.Helper()
	return newAwaitingFixtureConfig(t, orchestrator, configure, nil)
}

// newAwaitingFixtureConfig is newAwaitingFixtureWith with the manager's
// config changed by cfg too.
func newAwaitingFixtureConfig(t *testing.T, orchestrator bool, configure func(*stubProvider), cfg func(*session.Config)) *awaitingFixture {
	t.Helper()
	f := &awaitingFixture{p: newStubProvider(), clock: &clock{t: time.Unix(1_800_000_000, 0)}}
	if configure != nil {
		configure(f.p)
	}
	f.m = newStubManager(t, f.p, func(c *session.Config) {
		c.Now = f.clock.now
		if cfg != nil {
			cfg(c)
		}
	})
	ctx := context.Background()
	rec, err := f.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	f.id = rec.ID()
	if _, err := f.m.Store().UpdateSession(f.id, func(r *session.Record) bool {
		r.Session.IsOrchestrator = orchestrator
		return true
	}); err != nil {
		t.Fatal(err)
	}
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	t.Cleanup(sub.Close)
	go busEvents(f.m, sub, func(e event) {
		if e.s != nil && e.prev != nil && !samePtr(e.prev.AwaitingReplySince, e.s.AwaitingReplySince) {
			f.mu.Lock()
			f.msgs = append(f.msgs, e.s.AwaitingReplySince)
			f.mu.Unlock()
		}
	})
	if err := f.m.Resume(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	testutil.Eventually(t, "session ready", 10*time.Second, func() bool {
		st, err := state(f.m, f.id)
		return err == nil && st.Status == koewire.SessionStatusRunning
	})
	return f
}

func (f *awaitingFixture) emit(ev provider.Event) { f.p.session(f.id).emit(ev) }

// turn runs one turn of the agent and waits until it is over.
func (f *awaitingFixture) turn(t *testing.T) {
	t.Helper()
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	testutil.Eventually(t, "end of turn", 10*time.Second, func() bool {
		st, err := state(f.m, f.id)
		return err == nil && st.Status == koewire.SessionStatusRunning && !busy(&st)
	})
}

// since is the saved awaiting_reply_since (unix ms).
func (f *awaitingFixture) since() *int64 {
	rec, _ := f.m.Store().Session(f.id)
	return rec.Session.AwaitingReplySince
}

func (f *awaitingFixture) published() []*int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*int64(nil), f.msgs...)
}

// waitPublished waits for the n-th change of awaiting_reply_since and
// returns its new value.
func (f *awaitingFixture) waitPublished(t *testing.T, n int) *int64 {
	t.Helper()
	testutil.Eventually(t, "awaiting_reply_since change", 10*time.Second, func() bool { return len(f.published()) >= n })
	return f.published()[n-1]
}

func samePtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// The end of a turn puts the session in «Needs you» with the date of
// that end; the agent's next turn takes it out, and its end puts it back
// with its own date (each end is an event of its own); a prompt the agent
// accepts takes it out.
func TestAwaitingReplySetPerTurnAndClearedByPrompt(t *testing.T) {
	f := newAwaitingFixture(t, false)
	first := f.clock.now()
	f.turn(t)
	msg := f.waitPublished(t, 1)
	want := first.UnixMilli()
	if msg == nil || *msg != want {
		t.Fatalf("published %v, want since %v", msg, want)
	}
	if s := f.since(); s == nil || *s != want {
		t.Fatalf("saved since %v, want %v", s, want)
	}

	// Another turn without a reply (the agent's own) dates it anew.
	second := first.Add(time.Minute)
	f.clock.set(second)
	f.turn(t)
	if msg := f.waitPublished(t, 2); msg != nil {
		t.Fatalf("published %v when the turn began, want no date", *msg)
	}
	if msg := f.waitPublished(t, 3); msg == nil || *msg != second.UnixMilli() {
		t.Fatalf("published %v after the second turn, want since %v", msg, second.UnixMilli())
	}
	if s := f.since(); s == nil || *s != second.UnixMilli() {
		t.Fatalf("since after a second turn %v, want %v", s, second.UnixMilli())
	}

	// The user writes (in the terminal or from a client): cleared.
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "sí"})
	msg = f.waitPublished(t, 4)
	if msg != nil {
		t.Fatalf("published %v, want no date", *msg)
	}
	if s := f.since(); s != nil {
		t.Fatalf("saved since %v after a prompt", *s)
	}
}

// When the agent ends, the session has no reply pending.
func TestAwaitingReplyClearedWhenTheAgentEnds(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.turn(t)
	f.waitPublished(t, 1)
	f.emit(provider.Event{Kind: provider.EvEnded, Reason: "exit"})
	if msg := f.waitPublished(t, 2); msg != nil || f.since() != nil {
		t.Fatalf("published %v, saved %v", msg, f.since())
	}
}

// Closing the session clears it too.
func TestAwaitingReplyClearedOnClose(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.turn(t)
	f.waitPublished(t, 1)
	if err := f.m.Close(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	if msg := f.waitPublished(t, 2); msg != nil || f.since() != nil {
		t.Fatalf("published %v, saved %v", msg, f.since())
	}
}

// The orchestrator never waits in «Needs you».
func TestAwaitingReplyNotForTheOrchestrator(t *testing.T) {
	f := newAwaitingFixture(t, true)
	f.turn(t)
	time.Sleep(50 * time.Millisecond)
	if s := f.since(); s != nil {
		t.Fatalf("orchestrator awaiting since %v", *s)
	}
	if n := len(f.published()); n != 0 {
		t.Fatalf("%d changes of awaiting_reply_since for the orchestrator", n)
	}
}
