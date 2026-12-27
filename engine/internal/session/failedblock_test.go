// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// waitBlocked waits until the session is blocked for reason ("" = with no
// reason) and returns it.
func (f *blockFixture) waitBlocked(t *testing.T, reason koewire.SessionBlockReason) koewire.Session {
	t.Helper()
	var s koewire.Session
	testutil.Eventually(t, "blocked "+string(reason), 10*time.Second, func() bool {
		s, _ = f.m.Session(f.id)
		return blockedFor(s, reason)
	})
	return s
}

// failTurn opens a turn of the agent's and fails it with fail, then ends it
// with end.
func (f *blockFixture) failTurn(fail, end provider.Event) {
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	if fail.Kind != 0 {
		f.emit(fail)
	}
	f.emit(end)
}

// TestFailedTurnBlocks: a turn the agent failed (EvFailed before its end,
// as Codex, OpenCode and ACP report it) blocks the session with the
// structured cause as the reason and its retry time; a failure with no
// structured cause, or one read from the agent's words, blocks with no
// reason.
func TestFailedTurnBlocks(t *testing.T) {
	retry := time.Unix(1_800_003_600, 0)
	for _, c := range []struct {
		name    string
		ev      provider.Event
		reason  koewire.SessionBlockReason
		retryAt bool
	}{
		{"usage limit", provider.Event{External: provider.ExternalUsageLimit, RetryAt: retry}, koewire.SessionBlockReasonUsageLimit, true},
		{"credentials", provider.Event{External: provider.ExternalCredentials}, koewire.SessionBlockReasonCredentials, false},
		{"network", provider.Event{External: provider.ExternalNetwork}, koewire.SessionBlockReasonNetwork, false},
		{"service", provider.Event{External: provider.HTTPStatusCause(503)}, koewire.SessionBlockReasonService, false},
		{"no cause", provider.Event{}, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newBlockFixture(t)
			fail := c.ev
			fail.Kind, fail.Error = provider.EvFailed, koewire.Text{Text: "boom"}
			f.failTurn(fail, provider.Event{Kind: provider.EvProcessingFinished})
			s := f.waitBlocked(t, c.reason)
			if s.Status != koewire.SessionStatusRunning {
				t.Errorf("status %q, want running", s.Status)
			}
			if got := s.WaitingFor.RetryAt != nil; got != c.retryAt {
				t.Errorf("retry_at %v, want set %v", s.WaitingFor.RetryAt, c.retryAt)
			} else if got && *s.WaitingFor.RetryAt != retry.UnixMilli() {
				t.Errorf("retry_at %d, want %d", *s.WaitingFor.RetryAt, retry.UnixMilli())
			}
			if s.WaitingFor.Signal != koewire.WaitSignal(provider.SignalProtocol) {
				t.Errorf("signal %q, want protocol", s.WaitingFor.Signal)
			}
			if b := f.saved(); b == nil || b.Ended {
				t.Errorf("saved block %+v, want a turn's", b)
			}
			// The block's key is what an escalation about it is bound to.
			if o, _ := f.m.OpenRequests(f.id); o.Block != session.AttentionEventOf(s).Key || o.Block == "" {
				t.Errorf("open requests' block %q, want %q", o.Block, session.AttentionEventOf(s).Key)
			}
		})
	}
}

// TestStatusLineEndIsNoBlock: a turn the provider stopped with a status line,
// not a failure (Codex's model silent for too long: only time, no signal of
// the agent's), ends as a normal end of turn: idle, the line in the chat, no
// block.
func TestStatusLineEndIsNoBlock(t *testing.T) {
	f := newBlockFixture(t)
	line := provider.Event{Kind: provider.EvNotification, Source: provider.StatusLineSource, Error: koewire.Text{Text: "The model did not answer"}}
	f.failTurn(line, provider.Event{Kind: provider.EvProcessingFinished})
	testutil.Eventually(t, "idle", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return stateOf(s) == koewire.SessionStateIdle
	})
	if s, _ := f.m.Session(f.id); s.WaitingFor != nil && s.WaitingFor.Kind == koewire.SessionWaitKindBlocked {
		t.Errorf("blocked %+v, want no block", s.WaitingFor)
	}
	if b := f.saved(); b != nil {
		t.Fatalf("saved block %+v, want none", b)
	}
}

// TestStopFailureBlocks: Claude Code's failed end of a turn (StopFailure:
// EvProcessingFinished with Failure and its cause) blocks with the cause,
// from its hook; an unknown code with no reason.
func TestStopFailureBlocks(t *testing.T) {
	for _, c := range []struct {
		cause  provider.ExternalCause
		reason koewire.SessionBlockReason
	}{
		{provider.ExternalUsageLimit, koewire.SessionBlockReasonUsageLimit},
		{"", ""},
	} {
		f := newBlockFixture(t)
		f.failTurn(provider.Event{}, provider.Event{Kind: provider.EvProcessingFinished, Failure: "x", External: c.cause})
		s := f.waitBlocked(t, c.reason)
		if s.WaitingFor.Signal != koewire.WaitSignal(provider.SignalHook) {
			t.Errorf("signal %q, want hook", s.WaitingFor.Signal)
		}
	}
}

// TestFailureCancelledIsNoBlock: a failure the user's cancel brings
// (the turn interrupted after the cancel) leaves no block.
func TestFailureCancelledIsNoBlock(t *testing.T) {
	f := newBlockFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	testutil.Eventually(t, "working", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return stateOf(s) == koewire.SessionStateWorking
	})
	if err := f.m.Cancel(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvFailed, Error: koewire.Text{Text: "aborted"}, External: provider.ExternalService})
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted})
	testutil.Eventually(t, "idle", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return stateOf(s) == koewire.SessionStateIdle
	})
	if b := f.saved(); b != nil {
		t.Fatalf("saved block %+v, want none", b)
	}
}

// TestAgentExitBlocks: an agent that ends by itself, with no orderly end
// of its own, leaves the session stopped and blocked with agent_exited,
// in one projection; it replaces a failed turn's block.
func TestAgentExitBlocks(t *testing.T) {
	f := newBlockFixture(t)
	f.failTurn(provider.Event{Kind: provider.EvFailed, Error: koewire.Text{Text: "x"}, External: provider.ExternalService}, provider.Event{Kind: provider.EvProcessingFinished})
	f.waitBlocked(t, koewire.SessionBlockReasonService)
	f.agentEnds(t)
	s := f.waitBlocked(t, koewire.SessionBlockReasonAgentExited)
	if s.Status != koewire.SessionStatusStopped {
		t.Errorf("status %q, want stopped", s.Status)
	}
	if s.WaitingFor.Signal != koewire.WaitSignal(provider.SignalEngine) {
		t.Errorf("signal %q, want engine", s.WaitingFor.Signal)
	}
	if b := f.saved(); b == nil || !b.Ended || b.Reason != koewire.SessionBlockReasonAgentExited {
		t.Errorf("saved block %+v, want agent_exited", b)
	}
}

// TestOrderlyEndsAreNoBlock: /exit (the agent's own EvEnded before its
// exit), the user's Close and the engine's Shutdown leave the session
// stopped with no block.
func TestOrderlyEndsAreNoBlock(t *testing.T) {
	stopped := func(t *testing.T, f *blockFixture) {
		t.Helper()
		testutil.Eventually(t, "stopped", 10*time.Second, func() bool {
			s, _ := f.m.Session(f.id)
			return s.Status == koewire.SessionStatusStopped
		})
		s, _ := f.m.Session(f.id)
		if s.WaitingFor != nil || f.saved() != nil {
			t.Fatalf("waiting_for %+v, block %+v, want none", s.WaitingFor, f.saved())
		}
	}
	t.Run("exit", func(t *testing.T) {
		f := newBlockFixture(t)
		f.emit(provider.Event{Kind: provider.EvEnded, Reason: "prompt_input_exit"})
		testutil.Eventually(t, "ended", 10*time.Second, func() bool {
			s, _ := f.m.Session(f.id)
			return stateOf(s) != koewire.SessionStateIdle
		})
		f.agentEnds(t)
		stopped(t, f)
	})
	t.Run("exit after a turn block", func(t *testing.T) {
		// /exit is the user stopping the session: the block a failed
		// turn left goes with it.
		f := newBlockFixture(t)
		f.failTurn(provider.Event{Kind: provider.EvFailed, External: provider.ExternalUsageLimit, Error: koewire.Text{Text: "limit"}},
			provider.Event{Kind: provider.EvProcessingFinished})
		f.waitBlocked(t, koewire.SessionBlockReasonUsageLimit)
		f.emit(provider.Event{Kind: provider.EvEnded, Reason: "prompt_input_exit"})
		testutil.Eventually(t, "ended", 10*time.Second, func() bool {
			s, _ := f.m.Session(f.id)
			return stateOf(s) != koewire.SessionStateIdle
		})
		f.agentEnds(t)
		stopped(t, f)
	})
	t.Run("close", func(t *testing.T) {
		f := newBlockFixture(t)
		f.stop(t)
		stopped(t, f)
	})
	t.Run("restart then crash", func(t *testing.T) {
		// An end that restarts in place is no orderly end: a crash after
		// it is still a crash.
		f := newBlockFixture(t)
		f.emit(provider.Event{Kind: provider.EvEnded, Restart: true})
		f.agentEnds(t)
		f.waitBlocked(t, koewire.SessionBlockReasonAgentExited)
	})
	t.Run("shutdown", func(t *testing.T) {
		f := newBlockFixture(t)
		if err := f.m.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		if b := f.saved(); b != nil {
			t.Fatalf("block %+v, want none", b)
		}
	})
}

// TestFailedStartBlocks: an agent that does not start leaves the session
// blocked with agent_exited; the next start that
// works clears it.
func TestFailedStartBlocks(t *testing.T) {
	f := newBlockFixture(t)
	f.stop(t)
	f.p.openErr = errors.New("no agent")
	if err := f.m.Resume(context.Background(), f.id); err == nil {
		t.Fatal("resume worked, want the open's error")
	}
	s := f.waitBlocked(t, koewire.SessionBlockReasonAgentExited)
	if s.Status != koewire.SessionStatusStopped {
		t.Errorf("status %q, want stopped", s.Status)
	}
	f.p.openErr = nil
	f.start(t)
	if b := f.saved(); b != nil {
		t.Fatalf("block %+v after a start, want none", b)
	}
}

func TestFailedStartRequiresSignIn(t *testing.T) {
	f := newBlockFixture(t)
	f.stop(t)
	f.p.openErr = &provider.StartError{Err: provider.ErrAgentNotSignedIn}
	for range 2 {
		if err := f.m.Resume(context.Background(), f.id); !errors.Is(err, provider.ErrAgentNotSignedIn) {
			t.Fatalf("resume: %v", err)
		}
		f.waitBlocked(t, koewire.SessionBlockReasonCredentials)
		if b := f.saved(); b == nil || !b.Ended || b.Reason != koewire.SessionBlockReasonCredentials {
			t.Fatalf("saved block %+v", b)
		}
	}
	f.p.openErr = nil
	f.start(t)
	if b := f.saved(); b != nil {
		t.Fatalf("block after sign-in: %+v", b)
	}
}

// TestBlockedSessionTakesInput: a session blocked by a failed turn is not
// held by its block: the input gate lets the engine's messages in as to
// an idle session.
func TestBlockedSessionTakesInput(t *testing.T) {
	f := newBlockFixture(t)
	f.failTurn(provider.Event{Kind: provider.EvFailed, Error: koewire.Text{Text: "x"}, External: provider.ExternalUsageLimit}, provider.Event{Kind: provider.EvProcessingFinished})
	s := f.waitBlocked(t, koewire.SessionBlockReasonUsageLimit)
	if h := f.m.CanTakeInput(f.id); !h.OK() {
		t.Fatalf("holds %q, want none", h)
	}
	if !session.Idle(s) {
		t.Fatalf("Idle false for %+v", s.WaitingFor)
	}
	// The stub never acknowledges: only the typing is checked.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if notNow, _ := f.m.DeliverMessage(ctx, f.id, session.Delivery{Text: "go on", Origin: provenance.Session("s-api", "API")}); notNow != "" {
		t.Fatalf("deliver: not now (%v)", notNow)
	}
	st := f.p.session(f.id)
	st.mu.Lock()
	typed := len(st.prompts)
	st.mu.Unlock()
	if typed == 0 {
		t.Fatal("nothing typed to the blocked session")
	}
}

// agentEnds ends the agent by itself and waits until its session's stop
// has finished (its files written), so that nothing writes to the test's
// folders once it ends.
func (f *blockFixture) agentEnds(t *testing.T) {
	t.Helper()
	f.p.session(f.id).end()
	if err := f.m.Wait(testutil.Context(t, 10*time.Second), f.id); err != nil {
		t.Fatal(err)
	}
}
