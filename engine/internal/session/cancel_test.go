// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// syncBuffer is a log sink the session's goroutines may write to.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A cancel when the agent runs no turn (provider.ErrNoTurn: nothing typed)
// still ends the turn the session showed, and answers ok. The turn opened
// from the transcript and the cancel are logged with the state found.
func TestCancelWithoutATurnStillIdles(t *testing.T) {
	var logs syncBuffer
	f := newChatFixture(t, func(c *session.Config) {
		c.Log = slog.New(slog.NewTextHandler(&logs, nil))
	})
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	f.emit(provider.Event{Kind: provider.EvBackgroundTurnStarted})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	testutil.Eventually(t, "the background turn runs", 10*time.Second, func() bool {
		s, _ := state(f.m, f.id)
		return busy(&s)
	})
	ss := f.p.session(f.id)
	ss.mu.Lock()
	ss.cancelErr = provider.ErrNoTurn
	ss.mu.Unlock()
	if err := f.m.Cancel(context.Background(), f.id); err != nil {
		t.Fatalf("Cancel = %v", err)
	}
	if s, _ := state(f.m, f.id); busy(&s) {
		t.Fatalf("still working after the cancel: %+v", s)
	}
	out := logs.String()
	for _, want := range []string{
		`msg="background turn opened" session=` + f.id + ` from=transcript state=ready`,
		`msg=session.cancel session=` + f.id + ` state=processing turn_origin=background interrupt_sent=false`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("log lacks %q:\n%s", want, out)
		}
	}
}

// A prompt that could not be typed opened no turn: the session goes back
// to idle (instead of staying processing until a cancel), with no «turn
// finished», and the error says why.
func TestSendPromptNotTypedIdles(t *testing.T) {
	var logs syncBuffer
	f := newChatFixture(t, func(c *session.Config) {
		c.Log = slog.New(slog.NewTextHandler(&logs, nil))
	})
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	ss := f.p.session(f.id)
	ss.mu.Lock()
	ss.sendErr = errors.New("the agent's terminal is not attached")
	ss.mu.Unlock()
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "hola", MessageID: "C1"}); err == nil {
		t.Fatal("SendPrompt did not fail")
	}
	if s, _ := state(f.m, f.id); busy(&s) || s.AwaitingReplySince != nil {
		t.Fatalf("still working, or waiting for the user, after a prompt not typed: %+v", s)
	}
	if want := `msg="session state" session=` + f.id + ` from=processing to=ready input=promptNotSent`; !strings.Contains(logs.String(), want) {
		t.Fatalf("log lacks %q:\n%s", want, logs.String())
	}
}

// A Claude Code prompt whose terminal did not take input (its tty stayed
// canonical past the raw-mode wait, tuihooks.ErrTerminalNotReading) is a
// typing failure like any other: SendPrompt returns it, the prompt's
// record goes, the turn it opened goes back with no «turn finished», and
// the client gets the error notice. It is not taken for a busy agent or
// for the user typing (which DeliverMessage would try again).
func TestSendPromptIntoATerminalNotReading(t *testing.T) {
	var logs syncBuffer
	f := newChatFixture(t, func(c *session.Config) {
		c.Log = slog.New(slog.NewTextHandler(&logs, nil))
	})
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	ss := f.p.session(f.id)
	ss.mu.Lock()
	ss.sendErr = fmt.Errorf("typing the prompt: %w", tuihooks.ErrTerminalNotReading)
	ss.mu.Unlock()
	err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "hola", MessageID: "C1"})
	if !errors.Is(err, tuihooks.ErrTerminalNotReading) {
		t.Fatalf("SendPrompt = %v, want ErrTerminalNotReading", err)
	}
	if n := f.m.Provenance().Len(f.id); n != 0 {
		t.Fatalf("%d prompts still recorded", n)
	}
	if s, _ := state(f.m, f.id); busy(&s) || s.AwaitingReplySince != nil {
		t.Fatalf("still working, or waiting for the user, after a prompt not typed: %+v", s)
	}
	if want := `msg="session state" session=` + f.id + ` from=processing to=ready input=promptNotSent`; !strings.Contains(logs.String(), want) {
		t.Fatalf("log lacks %q:\n%s", want, logs.String())
	}
	ctx := testutil.Context(t, 10*time.Second)
	for {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("no error notice: %v", err)
		}
		if n, ok := ev.Frame.(*koewire.EngineNotice); ok && n.Level == koewire.EngineNoticeLevelError && strings.Contains(n.Message.Text, tuihooks.ErrTerminalNotReading.Error()) {
			break
		}
	}
}

// A cancel may stop the prompt while the engine is still typing it (before
// its Enter). The user asked for it, so the provider's provider.ErrNoTurn is
// no failure of session.send: it answers ok, nothing reached the agent, the
// session is ready with no «Needs you», and the prompt shows as discarded.
func TestPromptStoppedByACancelBeforeItsEnter(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	ss := f.p.session(f.id)
	ss.mu.Lock()
	ss.sendErr = fmt.Errorf("a cancel stopped the prompt before it was sent: %w", provider.ErrNoTurn)
	ss.mu.Unlock()
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "trabajo largo", MessageID: "C1"}); err != nil {
		t.Fatalf("SendPrompt stopped by a cancel: %v", err)
	}
	f.settled(t)
	if st := f.m.StateOf(f.id); st != session.StateReady {
		t.Fatalf("state %s, want ready", st)
	}
	if s, _ := state(f.m, f.id); busy(&s) || s.AwaitingReplySince != nil {
		t.Fatalf("still working, or waiting for the user, after a prompt stopped by a cancel: %+v", s)
	}
	discarded := false
	for _, it := range f.page(t, "", "", 0).Items {
		discarded = discarded || (it.ID == "C1" && it.User != nil && it.User.Delivery == koewire.ChatUserDeliveryDiscarded)
	}
	if !discarded {
		t.Fatal("the prompt stopped before its Enter is not shown discarded")
	}
}

// A prompt the agent held behind a dialog of its own (SendPrompt took it)
// that could not be typed once the dialog closed (provider.EvPromptFailed)
// goes back as one not typed at once does: the turn it opened ends with no
// «turn finished», its record goes and the error says why. It stayed
// processing for good.
func TestHeldPromptNotTypedIdles(t *testing.T) {
	var logs syncBuffer
	f := newChatFixture(t, func(c *session.Config) {
		c.Log = slog.New(slog.NewTextHandler(&logs, nil))
	})
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "hola", MessageID: "C1"}); err != nil {
		t.Fatal(err)
	}
	waitState(t, f.m, f.id, session.StateProcessing)
	if n := f.m.Provenance().Len(f.id); n != 1 {
		t.Fatalf("%d prompts recorded", n)
	}
	f.emit(provider.Event{Kind: provider.EvPromptFailed, Text: "hola", MessageID: "C1", Message: "the terminal went away", TurnOpened: true})
	waitState(t, f.m, f.id, session.StateReady)
	if want := `msg="session state" session=` + f.id + ` from=processing to=ready input=promptNotSent`; !strings.Contains(logs.String(), want) {
		t.Fatalf("log lacks %q:\n%s", want, logs.String())
	}
	if s, _ := state(f.m, f.id); s.AwaitingReplySince != nil {
		t.Fatal("«turn finished» for a prompt never typed")
	}
	if n := f.m.Provenance().Len(f.id); n != 0 {
		t.Fatalf("%d prompts still recorded", n)
	}
	ctx := testutil.Context(t, 10*time.Second)
	for {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("no error notice: %v", err)
		}
		if n, ok := ev.Frame.(*koewire.EngineNotice); ok && n.Level == koewire.EngineNoticeLevelError && strings.Contains(n.Message.Text, "the terminal went away") {
			break
		}
	}
	if !strings.Contains(logs.String(), `msg="prompt not typed" session=`+f.id+` message_id=C1`) {
		t.Fatalf("not logged:\n%s", logs.String())
	}
}

// testClock is the session's injectable clock (Config.Now).
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// working waits until the session works, with the turn origin want.
func working(t *testing.T, f *chatFixture, want koewire.TurnOrigin) {
	t.Helper()
	testutil.Eventually(t, "working, "+string(want), 10*time.Second, func() bool {
		s, _ := state(f.m, f.id)
		return s.Activity == koewire.SessionActivityWorking && s.TurnOrigin != nil && *s.TurnOrigin == want
	})
}

// A cancelled turn does not end on a clock: the session stays cancelling, in
// the same turn, until the agent's own end signal, however far the clock
// moves. A late event of the turn is then never taken for a new one.
func TestCancelledTurnWaitsForTheAgentsEnd(t *testing.T) {
	clock := newTestClock()
	f := newChatFixture(t, func(c *session.Config) { c.Now = clock.Now })
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	f.emit(provider.Event{Kind: provider.EvBackgroundTurnStarted})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	working(t, f, koewire.TurnOriginBackground)
	if err := f.m.Cancel(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	waitState(t, f.m, f.id, session.StateCancelling)
	working(t, f, koewire.TurnOriginBackground)

	// The interrupt is still taking effect: a tool of the main thread
	// belongs to the same turn, past 30 s.
	clock.advance(45 * time.Second)
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "t1"})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "t1", Success: true})
	clock.advance(45 * time.Second)
	working(t, f, koewire.TurnOriginBackground)
	if f.m.StateOf(f.id) != session.StateCancelling {
		t.Fatalf("state %s, want cancelling", f.m.StateOf(f.id))
	}
	// The agent's interrupted end: idle, not waiting for the user.
	f.emit(provider.Event{Kind: provider.EvToolRejected, Text: "[Request interrupted by user]"})
	waitState(t, f.m, f.id, session.StateReady)
	if s, _ := state(f.m, f.id); s.AwaitingReplySince != nil || s.TurnOrigin != nil {
		t.Fatalf("after the interrupted end: %+v", s)
	}
}

// A cancel that came too late: the agent finishes the turn anyway, and its
// Stop ends the cancelling state as a finished turn, «Needs you».
func TestCancelledTurnFinishedAnyway(t *testing.T) {
	clock := newTestClock()
	f := newChatFixture(t, func(c *session.Config) { c.Now = clock.Now })
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "hola", MessageID: "C1"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "hola", MessageID: "C1"})
	testutil.Eventually(t, "the prompt delivered", 10*time.Second, func() bool {
		s, _ := state(f.m, f.id)
		return s.AwaitingReplySince == nil
	})
	if err := f.m.Cancel(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	waitState(t, f.m, f.id, session.StateCancelling)
	if s, _ := state(f.m, f.id); s.AwaitingReplySince != nil {
		t.Fatal("waiting for the user right after the cancel")
	}
	clock.advance(time.Minute)
	f.emit(provider.Event{Kind: provider.EvResponse, Text: "Ya estaba hecho", ID: "r1"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	waitState(t, f.m, f.id, session.StateReady)
	testutil.Eventually(t, "the Stop ends the turn, «Needs you»", 10*time.Second, func() bool {
		s, _ := state(f.m, f.id)
		return s.AwaitingReplySince != nil
	})
	// A cancel after the turn ended sends nothing.
	n := f.p.session(f.id).interrupts()
	if err := f.m.Cancel(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	if got := f.p.session(f.id).interrupts(); got != n {
		t.Fatalf("%d interrupts sent to an idle agent", got-n)
	}
	if st := f.m.StateOf(f.id); st != session.StateReady {
		t.Fatalf("state %s after a late cancel", st)
	}
}

// Cancelling again sends the interrupt again and keeps the one turn.
func TestCancelTwice(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "hola", MessageID: "C1"}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.m.Cancel(context.Background(), f.id); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.p.session(f.id).interrupts(); n != 2 {
		t.Fatalf("%d interrupts, want 2", n)
	}
	waitState(t, f.m, f.id, session.StateCancelling)
	working(t, f, koewire.TurnOriginUser)
}

// When writing the interrupt fails, the turn is unchanged and the error is
// returned: the agent is still working.
func TestCancelWriteFailureKeepsTheTurn(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	waitState(t, f.m, f.id, session.StateProcessing)
	ss := f.p.session(f.id)
	ss.mu.Lock()
	ss.cancelErr = errors.New("the terminal is closed")
	ss.mu.Unlock()
	if err := f.m.Cancel(context.Background(), f.id); err == nil {
		t.Fatal("Cancel did not fail")
	}
	if st := f.m.StateOf(f.id); st != session.StateProcessing {
		t.Fatalf("state %s, want processing", st)
	}
	working(t, f, koewire.TurnOriginUser)
}

// engine.log traces a turn: the prompt the engine typed (with its origin
// and the state it found), every change of state with the input that made
// it, and every input the table refuses, once, with the state that refused
// it (here an end of turn with no turn open).
func TestTurnTraceInTheLog(t *testing.T) {
	var logs syncBuffer
	f := newChatFixture(t, func(c *session.Config) {
		c.Log = slog.New(slog.NewTextHandler(&logs, nil))
	})
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "[KoeCode] digest", Origin: provenance.Digest()}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	waitState(t, f.m, f.id, session.StateReady)
	f.emit(provider.Event{Kind: provider.EvProcessingFinished}) // a second Stop
	testutil.Eventually(t, "the trace", 10*time.Second, func() bool {
		return strings.Contains(logs.String(), "input refused")
	})
	out := logs.String()
	for _, want := range []string{
		`msg="session state" session=` + f.id + ` from=starting to=ready input=connected(agent)`,
		`msg="prompt typed" session=` + f.id + ` origin=digest state=ready`,
		`msg="session state" session=` + f.id + ` from=ready to=processing input=userPrompt`,
		`msg="session state" session=` + f.id + ` from=processing to=ready input=procEnd`,
		`msg="input refused" session=` + f.id + ` state=ready input=procEnd`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, `msg="input refused"`); n != 1 {
		t.Errorf("%d refused inputs logged, want 1:\n%s", n, out)
	}
}
