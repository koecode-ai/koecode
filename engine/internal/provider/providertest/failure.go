// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The four agents reach the same blocks (the engine's attention model): a
// turn the agent failed leaves its session blocked with the reason of its
// structured cause, and an agent that ended by itself leaves it blocked
// with agent_exited. The session layer decides both from the provider's
// events (session.FailureReason, session.ExitReason); these checks hold
// each provider's events to them.

// CheckFailedTurn checks the events of a turn the agent failed, up to its
// end: one failure (EvFailed before the end, or the end's own Failure),
// whose block reason is want ("" for a failure that gives none), and the
// end, last.
func CheckFailedTurn(t testing.TB, evs []provider.Event, want koewire.SessionBlockReason) {
	t.Helper()
	if len(evs) == 0 || evs[len(evs)-1].Kind != provider.EvProcessingFinished {
		t.Fatalf("the failed turn did not end: %s", kindNames(evs))
	}
	var failures []provider.Event
	for _, ev := range evs {
		if ev.Kind == provider.EvFailed || ev.Kind == provider.EvProcessingFinished && ev.Failure != "" {
			failures = append(failures, ev)
		}
	}
	if len(failures) != 1 {
		t.Fatalf("%d failures in the turn %s, want one", len(failures), kindNames(evs))
	}
	if got := session.FailureReason(failures[0]); got != want {
		t.Errorf("block reason %q (cause %q), want %q", got, failures[0].External, want)
	}
}

// CheckExited checks the events of a session whose agent ended by itself,
// up to its end: it gave no orderly end, so the session is left blocked
// with agent_exited.
func CheckExited(t testing.TB, evs []provider.Event) {
	t.Helper()
	if got := session.ExitReason(evs); got != koewire.SessionBlockReasonAgentExited {
		t.Errorf("block reason %q of the agent's exit, want %q; events %s", got, koewire.SessionBlockReasonAgentExited, kindNames(evs))
	}
}

// CheckOrderlyExit checks the events of a session whose agent ended
// orderly (as with /exit), up to its end: they leave no block.
func CheckOrderlyExit(t testing.TB, evs []provider.Event) {
	t.Helper()
	if got := session.ExitReason(evs); got != "" {
		t.Errorf("block reason %q of an orderly exit, want none; events %s", got, kindNames(evs))
	}
}

// UntilDone is the events of s up to its Done, failing the test when Done
// is not closed in 10 s.
func UntilDone(t testing.TB, s provider.Session) []provider.Event {
	t.Helper()
	var out []provider.Event
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-s.Events():
			if !ok {
				return out
			}
			out = append(out, ev)
		case <-s.Done():
			// Done is closed after the last event was emitted: what is not
			// in the channel now never comes.
			for {
				select {
				case ev, ok := <-s.Events():
					if !ok {
						return out
					}
					out = append(out, ev)
				default:
					return out
				}
			}
		case <-timeout:
			t.Fatalf("Done not closed; events %s", kindNames(out))
		}
	}
}
