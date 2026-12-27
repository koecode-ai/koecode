// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/turngate"
	"koecode.ai/engine/internal/wire/koewire"
)

// The queue's tests run on a frozen clock: deliveries follow only the
// fake engine's signals (its acknowledgement, its gate's changes, its
// turns' ends). The clock moves only for the pace limit; nothing expires.

const (
	idA     = "0d000000-0000-4000-8000-00000000000a"
	idB     = "0d000000-0000-4000-8000-00000000000b"
	idC     = "0d000000-0000-4000-8000-00000000000c"
	idD     = "0d000000-0000-4000-8000-00000000000d"
	idKoe   = "0d000000-0000-4000-8000-00000000000e"
	idWeb   = "0d000000-0000-4000-8000-0000000000aa"
	idMac   = "0d000000-0000-4000-8000-0000000000bb"
	idOther = "0d000000-0000-4000-8000-0000000000cc"
)

// delivered is a delivery the fake engine's agent took.
type delivered struct {
	to string
	session.Delivery
}

// engine is a fake of the sessions, their input gate, their turns and the
// delivery entry. An acknowledged delivery opens a turn that holds the
// gate (HoldTurn) until endTurn.
type engine struct {
	mu       sync.Mutex
	sessions map[string]koewire.Session
	order    []string
	holds    map[string]session.InputHolds
	got      []delivered
	calls    int
	inputs   map[int]func(string)
	turns    map[int]func(session.TurnEnded)
	next     int
	// answer, when set, answers a delivery instead of the agent.
	answer func(id string, d session.Delivery) (session.NotNow, error)
	// ackOnly: an acknowledged delivery shows nothing yet, its gate stays
	// open (an agent that acknowledges before its snapshot changes).
	ackOnly bool
	// open are the stopped sessions still open, which the engine reopens
	// (session.Manager.IsOpen).
	open map[string]bool
}

func newEngine() *engine {
	web, mac := idWeb, idMac
	e := &engine{sessions: map[string]koewire.Session{}, holds: map[string]session.InputHolds{},
		inputs: map[int]func(string){}, turns: map[int]func(session.TurnEnded){}, open: map[string]bool{}}
	e.add(idA, "alpha", &web)
	e.add(idB, "beta", &web)
	e.add(idC, "worker", &web)
	e.add(idD, "worker", &mac)
	return e
}

func (e *engine) add(id, name string, project *string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sessions[id] = koewire.Session{ID: id, Name: name, ProjectID: project, Status: koewire.SessionStatusRunning,
		Activity: koewire.SessionActivityIdle, ProviderCapabilities: []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging}}
	e.order = append(e.order, id)
}

func (e *engine) update(id string, fn func(*koewire.Session)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[id]
	fn(&s)
	e.sessions[id] = s
}

func (e *engine) Session(id string) (koewire.Session, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.sessions[ids.Norm(id)]
	return s, ok
}

func (e *engine) Sessions() []koewire.Session {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]koewire.Session, 0, len(e.order))
	for _, id := range e.order {
		out = append(out, e.sessions[id])
	}
	return out
}

func (e *engine) IsOpen(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.open[ids.Norm(id)]
}

// setOpen marks whether stopped session id is still open and, as the
// engine does when it closes a session, raises the gate's change signal.
func (e *engine) setOpen(id string, on bool) {
	e.mu.Lock()
	e.open[id] = on
	e.mu.Unlock()
	e.setHolds(id, e.CanTakeInput(id))
}

func (e *engine) Project(id string) (koewire.Project, bool) {
	switch id {
	case idWeb:
		return koewire.Project{ID: id, Name: "Web"}, true
	case idMac:
		return koewire.Project{ID: id, Name: "Mac"}, true
	}
	return koewire.Project{}, false
}

func (e *engine) CanTakeInput(id string) session.InputHolds {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.sessions[ids.Norm(id)]
	if !ok || s.Status == koewire.SessionStatusStopped {
		return session.HoldNotRunning
	}
	return e.holds[ids.Norm(id)]
}

func (e *engine) WatchInput(fn func(string)) func() {
	e.mu.Lock()
	defer e.mu.Unlock()
	k := e.next
	e.next++
	e.inputs[k] = fn
	return func() {
		e.mu.Lock()
		delete(e.inputs, k)
		e.mu.Unlock()
	}
}

func (e *engine) WatchTurns(fn func(session.TurnEnded)) func() {
	e.mu.Lock()
	defer e.mu.Unlock()
	k := e.next
	e.next++
	e.turns[k] = fn
	return func() {
		e.mu.Lock()
		delete(e.turns, k)
		e.mu.Unlock()
	}
}

// setHolds changes what holds session id and raises the gate's change
// signal.
func (e *engine) setHolds(id string, h session.InputHolds) {
	e.mu.Lock()
	e.holds[id] = h
	fns := slices.Collect(mapValues(e.inputs))
	e.mu.Unlock()
	for _, fn := range fns {
		fn(id)
	}
}

// endTurn ends session id's turn, which took the messages msgIDs: the
// turn-ended signal, then the gate's change.
func (e *engine) endTurn(id string, msgIDs ...string) {
	e.mu.Lock()
	e.holds[id] = 0
	fns := slices.Collect(mapValues(e.turns))
	e.mu.Unlock()
	for _, fn := range fns {
		fn(session.TurnEnded{SessionID: id, MessageIDs: msgIDs, Origin: koewire.TurnOriginBackground, Outcome: session.OutcomeFinished})
	}
	e.setHolds(id, 0)
}

func mapValues[K comparable, V any](m map[K]V) func(func(V) bool) {
	return func(yield func(V) bool) {
		for _, v := range m {
			if !yield(v) {
				return
			}
		}
	}
}

func (e *engine) deliver(_ context.Context, id string, d session.Delivery) (session.NotNow, error) {
	e.mu.Lock()
	e.calls++
	answer := e.answer
	if answer == nil {
		s, ok := e.sessions[ids.Norm(id)]
		switch {
		case !ok:
			e.mu.Unlock()
			return "", session.ErrNotFound
		case s.Status == koewire.SessionStatusStopped:
			e.mu.Unlock()
			return session.NotNowStopped, nil
		case e.holds[ids.Norm(id)] != 0:
			e.mu.Unlock()
			return session.NotNowBusy, nil
		}
	}
	e.mu.Unlock()
	// The gates let it: it is about to be typed, as session.DeliverMessage
	// does.
	if d.Typing != nil {
		if err := d.Typing(); err != nil {
			return "", fmt.Errorf("%w: %w", session.ErrNotTyped, err)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if answer != nil {
		return answer(id, d)
	}
	if !e.ackOnly {
		e.holds[ids.Norm(id)] = session.HoldTurn
	}
	e.got = append(e.got, delivered{to: ids.Norm(id), Delivery: d})
	return "", nil
}

func (e *engine) delivered() []delivered {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.got)
}

func (e *engine) texts(to string) []string {
	var out []string
	for _, d := range e.delivered() {
		if d.to == to {
			out = append(out, d.Text)
		}
	}
	return out
}

// last is the last delivery to session to.
func (e *engine) last(t *testing.T, to string) delivered {
	t.Helper()
	var out []delivered
	for _, d := range e.delivered() {
		if d.to == to {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		t.Fatalf("nothing delivered to %s", to)
	}
	return out[len(out)-1]
}

// clock is a frozen test clock.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// rig is a service over a fake engine and a frozen clock, with what it
// reported and published.
type rig struct {
	e       *engine
	c       *clock
	s       *messages.Service
	cfg     messages.Config
	mu      sync.Mutex
	reports []messages.Report
	notices []*koewire.EngineNotice
	// queues are the session.queue_changed published.
	queues []*koewire.SessionQueueChanged
}

func (r *rig) Publish(ev session.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch f := ev.Frame.(type) {
	case *koewire.EngineNotice:
		r.notices = append(r.notices, f)
	case *koewire.SessionQueueChanged:
		r.queues = append(r.queues, f)
	}
}

// queueEvents are the session.queue_changed published for session id.
func (r *rig) queueEvents(id string) []*koewire.SessionQueueChanged {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*koewire.SessionQueueChanged
	for _, q := range r.queues {
		if q.SessionID == id {
			out = append(out, q)
		}
	}
	return out
}

func (r *rig) reported() []messages.Report {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.reports)
}

func newRig(t *testing.T, e *engine, opts ...func(*messages.Config)) *rig {
	t.Helper()
	r := &rig{e: e, c: &clock{now: time.Unix(1_000_000, 0)}}
	r.cfg = messages.Config{Sessions: e, Input: e, Deliver: e.deliver, Now: r.c.Now, Publisher: r,
		Report: func(rep messages.Report) {
			r.mu.Lock()
			r.reports = append(r.reports, rep)
			r.mu.Unlock()
		}}
	for _, o := range opts {
		o(&r.cfg)
	}
	r.start(t)
	return r
}

// start makes and starts a service over r's config (again after restart).
func (r *rig) start(t *testing.T) {
	t.Helper()
	s, err := messages.New(r.cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.s = s
	s.Start()
	t.Cleanup(s.Close)
	s.Settle()
}

// restart closes the service and makes another over the same file.
func (r *rig) restart(t *testing.T) {
	t.Helper()
	r.s.Close()
	r.start(t)
}

// Every rejection answers at once with its reason, and none starts or
// reaches a session.
func TestSendRejects(t *testing.T) {
	e := newEngine()
	e.add(idOther, "plain", nil)
	e.update(idOther, func(s *koewire.Session) { s.ProviderCapabilities = nil })
	stopped := "0d000000-0000-4000-8000-0000000000ff"
	e.add(stopped, "sleeper", nil)
	e.update(stopped, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	s := newRig(t, e).s
	ctx := context.Background()
	for _, tc := range []struct {
		from, to, text string
		want           messages.Reason
	}{
		{idA, "beta", "  \n ", messages.ReasonEmpty},
		{idA, "ALPHA", "hi", messages.ReasonSelf},
		{idA, idA, "hi", messages.ReasonSelf},
		{idA, "nobody", "hi", messages.ReasonUnknown},
		{idA, "worker", "hi", messages.ReasonAmbiguous},
		{idA, "sleeper", "hi", messages.ReasonStopped},
		{idA, "plain", "hi", messages.ReasonNoCapability},
		{"0d000000-0000-4000-8000-000000000999", "beta", "hi", messages.ReasonNoSender},
	} {
		r := s.Send(ctx, tc.from, tc.to, tc.text)
		if r.Outcome != messages.Rejected || r.Reason != tc.want {
			t.Errorf("send %q to %q: %+v, want rejected %s", tc.text, tc.to, r, tc.want)
		}
	}
	if e.calls != 0 || s.Pending(stopped) != 0 {
		t.Fatalf("a rejected message reached the entry (%d calls)", e.calls)
	}
	if sn, _ := e.Session(stopped); sn.Status != koewire.SessionStatusStopped {
		t.Fatalf("the stopped session was started")
	}
}

// One resolver: id, name in any case, project/name, a leading @; two
// sessions with one name are never picked between.
func TestResolve(t *testing.T) {
	e := newEngine()
	for to, want := range map[string]string{
		strings.ToUpper(idB): idB, "BETA": idB, "@alpha": idA, "web/Worker": idC, "mac/worker": idD, " Mac/WORKER ": idD,
	} {
		r := session.ResolveRecipient(e.Sessions(), e, to)
		if !r.Found || r.Session.ID != want {
			t.Errorf("resolve %q: %+v, want %s", to, r, want)
		}
	}
	r := session.ResolveRecipient(e.Sessions(), e, "worker")
	if r.Found || len(r.Candidates) != 2 || r.Candidates[0].Address != "Web/worker" || r.Candidates[1].Address != "Mac/worker" ||
		r.Candidates[0].ID != idC || r.Candidates[1].Project != "Mac" {
		t.Fatalf("ambiguous: %+v", r)
	}
	// Two sessions of one project with one name: only the id tells them apart.
	web := idWeb
	e.add(idOther, "Worker", &web)
	r = session.ResolveRecipient(e.Sessions(), e, "web/worker")
	if r.Found || len(r.Candidates) != 2 || r.Candidates[0].Address != idC || r.Candidates[1].Address != idOther {
		t.Fatalf("ambiguous within a project: %+v", r)
	}
	if r := session.ResolveRecipient(e.Sessions(), e, ""); r.Found || len(r.Candidates) != 0 {
		t.Fatalf("empty recipient: %+v", r)
	}
}

// A target that can take input gets the message now, marked as another
// session's, under a message id of its own; «delivered» means its agent
// acknowledged it.
func TestSendDelivers(t *testing.T) {
	e := newEngine()
	s := newRig(t, e).s
	r := s.Send(context.Background(), idA, "beta", "  hello  ")
	if r.Outcome != messages.Delivered || r.To.ID != idB {
		t.Fatalf("send: %+v", r)
	}
	got := e.delivered()
	if len(got) != 1 || got[0].Text != "hello" || got[0].Origin.Kind != provenance.KindSession || got[0].Origin.SenderID != idA || got[0].ID == "" {
		t.Fatalf("delivered %+v", got)
	}
	if s.Pending(idB) != 0 {
		t.Fatalf("a delivered message is still queued")
	}
}

// The defect the turn grace hid: an agent acknowledges a message before
// its snapshot or its gate shows the turn. The second message waits for
// the turn-ended signal of the first one's id, and for no other turn's,
// with the clock frozen.
func TestNextWaitsForTheTurnEndedSignal(t *testing.T) {
	e := newEngine()
	e.ackOnly = true
	r := newRig(t, e)
	ctx := context.Background()
	if res := r.s.Send(ctx, idA, "beta", "one"); res.Outcome != messages.Delivered {
		t.Fatalf("one: %+v", res)
	}
	first := e.last(t, idB).ID
	if res := r.s.Send(ctx, idA, "beta", "two"); res.Outcome != messages.Queued {
		t.Fatalf("two went into the first one's turn: %+v", res)
	}
	// The gate changes and another turn ends: neither is the first one's.
	e.setHolds(idB, 0)
	e.endTurn(idB, "some-other-message")
	e.endTurn(idB)
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"one"}) {
		t.Fatalf("two went before the first one's turn ended: %q", got)
	}
	e.endTurn(idB, first)
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatalf("after the first one's turn: %q", got)
	}
}

// Koe in a turn has a peer message, a plan's notice and a wake digest
// queued: each goes after the turn before it ends, one per turn, in the
// order queued, each with its provenance.
func TestOnePerTurnInQueueOrder(t *testing.T) {
	e := newEngine()
	e.add(idKoe, "Koe", nil)
	e.setHolds(idKoe, session.HoldTurn)
	r := newRig(t, e)
	ctx := context.Background()
	if res := r.s.Send(ctx, idA, idKoe, "from alpha"); res.Outcome != messages.Queued {
		t.Fatalf("message: %+v", res)
	}
	if res := r.s.Queue(ctx, messages.Entry{Target: idKoe, Text: "[KoeCode] plan notice", Kind: messages.KindNotice,
		Origin: provenance.Plan("plan-1")}); res.Outcome != messages.Queued {
		t.Fatalf("notice: %+v", res)
	}
	if res := r.s.Queue(ctx, messages.Entry{Target: idKoe, Text: "[KoeCode] digest", Kind: messages.KindDigest,
		Origin: provenance.Digest()}); res.Outcome != messages.Queued {
		t.Fatalf("digest: %+v", res)
	}
	// Koe's own turn (the user's) ends.
	e.endTurn(idKoe)
	r.s.Settle()
	want := []string{"from alpha", "[KoeCode] plan notice", "[KoeCode] digest"}
	for i := range want {
		if got := e.texts(idKoe); !slices.Equal(got, want[:i+1]) {
			t.Fatalf("turn %d: %q", i+1, got)
		}
		// The gate opening alone lets nothing more in.
		e.setHolds(idKoe, 0)
		r.s.Settle()
		if got := e.texts(idKoe); len(got) != i+1 {
			t.Fatalf("two in one turn: %q", got)
		}
		e.endTurn(idKoe, e.last(t, idKoe).ID)
		r.s.Settle()
	}
	got := e.delivered()
	if got[0].Origin.Kind != provenance.KindSession || got[1].Origin != provenance.Plan("plan-1") || got[2].Origin.Kind != provenance.KindDigest {
		t.Fatalf("origins %+v", got)
	}
	// The entries with no session sender are reported delivered.
	reps := r.reported()
	if len(reps) != 2 || !reps[0].Delivered || reps[0].Entry.Kind != messages.KindNotice || reps[1].Entry.Kind != messages.KindDigest {
		t.Fatalf("reports %+v", reps)
	}
}

// Several senders at once: every message arrives, one per turn, each
// sender's in the order it sent them (run with -count=20 -race).
func TestQueueSeveralSenders(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	r := newRig(t, e)
	const each = 5
	senders := []string{idA, idC, idD}
	var wg sync.WaitGroup
	for _, from := range senders {
		wg.Go(func() {
			for i := range each {
				if res := r.s.Send(context.Background(), from, idB, fmt.Sprintf("%s#%d", from, i)); res.Outcome == messages.Rejected {
					t.Errorf("rejected: %+v", res)
				}
			}
		})
	}
	wg.Wait()
	e.endTurn(idB)
	r.s.Settle()
	total := each * len(senders)
	for n := 1; n <= total; n++ {
		if got := len(e.texts(idB)); got != n {
			t.Fatalf("turn %d: %d messages", n, got)
		}
		e.endTurn(idB, e.last(t, idB).ID)
		r.s.Settle()
	}
	next := map[string]int{}
	for _, text := range e.texts(idB) {
		from, i, _ := strings.Cut(text, "#")
		if want := fmt.Sprint(next[from]); i != want {
			t.Fatalf("%s's message %s before %s: %q", from, i, want, e.texts(idB))
		}
		next[from]++
	}
}

// The queue is kept across a restart: the same entries go in the same
// order, each with its provenance, exactly once.
func TestRestartKeepsOrderProvenanceAndOnce(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	path := filepath.Join(t.TempDir(), "messages", messages.FileName)
	r := newRig(t, e, func(c *messages.Config) { c.Path = path })
	ctx := context.Background()
	r.s.Send(ctx, idA, "beta", "from alpha")
	r.s.SendWith(ctx, idC, "beta", "from koe", messages.SendOptions{Origin: provenance.Koe("log-7")})
	r.s.Queue(ctx, messages.Entry{Target: idB, Text: "[KoeCode] notice", Kind: messages.KindNotice, Origin: provenance.Plan("p")})
	r.s.Queue(ctx, messages.Entry{Target: idB, Text: "first prompt", Kind: messages.KindFirstPrompt, Origin: provenance.App()})
	r.restart(t)
	if n := r.s.Pending(idB); n != 4 {
		t.Fatalf("%d entries after the restart", n)
	}
	e.endTurn(idB)
	r.s.Settle()
	for range 4 {
		e.endTurn(idB, e.last(t, idB).ID)
		// A second restart mid-way delivers nothing twice.
		r.restart(t)
		e.endTurn(idB)
		r.s.Settle()
	}
	got := e.delivered()
	texts := make([]string, len(got))
	for i, d := range got {
		texts[i] = d.Text
	}
	if !slices.Equal(texts, []string{"from alpha", "from koe", "[KoeCode] notice", "first prompt"}) {
		t.Fatalf("delivered %q", texts)
	}
	if got[0].Origin != provenance.Session(idA, "alpha") || got[1].Origin != provenance.Koe("log-7") ||
		got[2].Origin != provenance.Plan("p") || got[3].Origin != provenance.App() {
		t.Fatalf("origins %+v", got)
	}
	if r.s.Pending(idB) != 0 {
		t.Fatalf("entries left: %d", r.s.Pending(idB))
	}
}

// An entry whose delivery began when the engine stopped may have reached
// the agent: after the restart it is reported (a log line, an engine
// notice, its sender's notice) and never typed again.
func TestInFlightAtLoadIsReportedNotRetyped(t *testing.T) {
	e := newEngine()
	path := filepath.Join(t.TempDir(), messages.FileName)
	entered := make(chan struct{})
	e.answer = func(string, session.Delivery) (session.NotNow, error) {
		close(entered)
		return "", nil
	}
	r := newRig(t, e, func(c *messages.Config) {
		c.Path = path
		// The agent never acknowledges before the engine stops.
		c.Deliver = func(ctx context.Context, id string, d session.Delivery) (session.NotNow, error) {
			e.deliver(ctx, id, d)
			<-ctx.Done()
			return "", &session.DeliveryError{SessionID: id, MessageID: d.ID, Reason: session.ErrNotAcknowledged}
		}
	})
	e.setHolds(idB, session.HoldTurn)
	r.s.Send(context.Background(), idA, "beta", "cut off")
	e.setHolds(idB, 0)
	<-entered
	r.s.Close()
	e.mu.Lock()
	e.answer = nil
	e.mu.Unlock()
	r.cfg.Deliver = e.deliver
	r.start(t)
	e.endTurn(idB)
	e.endTurn(idA)
	r.s.Settle()
	if got := e.texts(idB); len(got) != 0 {
		t.Fatalf("typed again after the restart: %q", got)
	}
	if notice := e.texts(idA); len(notice) != 1 || !strings.Contains(notice[0], "never typed twice") || !strings.Contains(notice[0], "cut off") {
		t.Fatalf("sender's notice %q", notice)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.notices) != 1 || r.notices[0].SessionID == nil || *r.notices[0].SessionID != idB {
		t.Fatalf("engine notices %+v", r.notices)
	}
}

// An entry the drain before an exit holds was never typed: the engine
// exits with it still queued, not in flight, and after the restart it is
// delivered once, with no notice to its sender. Whether the wait ends with
// the service's context or with the gate closed for the exit.
func TestDrainHeldEntryIsDeliveredAfterTheRestart(t *testing.T) {
	for _, tc := range []struct {
		name string
		held func(ctx context.Context, entered chan struct{}) error
	}{
		{"context ends", func(ctx context.Context, entered chan struct{}) error {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		}},
		{"gate closed", func(_ context.Context, entered chan struct{}) error {
			close(entered)
			return turngate.ErrClosed
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEngine()
			path := filepath.Join(t.TempDir(), messages.FileName)
			entered := make(chan struct{})
			r := newRig(t, e, func(c *messages.Config) {
				c.Path = path
				// session.DeliverMessage while the turn gate drains: nothing
				// typed, Delivery.Typing never runs.
				c.Deliver = func(ctx context.Context, _ string, _ session.Delivery) (session.NotNow, error) {
					return "", fmt.Errorf("%w: %w", session.ErrNotTyped, tc.held(ctx, entered))
				}
			})
			e.setHolds(idB, session.HoldTurn)
			r.s.Send(context.Background(), idA, "beta", "queued during the drain")
			e.setHolds(idB, 0)
			<-entered
			r.s.Close()
			r.cfg.Deliver = e.deliver
			r.start(t)
			e.endTurn(idB)
			e.endTurn(idA)
			r.s.Settle()
			if got := e.texts(idB); !slices.Equal(got, []string{"queued during the drain"}) {
				t.Fatalf("delivered after the restart %q", got)
			}
			if got := e.texts(idA); len(got) != 0 {
				t.Fatalf("sender's notices %q", got)
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			if len(r.notices) != 0 {
				t.Fatalf("engine notices %+v", r.notices)
			}
		})
	}
}

// A delivery the agent never acknowledges fails at the call's deadline:
// reported to its sender, never typed again, and the next entry waits for
// the gate alone.
func TestNotAcknowledgedIsNotRetyped(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	r := newRig(t, e)
	ctx := context.Background()
	r.s.Send(ctx, idA, "beta", "lost")
	r.s.Send(ctx, idC, "beta", "next")
	e.mu.Lock()
	e.answer = func(id string, d session.Delivery) (session.NotNow, error) {
		e.got = append(e.got, delivered{to: id, Delivery: d})
		e.answer = nil
		return "", &session.DeliveryError{SessionID: id, MessageID: d.ID, Reason: session.ErrNotAcknowledged}
	}
	e.mu.Unlock()
	e.endTurn(idB)
	r.s.Settle()
	// The late turn of the lost one holds the gate; its end lets the next go.
	if got := e.texts(idB); !slices.Equal(got, []string{"lost", "next"}) {
		t.Fatalf("delivered %q", got)
	}
	e.endTurn(idB, e.last(t, idB).ID)
	e.endTurn(idA)
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"lost", "next"}) {
		t.Fatalf("typed again: %q", got)
	}
	if n := e.texts(idA); len(n) != 1 || !strings.Contains(n[0], session.ErrNotAcknowledged.Error()) {
		t.Fatalf("sender's notice %q", n)
	}
	// Sent directly, the sender hears it from the result.
	e.mu.Lock()
	e.answer = func(id string, d session.Delivery) (session.NotNow, error) {
		e.answer = nil
		return "", &session.DeliveryError{SessionID: id, MessageID: d.ID, Reason: session.ErrNotAcknowledged}
	}
	e.mu.Unlock()
	e.endTurn(idD)
	res := r.s.Send(ctx, idA, "Mac/worker", "direct")
	if res.Outcome != messages.Rejected || res.Reason != messages.ReasonNotDelivered || !strings.Contains(res.Detail, "acknowledge") {
		t.Fatalf("direct: %+v", res)
	}
}

// A target that stops after it ran in this run, or is deleted, drops its
// queue: each session sender gets its notice, an entry of the engine's is
// reported.
func TestStopAndDeleteDrop(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	e.setHolds(idD, session.HoldTurn)
	r := newRig(t, e)
	ctx := context.Background()
	r.s.Send(ctx, idA, "beta", "one")
	r.s.Queue(ctx, messages.Entry{Target: idB, Text: "[KoeCode] notice", Kind: messages.KindNotice, Origin: provenance.Plan("p")})
	r.s.Send(ctx, idC, "Mac/worker", "two")
	e.update(idB, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	r.s.Handle(session.Event{Frame: &koewire.SessionPatch{SessionID: idB, Changes: koewire.SessionChanges{Status: new(koewire.SessionStatusStopped)}}})
	e.update(idD, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	r.s.Handle(session.Event{Frame: &koewire.SessionRemoved{SessionID: idD}})
	r.s.Settle()
	if r.s.Pending(idB) != 0 || r.s.Pending(idD) != 0 {
		t.Fatalf("pending %d, %d", r.s.Pending(idB), r.s.Pending(idD))
	}
	if n := e.texts(idA); len(n) != 1 || !strings.Contains(n[0], "stopped") || !strings.Contains(n[0], "«beta»") {
		t.Fatalf("alpha's notice %q", n)
	}
	if n := e.texts(idC); len(n) != 1 || !strings.Contains(n[0], "deleted") {
		t.Fatalf("worker's notice %q", n)
	}
	// The plan's notice is reported (and so are the senders' notices,
	// delivered).
	if reps := r.reported(); len(reps) != 3 || reps[0].Delivered || reps[0].Entry.Origin.PlanID != "p" || !strings.Contains(reps[0].Why, "stopped") ||
		!reps[1].Delivered || reps[1].Entry.Kind != messages.KindNotice {
		t.Fatalf("reports %+v", reps)
	}
	if res := r.s.Send(ctx, idA, "beta", "three"); res.Outcome != messages.Rejected || res.Reason != messages.ReasonStopped {
		t.Fatalf("send to a stopped session: %+v", res)
	}
}

// Claude Code's /clear (and an in-process /resume) ends its conversation and
// starts the next one in the same process. It is no stop of the session,
// which would drop its queue: it runs on and holds its input (HoldRestarting)
// until the new conversation starts; the queue keeps its entries meanwhile
// and delivers them, in order, once the gate opens.
func TestInPlaceClearKeepsTheQueue(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	r := newRig(t, e)
	ctx := context.Background()
	r.s.Send(ctx, idA, "beta", "one")
	r.s.Queue(ctx, messages.Entry{Target: idB, Text: "[KoeCode] notice", Kind: messages.KindNotice, Origin: provenance.Plan("p")})
	r.s.Handle(session.Event{Frame: &koewire.SessionPatch{SessionID: idB, Changes: koewire.SessionChanges{Status: new(koewire.SessionStatusRunning)}}})
	r.s.Settle()

	// The turn ends and /clear goes: the gate holds while the CLI clears.
	e.setHolds(idB, session.HoldRestarting)
	r.s.Handle(session.Event{Frame: &koewire.SessionPatch{SessionID: idB, Changes: koewire.SessionChanges{Activity: new(koewire.SessionActivityIdle)}}})
	r.s.Settle()
	if n := r.s.Pending(idB); n != 2 {
		t.Fatalf("%d entries while the session clears, want both kept", n)
	}
	if got := e.texts(idB); len(got) != 0 {
		t.Fatalf("delivered into a CLI still clearing: %q", got)
	}
	if got := e.texts(idA); len(got) != 0 {
		t.Fatalf("the sender was told %q", got)
	}

	// The new conversation started: both go, in order, and nothing is
	// reported lost.
	e.setHolds(idB, 0)
	r.s.Settle()
	if got := e.texts(idB); len(got) != 1 || !strings.Contains(got[0], "one") {
		t.Fatalf("after the clear beta got %q, want the first message", got)
	}
	e.endTurn(idB, e.last(t, idB).ID)
	r.s.Settle()
	if got := e.texts(idB); len(got) != 2 || got[1] != "[KoeCode] notice" {
		t.Fatalf("after the clear beta got %q, want the notice second", got)
	}
	for _, rep := range r.reported() {
		if !rep.Delivered {
			t.Fatalf("reported lost: %+v", rep)
		}
	}
}

// A session found stopped at load that the engine reopens (it ran when
// the engine stopped) is only not reopened yet: its queue waits, and goes
// once it runs.
func TestStoppedAtLoadWaits(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	path := filepath.Join(t.TempDir(), messages.FileName)
	r := newRig(t, e, func(c *messages.Config) { c.Path = path })
	r.s.Send(context.Background(), idA, "beta", "kept")
	r.s.Close()
	e.update(idB, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	e.open[idB] = true
	e.setHolds(idB, 0)
	r.start(t)
	r.s.Handle(session.Event{Frame: &koewire.SessionUpsert{Session: koewire.Session{ID: idB, Status: koewire.SessionStatusStopped}}})
	r.s.Settle()
	if r.s.Pending(idB) != 1 {
		t.Fatalf("a session stopped at load dropped its queue")
	}
	e.update(idB, func(s *koewire.Session) { s.Status = koewire.SessionStatusRunning })
	r.s.Handle(session.Event{Frame: &koewire.SessionPatch{SessionID: idB, Changes: koewire.SessionChanges{Status: new(koewire.SessionStatusRunning)}}})
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"kept"}) {
		t.Fatalf("delivered %q", got)
	}
}

// A session the user stopped with the engine («quit and stop sessions»), or
// that the next start does not reopen («Restore sessions on launch» off, a
// reopening that failed), never runs again. A stopped target that is no
// longer open (session.Manager.IsOpen) drops its queue, with each sender's
// notice: at load, and when the engine closes it. Otherwise its entries would
// wait for good and count towards their senders' limit.
func TestStoppedAndNotReopenedDrops(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	e.setHolds(idD, session.HoldTurn)
	path := filepath.Join(t.TempDir(), messages.FileName)
	r := newRig(t, e, func(c *messages.Config) { c.Path = path })
	ctx := context.Background()
	r.s.Send(ctx, idA, "beta", "to beta")
	r.s.Send(ctx, idA, "Mac/worker", "to worker")
	r.s.Close()
	// The engine stops with both; at the next start beta is not reopened
	// and worker is, for now.
	e.update(idB, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	e.update(idD, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	e.open[idD] = true
	r.start(t)
	if r.s.Pending(idB) != 0 {
		t.Fatalf("a stopped session the engine does not reopen kept %d messages", r.s.Pending(idB))
	}
	if n := e.texts(idA); len(n) != 1 || !strings.Contains(n[0], "stopped") || !strings.Contains(n[0], "«beta»") {
		t.Fatalf("alpha's notice %q", n)
	}
	if r.s.Pending(idD) != 1 {
		t.Fatalf("the session the engine reopens lost its queue")
	}
	e.endTurn(idA, e.last(t, idA).ID)
	// Its reopening fails (or the user does not restore the sessions): the
	// engine gives it up, and its queue goes with a notice.
	e.setOpen(idD, false)
	r.s.Settle()
	if r.s.Pending(idD) != 0 {
		t.Fatalf("a session given up kept %d messages", r.s.Pending(idD))
	}
	if n := e.texts(idA); len(n) != 2 || !strings.Contains(n[1], "stopped") || !strings.Contains(n[1], "«worker»") {
		t.Fatalf("alpha's notices %q", n)
	}
}

// A session typed into holds the queue until the typing window's end,
// whose change signal tries it again: no ticker. A message the
// agent refuses to type (the user's draft) stays at the head.
func TestTypingWindowEndWakesTheQueue(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTyping)
	r := newRig(t, e)
	if res := r.s.Send(context.Background(), idA, "beta", "after typing"); res.Outcome != messages.Queued {
		t.Fatalf("send: %+v", res)
	}
	// The gate opens, and the agent still refuses the typing once.
	e.mu.Lock()
	e.answer = func(string, session.Delivery) (session.NotNow, error) {
		e.answer = nil
		return session.NotNowTyping, nil
	}
	e.mu.Unlock()
	e.setHolds(idB, 0)
	r.s.Settle()
	if len(e.texts(idB)) != 0 || r.s.Pending(idB) != 1 {
		t.Fatalf("delivered %q, pending %d", e.texts(idB), r.s.Pending(idB))
	}
	// The window's end raises the change signal.
	e.setHolds(idB, 0)
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"after typing"}) {
		t.Fatalf("delivered %q", got)
	}
}

// Nothing expires: a session's message, a first prompt and a plan's
// notice wait for days while their target works or waits for the user,
// and go in order once it is free. Only the target's stop drops them, with
// the sender's notice.
func TestNothingExpires(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	r := newRig(t, e)
	ctx := context.Background()
	if res := r.s.Send(ctx, idA, "beta", "are you there?"); res.Outcome != messages.Queued || res.Waiting != messages.WaitTurnEnd {
		t.Fatalf("send: %+v", res)
	}
	r.s.Queue(ctx, messages.Entry{Target: idB, Text: "[KoeCode] plan notice", Kind: messages.KindNotice, Origin: provenance.Plan("p")})
	r.c.advance(72 * time.Hour)
	e.setHolds(idB, session.HoldAwaiting|session.HoldTurn)
	r.c.advance(72 * time.Hour)
	e.setHolds(idB, session.HoldTurn)
	r.s.Settle()
	if r.s.Pending(idB) != 2 || len(e.texts(idA)) != 0 || len(r.reported()) != 0 {
		t.Fatalf("pending %d, notices to alpha %q, reports %+v", r.s.Pending(idB), e.texts(idA), r.reported())
	}
	e.endTurn(idB)
	r.s.Settle()
	d := e.last(t, idB)
	e.endTurn(idB, d.ID)
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"are you there?", "[KoeCode] plan notice"}) {
		t.Fatalf("delivered %q", got)
	}
}

// The engine's hold (Koe paused) keeps the head of a queue, and the bus's
// news of Koe's resume tries it again.
func TestHoldUntilResume(t *testing.T) {
	e := newEngine()
	var mu sync.Mutex
	paused := true
	r := newRig(t, e, func(c *messages.Config) {
		c.Hold = func(target koewire.Session, en messages.Entry) bool {
			mu.Lock()
			defer mu.Unlock()
			return paused && en.Origin.Kind == provenance.KindKoe
		}
	})
	if res := r.s.SendWith(context.Background(), idA, "beta", "held", messages.SendOptions{Origin: provenance.Koe("l")}); res.Outcome != messages.Queued {
		t.Fatalf("send while paused: %+v", res)
	}
	mu.Lock()
	paused = false
	mu.Unlock()
	r.s.Handle(session.Event{Frame: &koewire.DecisionPaused{KoePaused: false}})
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"held"}) {
		t.Fatalf("delivered %q", got)
	}
}

// A queue file that cannot be read is moved aside, told to the clients,
// and the queues start empty.
func TestCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), messages.FileName)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, newEngine(), func(c *messages.Config) { c.Path = path })
	if r.s.Pending(idB) != 0 {
		t.Fatal("entries from a corrupt file")
	}
	aside, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "queue.corrupt-*.json"))
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(aside) != 1 || len(r.notices) != 1 || !strings.Contains(r.notices[0].Message.Text, aside[0]) {
		t.Fatalf("aside %v, notices %+v", aside, r.notices)
	}
}

// The limits: a text too long, more of a sender's messages waiting for one
// target than MaxPendingPerTarget, more than MaxPerMinute a minute, and a target's
// queue of MaxQueue, each refused with its reason.
func TestSendLimits(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	r := newRig(t, e)
	s := r.s
	ctx := context.Background()
	if res := s.Send(ctx, idA, "beta", strings.Repeat("é", messages.MaxMessageRunes+1)); res.Reason != messages.ReasonTooLong {
		t.Fatalf("too long: %+v", res)
	}
	for i := range messages.MaxPendingPerTarget {
		if res := s.Send(ctx, idA, "beta", fmt.Sprint("m", i)); res.Outcome != messages.Queued {
			t.Fatalf("message %d: %+v", i, res)
		}
	}
	if res := s.Send(ctx, idA, "beta", "one more"); res.Reason != messages.ReasonTooMany {
		t.Fatalf("too many waiting: %+v", res)
	}
	// The app's notices fill the target's queue: the next is refused for
	// that before any other limit.
	for i := range messages.MaxQueue - messages.MaxPendingPerTarget {
		s.Queue(ctx, messages.Entry{Target: idB, Text: fmt.Sprint("[KoeCode] n", i), Kind: messages.KindNotice, Origin: provenance.Digest()})
	}
	if res := s.Send(ctx, idC, "beta", "full"); res.Reason != messages.ReasonQueueFull {
		t.Fatalf("queue full: %+v", res)
	}
	// A sender's pace: its limit in a minute, then refused until the
	// minute passes.
	e2 := newEngine()
	e2.setHolds(idB, session.HoldTurn)
	paced := newRig(t, e2, func(c *messages.Config) { c.PerMinute = 3 })
	for i := range 3 {
		if res := paced.s.Send(ctx, idA, "beta", fmt.Sprint("p", i)); res.Outcome != messages.Queued {
			t.Fatalf("paced message %d: %+v", i, res)
		}
	}
	if res := paced.s.Send(ctx, idA, "beta", "fast"); res.Reason != messages.ReasonTooFast {
		t.Fatalf("too fast: %+v", res)
	}
	paced.c.advance(time.Minute)
	if res := paced.s.Send(ctx, idA, "beta", "later"); res.Outcome != messages.Queued {
		t.Fatalf("after a minute: %+v", res)
	}
}

// The limit of a sender's messages waiting is per target: a target that
// works for hours and holds as many as the limit lets them wait, and the
// sender still reaches every other session, free or not.
func TestPendingLimitIsPerTarget(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	e.setHolds(idD, session.HoldTurn)
	r := newRig(t, e)
	ctx := context.Background()
	for i := range messages.MaxPendingPerTarget {
		if res := r.s.Send(ctx, idA, "beta", fmt.Sprint("m", i)); res.Outcome != messages.Queued {
			t.Fatalf("message %d: %+v", i, res)
		}
	}
	if res := r.s.Send(ctx, idA, "beta", "one more"); res.Reason != messages.ReasonTooMany {
		t.Fatalf("one more to the busy target: %+v", res)
	}
	// Another busy target queues it, a free one takes it now.
	if res := r.s.Send(ctx, idA, idD, "to the other busy one"); res.Outcome != messages.Queued {
		t.Fatalf("to another busy target: %+v", res)
	}
	if res := r.s.Send(ctx, idA, idC, "to the free one"); res.Outcome != messages.Delivered {
		t.Fatalf("to a free target: %+v", res)
	}
}

// A delivered entry's turn may end before its delivery returns: the
// turn-ended signal clears the turn awaited and wakes the queue while the
// delivery still runs, so that try only marks the queue to be tried again.
// The delivery, settled Delivered, must try it then: else the next entry
// waits for an unrelated trigger. The fake agent here ends each turn inside
// its delivery and waits until the queue was tried meanwhile
// (Config.Tried).
func TestTurnEndedDuringTheDeliveryLetsTheNextGo(t *testing.T) {
	e := newEngine()
	e.ackOnly = true
	e.setHolds(idB, session.HoldTurn)
	var mu sync.Mutex
	var tried chan struct{}
	r := newRig(t, e, func(c *messages.Config) {
		c.Tried = func(string) {
			mu.Lock()
			if tried != nil {
				close(tried)
				tried = nil
			}
			mu.Unlock()
		}
		c.Deliver = func(ctx context.Context, id string, d session.Delivery) (session.NotNow, error) {
			notNow, err := e.deliver(ctx, id, d)
			if err != nil || notNow != "" {
				return notNow, err
			}
			wait := make(chan struct{})
			mu.Lock()
			tried = wait
			mu.Unlock()
			e.mu.Lock()
			fns := slices.Collect(mapValues(e.turns))
			e.mu.Unlock()
			for _, fn := range fns {
				fn(session.TurnEnded{SessionID: id, MessageIDs: []string{d.ID}, Origin: koewire.TurnOriginBackground, Outcome: session.OutcomeFinished})
			}
			<-wait
			return "", nil
		}
	})
	ctx := context.Background()
	r.s.Send(ctx, idA, "beta", "one")
	r.s.Send(ctx, idC, "beta", "two")
	r.s.Settle()
	// One trigger, the gate opening: both go.
	e.setHolds(idB, 0)
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatalf("delivered %q, want both with no further trigger", got)
	}
}

// The engine's hold reads a copy of the head taken under the queue's lock:
// an entry's own delivery (Queue) and a try woken by the gate at once both
// read the new head while one of them begins it, and neither races on it
// (run with -race). Each delivery fails typed and not taken, so every round
// starts with an empty queue.
func TestHoldReadsNoEntryBeingDelivered(t *testing.T) {
	e := newEngine()
	e.answer = func(id string, d session.Delivery) (session.NotNow, error) {
		return "", &session.DeliveryError{SessionID: id, MessageID: d.ID, Reason: session.ErrNotAcknowledged}
	}
	r := newRig(t, e, func(c *messages.Config) {
		c.Hold = func(_ koewire.Session, en messages.Entry) bool { return false }
	})
	for i := range 200 {
		var wg sync.WaitGroup
		wg.Go(func() {
			r.s.Queue(context.Background(), messages.Entry{Target: idB, Text: fmt.Sprint("[KoeCode] n", i),
				Kind: messages.KindNotice, Origin: provenance.Digest()})
		})
		wg.Go(func() { e.setHolds(idB, 0) })
		wg.Wait()
		r.s.Settle()
	}
}

// A sender sees the id of each message queued, and takes one back while
// it waits (WithdrawSent): only its own, only one not yet being
// delivered; the rest of the queue keeps its order, and nobody is told.
func TestWithdrawSent(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	r := newRig(t, e)
	ctx := context.Background()
	first := r.s.Send(ctx, idA, "beta", "first")
	second := r.s.Send(ctx, idA, "beta", "second")
	if first.Outcome != messages.Queued || first.ID == "" || second.ID == "" || first.ID == second.ID {
		t.Fatalf("queued ids: %+v, %+v", first, second)
	}
	if _, err := r.s.WithdrawSent(idC, first.ID); !errors.Is(err, messages.ErrNotWaiting) {
		t.Fatal("another session withdrew alpha's message")
	}
	if _, err := r.s.WithdrawSent(idA, "0e000000-0000-4000-8000-0000000000ff"); !errors.Is(err, messages.ErrNotWaiting) {
		t.Fatal("withdrew a message that does not exist")
	}
	got, err := r.s.WithdrawSent(idA, first.ID)
	if err != nil || got.Text != "first" || ids.Norm(got.Target) != idB {
		t.Fatalf("withdraw: %+v, %v", got, err)
	}
	if _, err := r.s.WithdrawSent(idA, first.ID); !errors.Is(err, messages.ErrNotWaiting) {
		t.Fatal("withdrew the same message twice")
	}
	if v := r.s.View(idB); len(v) != 1 || v[0].ID != second.ID {
		t.Fatalf("beta's queue after the withdrawal: %+v", v)
	}
	e.endTurn(idB)
	r.s.Settle()
	if got := e.texts(idB); !slices.Equal(got, []string{"second"}) {
		t.Fatalf("delivered %q", got)
	}
	if n := e.texts(idA); len(n) != 0 {
		t.Fatalf("alpha was told %q", n)
	}
	// One being delivered is not withdrawn.
	if _, err := r.s.WithdrawSent(idA, second.ID); !errors.Is(err, messages.ErrNotWaiting) {
		t.Fatal("withdrew a message already delivered")
	}
}

// What the sender is told of a message is what the file has: with a disk
// that refuses the save, a message is not queued and a withdrawn one goes on
// waiting, and a restart finds the same.
func TestQueueNotSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), messages.DirName, messages.FileName)
	e := newEngine()
	e.setHolds(idB, session.HoldTurn)
	r := newRig(t, e, func(c *messages.Config) { c.Path = path })
	ctx := context.Background()
	kept, taken := r.s.Send(ctx, idA, "beta", "kept"), r.s.Send(ctx, idA, "beta", "taken")
	waiting := func(want ...string) {
		t.Helper()
		var got []string
		for _, q := range r.s.View(idB) {
			got = append(got, q.Excerpt)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("waiting %q, want %q", got, want)
		}
	}

	undo := denied.Writes(t, filepath.Dir(path))
	if res := r.s.Send(ctx, idA, "beta", "not saved"); res.Outcome != messages.Rejected || res.Reason != messages.ReasonNotSaved || res.Detail == "" {
		t.Fatalf("a message that could not be saved: %+v", res)
	}
	if _, err := r.s.WithdrawSent(idA, taken.ID); err == nil || errors.Is(err, messages.ErrNotWaiting) {
		t.Fatalf("a withdrawal that could not be saved: %v", err)
	}
	waiting("kept", "taken")
	undo()
	r.restart(t)
	waiting("kept", "taken")

	// A queue dropped while the disk refused it is saved at the close.
	if _, err := r.s.WithdrawSent(idA, taken.ID); err != nil {
		t.Fatal(err)
	}
	undo = denied.Writes(t, filepath.Dir(path))
	if got := r.s.DiscardFrom(idA); len(got) != 1 {
		t.Fatalf("discarded %+v", got)
	}
	undo()
	r.restart(t)
	waiting()
	if _, err := r.s.WithdrawSent(idA, kept.ID); !errors.Is(err, messages.ErrNotWaiting) {
		t.Fatalf("a message discarded: %v", err)
	}
}
