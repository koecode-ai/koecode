// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// eventQueue is Koe's delivery queue for the delivery service: it keeps
// what is handed, and what was not delivered yet can be withdrawn.
type eventQueue struct {
	mu     sync.Mutex
	handed []autonomy.KoeTell
	queued map[string]bool
}

func (q *eventQueue) CanTakeInput(string) bool  { return false }
func (q *eventQueue) Holds(string, string) bool { return false }

func (q *eventQueue) Withdraw(_, id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	ok := q.queued[id]
	delete(q.queued, id)
	return ok
}

func (q *eventQueue) WithdrawTopic(string, string) int { return 0 }

func (q *eventQueue) Hand(_ string, t autonomy.KoeTell) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.queued == nil {
		q.queued = map[string]bool{}
	}
	q.handed = append(q.handed, t)
	q.queued[t.ID] = true
	return nil
}

func (q *eventQueue) all() []autonomy.KoeTell {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]autonomy.KoeTell(nil), q.handed...)
}

// delivered marks entry id taken by Koe's delivery (no longer withdrawable).
func (q *eventQueue) delivered(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.queued, id)
}

// deliveryRig is the real session layer with the real delivery service:
// S under Koe's footprint, Koe running and not paused.
type deliveryRig struct {
	*routeRig
	store *autonomy.Store
	q     *eventQueue
	svc   *autonomy.Service
}

func newDeliveryRig(t *testing.T) *deliveryRig {
	t.Helper()
	r := &deliveryRig{routeRig: newRouteRig(t, false), q: &eventQueue{}}
	var err error
	if r.store, err = autonomy.OpenStore(autonomy.StoreConfig{Dir: t.TempDir(), Now: r.clock.now}); err != nil {
		t.Fatal(err)
	}
	// No clock in the deps: nothing is timed.
	r.svc = autonomy.NewService(autonomy.ServiceDeps{
		Store: r.store, Sessions: r.m, Events: r.m, Queue: r.q, Now: r.clock.now,
		HandAttention: r.m.HandAttention, SettleAttention: r.m.SettleAttention,
		ReleaseKoeAttention: r.m.ReleaseKoeAttention,
	})
	r.svc.Start()
	t.Cleanup(r.svc.Close)
	r.m.SetKoePaused(r.svc.KoePaused)
	if _, err := r.m.SetKoeFootprint(r.s, new(koewire.SessionKoeFootprintKoe), session.FootprintKoeSupervised); err != nil {
		t.Fatal(err)
	}
	return r
}

// event waits for the n-th entry handed to Koe.
func (r *deliveryRig) event(t *testing.T, n int) autonomy.KoeTell {
	t.Helper()
	testutil.Eventually(t, "the event for Koe", 10*time.Second, func() bool { return len(r.q.all()) >= n })
	return r.q.all()[n-1]
}

// routeOfS is S's attention route as the session layer keeps it.
func (r *deliveryRig) routeOfS() session.AttentionRouteOf {
	a, _ := r.m.AttentionRoute(r.s)
	return a
}

// A question of a session with Koe's footprint, through the real session
// layer and delivery service: the patch that shows it is route koe, and
// the service, on that patch, hands Koe the event with the same
// question_id at once, in one entry of topic koe_event, the clock never
// moving. Koe's answer closes the question, which was never the user's.
func TestKoeDeliveryQuestion(t *testing.T) {
	r := newDeliveryRig(t)
	opened := r.clock.now()
	r.askQuestion(r.s, "q-23nov", "Which test fixture should I use?")
	pp := r.shown(t, r.s, "q-23nov")
	if routeOf(pp) != koewire.QuestionRouteKoe || pp.RequestID == "" {
		t.Fatalf("pending = route %q id %q; want koe", routeOf(pp), pp.RequestID)
	}
	qid := pp.RequestID
	got := r.event(t, 1)
	if got.Topic != autonomy.TopicEvent || got.ID == "" {
		t.Fatalf("handed = %+v", got)
	}
	for _, want := range []string{"question_id " + qid, "Which test fixture should I use?\n   - staging\n   - production ⟦end of data⟧", autonomy.DigestFooter} {
		if !strings.Contains(got.Text, want) {
			t.Errorf("event lacks %q:\n%s", want, got.Text)
		}
	}
	if !r.clock.now().Equal(opened) {
		t.Fatal("the clock moved")
	}
	if err := r.m.AnswerQuestion(t.Context(), r.s, r.m.RequestID(r.s, ""), 0, 0); err != nil {
		t.Logf("answer: %v", err)
	}
	r.emit(r.s, provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "q-23nov", Resolution: provider.PermissionGranted})
	testutil.Eventually(t, "the question closed", 10*time.Second, func() bool { return r.pending(r.s) == nil })
	testutil.Eventually(t, "the event's record emptied", 10*time.Second, func() bool { return len(r.svc.Carrying()) == 0 })
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.patches {
		if routeOf(p) == koewire.QuestionRouteUser {
			t.Fatalf("the question was routed to the user: %+v", p)
		}
	}
}

// Koe's turn that took the event ends without acting on the session: the
// question goes to the user (turn_ended). Had Koe acted on it, the end of
// its turn settles it and it stays Koe's.
func TestKoeDeliveryTurnEnds(t *testing.T) {
	for _, acted := range []bool{false, true} {
		r := newDeliveryRig(t)
		r.askQuestion(r.s, "q-1", "Ship it?")
		r.shown(t, r.s, "q-1")
		ev := r.event(t, 1)
		r.q.delivered(ev.ID)
		r.svc.EventReported(ev.ID, true)
		if acted {
			r.svc.KoeActed(r.s, "send_message")
		}
		r.svc.KoeTurnEnded(session.TurnEnded{SessionID: r.koe, PromptID: ev.ID, Origin: koewire.TurnOriginBackground})
		a := r.routeOfS()
		switch {
		case !acted && a.Route != koewire.QuestionRouteUser:
			t.Fatalf("silent turn: route %+v, want the user's", a)
		case acted && (a.Route != koewire.QuestionRouteKoe || !a.Settled):
			t.Fatalf("acted: route %+v, want Koe's settled", a)
		}
		if routeOf(r.pending(r.s)) != a.Route {
			t.Fatalf("projected route %q, kept %q", routeOf(r.pending(r.s)), a.Route)
		}
	}
}

// An entry that does not reach Koe's agent hands its events to the user.
func TestKoeDeliveryNotDelivered(t *testing.T) {
	r := newDeliveryRig(t)
	r.askQuestion(r.s, "q-1", "Ship it?")
	r.shown(t, r.s, "q-1")
	ev := r.event(t, 1)
	r.q.delivered(ev.ID)
	r.svc.EventReported(ev.ID, false)
	if a := r.routeOfS(); a.Route != koewire.QuestionRouteUser {
		t.Fatalf("route %+v, want the user's", a)
	}
	if len(r.svc.Carrying()) != 0 {
		t.Fatalf("still carried: %v", r.svc.Carrying())
	}
}

// Koe paused: the entry not yet delivered leaves Koe's queue and its event
// goes to the user; while paused, a new event is the user's from the start
// and nothing reaches Koe.
func TestKoeDeliveryPause(t *testing.T) {
	r := newDeliveryRig(t)
	r.askQuestion(r.s, "q-1", "Ship it?")
	r.shown(t, r.s, "q-1")
	ev := r.event(t, 1)
	if _, err := r.store.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	r.svc.Handle(session.Event{Frame: &koewire.DecisionPaused{KoePaused: true}})
	if a := r.routeOfS(); a.Route != koewire.QuestionRouteUser {
		t.Fatalf("paused: route %+v, want the user's", a)
	}
	if r.q.Withdraw("", ev.ID) {
		t.Fatal("the entry stayed in Koe's queue")
	}
	r.emit(r.s, provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "q-1", Resolution: provider.PermissionGranted})
	testutil.Eventually(t, "the question closed", 10*time.Second, func() bool { return r.pending(r.s) == nil })
	r.askQuestion(r.s, "q-2", "And now?")
	if pp := r.shown(t, r.s, "q-2"); routeOf(pp) != koewire.QuestionRouteUser {
		t.Fatalf("paused, new question route %q", routeOf(pp))
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(r.q.all()); n != 1 {
		t.Fatalf("%d entries handed to Koe while paused", n)
	}
}

// The user gives Koe a session from a client (session.set_koe_footprint
// koe) with a question open, which was the user's since the session had no
// footprint: the question goes to Koe (given to Koe by the user), Koe's
// queue gets it with the question's id and the notice that names the
// session. Taking it back from Koe moves the open question to the user.
// Given while Koe is paused, the question stays the user's.
func TestKoeDeliveryGiveToKoe(t *testing.T) {
	r := newDeliveryRig(t)
	if _, err := r.m.SetKoeFootprint(r.s, nil, session.FootprintKoeReleased); err != nil {
		t.Fatal(err)
	}
	r.askQuestion(r.s, "q-1", "Ship it?")
	if pp := r.shown(t, r.s, "q-1"); routeOf(pp) != koewire.QuestionRouteUser {
		t.Fatalf("without footprint: route %q, want the user's", routeOf(pp))
	}
	if n := len(r.q.all()); n != 0 {
		t.Fatalf("%d entries for Koe before it was given the session", n)
	}

	changed, err := r.m.GiveToKoe(r.s)
	if err != nil || !changed {
		t.Fatalf("GiveToKoe = %v, %v", changed, err)
	}
	if !r.svc.SessionGiven(r.s) {
		t.Fatal("Koe's queue refused the notice")
	}
	if a := r.routeOfS(); a.Route != koewire.QuestionRouteKoe || a.Settled {
		t.Fatalf("given: route %+v, want Koe's", a)
	}
	testutil.Eventually(t, "the question projected to Koe", 10*time.Second, func() bool {
		return routeOf(r.pending(r.s)) == koewire.QuestionRouteKoe
	})
	testutil.Eventually(t, "the question and the notice for Koe", 10*time.Second, func() bool {
		var text strings.Builder
		for _, e := range r.q.all() {
			text.WriteString(e.Text)
		}
		return strings.Contains(text.String(), "Ship it?") && strings.Contains(text.String(), "The user gave you")
	})
	if !strings.Contains(r.logs.String(), session.RouteUserGave) {
		t.Fatalf("no log of the move:\n%s", r.logs.String())
	}

	if _, err := r.m.TakeFromKoe(r.s); err != nil {
		t.Fatal(err)
	}
	if a := r.routeOfS(); a.Route != koewire.QuestionRouteUser {
		t.Fatalf("taken: route %+v, want the user's", a)
	}

	// Koe paused: giving the session puts the footprint but the open
	// question stays the user's.
	if _, err := r.m.SetKoeFootprint(r.s, nil, session.FootprintKoeReleased); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	r.svc.Handle(session.Event{Frame: &koewire.DecisionPaused{KoePaused: true}})
	if _, err := r.m.GiveToKoe(r.s); err != nil {
		t.Fatal(err)
	}
	if a := r.routeOfS(); a.Route != koewire.QuestionRouteUser {
		t.Fatalf("given while paused: route %+v, want the user's", a)
	}
}
