// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/session"
)

// Auto-resolve of the items that wait for a session's permission or question:
// each is bound to one request id and closes when that id is no longer open,
// judged from a fake lookup of the open ids.

// openFacts looks the sessions up in open; a session missing from it does
// not exist.
func openFacts(open map[string]session.OpenRequests) ResolveFacts {
	return ResolveFacts{Session: func(id string) (session.OpenRequests, bool) {
		o, ok := open[id]
		return o, ok
	}}
}

// boundTo is the cause of an item tied to session s1's request of kind,
// bound to request.
func boundTo(kind RequestKind, request string) DecisionCause {
	return DecisionCause{SessionID: "s1", Request: kind, RequestID: new(request)}
}

func checkOne(t *testing.T, it Decision, facts ResolveFacts) ([]Resolution, []Binding) {
	t.Helper()
	var b DecisionBook
	mustPost(t, &b, it)
	var r AutoResolver
	return r.Check(b.Open(), facts)
}

// An item posted while tu_1 is open is bound to it (the oldest open request
// of its kind) and stays open while tu_1 is.
func TestAutoResolveBindsToTheOldestRequestOfItsKind(t *testing.T) {
	open := map[string]session.OpenRequests{"s1": {Running: true, Permissions: []string{"tu_1", "tu_2"}, Questions: []string{"q_1"}}}
	facts := openFacts(open)
	if got := BindRequest(DecisionCause{SessionID: "s1", Request: RequestPermission}, facts); got != "tu_1" {
		t.Errorf("permission bound to %q, want tu_1", got)
	}
	if got := BindRequest(DecisionCause{SessionID: "s1", Request: RequestQuestion}, facts); got != "q_1" {
		t.Errorf("question bound to %q, want q_1", got)
	}
	if got := BindRequest(DecisionCause{SessionID: "s9", Request: RequestPermission}, facts); got != "" {
		t.Errorf("missing session bound to %q", got)
	}
	due, binds := checkOne(t, userAction("Aprobar el permiso", "s1", t0, boundTo(RequestPermission, "tu_1")), facts)
	if len(due) != 0 || len(binds) != 0 {
		t.Fatalf("tu_1 still open: resolved %v, bound %v", due, binds)
	}
}

// tu_1 is answered and tu_2 opens before the next check: the item resolves,
// though the session still has a permission open.
func TestAutoResolveANewerRequestDoesNotKeepTheItemOpen(t *testing.T) {
	facts := openFacts(map[string]session.OpenRequests{"s1": {Running: true, Permissions: []string{"tu_2"}}})
	it := userAction("Aprobar el permiso", "s1", t0, boundTo(RequestPermission, "tu_1"))
	due, _ := checkOne(t, it, facts)
	if len(due) != 1 || due[0].ID != it.ID || due[0].Reason != "the permission was answered" {
		t.Fatalf("got %v, want the item resolved as «the permission was answered»", due)
	}
}

// An item posted with no open request of its kind (bound to nothing) resolves
// at its next check, with no grace, even when a request opened since.
func TestAutoResolveBoundToNothingResolvesAtOnce(t *testing.T) {
	facts := openFacts(map[string]session.OpenRequests{"s1": {Running: true, Permissions: []string{"tu_9"}, Questions: []string{"q_9"}}})
	for event, reason := range map[RequestKind]string{
		RequestPermission: "the permission was answered",
		RequestQuestion:   "the question was answered",
	} {
		due, binds := checkOne(t, userAction("Item", "s1", t0, boundTo(event, "")), facts)
		if len(due) != 1 || due[0].Reason != reason || len(binds) != 0 {
			t.Errorf("%s: resolved %v, bound %v; want %q", event, due, binds, reason)
		}
	}
}

// The resolver keeps nothing between checks, so a fresh one (a restarted
// engine) judges a bound item by its saved id.
func TestAutoResolveFreshResolverKeepsTheBinding(t *testing.T) {
	open := map[string]session.OpenRequests{"s1": {Running: true, Permissions: []string{"tu_1"}}}
	it := userAction("Aprobar el permiso", "s1", t0, boundTo(RequestPermission, "tu_1"))
	if due, _ := checkOne(t, it, openFacts(open)); len(due) != 0 {
		t.Fatalf("resolved while tu_1 is open: %v", due)
	}
	open["s1"] = session.OpenRequests{Running: true}
	if due, _ := checkOne(t, it, openFacts(open)); len(due) != 1 {
		t.Fatalf("tu_1 closed: got %v", due)
	}
}

// An item saved by an older engine, with no binding, is bound on its first
// check to the oldest open request of its kind, or resolved when there is
// none.
func TestAutoResolveBindsAnOlderItemOnItsFirstCheck(t *testing.T) {
	open := map[string]session.OpenRequests{"s1": {Running: true, Permissions: []string{"tu_3", "tu_4"}}}
	old := userAction("Aprobar el permiso", "s1", t0, DecisionCause{Request: RequestPermission})
	due, binds := checkOne(t, old, openFacts(open))
	if len(due) != 0 || !slices.Equal(binds, []Binding{{ID: old.ID, Request: "tu_3"}}) {
		t.Fatalf("resolved %v, bound %v; want bound to tu_3", due, binds)
	}

	var b DecisionBook
	mustPost(t, &b, old)
	if !b.Bind(old.ID, "tu_3") || b.Bind(old.ID, "tu_3") {
		t.Fatal("Bind should change the item once")
	}
	if got, _ := b.Item(old.ID); got.Cause.RequestID == nil || *got.Cause.RequestID != "tu_3" {
		t.Fatalf("saved binding %+v", got.Cause)
	}

	open["s1"] = session.OpenRequests{Running: true, Questions: []string{"q_1"}}
	due, binds = checkOne(t, old, openFacts(open))
	if len(due) != 1 || due[0].Reason != "the permission was answered" || len(binds) != 0 {
		t.Fatalf("no permission open: resolved %v, bound %v", due, binds)
	}
}

// A stopped session and a deleted one each give their own reason.
func TestAutoResolveStoppedAndDeletedSessions(t *testing.T) {
	facts := ResolveFacts{Session: func(id string) (session.OpenRequests, bool) {
		if id == "s2" {
			return session.OpenRequests{Running: false, Questions: []string{"q_1"}}, true
		}
		return session.OpenRequests{}, false
	}}
	var b DecisionBook
	mustPost(t, &b, userAction("Otra", "s2", t0, DecisionCause{Request: RequestQuestion, RequestID: new("q_1")}))
	mustPost(t, &b, userAction("Borrada", "s3", t0, DecisionCause{Request: RequestQuestion}))
	var r AutoResolver
	got, binds := r.Check(b.Open(), facts)
	reasons := []string{}
	for _, g := range got {
		reasons = append(reasons, g.Reason)
	}
	slices.Sort(reasons)
	if !slices.Equal(reasons, []string{"the session no longer exists", "the session stopped"}) || len(binds) != 0 {
		t.Fatalf("stopped and deleted: %v, bound %v", reasons, binds)
	}
}

// A cause bound to a session's block closes when the session shows another
// block or none, and stays while it shows the same one.
func TestAutoResolveBlock(t *testing.T) {
	const block = "blocked:usage_limit:10"
	open := map[string]session.OpenRequests{"s1": {Running: true, Block: block}}
	facts := openFacts(open)

	bound := BindCause(DecisionCause{SessionID: "s1"}, facts)
	if bound.Block != block || bound.RequestID != nil {
		t.Fatalf("session cause bound to %+v", bound)
	}
	if got := BindCause(DecisionCause{SessionID: "s1", Request: RequestQuestion}, facts); got.Block != "" {
		t.Fatalf("a request's item bound to the block %q", got.Block)
	}

	var b DecisionBook
	mustPost(t, &b, userAction("Bloqueada", "s1", t0, bound))
	var r AutoResolver
	if got, _ := r.Check(b.Open(), facts); len(got) != 0 {
		t.Fatalf("resolved while the block holds: %v", got)
	}
	open["s1"] = session.OpenRequests{Running: true, Block: "blocked:usage_limit:20"}
	got, _ := r.Check(b.Open(), facts)
	if len(got) != 1 || got[0].Reason != "the session is no longer blocked" {
		t.Fatalf("after the block changed: %v", got)
	}
	open["s1"] = session.OpenRequests{Running: true, Block: block}
	if got, _ := r.Check(b.Open(), facts); len(got) != 0 {
		t.Fatalf("closed with the original block: %v", got)
	}
}
