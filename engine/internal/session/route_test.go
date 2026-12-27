// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// routeRig is a manager with Koe and a session S, both running, a clock
// that only moves when a test moves it, and, with router, S under Koe's
// footprint and a reader of Koe's pause whose answer the test sets (takes:
// not paused; asked counts the reads).
type routeRig struct {
	m      *session.Manager
	p      *stubProvider
	clock  *clock
	koe, s string
	// dir is the manager's state directory, for a restart (reopen).
	dir   string
	takes atomic.Bool
	asked atomic.Int32
	// logs is the engine's log.
	logs syncBuffer

	mu      sync.Mutex
	patches []*koewire.PendingPermission // S's pending_permission at each patch that has one
}

func newRouteRig(t *testing.T, router bool) *routeRig {
	t.Helper()
	r := &routeRig{p: newStubProvider(), clock: &clock{t: time.Unix(1_800_000_000, 0)}, dir: t.TempDir()}
	r.m = newStubManager(t, r.p, func(c *session.Config) {
		c.StateDir = r.dir
		c.Now = r.clock.now
		c.Log = slog.New(slog.NewTextHandler(&r.logs, nil))
	})
	if router {
		r.m.SetKoePaused(func() bool {
			r.asked.Add(1)
			return !r.takes.Load()
		})
	}
	ctx := context.Background()
	koe, err := r.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Orchestrator: true, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	r.koe = koe.ID()
	s, err := r.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	r.s = s.ID()
	sub := r.m.Subscribe(session.SubscribeOptions{SessionID: r.s})
	t.Cleanup(sub.Close)
	go busEvents(r.m, sub, func(e event) {
		if e.s != nil && e.s.PendingPermission != nil {
			r.mu.Lock()
			c := *e.s.PendingPermission
			r.patches = append(r.patches, &c)
			r.mu.Unlock()
		}
	})
	r.start(t, r.koe)
	r.start(t, r.s)
	if router {
		if _, err := r.m.SetKoeFootprint(r.s, new(koewire.SessionKoeFootprintKoe), session.FootprintKoeSupervised); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *routeRig) start(t *testing.T, id string) {
	t.Helper()
	if err := r.m.Resume(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	r.p.session(id).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent-" + id})
	testutil.Eventually(t, "session ready", 10*time.Second, func() bool {
		st, err := state(r.m, id)
		return err == nil && st.Status == koewire.SessionStatusRunning
	})
}

func (r *routeRig) emit(id string, ev provider.Event) { r.p.session(id).emit(ev) }

// askQuestion has session id's agent ask an AskUserQuestion with request
// id req.
func (r *routeRig) askQuestion(id, req, text string) {
	r.emit(id, provider.Event{Kind: provider.EvPermissionRequested, Tool: provider.QuestionTool, ToolUseID: req,
		Permission: texts.PermissionRun(text),
		Question: &koewire.Question{Questions: []koewire.QuestionItem{{Question: text, Options: []koewire.QuestionOption{{Label: "staging"}, {Label: "production"}}}},
			Answers: []int64{}}})
}

func (r *routeRig) askPermission(id, req string) {
	r.emit(id, provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: req, Permission: texts.PermissionRun("ls")})
}

// shown waits until session id shows request req, and returns it.
func (r *routeRig) shown(t *testing.T, id, req string) *koewire.PendingPermission {
	t.Helper()
	var pp *koewire.PendingPermission
	testutil.Eventually(t, "request "+req+" shown", 10*time.Second, func() bool {
		s, _ := r.m.Session(id)
		pp = s.PendingPermission
		return pp != nil && pp.ToolUseID != nil && *pp.ToolUseID == req
	})
	return pp
}

func (r *routeRig) pending(id string) *koewire.PendingPermission {
	s, _ := r.m.Session(id)
	return s.PendingPermission
}

func routeOf(pp *koewire.PendingPermission) koewire.QuestionRoute {
	if pp == nil || pp.Route == nil {
		return ""
	}
	return *pp.Route
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// A followed session's question that Koe takes is routed koe in the very
// patch that shows it, dated when it opened, with an id of its own; a pass
// moves it to the user once, dated then, with the note; a second pass only
// replaces the note; the route never goes back to koe.
func TestRouteQuestionToKoeAndHandOn(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	opened := r.clock.now()
	r.askQuestion(r.s, "q1", "Which fixture?")
	pp := r.shown(t, r.s, "q1")
	if routeOf(pp) != koewire.QuestionRouteKoe || pp.RoutedAt == nil || *pp.RoutedAt != opened.UnixMilli() || pp.RequestID == "" || pp.KoeNote != nil {
		t.Fatalf("pending = route %q, routed_at %v, question_id %q, note %v; want koe at %d with an id", routeOf(pp), pp.RoutedAt, pp.RequestID, pp.KoeNote, opened.UnixMilli())
	}
	qid := pp.RequestID
	testutil.Eventually(t, "the patch with the question", 10*time.Second, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return len(r.patches) > 0
	})
	r.mu.Lock()
	first := r.patches[0]
	r.mu.Unlock()
	if routeOf(first) != koewire.QuestionRouteKoe || first.RequestID != qid {
		t.Fatalf("the patch that showed the question had route %q, id %q; want koe, %q", routeOf(first), first.RequestID, qid)
	}

	// Stable across re-projections: something else changes in the session.
	r.emit(r.s, provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "t1"})
	r.emit(r.s, provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "t1"})
	if got := r.pending(r.s); got.RequestID != qid || routeOf(got) != koewire.QuestionRouteKoe {
		t.Fatalf("after a re-projection: id %q route %q; want %q koe", got.RequestID, routeOf(got), qid)
	}

	// Refusals change nothing.
	if _, err := r.m.HandQuestion(r.s, "", session.RoutePassed, nil); !errors.Is(err, session.ErrQuestionIDRequired) {
		t.Fatalf("no id: %v", err)
	}
	var stale *session.StaleQuestionError
	if _, err := r.m.HandQuestion(r.s, "not-it", session.RoutePassed, new("x")); !errors.As(err, &stale) || stale.Open != qid {
		t.Fatalf("stale id: %v; want StaleQuestionError naming %q", err, qid)
	}
	if _, err := r.m.HandQuestion(r.koe, qid, session.RoutePassed, nil); !errors.Is(err, session.ErrNoQuestion) {
		t.Fatalf("another session: %v", err)
	}
	if _, err := r.m.HandQuestion("no-such-session", qid, session.RoutePassed, nil); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("unknown session: %v", err)
	}
	if got := r.pending(r.s); routeOf(got) != koewire.QuestionRouteKoe || got.KoeNote != nil {
		t.Fatalf("a refusal changed the question: %q %v", routeOf(got), got.KoeNote)
	}

	r.clock.set(r.clock.now().Add(time.Minute))
	passed := r.clock.now()
	got, err := r.m.HandQuestion(r.s, qid, session.RoutePassed, new("I'd pick staging"))
	if err != nil || !got.Moved || got.Route != koewire.QuestionRouteUser || !got.RoutedAt.Equal(passed) || got.Note != "I'd pick staging" {
		t.Fatalf("pass = %+v, %v", got, err)
	}
	if pp := r.pending(r.s); routeOf(pp) != koewire.QuestionRouteUser || *pp.RoutedAt != passed.UnixMilli() || str(pp.KoeNote) != "I'd pick staging" || pp.RequestID != qid {
		t.Fatalf("pending after the pass: %q %v %q %q", routeOf(pp), pp.RoutedAt, str(pp.KoeNote), pp.RequestID)
	}

	r.clock.set(r.clock.now().Add(time.Minute))
	got, err = r.m.HandQuestion(r.s, qid, session.RoutePassed, new("staging, really"))
	if err != nil || got.Moved || !got.RoutedAt.Equal(passed) || got.Note != "staging, really" {
		t.Fatalf("second pass = %+v, %v; want the note replaced, routed_at kept", got, err)
	}
	got, err = r.m.HandQuestion(r.s, qid, session.RouteTurnEnded, nil)
	if err != nil || got.Moved || got.Route != koewire.QuestionRouteUser || !got.RoutedAt.Equal(passed) {
		t.Fatalf("a later move = %+v, %v; want nothing moved", got, err)
	}
	// Never back to koe, also when something re-projects it.
	r.emit(r.s, provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "t2"})
	if pp := r.pending(r.s); routeOf(pp) != koewire.QuestionRouteUser || *pp.RoutedAt != passed.UnixMilli() {
		t.Fatalf("route went back: %q", routeOf(pp))
	}
}

// Every request that Koe does not take is the user's from the moment it
// opens, and a permission has no question id.
func TestRouteUserByDefault(t *testing.T) {
	t.Run("no router", func(t *testing.T) {
		r := newRouteRig(t, false)
		r.askQuestion(r.s, "q1", "Which?")
		pp := r.shown(t, r.s, "q1")
		if routeOf(pp) != koewire.QuestionRouteUser || pp.RequestID == "" || *pp.RoutedAt != r.clock.now().UnixMilli() {
			t.Fatalf("route %q id %q", routeOf(pp), pp.RequestID)
		}
	})
	t.Run("router says no", func(t *testing.T) {
		r := newRouteRig(t, true)
		r.askQuestion(r.s, "q1", "Which?")
		if pp := r.shown(t, r.s, "q1"); routeOf(pp) != koewire.QuestionRouteUser || r.asked.Load() != 1 {
			t.Fatalf("route %q, router asked %d times", routeOf(pp), r.asked.Load())
		}
	})
	t.Run("permission", func(t *testing.T) {
		r := newRouteRig(t, true)
		r.takes.Store(true)
		r.askPermission(r.s, "p1")
		pp := r.shown(t, r.s, "p1")
		if routeOf(pp) != koewire.QuestionRouteUser || pp.RoutedAt == nil || r.asked.Load() != 0 {
			t.Fatalf("route %q routed_at %v asked %d", routeOf(pp), pp.RoutedAt, r.asked.Load())
		}
		if _, err := r.m.HandQuestion(r.s, "anything", session.RoutePassed, new("x")); !errors.Is(err, session.ErrNotAQuestion) {
			t.Fatalf("pass on a permission: %v", err)
		}
	})
	t.Run("Koe's own question", func(t *testing.T) {
		r := newRouteRig(t, true)
		r.takes.Store(true)
		r.askQuestion(r.koe, "kq", "Mine?")
		if pp := r.shown(t, r.koe, "kq"); routeOf(pp) != koewire.QuestionRouteUser || pp.RequestID == "" {
			t.Fatalf("Koe's own question: %q", routeOf(pp))
		}
	})
	t.Run("Koe waits for the user", func(t *testing.T) {
		r := newRouteRig(t, true)
		r.takes.Store(true)
		r.emit(r.koe, provider.Event{Kind: provider.EvProcessingStarted})
		r.askPermission(r.koe, "kp")
		r.shown(t, r.koe, "kp")
		r.askQuestion(r.s, "q1", "Which?")
		if pp := r.shown(t, r.s, "q1"); routeOf(pp) != koewire.QuestionRouteUser {
			t.Fatalf("Koe waiting: %q", routeOf(pp))
		}
	})
	t.Run("Koe stopped", func(t *testing.T) {
		r := newRouteRig(t, true)
		r.takes.Store(true)
		if err := r.m.Close(context.Background(), r.koe); err != nil {
			t.Fatal(err)
		}
		r.askQuestion(r.s, "q1", "Which?")
		if pp := r.shown(t, r.s, "q1"); routeOf(pp) != koewire.QuestionRouteUser {
			t.Fatalf("Koe stopped: %q", routeOf(pp))
		}
	})
}

// Each question gets its own id when it becomes the one shown, and its own
// route then: the second of a session's queue is routed only once the
// first closes, and never shares the first one's id.
func TestRouteEachQuestionItsOwn(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	r.askQuestion(r.s, "q1", "First?")
	first := r.shown(t, r.s, "q1")
	r.askQuestion(r.s, "q2", "Second?")
	r.askPermission(r.s, "p1")
	testutil.Eventually(t, "three requests open", 10*time.Second, func() bool {
		o, _ := r.m.OpenRequests(r.s)
		return len(o.Questions) == 2 && len(o.Permissions) == 1
	})
	if n := r.asked.Load(); n != 1 {
		t.Fatalf("router asked %d times with one question shown; want 1", n)
	}
	r.takes.Store(false)
	r.emit(r.s, provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "q1", Resolution: provider.PermissionGranted})
	second := r.shown(t, r.s, "q2")
	if second.RequestID == "" || second.RequestID == first.RequestID || routeOf(second) != koewire.QuestionRouteUser {
		t.Fatalf("second question: id %q (first %q), route %q", second.RequestID, first.RequestID, routeOf(second))
	}
	var stale *session.StaleQuestionError
	if _, err := r.m.HandQuestion(r.s, first.RequestID, session.RoutePassed, new("old")); !errors.As(err, &stale) || stale.Open != second.RequestID {
		t.Fatalf("the closed question's id: %v", err)
	}
	if pp := r.pending(r.s); pp.KoeNote != nil {
		t.Fatalf("a stale pass set a note: %q", *pp.KoeNote)
	}
	r.emit(r.s, provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "q2", Resolution: provider.PermissionGranted})
	if pp := r.shown(t, r.s, "p1"); routeOf(pp) != koewire.QuestionRouteUser {
		t.Fatalf("permission after the questions: %q", routeOf(pp))
	}
}

// The engine's own ask_user question is a question too: it gets an id and
// a route.
func TestRouteEngineQuestion(t *testing.T) {
	f := askFixture(t, true)
	ch := f.ask(context.Background(), []koewire.QuestionItem{{Question: "Pick one", Options: []koewire.QuestionOption{{Label: "A"}, {Label: "B"}}}})
	pp := f.shownQuestion(t, "Pick one")
	if routeOf(pp) != koewire.QuestionRouteUser || pp.RequestID == "" || pp.RoutedAt == nil {
		t.Fatalf("ask_user: route %q id %q routed_at %v", routeOf(pp), pp.RequestID, pp.RoutedAt)
	}
	// cloneSession copies the route: a caller's change does not reach the
	// manager's copy.
	s, _ := f.m.Session(f.id)
	s.PendingPermission.RequestID = "changed"
	if again, _ := f.m.Session(f.id); again.PendingPermission.RequestID != pp.RequestID {
		t.Fatal("Session handed out the manager's own question id")
	}
	note := "pick A"
	if _, err := f.m.HandQuestion(f.id, pp.RequestID, session.RoutePassed, &note); err != nil {
		t.Fatal(err)
	}
	if again, _ := f.m.Session(f.id); str(again.PendingPermission.KoeNote) != note {
		t.Fatalf("note %q", str(again.PendingPermission.KoeNote))
	}
	_ = ch
}

// Each automatic move to the user is written to the engine's log
// with the session, the question_id and the reason; a call that moves
// nothing writes no such line.
func TestRouteAutomaticMoveLogged(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	r.askQuestion(r.s, "q1", "Which fixture?")
	qid := r.shown(t, r.s, "q1").RequestID
	if _, err := r.m.HandQuestion(r.s, "stale", session.RouteNotDelivered, nil); err == nil {
		t.Fatal("a stale id moved the question")
	}
	if strings.Contains(r.logs.String(), "attention routed to the user") {
		t.Fatalf("a refused move was logged:\n%s", r.logs.String())
	}
	got, err := r.m.HandQuestion(r.s, qid, session.RouteNotDelivered, nil)
	if err != nil || !got.Moved {
		t.Fatalf("move = %+v, %v", got, err)
	}
	var line string
	for l := range strings.SplitSeq(r.logs.String(), "\n") {
		if strings.Contains(l, "attention routed to the user") {
			line = l
		}
	}
	for _, want := range []string{"session=" + r.s, "event=question:" + qid, `reason="not delivered"`} {
		if !strings.Contains(line, want) {
			t.Errorf("log line %q lacks %q", line, want)
		}
	}
}

func (r *routeRig) koeSession() koewire.Session {
	s, _ := r.m.Session(r.koe)
	return s
}
