// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// fakeTimers is Config.AfterFunc for tests: nothing fires on a clock; fire
// runs the deadlines armed and not stopped.
type fakeTimers struct {
	mu     sync.Mutex
	timers []*fakeTimer
}

type fakeTimer struct {
	owner   *fakeTimers
	d       time.Duration
	f       func()
	stopped bool
}

func (ft *fakeTimers) afterFunc(d time.Duration, f func()) session.Timer {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	t := &fakeTimer{owner: ft, d: d, f: f}
	ft.timers = append(ft.timers, t)
	return t
}

func (t *fakeTimer) Stop() bool {
	t.owner.mu.Lock()
	defer t.owner.mu.Unlock()
	was := !t.stopped
	t.stopped = true
	return was
}

// armed counts the deadlines of length d armed and not stopped.
func (ft *fakeTimers) armed(d time.Duration) int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	n := 0
	for _, t := range ft.timers {
		if !t.stopped && t.d == d {
			n++
		}
	}
	return n
}

// fire runs every deadline of length d armed and not stopped, as when its
// time comes.
func (ft *fakeTimers) fire(d time.Duration) {
	ft.mu.Lock()
	var due []*fakeTimer
	for _, t := range ft.timers {
		if !t.stopped && t.d == d {
			t.stopped = true
			due = append(due, t)
		}
	}
	ft.mu.Unlock()
	for _, t := range due {
		t.f()
	}
}

// gateFixture is a running session of an agent whose prompts are typed (a
// terminal and no internal messages), with the manager's deadlines fired by
// hand and a frozen clock.
type gateFixture struct {
	p      *stubProvider
	m      *session.Manager
	id     string
	timers *fakeTimers
	voice  *voiceFlag
}

// voiceFlag is a voice exchange the test turns on and off.
type voiceFlag struct {
	mu sync.Mutex
	on bool
}

func (v *voiceFlag) active(string) bool { v.mu.Lock(); defer v.mu.Unlock(); return v.on }
func (v *voiceFlag) set(on bool)        { v.mu.Lock(); v.on = on; v.mu.Unlock() }

func newGateFixture(t *testing.T, typed bool, start bool) *gateFixture {
	t.Helper()
	f := &gateFixture{p: newStubProvider(), timers: &fakeTimers{}, voice: &voiceFlag{}}
	if typed {
		f.p.caps = []koewire.ProviderCapability{koewire.ProviderCapabilityPTYTerminal}
	}
	frozen := time.Unix(1_800_000_000, 0)
	f.m = newStubManager(t, f.p, func(c *session.Config) {
		c.Now = func() time.Time { return frozen }
		c.AfterFunc = f.timers.afterFunc
	})
	f.m.SetVoiceActive(f.voice.active)
	rec, err := f.m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	f.id = rec.ID()
	if start {
		f.start(t)
	}
	return f
}

// start starts the session and waits, on the gate's own signal, until it
// can take input.
func (f *gateFixture) start(t *testing.T) {
	t.Helper()
	if err := f.m.Resume(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	f.wait(t, 0)
}

func (f *gateFixture) emit(ev provider.Event) { f.p.session(f.id).emit(ev) }

// wait waits, on the gate's change signal alone, until it holds exactly
// want.
func (f *gateFixture) wait(t *testing.T, want session.InputHolds) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if got, err := f.m.WaitInput(ctx, f.id, func(h session.InputHolds) bool { return h == want }); err != nil {
		t.Fatalf("the gate holds %q, want %q (no change signal woke the wait)", got, want)
	}
}

// One gate says whether the engine may send a session input on its own,
// and why not: one row per reason. Each row then undoes its reason, and a
// waiter blocked on the gate is woken by that change alone (no clock moves,
// nothing polls).
func TestCanTakeInputReasons(t *testing.T) {
	phone := provenance.Device("d1", "iPhone")
	cases := []struct {
		name  string
		hold  func(t *testing.T, f *gateFixture)
		want  session.InputHolds
		undo  func(t *testing.T, f *gateFixture)
		typed bool
	}{
		{name: "in a turn", want: session.HoldTurn,
			hold: func(t *testing.T, f *gateFixture) { f.emit(provider.Event{Kind: provider.EvProcessingStarted}) },
			undo: func(t *testing.T, f *gateFixture) { f.emit(provider.Event{Kind: provider.EvProcessingFinished}) }},
		{name: "compacting", want: session.HoldCompacting,
			hold: func(t *testing.T, f *gateFixture) { f.emit(provider.Event{Kind: provider.EvCompactingStarted}) },
			undo: func(t *testing.T, f *gateFixture) { f.emit(provider.Event{Kind: provider.EvCompactingFinished}) }},
		{name: "cancelling", want: session.HoldCancelling,
			hold: func(t *testing.T, f *gateFixture) {
				f.emit(provider.Event{Kind: provider.EvProcessingStarted})
				f.wait(t, session.HoldTurn)
				if err := f.m.Cancel(context.Background(), f.id); err != nil {
					t.Fatal(err)
				}
			},
			undo: func(t *testing.T, f *gateFixture) {
				f.emit(provider.Event{Kind: provider.EvTurnInterrupted})
			}},
		{name: "awaiting a permission", want: session.HoldAwaiting,
			hold: func(t *testing.T, f *gateFixture) {
				f.emit(provider.Event{Kind: provider.EvProcessingStarted})
				f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu_1", Permission: texts.PermissionRun("ls")})
				f.wait(t, session.HoldAwaiting)
				// The turn goes on once the request is resolved; its end
				// opens the gate.
				f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_1", Resolution: provider.PermissionDenied})
				f.wait(t, session.HoldTurn)
				f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu_2", Permission: texts.PermissionRun("ls")})
			},
			undo: func(t *testing.T, f *gateFixture) {
				f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_2", Resolution: provider.PermissionDenied})
				f.emit(provider.Event{Kind: provider.EvProcessingFinished})
			}},
		{name: "at the folder-trust dialog", want: session.HoldStartupDialog,
			hold: func(t *testing.T, f *gateFixture) {
				f.emit(provider.Event{Kind: provider.EvDialog, Dialog: provider.DialogFolderTrust})
			},
			undo: func(t *testing.T, f *gateFixture) { f.emit(provider.Event{Kind: provider.EvDialog}) }},
		{name: "at another CLI dialog", want: session.HoldAgentDialog,
			hold: func(t *testing.T, f *gateFixture) {
				f.emit(provider.Event{Kind: provider.EvDialog, Dialog: provider.DialogOther})
			},
			undo: func(t *testing.T, f *gateFixture) { f.emit(provider.Event{Kind: provider.EvDialog}) }},
		{name: "holding a peer message", want: session.HoldPeerMessage,
			hold: func(t *testing.T, f *gateFixture) {
				f.emit(provider.Event{Kind: provider.EvPeerMessageHeld, Held: true})
			},
			undo: func(t *testing.T, f *gateFixture) { f.emit(provider.Event{Kind: provider.EvPeerMessageHeld}) }},
		{name: "in a voice exchange", want: session.HoldVoice,
			hold: func(t *testing.T, f *gateFixture) { f.voice.set(true); f.m.VoiceChanged(f.id) },
			undo: func(t *testing.T, f *gateFixture) { f.voice.set(false); f.m.VoiceChanged(f.id) }},
		{name: "typed into within RecentTyping", want: session.HoldTyping, typed: true,
			hold: func(t *testing.T, f *gateFixture) {
				// A key and its erasure: the box is empty, the window holds.
				f.m.TerminalInput(f.id, term.SlotAgent, phone, []byte("x\x15"))
				if n := f.timers.armed(session.RecentTyping); n != 1 {
					t.Fatalf("%d typing windows armed, want 1", n)
				}
			},
			// The window's end is its own deadline: firing it is the only
			// thing that happens.
			undo: func(t *testing.T, f *gateFixture) { f.timers.fire(session.RecentTyping) }},
		{name: "a line typed and not sent", want: session.HoldTyping | session.HoldInputBox, typed: true,
			hold: func(t *testing.T, f *gateFixture) { f.m.TerminalInput(f.id, term.SlotAgent, phone, []byte("hola")) },
			undo: func(t *testing.T, f *gateFixture) {
				f.m.TerminalInput(f.id, term.SlotAgent, phone, []byte("\x15"))
				f.wait(t, session.HoldTyping)
				f.timers.fire(session.RecentTyping)
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newGateFixture(t, c.typed, true)
			c.hold(t, f)
			f.wait(t, c.want)
			done := make(chan error, 1)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_, err := f.m.WaitInput(ctx, f.id, session.InputHolds.OK)
				done <- err
			}()
			c.undo(t, f)
			if err := <-done; err != nil {
				t.Fatalf("the waiter was not woken when %s ended: holds %q", c.name, f.m.CanTakeInput(f.id))
			}
		})
	}
}

// The input box read from the screen is the truth (provider.InputReader):
// text in it holds a typed agent, an empty one does not.
func TestCanTakeInputBoxOnScreen(t *testing.T) {
	f := newGateFixture(t, true, true)
	s := f.p.session(f.id)
	s.holding("restaurado")
	if got := f.m.CanTakeInput(f.id); got != session.HoldInputBox {
		t.Fatalf("holds %q with text in the box, want input_box", got)
	}
	// A line followed as typed and not sent: the screen says empty.
	f.m.TerminalInput(f.id, term.SlotAgent, provenance.Device("d1", "iPhone"), []byte("x"))
	s.holding("")
	f.timers.fire(session.RecentTyping)
	f.wait(t, 0)
}

// An agent whose messages do not go through its input box (no terminal)
// is not held by typing: nothing the engine sends touches the box.
func TestCanTakeInputUntypedAgent(t *testing.T) {
	f := newGateFixture(t, false, true)
	f.m.TerminalInput(f.id, term.SlotAgent, provenance.Device("d1", "iPhone"), []byte("hola"))
	if got := f.m.CanTakeInput(f.id); !got.OK() {
		t.Fatalf("holds %q, want nothing", got)
	}
}

// A session that does not run holds for that alone, and its start
// finishing wakes a waiter: not started, starting, start failed, stopped.
func TestCanTakeInputNotRunning(t *testing.T) {
	t.Run("not started", func(t *testing.T) {
		f := newGateFixture(t, true, false)
		if got := f.m.CanTakeInput(f.id); got != session.HoldNotRunning {
			t.Fatalf("holds %q, want not_running", got)
		}
		if got := f.m.CanTakeInput("0c000000-0000-4000-8000-000000000999"); got != session.HoldNotRunning {
			t.Fatalf("an unknown session holds %q", got)
		}
	})
	t.Run("starting, then started", func(t *testing.T) {
		f := newGateFixture(t, true, false)
		f.p.openGate = make(chan struct{})
		resumed := make(chan error, 1)
		go func() { resumed <- f.m.Resume(context.Background(), f.id) }()
		<-f.p.opened
		if got := f.m.CanTakeInput(f.id); !got.Has(session.HoldStarting) {
			t.Fatalf("holds %q while opening, want starting", got)
		}
		done := make(chan error, 1)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := f.m.WaitInput(ctx, f.id, session.InputHolds.OK)
			done <- err
		}()
		close(f.p.openGate)
		if err := <-resumed; err != nil {
			t.Fatal(err)
		}
		f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
		if err := <-done; err != nil {
			t.Fatalf("the start's end did not wake the waiter: holds %q", f.m.CanTakeInput(f.id))
		}
	})
	t.Run("start failed", func(t *testing.T) {
		f := newGateFixture(t, true, false)
		f.p.openErr = context.DeadlineExceeded
		if err := f.m.Resume(context.Background(), f.id); err == nil {
			t.Fatal("the start did not fail")
		}
		if got := f.m.CanTakeInput(f.id); got != session.HoldStartFailed {
			t.Fatalf("a session whose start failed is held by %q", got)
		}
	})
	t.Run("stopped", func(t *testing.T) {
		f := newGateFixture(t, true, true)
		done := make(chan error, 1)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := f.m.WaitInput(ctx, f.id, func(h session.InputHolds) bool { return h.Has(session.HoldNotRunning | session.HoldStopped) })
			done <- err
		}()
		if err := f.m.Close(context.Background(), f.id); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatalf("the stop did not wake the waiter: holds %q", f.m.CanTakeInput(f.id))
		}
		if got := f.m.CanTakeInput(f.id); got != session.HoldNotRunning {
			t.Fatalf("holds %q once stopped, want not_running", got)
		}
	})
}

// The typing window counts from the last key: a later key re-arms its one
// deadline, and only that one's end opens the gate.
func TestTypingWindowRearms(t *testing.T) {
	f := newGateFixture(t, true, true)
	phone := provenance.Device("d1", "iPhone")
	f.m.TerminalInput(f.id, term.SlotAgent, phone, []byte("a\x15"))
	f.m.TerminalInput(f.id, term.SlotAgent, phone, []byte("b\x15"))
	if n := f.timers.armed(session.RecentTyping); n != 1 {
		t.Fatalf("%d typing windows armed, want the last key's alone", n)
	}
	if got := f.m.CanTakeInput(f.id); got != session.HoldTyping {
		t.Fatalf("holds %q, want typing", got)
	}
	f.timers.fire(session.RecentTyping)
	if got := f.m.CanTakeInput(f.id); !got.OK() {
		t.Fatalf("holds %q after the window ended", got)
	}
}
