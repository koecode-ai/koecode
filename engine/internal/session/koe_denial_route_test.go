// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"encoding/json"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// koeTurnWithDenial runs a turn of Koe's in which its agent's auto mode
// denies the last call: the turn's end
// leaves Koe's session blocked with auto_mode_denied. end false leaves the
// turn open, for the caller to end.
func (r *routeRig) koeTurnWithDenial(end bool) {
	rm := json.RawMessage(`{"command":"rm -rf $TMPDIR/go-build*"}`)
	r.emit(r.koe, provider.Event{Kind: provider.EvProcessingStarted})
	r.emit(r.koe, provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_clean"})
	r.emit(r.koe, provider.Event{Kind: provider.EvToolFinished, Tool: "Bash", ToolUseID: "tu_clean", Success: true})
	r.emit(r.koe, provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_rm", Input: rm})
	r.emit(r.koe, provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_rm", Input: rm, Reason: "Destructive or Unwanted Actions"})
	if end {
		r.emit(r.koe, provider.Event{Kind: provider.EvProcessingFinished})
	}
}

// sTurnEnded waits until the end of a turn of r's session S has a route,
// and returns it with the reason the log gives.
func (r *routeRig) sTurnEnded(t *testing.T) session.AttentionRouteOf {
	t.Helper()
	var a session.AttentionRouteOf
	testutil.Eventually(t, "S's turn end routed", 10*time.Second, func() bool {
		a, _ = r.m.AttentionRoute(r.s)
		return a.Kind == session.AttentionTurnEnded && attention(r.m, r.s) != ""
	})
	return a
}

// Koe's agent's auto mode denies its last call and Koe ends
// its turn, which blocks Koe's session with
// auto_mode_denied. Were that block a wait for the user, every turn's end
// of the sessions Koe supervises would go to the user instead, where a
// turn's end does not sound, until the user wrote to Koe. A denial is
// Koe's guard at work within a turn Koe ended by itself: its agent takes
// the next event as usual, so Koe stays available. The block is still
// Koe's alert to the user. The supervised session's turn ends before,
// while or after Koe's own ends, and in every order it reaches Koe.
func TestKoeAutoModeDenialKeepsKoeAvailable(t *testing.T) {
	for _, when := range []string{"after", "together", "during"} {
		t.Run(when, func(t *testing.T) {
			r := newRouteRig(t, true)
			r.takes.Store(true)
			r.emit(r.s, provider.Event{Kind: provider.EvProcessingStarted})
			switch when {
			case "after":
				r.koeTurnWithDenial(true)
				testutil.Eventually(t, "Koe blocked by the denial", 10*time.Second, func() bool {
					return blockedFor(r.koeSession(), koewire.SessionBlockReasonAutoModeDenied)
				})
				r.emit(r.s, provider.Event{Kind: provider.EvProcessingFinished})
			case "together":
				r.koeTurnWithDenial(false)
				r.emit(r.koe, provider.Event{Kind: provider.EvProcessingFinished})
				r.emit(r.s, provider.Event{Kind: provider.EvProcessingFinished})
			case "during":
				r.koeTurnWithDenial(false)
				r.emit(r.s, provider.Event{Kind: provider.EvProcessingFinished})
				r.sTurnEnded(t)
				r.emit(r.koe, provider.Event{Kind: provider.EvProcessingFinished})
			}
			a := r.sTurnEnded(t)
			testutil.Eventually(t, "Koe blocked by the denial", 10*time.Second, func() bool {
				return blockedFor(r.koeSession(), koewire.SessionBlockReasonAutoModeDenied)
			})
			if a.Route != koewire.QuestionRouteKoe || attention(r.m, r.s) != koewire.QuestionRouteKoe {
				t.Fatalf("S's turn end went to %q (%+v), want Koe; log:\n%s", attention(r.m, r.s), a, r.logs.String())
			}
			if av := r.m.KoeAvailability(); !av.Available {
				t.Fatalf("Koe blocked by a denial of its auto mode is not available: %+v", av)
			}
			// Koe's own block is still the user's: the denial's alert.
			if attention(r.m, r.koe) != koewire.QuestionRouteUser {
				t.Fatalf("Koe's block routed %q, want the user's", attention(r.m, r.koe))
			}
			// Nothing moves the turn's end to the user while Koe is free.
			if n := r.m.ReleaseKoeAttention(); n != 0 {
				t.Fatalf("released %d events with Koe blocked by a denial", n)
			}
		})
	}
}
