// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/turngate"
)

// openGatedEngine is a manager behind turn gate gate and its messages
// service, over state folder dir and its queue file, as the engine runs
// them.
func openGatedEngine(t *testing.T, dir string, gate *turngate.Gate) *firstPromptEngine {
	t.Helper()
	e := &firstPromptEngine{p: newStubProvider(), log: &lockedBuffer{}}
	m, err := session.NewManager(session.Config{StateDir: dir, Providers: []provider.Provider{e.p}, Grace: time.Second, Gate: gate})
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

// running starts session id and waits until it can take input.
func (e *firstPromptEngine) running(t *testing.T, id string) *stubSession {
	t.Helper()
	if err := e.m.Resume(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	stub := e.p.session(id)
	stub.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	return stub
}

const drainNotice = provenance.AppMessageTag + " task 3 was verified"

// A queued entry and a held item the queue tries while the engine drains
// before an exit (an update's restart) wait in the turn gate with nothing
// typed. The engine exits with them still queued or held, not in flight
// (whether the wait ends with the queue's close or the gate's), and after the
// restart each is delivered exactly once. Marked in flight before the gate,
// they would be dropped at the next start as maybe typed.
func TestDrainHeldDeliveryGoesAfterTheRestart(t *testing.T) {
	for _, kind := range []string{"entry", "held item"} {
		for _, gateCloses := range []bool{false, true} {
			name := kind + "/queue closes"
			if gateCloses {
				name = kind + "/gate closes"
			}
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				gate := turngate.New()
				e1 := openGatedEngine(t, dir, gate)
				rec, err := e1.m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
				if err != nil {
					t.Fatal(err)
				}
				id := rec.ID()
				want := drainNotice
				if kind != "entry" {
					want = session.ContinuePrompt
					if _, err := e1.m.UpdateSaved(id, func(r *session.Record) bool {
						r.PendingContinuation = true
						return true
					}); err != nil {
						t.Fatal(err)
					}
				}
				gate.Drain()
				stub1 := e1.running(t, id)
				if kind == "entry" {
					// The queue takes an entry only for a running session.
					waitGate(t, e1.m, id, "started", canTake)
					if r := e1.msgs.Post(messages.Entry{Target: id, Text: drainNotice, Kind: messages.KindNotice, Origin: provenance.Plan("p")}); r.Outcome != messages.Queued {
						t.Fatalf("post %+v", r)
					}
				}
				testutil.Eventually(t, "the delivery held by the drain", 5*time.Second, func() bool { return gate.Held() == 1 })
				if got := stubPrompts(stub1); len(got) != 0 {
					t.Fatalf("typed while draining: %q", got)
				}
				if gateCloses {
					gate.Close()
				}
				e1.stop()
				if r, _ := e1.m.Store().Session(id); r.HeldInFlight != nil {
					t.Fatalf("held item in flight at the exit: %+v", r.HeldInFlight)
				}

				e2 := openGatedEngine(t, dir, turngate.New())
				if kind == "entry" {
					if n := e2.msgs.Pending(id); n != 1 {
						t.Fatalf("%d entries after the restart, want the notice", n)
					}
				} else if r, _ := e2.m.Store().Session(id); !r.PendingContinuation || r.HeldInFlight != nil {
					t.Fatalf("record after the restart: continuation %v, in flight %+v", r.PendingContinuation, r.HeldInFlight)
				}
				stub2 := e2.running(t, id)
				testutil.Eventually(t, "the delivery after the restart", 5*time.Second, func() bool { return len(stubPrompts(stub2)) > 0 })
				e2.msgs.Settle()
				if got := stubPrompts(stub2); len(got) != 1 || !strings.Contains(got[0], strings.TrimPrefix(want, provenance.AppMessageTag)) {
					t.Fatalf("agent got %q, want %q once", got, want)
				}
				if strings.Contains(e2.log.String(), "never typed again") || strings.Contains(e2.log.String(), "not typed again") {
					t.Fatalf("reported as maybe typed: %s", e2.log.String())
				}
				if n := e2.msgs.Pending(id); n != 0 {
					t.Fatalf("%d entries left", n)
				}
				if r, _ := e2.m.Store().Session(id); r.PendingContinuation || r.HeldInFlight != nil {
					t.Fatalf("record once delivered: continuation %v, in flight %+v", r.PendingContinuation, r.HeldInFlight)
				}
			})
		}
	}
}
