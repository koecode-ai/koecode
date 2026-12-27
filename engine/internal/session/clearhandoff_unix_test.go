// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package session_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// busLog records every event of one session's bus, in order.
type busLog struct {
	mu     sync.Mutex
	events []session.Event
}

func recordBus(t *testing.T, m *session.Manager, id string) *busLog {
	t.Helper()
	b := &busLog{}
	sub := m.Subscribe(session.SubscribeOptions{SessionID: id})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			ev, err := sub.Next(ctx)
			if err != nil {
				return
			}
			b.mu.Lock()
			b.events = append(b.events, ev)
			b.mu.Unlock()
		}
	}()
	t.Cleanup(func() { cancel(); sub.Close(); <-done })
	return b
}

// index is the position of the first event ok accepts, -1 for none.
func (b *busLog) index(ok func(session.Event) bool) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.IndexFunc(b.events, ok)
}

// chatItem accepts the chat.upsert of an item ok accepts.
func chatItem(ok func(koewire.ChatItem) bool) func(session.Event) bool {
	return func(ev session.Event) bool {
		u, isUpsert := ev.Frame.(*koewire.ChatUpsert)
		return isUpsert && ok(u.Item)
	}
}

// statusOf accepts the status item of code with text.
func statusOf(code koewire.ChatStatusCode, text string) func(session.Event) bool {
	return chatItem(func(it koewire.ChatItem) bool {
		return it.Status != nil && it.Status.Code == code && it.Status.Text != nil && *it.Status.Text == text
	})
}

// A /clear's handoff must not be typed into a CLI still clearing, and Claude
// Code's SessionEnd of the /clear is no stop of the session. Against
// fakeclaude, held between the /clear's SessionEnd and its SessionStart: the
// session runs on and holds its input meanwhile, a queued entry stays, the
// handoff is typed only after SessionStart (source clear), is acknowledged,
// and only then leaves the record; the entry follows.
func TestClearHandoffWaitsForTheNewConversation(t *testing.T) {
	ctx := context.Background()
	pipe := filepath.Join(t.TempDir(), "clearing")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	fake := fakeprovider.New(t, script.Script{Clear: []script.Step{{AwaitPipe: pipe}}})
	m, err := session.NewManager(session.Config{StateDir: t.TempDir(), Providers: fake.Providers(), Grace: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = m.Shutdown(ctx)
	})
	msgs, err := messages.New(messages.Config{Sessions: m, Input: m, Events: m, Deliver: m.DeliverMessage, Held: m, Publisher: m})
	if err != nil {
		t.Fatal(err)
	}
	msgs.Start()
	t.Cleanup(msgs.Close)

	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	bus := recordBus(t, m, id)
	if err := m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitGate(t, m, id, "started", canTake)

	if cleared, err := m.RequestClear(ctx, id, clearHandoff); !cleared || err != nil {
		t.Fatalf("idle clear: %v, %v", cleared, err)
	}
	// The CLI ended the old conversation and is still clearing.
	testutil.Eventually(t, "the /clear's SessionEnd", 10*time.Second, func() bool {
		return bus.index(statusOf(koewire.ChatStatusCodeSessionEnded, "clear")) >= 0
	})
	if s, _ := m.Session(id); s.Status != koewire.SessionStatusRunning {
		t.Fatalf("while clearing the session reads %s, want running", s.Status)
	}
	if h := m.CanTakeInput(id); !h.Has(session.HoldRestarting) {
		t.Fatalf("while clearing the gate holds %q, want restarting", h)
	}
	const notice = "[KoeCode] task 3 was verified"
	if r := msgs.Post(messages.Entry{Target: id, Text: notice, Kind: messages.KindNotice, Origin: provenance.Plan("p")}); r.Outcome != messages.Queued {
		t.Fatalf("post while clearing: %+v", r)
	}
	if r, _ := m.Store().Session(id); r.PendingClear == nil || !r.PendingClear.Cleared || r.PendingClear.Handoff != clearHandoff || r.HeldInFlight != nil {
		t.Fatalf("record while clearing: pending clear %+v, in flight %+v; want the handoff held, not typed", r.PendingClear, r.HeldInFlight)
	}
	handoffItem := chatItem(func(it koewire.ChatItem) bool {
		return it.Peer != nil && strings.Contains(it.Peer.Text, "go on with X")
	})
	if bus.index(handoffItem) >= 0 {
		t.Fatal("the handoff was typed while the CLI was clearing")
	}

	// The new conversation starts: the handoff goes, then the entry.
	if err := os.WriteFile(pipe, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the handoff and the entry delivered", 15*time.Second, func() bool {
		r, _ := m.Store().Session(id)
		return r.PendingClear == nil && r.HeldInFlight == nil && msgs.Pending(id) == 0 &&
			bus.index(chatItem(func(it koewire.ChatItem) bool {
				return it.Peer != nil && strings.Contains(it.Peer.Text, "task 3 was verified")
			})) >= 0
	})
	msgs.Settle()

	started := bus.index(statusOf(koewire.ChatStatusCodeSessionStarted, "clear"))
	typed := bus.index(handoffItem)
	if started < 0 || typed < started {
		t.Fatalf("SessionStart (clear) at %d, the handoff at %d: want the handoff after the new conversation started", started, typed)
	}
	if i := bus.index(func(ev session.Event) bool {
		p, ok := ev.Frame.(*koewire.SessionPatch)
		return ok && p.Changes.Status != nil && *p.Changes.Status == koewire.SessionStatusStopped
	}); i >= 0 {
		t.Fatalf("the clear published the session stopped (event %d)", i)
	}
	if i := bus.index(func(ev session.Event) bool { _, ok := ev.Frame.(*koewire.EngineNotice); return ok }); i >= 0 {
		bus.mu.Lock()
		n := bus.events[i].Frame.(*koewire.EngineNotice)
		bus.mu.Unlock()
		t.Fatalf("engine notice: %+v", n)
	}
	// The handoff was the new conversation's first prompt, the entry its
	// second, each typed once.
	log, err := os.ReadFile(fake.Log)
	if err != nil {
		t.Fatal(err)
	}
	cleared := strings.Index(string(log), "cleared ")
	first := strings.Index(string(log), "prompt 1 ")
	if cleared < 0 || first < cleared || !strings.Contains(string(log), "prompt 2 ") || strings.Contains(string(log), "prompt 3 ") {
		t.Fatalf("fakeclaude log, want two prompts after the clear:\n%s", log)
	}
}
