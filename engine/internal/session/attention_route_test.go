// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// The rule of a new attention event's route: every reason for attention ×
// footprint × each reason Koe is not available.
func TestRouteAttentionTable(t *testing.T) {
	avail := session.KoeAvailability{Available: true}
	unavailable := []string{session.RouteKoePaused, session.RouteKoeStopped, session.RouteKoeWaiting}
	for _, kind := range []session.AttentionKind{session.AttentionPermission, session.AttentionQuestion, session.AttentionBlocked, session.AttentionTurnEnded} {
		for _, fp := range []bool{false, true} {
			for _, koe := range append([]string{""}, unavailable...) {
				av := avail
				if koe != "" {
					av = session.KoeAvailability{Reason: koe}
				}
				route, reason := session.RouteAttention(kind, fp, av)
				want, wantReason := koewire.QuestionRouteUser, ""
				switch {
				case kind == session.AttentionPermission:
					wantReason = session.RoutePermission
				case !fp:
					wantReason = session.RouteNoFootprint
				case koe != "":
					wantReason = koe
				default:
					want, wantReason = koewire.QuestionRouteKoe, session.RouteOpened
				}
				if route != want || reason != wantReason {
					t.Errorf("kind %d footprint %v koe %q: %q %q, want %q %q", kind, fp, koe, route, reason, want, wantReason)
				}
			}
		}
	}
}

// attention is session id's published attention route ("" for none).
func attention(m *session.Manager, id string) koewire.QuestionRoute {
	s, _ := m.Session(id)
	if s.AttentionRoute == nil {
		return ""
	}
	return *s.AttentionRoute
}

// Koe's availability, the one definition: available; paused; waiting for
// the user; stopped. Each one routes a new question of a session with the
// footprint to the user, published with the question.
func TestKoeAvailabilityReasons(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	if av := r.m.KoeAvailability(); !av.Available {
		t.Fatalf("Koe running and free: %+v", av)
	}
	// Koe's block by its own plans is no wait of Koe's: it follows from
	// the availability, so it never keeps Koe unavailable.
	r.m.SetPlanNeeds(r.koe, []string{"plan-1"}, 0)
	if w, _ := session.WaitOf(r.koeSession()); w != session.WaitBlocked {
		t.Fatalf("Koe not blocked by its plan: %v", w)
	}
	if av := r.m.KoeAvailability(); !av.Available {
		t.Fatalf("Koe blocked by its plan: %+v", av)
	}
	r.m.SetPlanNeeds(r.koe, nil, 0)
	r.takes.Store(false)
	if av := r.m.KoeAvailability(); av.Available || av.Reason != session.RouteKoePaused {
		t.Fatalf("paused: %+v", av)
	}
	r.askQuestion(r.s, "q1", "Which?")
	if pp := r.shown(t, r.s, "q1"); routeOf(pp) != koewire.QuestionRouteUser || attention(r.m, r.s) != koewire.QuestionRouteUser {
		t.Fatalf("paused: pending %q, attention %q", routeOf(pp), attention(r.m, r.s))
	}
	r.takes.Store(true)
	r.emit(r.koe, provider.Event{Kind: provider.EvProcessingStarted})
	r.askPermission(r.koe, "kp")
	r.shown(t, r.koe, "kp")
	if av := r.m.KoeAvailability(); av.Reason != session.RouteKoeWaiting {
		t.Fatalf("Koe waiting: %+v", av)
	}
	if err := r.m.Close(context.Background(), r.koe); err != nil {
		t.Fatal(err)
	}
	if av := r.m.KoeAvailability(); av.Reason != session.RouteKoeStopped {
		t.Fatalf("Koe stopped: %+v", av)
	}
}

// A question routed to Koe goes to the user when Koe stops being
// available (ReleaseKoeAttention) and stays there when Koe is available
// again; the session's next question is Koe's again.
func TestAttentionNoWayBackOnResume(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	r.askQuestion(r.s, "q1", "Which?")
	pp := r.shown(t, r.s, "q1")
	if routeOf(pp) != koewire.QuestionRouteKoe || attention(r.m, r.s) != koewire.QuestionRouteKoe {
		t.Fatalf("pending %q, attention %q; want koe", routeOf(pp), attention(r.m, r.s))
	}
	if n := r.m.ReleaseKoeAttention(); n != 0 {
		t.Fatalf("released %d with Koe available", n)
	}
	r.takes.Store(false)
	if n := r.m.ReleaseKoeAttention(); n != 1 {
		t.Fatalf("released %d with Koe paused, want 1", n)
	}
	if routeOf(r.pending(r.s)) != koewire.QuestionRouteUser || attention(r.m, r.s) != koewire.QuestionRouteUser {
		t.Fatalf("after the pause: pending %q, attention %q", routeOf(r.pending(r.s)), attention(r.m, r.s))
	}
	r.takes.Store(true)
	r.m.ReleaseKoeAttention()
	if a, _ := r.m.AttentionRoute(r.s); a.Route != koewire.QuestionRouteUser {
		t.Fatalf("the route came back to Koe: %+v", a)
	}
	r.emit(r.s, provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "q1", Resolution: provider.PermissionGranted})
	r.askQuestion(r.s, "q2", "And now?")
	if pp := r.shown(t, r.s, "q2"); routeOf(pp) != koewire.QuestionRouteKoe {
		t.Fatalf("the next question: %q, want koe", routeOf(pp))
	}
}

// Losing the footprint moves an event routed to Koe to the user in the
// patch that drops the footprint; one Koe settled stays.
func TestAttentionFootprintLost(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	r.askQuestion(r.s, "q1", "Which?")
	qid := r.shown(t, r.s, "q1").RequestID
	if _, err := r.m.SetKoeFootprint(r.s, new(koewire.SessionKoeFootprintTakenByUser), session.FootprintUserTook); err != nil {
		t.Fatal(err)
	}
	a, _ := r.m.AttentionRoute(r.s)
	if a.Route != koewire.QuestionRouteUser || attention(r.m, r.s) != koewire.QuestionRouteUser || routeOf(r.pending(r.s)) != koewire.QuestionRouteUser {
		t.Fatalf("after the user took it: %+v", a)
	}
	if a.Key != session.QuestionKey(qid) {
		t.Fatalf("key %q, want %q", a.Key, session.QuestionKey(qid))
	}

	r2 := newRouteRig(t, true)
	r2.takes.Store(true)
	r2.askQuestion(r2.s, "q1", "Which?")
	qid2 := r2.shown(t, r2.s, "q1").RequestID
	if !r2.m.SettleAttention(r2.s, session.QuestionKey(qid2)) {
		t.Fatal("not settled")
	}
	if _, err := r2.m.SetKoeFootprint(r2.s, nil, session.FootprintKoeReleased); err != nil {
		t.Fatal(err)
	}
	r2.takes.Store(false)
	r2.m.ReleaseKoeAttention()
	if a, _ := r2.m.AttentionRoute(r2.s); a.Route != koewire.QuestionRouteKoe || !a.Settled {
		t.Fatalf("a settled event moved: %+v", a)
	}
}

// endTurn ends a turn of r's session S and waits until its end is routed
// to want; it is the event's key.
func (r *routeRig) endTurn(t *testing.T, want koewire.QuestionRoute) string {
	t.Helper()
	r.emit(r.s, provider.Event{Kind: provider.EvProcessingStarted})
	r.emit(r.s, provider.Event{Kind: provider.EvProcessingFinished})
	var a session.AttentionRouteOf
	testutil.Eventually(t, "the turn's end routed", 10*time.Second, func() bool {
		a, _ = r.m.AttentionRoute(r.s)
		return a.Kind == session.AttentionTurnEnded && attention(r.m, r.s) == want
	})
	return a.Key
}

// Koe letting a session go (release_session, with or without stop) after
// its turn ended and came to Koe settles that end: Koe dealt with it, so
// the user does not get it again, not even after a restart. The user who
// takes the session instead gets it: Koe did nothing with it.
func TestAttentionReleaseSettlesTurnEnded(t *testing.T) {
	for _, stop := range []bool{false, true} {
		r := newRouteRig(t, true)
		r.takes.Store(true)
		key := r.endTurn(t, koewire.QuestionRouteKoe)
		changed, err := r.m.ReleaseFromKoe(r.s)
		if err != nil || !changed {
			t.Fatalf("stop %v: release = %v, %v", stop, changed, err)
		}
		if got := footprintOf(t, r.m, r.s); got != "" {
			t.Fatalf("stop %v: footprint %q after the release", stop, got)
		}
		if stop {
			if err := r.m.Close(context.Background(), r.s); err != nil {
				t.Fatal(err)
			}
		}
		r.takes.Store(false)
		r.m.ReleaseKoeAttention()
		a, _ := r.m.AttentionRoute(r.s)
		if !stop && (a.Key != key || a.Route != koewire.QuestionRouteKoe || !a.Settled || attention(r.m, r.s) != koewire.QuestionRouteKoe) {
			t.Fatalf("the released turn's end: %+v, published %q", a, attention(r.m, r.s))
		}
		if strings.Contains(r.logs.String(), "attention routed to the user") {
			t.Fatalf("stop %v: the turn's end Koe let go went to the user:\n%s", stop, r.logs.String())
		}
		if rec, _ := r.m.Store().Session(r.s); rec.Attention == nil || rec.Attention.Key != key ||
			rec.Attention.Route != koewire.QuestionRouteKoe || !rec.Attention.Settled {
			t.Fatalf("stop %v: saved route %+v", stop, rec.Attention)
		}
	}

	r := newRouteRig(t, true)
	r.takes.Store(true)
	r.endTurn(t, koewire.QuestionRouteKoe)
	if _, err := r.m.TakeFromKoe(r.s); err != nil {
		t.Fatal(err)
	}
	if a, _ := r.m.AttentionRoute(r.s); a.Route != koewire.QuestionRouteUser || a.Settled {
		t.Fatalf("the user took the session: %+v, want the turn's end theirs", a)
	}
}

// What still waits for someone when Koe lets the session go, an open
// question, goes to the user with the footprint.
func TestAttentionReleasePassesQuestion(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	r.askQuestion(r.s, "q1", "Which?")
	qid := r.shown(t, r.s, "q1").RequestID
	if _, err := r.m.ReleaseFromKoe(r.s); err != nil {
		t.Fatal(err)
	}
	a, _ := r.m.AttentionRoute(r.s)
	if a.Key != session.QuestionKey(qid) || a.Route != koewire.QuestionRouteUser || a.Settled ||
		attention(r.m, r.s) != koewire.QuestionRouteUser || routeOf(r.pending(r.s)) != koewire.QuestionRouteUser {
		t.Fatalf("the open question after the release: %+v", a)
	}
	if !strings.Contains(r.logs.String(), `reason="footprint lost"`) {
		t.Fatalf("the move is not logged:\n%s", r.logs.String())
	}
}

// The user's mark stays: releasing a session the user took changes
// nothing, and its event stays theirs.
func TestAttentionReleaseKeepsUsersTake(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	r.endTurn(t, koewire.QuestionRouteKoe)
	if _, err := r.m.TakeFromKoe(r.s); err != nil {
		t.Fatal(err)
	}
	changed, err := r.m.ReleaseFromKoe(r.s)
	if err != nil || changed {
		t.Fatalf("release of a session the user took = %v, %v", changed, err)
	}
	if got := footprintOf(t, r.m, r.s); got != string(koewire.SessionKoeFootprintTakenByUser) {
		t.Fatalf("footprint %q, want the user's take kept", got)
	}
	if a, _ := r.m.AttentionRoute(r.s); a.Route != koewire.QuestionRouteUser || a.Settled {
		t.Fatalf("the user's event: %+v", a)
	}
}

// A turn that ends in a session with the footprint is an attention event
// of its own, routed to Koe in the patch that brings awaiting_reply_since;
// a new turn ends it, and the route goes with it.
func TestAttentionTurnEnded(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	r.emit(r.s, provider.Event{Kind: provider.EvProcessingStarted})
	r.emit(r.s, provider.Event{Kind: provider.EvProcessingFinished})
	testutil.Eventually(t, "the turn's end routed", 10*time.Second, func() bool {
		return attention(r.m, r.s) == koewire.QuestionRouteKoe
	})
	a, _ := r.m.AttentionRoute(r.s)
	if a.Kind != session.AttentionTurnEnded {
		t.Fatalf("event %+v, want an ended turn", a)
	}
	s, _ := r.m.Session(r.s)
	if s.AwaitingReplySince == nil || s.AttentionRoutedAt == nil {
		t.Fatalf("awaiting_reply_since %v, attention_routed_at %v", s.AwaitingReplySince, s.AttentionRoutedAt)
	}
	r.emit(r.s, provider.Event{Kind: provider.EvProcessingStarted})
	testutil.Eventually(t, "the route gone with the event", 10*time.Second, func() bool {
		return attention(r.m, r.s) == ""
	})
}

// Each turn's end is an event of its own, with its own key: a background
// turn (a prompt the user did not write) after an ended turn, which asks
// a question and ends, ends with a new key, so it is routed as a new event
// and never takes the earlier end's route or alert id.
func TestAttentionTurnEndedKeyPerTurn(t *testing.T) {
	r := newRouteRig(t, false)
	ended := func(what string) string {
		t.Helper()
		var key string
		testutil.Eventually(t, what, 10*time.Second, func() bool {
			a, ok := r.m.AttentionRoute(r.s)
			key = a.Key
			return ok && a.Kind == session.AttentionTurnEnded
		})
		return key
	}
	r.emit(r.s, provider.Event{Kind: provider.EvProcessingStarted})
	r.emit(r.s, provider.Event{Kind: provider.EvProcessingFinished})
	first := ended("the first turn's end")

	r.clock.set(r.clock.now().Add(time.Minute))
	r.emit(r.s, provider.Event{Kind: provider.EvBackgroundTurnStarted, HookName: "UserPromptSubmit"})
	r.askQuestion(r.s, "q1", "Which?")
	r.shown(t, r.s, "q1")
	r.emit(r.s, provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "q1", Resolution: provider.PermissionGranted})
	r.emit(r.s, provider.Event{Kind: provider.EvProcessingFinished})
	if second := ended("the second turn's end"); second == first {
		t.Fatalf("the second turn's end kept the first one's key %q", first)
	}
}

func TestAutoDenialRecoveryRoute(t *testing.T) {
	for _, tc := range []struct {
		name, sub string
		success   bool
		want      session.AttentionKind
	}{
		{"recovered", "", true, session.AttentionTurnEnded},
		{"failed fallback", "", false, session.AttentionBlocked},
		{"subagent", "sub", true, session.AttentionBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRouteRig(t, true)
			r.takes.Store(true)
			emit := func(e provider.Event) { r.emit(r.s, e) }
			emit(provider.Event{Kind: provider.EvProcessingStarted})
			denial := provider.Event{Kind: provider.EvPermissionDenied, ToolUseID: "first", Tool: "commandExecution"}
			emit(denial)
			emit(provider.Event{Kind: provider.EvToolStarted, ToolUseID: "next", Tool: "read", SubagentID: tc.sub})
			emit(provider.Event{Kind: provider.EvToolFinished, ToolUseID: "next", Tool: "read", Success: tc.success, SubagentID: tc.sub})
			denial.Reason = "late rationale"
			emit(denial)
			emit(provider.Event{Kind: provider.EvResponse, Text: "summary"})
			emit(provider.Event{Kind: provider.EvProcessingFinished})
			testutil.Eventually(t, "routed", 10*time.Second, func() bool { return attention(r.m, r.s) == koewire.QuestionRouteKoe })
			a, _ := r.m.AttentionRoute(r.s)
			if a.Kind != tc.want {
				t.Fatalf("route %+v, want %v", a, tc.want)
			}
			for _, it := range r.m.RecentChat(r.s) {
				if it.Assistant != nil && it.Assistant.Text == "summary" {
					return
				}
			}
			t.Fatal("missing summary")
		})
	}
}
