// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package session_test

import (
	"context"
	"os"
	"path/filepath"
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

// The CLI runs a /clear sent while the agent works after the turn, so at the
// turn's Stop the session must not take input: the queue would type its next
// entry into a CLI about to clear. Against fakeclaude, held after the turn's
// Stop and again between the /clear's SessionEnd and its SessionStart: from
// the Stop the session restarts in place and holds its input, and the entry
// is typed only after SessionStart (source clear) and is acknowledged.
func TestMidTurnClearHoldsTheQueueUntilTheNewConversation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pipe := func(name string) string {
		p := filepath.Join(dir, name)
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	working, stopped, clearing := pipe("working"), pipe("stopped"), pipe("clearing")
	release := func(p string) {
		t.Helper()
		if err := os.WriteFile(p, []byte("go"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fake := fakeprovider.New(t, script.Script{
		Turns: [][]script.Step{
			{
				script.Say("working"),
				// The turn runs until the test lets it end.
				{AwaitPipe: working},
				script.Stop(),
				// The CLI reads its queued input (the /clear) only once the
				// test lets it.
				{AwaitPipe: stopped},
			},
			script.DefaultTurn(),
		},
		Clear: []script.Step{{AwaitPipe: clearing}},
	})
	m, err := session.NewManager(session.Config{StateDir: t.TempDir(), Providers: fake.Providers(), Grace: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = m.Shutdown(ctx)
	})
	var (
		reportsMu sync.Mutex
		reports   []messages.Report
	)
	msgs, err := messages.New(messages.Config{Sessions: m, Input: m, Events: m, Deliver: m.DeliverMessage, Held: m, Publisher: m,
		Report: func(r messages.Report) {
			reportsMu.Lock()
			reports = append(reports, r)
			reportsMu.Unlock()
		}})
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

	if err := m.SendPrompt(ctx, id, session.Prompt{Text: "trabajo largo", MessageID: "M1"}); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the turn running", 10*time.Second, func() bool {
		log, _ := os.ReadFile(fake.Log)
		return strings.Contains(string(log), "prompt 1 ") && m.StateOf(id) == session.StateProcessing
	})
	// The user clears while the agent works, and an entry waits behind the
	// turn.
	if err := m.Clear(ctx, id); err != nil {
		t.Fatalf("mid-turn clear: %v", err)
	}
	const notice = "[KoeCode] task 3 was verified"
	if r := msgs.Post(messages.Entry{Target: id, Text: notice, Kind: messages.KindNotice, Origin: provenance.Plan("p")}); r.Outcome != messages.Queued {
		t.Fatalf("post mid-turn: %+v", r)
	}
	entryItem := chatItem(func(it koewire.ChatItem) bool {
		return it.Peer != nil && strings.Contains(it.Peer.Text, "task 3 was verified")
	})

	// The turn ends; the CLI has not run the /clear yet.
	release(working)
	// Either the session holds its input from the Stop, or the queue types
	// the entry into the CLI that has the /clear queued.
	testutil.Eventually(t, "the turn's end", 10*time.Second, func() bool {
		return m.StateOf(id) == session.StateRestarting || bus.index(entryItem) >= 0
	})
	if bus.index(entryItem) >= 0 {
		t.Fatal("the entry was typed after the Stop, before the CLI ran its queued /clear")
	}
	if s := m.StateOf(id); s != session.StateRestarting {
		t.Fatalf("after the Stop of a turn with a /clear queued the session is %s, want restarting", s)
	}
	if h := m.CanTakeInput(id); !h.Has(session.HoldRestarting) {
		t.Fatalf("after the Stop of a turn with a /clear queued the gate holds %q, want restarting", h)
	}

	// The CLI runs the /clear and is still clearing.
	release(stopped)
	testutil.Eventually(t, "the /clear's SessionEnd", 10*time.Second, func() bool {
		return bus.index(statusOf(koewire.ChatStatusCodeSessionEnded, "clear")) >= 0
	})
	if h := m.CanTakeInput(id); !h.Has(session.HoldRestarting) {
		t.Fatalf("while clearing the gate holds %q, want restarting", h)
	}
	if bus.index(entryItem) >= 0 {
		t.Fatal("the entry was typed before the new conversation started")
	}
	if n := msgs.Pending(id); n != 1 {
		t.Fatalf("while clearing %d entries wait, want the entry", n)
	}

	// The new conversation starts: the entry goes and is acknowledged.
	release(clearing)
	testutil.Eventually(t, "the entry delivered", 15*time.Second, func() bool {
		reportsMu.Lock()
		defer reportsMu.Unlock()
		return len(reports) > 0 && msgs.Pending(id) == 0
	})
	msgs.Settle()
	reportsMu.Lock()
	got := append([]messages.Report(nil), reports...)
	reportsMu.Unlock()
	if len(got) != 1 || !got[0].Delivered {
		t.Fatalf("reports %+v, want the entry delivered", got)
	}
	started := bus.index(statusOf(koewire.ChatStatusCodeSessionStarted, "clear"))
	typed := bus.index(entryItem)
	if started < 0 || typed < started {
		t.Fatalf("SessionStart (clear) at %d, the entry at %d: want the entry after the new conversation started", started, typed)
	}
	if i := bus.index(func(ev session.Event) bool { _, ok := ev.Frame.(*koewire.EngineNotice); return ok }); i >= 0 {
		t.Fatalf("engine notice at event %d", i)
	}
	log, err := os.ReadFile(fake.Log)
	if err != nil {
		t.Fatal(err)
	}
	cleared := strings.Index(string(log), "cleared ")
	second := strings.Index(string(log), "prompt 2 ")
	if cleared < 0 || second < cleared || strings.Contains(string(log), "prompt 3 ") {
		t.Fatalf("fakeclaude log, want the entry as the one prompt after the clear:\n%s", log)
	}
}
