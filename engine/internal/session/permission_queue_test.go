// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// pendingNow is the session's pending_permission.
func (f *awaitingFixture) pendingNow() *koewire.PendingPermission {
	s, _ := f.m.Session(f.id)
	return s.PendingPermission
}

// activity is the session's activity.
func (f *awaitingFixture) activity() koewire.SessionActivity {
	s, _ := f.m.Session(f.id)
	return s.Activity
}

// shown waits until the session shows request id.
func (f *awaitingFixture) shown(t *testing.T, id string) *koewire.PendingPermission {
	t.Helper()
	var pp *koewire.PendingPermission
	testutil.Eventually(t, "request "+id+" shown", 10*time.Second, func() bool {
		pp = f.pendingNow()
		return pp != nil && pp.ToolUseID != nil && *pp.ToolUseID == id
	})
	return pp
}

// outcomes are the permission chat items by id, with their outcome ("" for
// none).
func (f *awaitingFixture) outcomes(t *testing.T) map[string]string {
	t.Helper()
	page, err := f.m.ChatHistory(context.Background(), f.id, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, it := range page.Items {
		if it.Permission != nil {
			o := ""
			if it.Permission.Outcome != nil {
				o = string(*it.Permission.Outcome)
			}
			out[it.ID] = o
		}
	}
	return out
}

// sentAnswers are the permission answers the provider received.
func (f *awaitingFixture) sentAnswers() []provider.PermissionAnswer {
	ps := f.p.session(f.id)
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return slices.Clone(ps.answers)
}

func (f *awaitingFixture) request(id, tool, text string, allowAlways bool) {
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: tool, ToolUseID: id, Permission: texts.PermissionRun(text), AllowAlways: allowAlways})
}

// Every request is kept, the oldest shown with its own options, and each
// answer closes the request it names and marks that request's chat item; the
// next one is then shown.
func TestParallelPermissionsAreAllKeptAndAnsweredInOrder(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "echo one", false)
	f.request("tu_2", "Edit", "edit main.go", true)
	f.handled(t)
	pp := f.shown(t, "tu_1")
	if pp.Tool != "Bash" || pp.Message.Text != "Run: echo one" || pp.AllowAlways || f.activity() != koewire.SessionActivityWaitingPermission {
		t.Fatalf("pending %+v (%s), want tu_1 with its own options", pp, f.activity())
	}
	if o := f.outcomes(t); len(o) != 2 || o["perm-tu_1"] != "" || o["perm-tu_2"] != "" {
		t.Fatalf("chat permission items %v, want both, unanswered", o)
	}
	ctx := testutil.Context(t, 10*time.Second)
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu_1"), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	if o := f.outcomes(t); o["perm-tu_1"] != string(koewire.ChatPermissionOutcomeAllowed) || o["perm-tu_2"] != "" {
		t.Fatalf("outcomes %v, want only tu_1 allowed", o)
	}
	pp = f.shown(t, "tu_2")
	if pp.Tool != "Edit" || pp.Message.Text != "Run: edit main.go" || !pp.AllowAlways || f.activity() != koewire.SessionActivityWaitingPermission {
		t.Fatalf("pending %+v (%s), want tu_2 with its own options", pp, f.activity())
	}
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu_2"), provider.PermissionAnswer{}); err != nil {
		t.Fatal(err)
	}
	if o := f.outcomes(t); o["perm-tu_2"] != string(koewire.ChatPermissionOutcomeDenied) {
		t.Fatalf("outcomes %v, want tu_2 denied", o)
	}
	if pp := f.pendingNow(); pp != nil || f.activity() != koewire.SessionActivityWorking {
		t.Fatalf("pending %+v (%s), want none and the turn working", pp, f.activity())
	}
	got := f.sentAnswers()
	if len(got) != 2 || got[0].ToolUseID != "tu_1" || !got[0].Granted || got[1].ToolUseID != "tu_2" || got[1].Granted {
		t.Fatalf("answers sent %+v", got)
	}
}

// Three requests answered out of order, each by its id: the oldest
// open one stays shown, and every answer reaches the provider.
func TestThreeRequestsAnsweredOutOfOrder(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "one", false)
	f.request("tu_2", "Bash", "two", false)
	f.request("tu_3", "Bash", "three", false)
	f.handled(t)
	ctx := testutil.Context(t, 10*time.Second)
	for _, step := range []struct{ answer, shown string }{{"tu_2", "tu_1"}, {"tu_1", "tu_3"}, {"tu_3", ""}} {
		if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, step.answer), provider.PermissionAnswer{Granted: true}); err != nil {
			t.Fatalf("answer %s: %v", step.answer, err)
		}
		if step.shown != "" {
			f.shown(t, step.shown)
		} else if pp := f.pendingNow(); pp != nil {
			t.Fatalf("pending %+v after the last answer", pp)
		}
	}
	got := f.sentAnswers()
	if len(got) != 3 || got[0].ToolUseID != "tu_2" || got[1].ToolUseID != "tu_1" || got[2].ToolUseID != "tu_3" {
		t.Fatalf("answers sent %+v", got)
	}
	for id, o := range f.outcomes(t) {
		if o != string(koewire.ChatPermissionOutcomeAllowed) {
			t.Errorf("%s: outcome %q", id, o)
		}
	}
}

// An answer naming no request, or one that is not open, reaches no
// provider and is «nothing to answer»; one the provider refuses leaves the
// request open, with no outcome in the chat.
func TestPermissionAnswerNamesTheRequest(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "rm -rf build", false)
	f.request("tu_2", "Bash", "ls", false)
	f.handled(t)
	ctx := testutil.Context(t, 10*time.Second)
	for _, name := range []string{"", "tu_1", "other"} {
		if err := f.m.AnswerPermission(ctx, f.id, name, provider.PermissionAnswer{Granted: true}); !errors.Is(err, session.ErrNoPendingQuery) {
			t.Fatalf("answer to the request %q: %v", name, err)
		}
	}
	if got := f.sentAnswers(); len(got) != 0 {
		t.Fatalf("the provider got %+v for a request not open", got)
	}
	ps := f.p.session(f.id)
	ps.mu.Lock()
	ps.answerErr = fmt.Errorf("stub: %w", provider.ErrNotPending)
	ps.mu.Unlock()
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu_2"), provider.PermissionAnswer{Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("answer the provider refuses: %v", err)
	}
	f.shown(t, "tu_1")
	if o := f.outcomes(t); o["perm-tu_2"] != "" {
		t.Fatalf("a refused answer marked its item: %v", o)
	}
	ps.mu.Lock()
	ps.answerErr = nil
	ps.mu.Unlock()
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, ""), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	f.shown(t, "tu_2")
	got := f.sentAnswers()
	if len(got) != 2 || got[0].ToolUseID != "tu_2" || got[1].ToolUseID != "tu_1" {
		t.Fatalf("answers sent %+v: want tu_2 (refused), then the shown tu_1", got)
	}
}

// An answer reaches the agent only while the request it names is open.
// Given twice, late (the agent closed the request itself) or for the
// request before the one now open, it is «nothing to answer», and the next
// request stays open for its own answer. The agent's id of both requests is
// the same, so only the engine's tells them apart.
func TestAnswerNeverReachesAnotherRequest(t *testing.T) {
	question := func() *koewire.Question {
		return &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which?", Options: []koewire.QuestionOption{{Label: "A"}, {Label: "B"}}}}, Answers: []int64{}}
	}
	for _, c := range []struct {
		name, tool string
		question   func() *koewire.Question
	}{{"permission", "Bash", func() *koewire.Question { return nil }}, {"question", provider.QuestionTool, question}} {
		t.Run(c.name, func(t *testing.T) {
			f := newAwaitingFixture(t, false)
			ctx := testutil.Context(t, 10*time.Second)
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			ask := func() string {
				t.Helper()
				f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: c.tool, ToolUseID: "tu", Question: c.question()})
				return f.shown(t, "tu").RequestID
			}
			answer := func(requestID string) error {
				if c.tool == provider.QuestionTool {
					return f.m.AnswerQuestion(ctx, f.id, requestID, 0, 1)
				}
				return f.m.AnswerPermission(ctx, f.id, requestID, provider.PermissionAnswer{Granted: true})
			}
			sent := func() int {
				ps := f.p.session(f.id)
				ps.mu.Lock()
				defer ps.mu.Unlock()
				return len(ps.answers) + len(ps.questionAnswers)
			}
			refused := func(what, requestID string, want int) {
				t.Helper()
				if err := answer(requestID); !errors.Is(err, session.ErrNoPendingQuery) {
					t.Fatalf("%s: %v, want ErrNoPendingQuery", what, err)
				}
				if n := sent(); n != want {
					t.Fatalf("%s: the agent got %d answers, want %d", what, n, want)
				}
			}

			first := ask()
			if err := answer(first); err != nil {
				t.Fatal(err)
			}
			refused("the same answer twice", first, 1)

			second := ask()
			if second == first {
				t.Fatalf("two requests share the id %s", first)
			}
			refused("the first request's answer with the second open", first, 1)
			if pp := f.pendingNow(); pp == nil || pp.RequestID != second {
				t.Fatalf("pending %+v, want the second request", pp)
			}
			f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu", Resolution: provider.PermissionGranted})
			f.handled(t)
			refused("an answer after the agent closed the request", second, 1)

			third := ask()
			if err := answer(third); err != nil || sent() != 2 {
				t.Fatalf("the open request's own answer: %v, %d sent", err, sent())
			}
		})
	}
}

// The agent's activity while a request is open (its start, its text, a tool's
// end) does not close it; only its own resolution does, and a resolution for
// a request the engine already answered changes nothing.
func TestActivityDoesNotCloseTheShownRequest(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "make", false)
	f.handled(t)
	for _, ev := range []provider.Event{
		{Kind: provider.EvProcessingStarted},
		{Kind: provider.EvResponse, ID: "r1", Text: "working on it"},
		{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "tu_9"},
		{Kind: provider.EvToolFinished, Tool: "Bash", Success: true},
		{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "tu_9", Success: true},
	} {
		f.emit(ev)
		f.handled(t)
		if pp := f.pendingNow(); pp == nil || *pp.ToolUseID != "tu_1" || f.activity() != koewire.SessionActivityWaitingPermission {
			t.Fatalf("after %v: pending %+v (%s), want tu_1 still awaited", ev.Kind, pp, f.activity())
		}
	}
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_1", Resolution: provider.PermissionGranted})
	f.handled(t)
	if pp := f.pendingNow(); pp != nil || f.activity() != koewire.SessionActivityWorking {
		t.Fatalf("after its resolution: pending %+v (%s)", pp, f.activity())
	}
	if o := f.outcomes(t); o["perm-tu_1"] != string(koewire.ChatPermissionOutcomeAllowed) {
		t.Fatalf("outcomes %v", o)
	}

	// Answered through the engine, then reported closed: nothing changes.
	f.request("tu_2", "Bash", "make test", false)
	f.shown(t, "tu_2")
	ctx := testutil.Context(t, 10*time.Second)
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu_2"), provider.PermissionAnswer{}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_2", Resolution: provider.PermissionGranted})
	f.handled(t)
	if o := f.outcomes(t); o["perm-tu_2"] != string(koewire.ChatPermissionOutcomeDenied) {
		t.Fatalf("the late resolution rewrote the outcome: %v", o)
	}
}

// A request resolved by the provider with Granted false is denied, and one
// that is not the head leaves the queue while the head stays shown.
func TestResolvedRequestNotTheHead(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "a", false)
	f.request("tu_2", "Bash", "b", false)
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_2", Resolution: provider.PermissionDenied})
	f.handled(t)
	f.shown(t, "tu_1")
	if o := f.outcomes(t); o["perm-tu_2"] != string(koewire.ChatPermissionOutcomeDenied) || o["perm-tu_1"] != "" {
		t.Fatalf("outcomes %v", o)
	}
}

// OpenRequests, autonomy's read of the queue: the open ids in order, split
// into permissions and questions; a session that does not exist is not ok.
func TestOpenRequestsByKind(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "a", false)
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: provider.QuestionTool, ToolUseID: "q_1",
		Question: &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which?", Options: []koewire.QuestionOption{{Label: "A"}, {Label: "B"}}}}, Answers: []int64{}}})
	f.request("tu_2", "Edit", "b", false)
	f.handled(t)
	tu1, tu2, q1 := f.m.RequestID(f.id, "tu_1"), f.m.RequestID(f.id, "tu_2"), f.m.RequestID(f.id, "q_1")
	got, ok := f.m.OpenRequests(f.id)
	if !ok || !got.Running || !slices.Equal(got.Permissions, []string{tu1, tu2}) || !slices.Equal(got.Questions, []string{q1}) {
		t.Fatalf("open %+v (%v), want tu_1, tu_2 and the question q_1", got, ok)
	}
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_1", Resolution: provider.PermissionDenied})
	f.handled(t)
	if got, _ := f.m.OpenRequests(f.id); !slices.Equal(got.Permissions, []string{tu2}) || !got.Has(q1) || got.Has(tu1) {
		t.Fatalf("after tu_1 closed: %+v", got)
	}
	if _, ok := f.m.OpenRequests("0c000000-0000-4000-8000-0000000000ff"); ok {
		t.Fatal("a missing session is ok")
	}
}

// A request still open when the agent ends its turn keeps the session
// awaiting; once it is resolved the session is idle, not working.
func TestRequestResolvedAfterTheTurnEnded(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "a", false)
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	f.handled(t)
	if pp := f.pendingNow(); pp == nil || f.activity() != koewire.SessionActivityWaitingPermission {
		t.Fatalf("pending %+v (%s) after the turn's end", pp, f.activity())
	}
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_1", Resolution: provider.PermissionDenied})
	f.handled(t)
	if pp := f.pendingNow(); pp != nil || f.activity() != koewire.SessionActivityIdle {
		t.Fatalf("pending %+v (%s), want idle", pp, f.activity())
	}
}

// A cancel closes every open request, denied; the end of the session leaves
// none.
func TestCancelAndEndCloseEveryRequest(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "a", false)
	f.request("tu_2", "Bash", "b", false)
	f.handled(t)
	ctx := testutil.Context(t, 10*time.Second)
	if err := f.m.Cancel(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	if o := f.outcomes(t); o["perm-tu_1"] != string(koewire.ChatPermissionOutcomeDenied) || o["perm-tu_2"] != string(koewire.ChatPermissionOutcomeDenied) {
		t.Fatalf("outcomes after cancel %v", o)
	}
	if pp := f.pendingNow(); pp != nil {
		t.Fatalf("pending %+v after cancel", pp)
	}
	f.request("tu_3", "Bash", "c", false)
	f.request("tu_4", "Bash", "d", false)
	f.handled(t)
	f.emit(provider.Event{Kind: provider.EvEnded, Reason: "exit"})
	f.handled(t)
	if pp := f.pendingNow(); pp != nil {
		t.Fatalf("pending %+v after the session ended", pp)
	}
	if o := f.outcomes(t); o["perm-tu_3"] != string(koewire.ChatPermissionOutcomeDenied) || o["perm-tu_4"] != string(koewire.ChatPermissionOutcomeDenied) {
		t.Fatalf("outcomes after the end %v", o)
	}
}

// A request during a compaction or while idle (a background subagent's, after
// the main turn) is queued and shown.
func TestRequestWhileCompactingOrIdle(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvCompactingStarted})
	f.handled(t)
	if a := f.activity(); a != koewire.SessionActivityCompacting {
		t.Fatalf("activity %s, want compacting", a)
	}
	f.request("tu_1", "Bash", "a", false)
	f.shown(t, "tu_1")
	f.emit(provider.Event{Kind: provider.EvCompactingFinished})
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_1", Resolution: provider.PermissionGranted})
	f.handled(t)
	if pp := f.pendingNow(); pp != nil || f.activity() != koewire.SessionActivityIdle {
		t.Fatalf("pending %+v (%s), want idle", pp, f.activity())
	}
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu_sub", SubagentID: "agent-1", Permission: texts.PermissionRun("b")})
	f.shown(t, "tu_sub")
	if a := f.activity(); a != koewire.SessionActivityWaitingPermission {
		t.Fatalf("activity %s", a)
	}
	ctx := testutil.Context(t, 10*time.Second)
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, ""), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	if pp := f.pendingNow(); pp != nil || f.activity() != koewire.SessionActivityIdle {
		t.Fatalf("pending %+v (%s), want idle", pp, f.activity())
	}
}

// Under -race, answers race the pump's requests and resolutions with nothing
// reported; every request ends closed. TestAskUserDropRacesARequest
// reproduces the race itself.
func TestAnswersRaceThePump(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.handled(t)
	const n = 40
	ctx := testutil.Context(t, 20*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range n {
			id := fmt.Sprintf("tu_%d", i)
			f.request(id, "Bash", id, false)
			if i%3 == 0 {
				f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: id, Resolution: provider.PermissionGranted})
			}
		}
	}()
	answer := func() bool {
		err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, ""), provider.PermissionAnswer{Granted: true})
		if err != nil && !errors.Is(err, session.ErrNoPendingQuery) {
			t.Fatal(err)
		}
		return err == nil
	}
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
			answer()
		}
	}
	// Every event is handled; what is still open is answered.
	f.handled(t)
	for answer() {
	}
	f.handled(t)
	if pp := f.pendingNow(); pp != nil {
		t.Fatalf("pending %+v left", pp)
	}
	for id, o := range f.outcomes(t) {
		if o == "" {
			t.Errorf("%s left without an outcome", id)
		}
	}
}

// Each closed request marks its own chat item inside the transition, under
// the session's lock, which the event pump also takes to show a request:
// ask_user calls the agent drops race the agent's requests with nothing
// reported by -race.
func TestAskUserDropRacesARequest(t *testing.T) {
	f := askFixture(t, true)
	for i := range 20 {
		ctx, cancel := context.WithCancel(context.Background())
		ch := f.ask(ctx, askItems()[:1])
		f.shownQuestion(t, "Which database?")
		id := fmt.Sprintf("tu_%d", i)
		go cancel()
		f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: id, Permission: texts.PermissionRun(id)})
		if r := receive(t, ch); r.ans.Answered {
			t.Fatalf("call %d answered, want dropped", i)
		}
		testutil.Eventually(t, "request "+id+" shown", 10*time.Second, func() bool {
			s, _ := f.m.Session(f.id)
			pp := s.PendingPermission
			return pp != nil && pp.ToolUseID != nil && *pp.ToolUseID == id
		})
		if err := f.m.AnswerPermission(context.Background(), f.id, f.m.RequestID(f.id, id), provider.PermissionAnswer{Granted: true}); err != nil {
			t.Fatal(err)
		}
		f.noPending(t)
	}
	for id, o := range f.outcomes(t) {
		if o == "" {
			t.Errorf("%s left without an outcome", id)
		}
	}
}

// Koe's permission for a tool with effect (send_message, which its list no
// longer allows) reaches the clients as any session's and stays pending:
// the engine never answers it by itself, only a client's answer does.
func TestKoePermissionWaitsForAClient(t *testing.T) {
	f := newAwaitingFixture(t, true)
	if !f.m.IsOrchestrator(f.id) {
		t.Fatal("the fixture is not Koe")
	}
	const tool = provider.KoeCodeToolPrefix + "send_message"
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: tool, ToolUseID: "tu_send", Permission: texts.PermissionMessage(`{"to":"web","text":"run the tests"}`)})
	testutil.Eventually(t, "Koe's permission shown", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return s.PendingPermission != nil
	})
	ps := f.p.session(f.id)
	answers := func() int {
		ps.mu.Lock()
		defer ps.mu.Unlock()
		return len(ps.answers)
	}
	// Nothing answers it while no client does.
	time.Sleep(300 * time.Millisecond)
	s, _ := f.m.Session(f.id)
	if pp := s.PendingPermission; pp == nil || pp.Tool != tool || pp.ToolUseID == nil || *pp.ToolUseID != "tu_send" {
		t.Fatalf("pending permission %+v, want Koe's send_message", pp)
	}
	if n := answers(); n != 0 {
		t.Fatalf("the engine answered Koe's permission %d times by itself", n)
	}
	ctx := testutil.Context(t, 10*time.Second)
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu_send"), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	ps.mu.Lock()
	got := slices.Clone(ps.answers)
	ps.mu.Unlock()
	if len(got) != 1 || !got[0].Granted || got[0].ToolUseID != "tu_send" {
		t.Fatalf("answers = %+v, want the client's one", got)
	}
}
