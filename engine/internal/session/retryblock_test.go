// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// retrying is the agent's own retry of its turn after cause, trying again
// at at (zero: not said).
func retrying(cause provider.ExternalCause, at time.Time) provider.Event {
	return provider.Event{Kind: provider.EvRetrying, External: cause, RetryAt: at}
}

// TestRetryBlockCauses: a usage limit, a service failure or no answer
// blocks the session during a retry. Credentials or no cause leave the
// turn working. The block keeps its start and retry times.
func TestRetryBlockCauses(t *testing.T) {
	at := time.Unix(1_800_003_600, 0)
	for _, c := range []struct {
		name   string
		ev     provider.Event
		reason koewire.SessionBlockReason
	}{
		{"usage limit", retrying(provider.ExternalUsageLimit, at), koewire.SessionBlockReasonUsageLimit},
		{"service", retrying(provider.ExternalService, at), koewire.SessionBlockReasonService},
		{"network", retrying(provider.ExternalNetwork, at), koewire.SessionBlockReasonNetwork},
		{"credentials", retrying(provider.ExternalCredentials, at), ""},
		{"no cause", retrying("", at), ""},
	} {
		b, ok := session.RetryBlock(c.ev, 42)
		if ok != (c.reason != "") || b.Reason != c.reason {
			t.Errorf("%s: block %+v %v, want reason %q", c.name, b, ok, c.reason)
			continue
		}
		if ok && (b.Since != 42 || b.RetryAt != at.UnixMilli() || b.Signal != provider.SignalProtocol || b.Ended) {
			t.Errorf("%s: block %+v", c.name, b)
		}
	}
}

// TestRetryBlocksWhileItLasts: the agent's retry after its limit blocks
// the running session with the reason, retry_at and the protocol's signal,
// without saving it; the turn's next activity (output, a tool) or its end
// leaves working or idle.
func TestRetryBlocksWhileItLasts(t *testing.T) {
	at := time.Unix(1_800_003_600, 0)
	for _, c := range []struct {
		name  string
		next  provider.Event
		state koewire.SessionState
	}{
		{"output", provider.Event{Kind: provider.EvResponse, Text: "hi"}, koewire.SessionStateWorking},
		{"tool", provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "t1"}, koewire.SessionStateWorking},
		{"turn end", provider.Event{Kind: provider.EvProcessingFinished}, koewire.SessionStateIdle},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newBlockFixture(t)
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			f.emit(retrying(provider.ExternalUsageLimit, at))
			s := f.waitBlocked(t, koewire.SessionBlockReasonUsageLimit)
			if s.Status != koewire.SessionStatusRunning {
				t.Errorf("status %q, want running", s.Status)
			}
			if s.WaitingFor.RetryAt == nil || *s.WaitingFor.RetryAt != at.UnixMilli() {
				t.Errorf("retry_at %v, want %d", s.WaitingFor.RetryAt, at.UnixMilli())
			}
			if s.WaitingFor.Signal != koewire.WaitSignal(provider.SignalProtocol) {
				t.Errorf("signal %q, want protocol", s.WaitingFor.Signal)
			}
			if b := f.saved(); b != nil {
				t.Errorf("saved block %+v: a retry is never saved", b)
			}
			f.emit(c.next)
			f.waitState(t, c.state, "")
		})
	}
}

// TestRetryAgainKeepsSince: a turn that retries again stays blocked since
// its first retry, with the new retry time.
func TestRetryAgainKeepsSince(t *testing.T) {
	f := newBlockFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(retrying(provider.ExternalService, time.Time{}))
	first := f.waitBlocked(t, koewire.SessionBlockReasonService)
	at := time.Unix(1_800_007_200, 0)
	f.emit(retrying(provider.ExternalService, at))
	var s koewire.Session
	testutil.Eventually(t, "the new retry_at", 10*time.Second, func() bool {
		s, _ = f.m.Session(f.id)
		return blockedFor(s, koewire.SessionBlockReasonService) && s.WaitingFor.RetryAt != nil && *s.WaitingFor.RetryAt == at.UnixMilli()
	})
	if first.WaitingFor.Since == nil || s.WaitingFor.Since == nil || *s.WaitingFor.Since != *first.WaitingFor.Since {
		t.Errorf("since %v, want the first retry's %v", s.WaitingFor.Since, first.WaitingFor.Since)
	}
}

// TestRetryThenFinalFailure: a retry the agent gives up on ends in its
// final failure, whose saved block replaces it.
func TestRetryThenFinalFailure(t *testing.T) {
	f := newBlockFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(retrying(provider.ExternalService, time.Time{}))
	f.waitBlocked(t, koewire.SessionBlockReasonService)
	f.emit(provider.Event{Kind: provider.EvFailed, Error: koewire.Text{Text: "unauthorized"}, External: provider.ExternalCredentials})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	f.waitBlocked(t, koewire.SessionBlockReasonCredentials)
	if b := f.saved(); b == nil || b.Reason != koewire.SessionBlockReasonCredentials {
		t.Fatalf("saved block %+v, want the final failure's", b)
	}
}

// TestNetworkRetryThenFailure: an agent with no network (Codex's and
// OpenCode's retries of no answer, then their final failure, or Codex's
// stall after its retries) blocks its session for lack of network while it
// retries, live, then with its failure, saved.
func TestNetworkRetryThenFailure(t *testing.T) {
	f := newBlockFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(retrying(provider.ExternalNetwork, time.Time{}))
	s := f.waitBlocked(t, koewire.SessionBlockReasonNetwork)
	if s.WaitingFor.Signal != koewire.WaitSignal(provider.SignalProtocol) || f.saved() != nil {
		t.Fatalf("retry block %+v, saved %+v", s.WaitingFor, f.saved())
	}
	f.emit(provider.Event{Kind: provider.EvFailed, Error: koewire.Text{Text: "Codex cannot reach the model"}, External: provider.ExternalNetwork})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	testutil.Eventually(t, "the failure's block saved", 10*time.Second, func() bool {
		b := f.saved()
		return b != nil && b.Reason == koewire.SessionBlockReasonNetwork
	})
	f.waitBlocked(t, koewire.SessionBlockReasonNetwork)
}

// TestRetryEndsWithTheSession: the agent that ends while it retries
// leaves agent_exited, not the retry.
func TestRetryEndsWithTheSession(t *testing.T) {
	f := newBlockFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(retrying(provider.ExternalUsageLimit, time.Time{}))
	f.waitBlocked(t, koewire.SessionBlockReasonUsageLimit)
	f.agentEnds(t)
	s := f.waitBlocked(t, koewire.SessionBlockReasonAgentExited)
	if s.Status != koewire.SessionStatusStopped {
		t.Errorf("status %q, want stopped", s.Status)
	}
}
