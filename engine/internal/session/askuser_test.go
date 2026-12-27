// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// askProvider is the stub provider of an agent without questions of its
// own (Codex, ACP): its sessions ask with the engine's ask_user.
type askProvider struct{ *stubProvider }

func (askProvider) EngineQuestions() bool { return true }

// askFixture is a running session of askProvider, in a turn.
func askFixture(t *testing.T, engine bool) *awaitingFixture {
	t.Helper()
	f := &awaitingFixture{p: newStubProvider(), clock: &clock{t: time.Unix(1_800_000_000, 0)}}
	f.m = newStubManager(t, f.p, func(c *session.Config) {
		if engine {
			c.Providers = []provider.Provider{askProvider{f.p}}
		}
	})
	ctx := context.Background()
	rec, err := f.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	f.id = rec.ID()
	if err := f.m.Resume(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	testutil.Eventually(t, "session ready", 10*time.Second, func() bool {
		st, err := state(f.m, f.id)
		return err == nil && st.Status == koewire.SessionStatusRunning
	})
	f.working(t)
	return f
}

// working starts a turn of the agent and waits until the session works,
// so the ask comes after it, as an ask_user call does.
func (f *awaitingFixture) working(t *testing.T) {
	t.Helper()
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	testutil.Eventually(t, "session working", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return s.Activity == koewire.SessionActivityWorking
	})
}

func askItems() []koewire.QuestionItem {
	return []koewire.QuestionItem{
		{Question: "Which database?", Options: []koewire.QuestionOption{{Label: "Postgres"}, {Label: "SQLite"}}},
		{Question: "Run the migrations?", Options: []koewire.QuestionOption{{Label: "Yes"}, {Label: "No"}}},
	}
}

type askResult struct {
	ans session.AskAnswer
	err error
}

// ask calls AskUser in the background.
func (f *awaitingFixture) ask(ctx context.Context, qs []koewire.QuestionItem) chan askResult {
	out := make(chan askResult, 1)
	go func() {
		ans, err := f.m.AskUser(ctx, f.id, qs)
		out <- askResult{ans, err}
	}()
	return out
}

// shownQuestion waits for the session to show a question whose first
// text is text, and returns its pending permission.
func (f *awaitingFixture) shownQuestion(t *testing.T, text string) *koewire.PendingPermission {
	t.Helper()
	var pp *koewire.PendingPermission
	testutil.Eventually(t, "question "+text+" shown", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		pp = s.PendingPermission
		return pp != nil && pp.Question != nil && pp.Question.Questions[0].Question == text
	})
	return pp
}

func (f *awaitingFixture) noPending(t *testing.T) {
	t.Helper()
	testutil.Eventually(t, "no pending prompt", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return s.PendingPermission == nil
	})
}

func receive(t *testing.T, ch chan askResult) askResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("ask_user did not return")
	}
	return askResult{}
}

// asked waits until n ask_user questions are queued and open: their chat
// items are there, with no outcome. It returns their tool_use_ids.
func (f *awaitingFixture) asked(t *testing.T, n int) []string {
	t.Helper()
	var open []string
	testutil.Eventually(t, strconv.Itoa(n)+" questions queued", 10*time.Second, func() bool {
		open = open[:0]
		for id, o := range f.outcomes(t) {
			if strings.HasPrefix(id, "perm-koecode-ask-") && o == "" {
				open = append(open, strings.TrimPrefix(id, "perm-"))
			}
		}
		return len(open) == n
	})
	return open
}

// notReturned fails when the call already returned.
func notReturned(t *testing.T, ch chan askResult, after string) {
	t.Helper()
	select {
	case r := <-ch:
		t.Fatalf("the call returned after %s: %+v", after, r)
	default:
	}
}

// Two questions answered one after the other with question.answer: the call
// gets each chosen label, the agent's provider is never asked, and the entry
// leaves the queue, the session working again.
func TestAskUserTwoQuestions(t *testing.T) {
	f := askFixture(t, true)
	ctx := testutil.Context(t, 20*time.Second)
	res := f.ask(ctx, askItems())
	pp := f.shownQuestion(t, "Which database?")
	if pp.ToolUseID == nil || !strings.HasPrefix(*pp.ToolUseID, "koecode-ask-") || pp.Tool != provider.QuestionTool {
		t.Fatalf("pending %+v", pp)
	}
	if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 0, 1); err != nil {
		t.Fatal(err)
	}
	notReturned(t, res, "the first answer")
	if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 1, 0); err != nil {
		t.Fatal(err)
	}
	r := receive(t, res)
	if r.err != nil || !r.ans.Answered || !slices.Equal(r.ans.Labels, []string{"SQLite", "Yes"}) {
		t.Fatalf("answer %+v %v", r.ans, r.err)
	}
	f.noPending(t)
	if o := f.outcomes(t)["perm-"+*pp.ToolUseID]; o != string(koewire.ChatPermissionOutcomeAllowed) {
		t.Errorf("chat item outcome %q, want allowed", o)
	}
	if a := f.activity(); a != koewire.SessionActivityWorking {
		t.Errorf("activity %v, want working again", a)
	}
	if got := len(f.p.session(f.id).answers); got != 0 {
		t.Errorf("the provider got %d answers", got)
	}
}

// A refusal of the question, a cancel of the turn and the agent dropping the
// call (its context ends) each end the call with «no answer»: the entry
// leaves the queue and its chat item is denied.
func TestAskUserUnansweredCloses(t *testing.T) {
	for _, how := range []string{"refusal", "cancel", "dropped call"} {
		t.Run(how, func(t *testing.T) {
			f := askFixture(t, true)
			ctx := testutil.Context(t, 20*time.Second)
			callCtx, drop := context.WithCancel(ctx)
			defer drop()
			res := f.ask(callCtx, askItems())
			pp := f.shownQuestion(t, "Which database?")
			if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 0, 1); err != nil {
				t.Fatal(err)
			}
			switch how {
			case "refusal":
				if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, *pp.ToolUseID), provider.PermissionAnswer{}); err != nil {
					t.Fatal(err)
				}
			case "cancel":
				if err := f.m.Cancel(ctx, f.id); err != nil {
					t.Fatal(err)
				}
			case "dropped call":
				drop()
			}
			if r := receive(t, res); r.err != nil || r.ans.Answered || r.ans.Labels != nil {
				t.Fatalf("after the %s: %+v %v", how, r.ans, r.err)
			}
			f.noPending(t)
			if o := f.outcomes(t)["perm-"+*pp.ToolUseID]; o != string(koewire.ChatPermissionOutcomeDenied) {
				t.Errorf("chat item outcome %q, want denied", o)
			}
		})
	}
}

// TestAskUserCancelEndsTheCallFirst: an agent inside an ask_user call (as
// fakecodex is) takes the turn's interrupt only once the call returns. So the
// cancel ends the engine's questions, unanswered, before the interrupt;
// otherwise both would wait on each other.
func TestAskUserCancelEndsTheCallFirst(t *testing.T) {
	f := askFixture(t, true)
	ctx := testutil.Context(t, 20*time.Second)
	res := f.ask(ctx, askItems())
	pp := f.shownQuestion(t, "Which database?")
	returned := make(chan struct{})
	sess := f.p.session(f.id)
	sess.mu.Lock()
	sess.cancelWait = returned
	sess.mu.Unlock()
	got := make(chan askResult, 1)
	go func() {
		r := <-res
		close(returned)
		got <- r
	}()
	cancelCtx := testutil.Context(t, 5*time.Second)
	if err := f.m.Cancel(cancelCtx, f.id); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if r := receive(t, got); r.err != nil || r.ans.Answered {
		t.Fatalf("after the cancel: %+v %v", r.ans, r.err)
	}
	if sess.interrupts() != 1 {
		t.Errorf("%d interrupts, want 1", sess.interrupts())
	}
	if o := f.outcomes(t)["perm-"+*pp.ToolUseID]; o != string(koewire.ChatPermissionOutcomeDenied) {
		t.Errorf("chat item outcome %q, want denied", o)
	}
}

// The engine's ask_user question is an entry of its own that nothing the
// agent reports closes (Codex and ACP agents go on sending activity while it
// waits); it keeps its tool_use_id and answers so far, the call does not
// return, and the answer still reaches it.
func TestAskUserKeptWhileTheAgentWorks(t *testing.T) {
	f := askFixture(t, true)
	ctx := testutil.Context(t, 20*time.Second)
	res := f.ask(ctx, askItems())
	pp := f.shownQuestion(t, "Which database?")
	id := *pp.ToolUseID
	if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 0, 1); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvResponse, ID: "msg-1", Text: "Waiting for the user."})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_ls"})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Bash", ToolUseID: "tu_ls"})
	f.emit(provider.Event{Kind: provider.EvResponse, ID: "msg-2", Text: "Still waiting."})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	f.handled(t)
	notReturned(t, res, "the agent's activity")
	pp = f.pendingNow()
	if pp == nil || pp.ToolUseID == nil || *pp.ToolUseID != id || pp.Tool != provider.QuestionTool ||
		pp.Question == nil || pp.Question.CurrentIndex != 1 || !slices.Equal(pp.Question.Answers, []int64{1}) {
		t.Fatalf("pending after the agent's activity %+v", pp)
	}
	if a := f.activity(); a != koewire.SessionActivityWaitingPermission {
		t.Errorf("activity %v, want waiting_permission", a)
	}
	if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 1, 0); err != nil {
		t.Fatal(err)
	}
	r := receive(t, res)
	if r.err != nil || !r.ans.Answered || !slices.Equal(r.ans.Labels, []string{"SQLite", "Yes"}) {
		t.Fatalf("answer %+v %v", r.ans, r.err)
	}
	f.noPending(t)
	if a := f.activity(); a != koewire.SessionActivityIdle {
		t.Errorf("activity %s, want idle: the turn ended while the question was open", a)
	}
}

// The provider's report that a request closed is never the engine question's
// close, whatever id it names: its own, another request's or one nobody
// asked.
func TestAskUserNotClosedByResolutions(t *testing.T) {
	f := askFixture(t, true)
	ctx := testutil.Context(t, 20*time.Second)
	res := f.ask(ctx, askItems()[:1])
	pp := f.shownQuestion(t, "Which database?")
	id := *pp.ToolUseID
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: id, Resolution: provider.PermissionGranted})
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: id, Resolution: provider.PermissionDenied})
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_unknown", Resolution: provider.PermissionGranted})
	f.handled(t)
	notReturned(t, res, "a provider resolution")
	f.shown(t, id)
	if o := f.outcomes(t)["perm-"+id]; o != "" {
		t.Fatalf("chat item outcome %q after a provider resolution", o)
	}
	if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 0, 0); err != nil {
		t.Fatal(err)
	}
	if r := receive(t, res); !r.ans.Answered || r.ans.Labels[0] != "Postgres" {
		t.Fatalf("answer %+v", r.ans)
	}
}

// The questions of ask_user and the agent's requests share one queue in
// arrival order. A question asked while the agent's request tu_1 is open
// waits behind it (it takes no answer) and is shown once tu_1 is resolved;
// an agent request asked while the question is shown waits behind the
// question.
func TestAskUserQueuedInArrivalOrder(t *testing.T) {
	f := askFixture(t, true)
	ctx := testutil.Context(t, 20*time.Second)
	f.request("tu_1", "Bash", "ls", false)
	f.shown(t, "tu_1")
	res := f.ask(ctx, askItems()[:1])
	ask := f.asked(t, 1)[0]
	if pp := f.pendingNow(); pp == nil || *pp.ToolUseID != "tu_1" {
		t.Fatalf("pending %+v, want tu_1 still", pp)
	}
	if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 0, 0); !errors.Is(err, session.ErrNoPendingQuery) {
		t.Fatalf("the question behind tu_1 took an answer: %v", err)
	}
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_1", Resolution: provider.PermissionGranted})
	f.shown(t, ask)

	f.request("tu_2", "Bash", "pwd", false)
	f.handled(t)
	if pp := f.pendingNow(); pp == nil || *pp.ToolUseID != ask {
		t.Fatalf("pending %+v, want the question still", pp)
	}
	if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 0, 1); err != nil {
		t.Fatal(err)
	}
	if r := receive(t, res); r.err != nil || !r.ans.Answered || r.ans.Labels[0] != "SQLite" {
		t.Fatalf("answer %+v %v", r.ans, r.err)
	}
	f.shown(t, "tu_2")
}

// Two calls at once queue in order and are shown one after the other; a
// call the agent drops while it waits behind another leaves the queue, and
// the session's end ends the one left unanswered.
func TestAskUserQueueAndEnd(t *testing.T) {
	f := askFixture(t, true)
	ctx := testutil.Context(t, 20*time.Second)
	first := f.ask(ctx, askItems()[:1])
	f.shownQuestion(t, "Which database?")
	second := f.ask(ctx, askItems()[1:])
	f.asked(t, 2)
	f.shownQuestion(t, "Which database?")
	if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 0, 0); err != nil {
		t.Fatal(err)
	}
	if r := receive(t, first); !r.ans.Answered || r.ans.Labels[0] != "Postgres" {
		t.Fatalf("first %+v", r.ans)
	}
	f.shownQuestion(t, "Run the migrations?")

	dropCtx, drop := context.WithCancel(ctx)
	third := f.ask(dropCtx, []koewire.QuestionItem{{Question: "Third?", Options: []koewire.QuestionOption{{Label: "A"}}}})
	f.asked(t, 2)
	drop() // dropped while it waits its turn
	if r := receive(t, third); r.ans.Answered {
		t.Fatalf("dropped call answered %+v", r.ans)
	}
	f.asked(t, 1)
	f.shownQuestion(t, "Run the migrations?")
	if err := f.m.Close(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	if r := receive(t, second); r.ans.Answered {
		t.Fatalf("answered after the session closed %+v", r.ans)
	}
	if s, _ := f.m.Session(f.id); s.PendingPermission != nil {
		t.Errorf("a stopped session keeps %+v", s.PendingPermission)
	}
}

// Questions without text or options are refused before anything is
// shown, and a session whose agent has questions of its own may not ask.
func TestAskUserRefused(t *testing.T) {
	f := askFixture(t, true)
	ctx := testutil.Context(t, 10*time.Second)
	for _, qs := range [][]koewire.QuestionItem{
		nil,
		{{Question: " ", Options: []koewire.QuestionOption{{Label: "A"}}}},
		{{Question: "Q?", Options: []koewire.QuestionOption{}}},
		{{Question: "Q?", Options: []koewire.QuestionOption{{Label: ""}}}},
	} {
		if _, err := f.m.AskUser(ctx, f.id, qs); !errors.Is(err, session.ErrAskInvalid) {
			t.Errorf("%+v: %v", qs, err)
		}
	}
	if s, _ := f.m.Session(f.id); s.PendingPermission != nil {
		t.Errorf("pending %+v", s.PendingPermission)
	}
	claude := askFixture(t, false)
	if _, err := claude.m.AskUser(ctx, claude.id, askItems()); !errors.Is(err, session.ErrAskUnavailable) {
		t.Errorf("Claude Code: %v", err)
	}
}

// Only a session whose agent has no questions of its own gets ask_user
// listed: the engine sets catalog.AskUserEnv on its koecode MCP server.
func TestAskUserListedByEnv(t *testing.T) {
	for _, engine := range []bool{true, false} {
		p := newStubProvider()
		m := newStubManager(t, p, func(c *session.Config) {
			c.KoeCodeMCP = &provider.MCPServer{Command: "koecode", Args: []string{"mcp"}}
			if engine {
				c.Providers = []provider.Provider{askProvider{p}}
			}
		})
		ctx := context.Background()
		rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Resume(ctx, rec.ID()); err != nil {
			t.Fatal(err)
		}
		cfg := p.session(rec.ID()).cfg
		if got := cfg.KoeCodeMCP.Env[catalog.AskUserEnv] == "1"; got != engine {
			t.Errorf("engine questions %v: env %v", engine, cfg.KoeCodeMCP.Env)
		}
	}
}

// An option the question does not have is not an answer: the question
// stays, and a real option still answers it.
func TestAskUserOptionOutOfRange(t *testing.T) {
	f := askFixture(t, true)
	ctx := testutil.Context(t, 20*time.Second)
	res := f.ask(ctx, askItems()[:1])
	f.shownQuestion(t, "Which database?")
	for _, option := range []int{-1, 2, 7} {
		if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 0, option); !errors.Is(err, session.ErrNoPendingQuery) {
			t.Fatalf("option %d: %v, want ErrNoPendingQuery", option, err)
		}
	}
	f.shownQuestion(t, "Which database?")
	if err := f.m.AnswerQuestion(ctx, f.id, f.m.RequestID(f.id, ""), 0, 1); err != nil {
		t.Fatal(err)
	}
	if r := receive(t, res); !r.ans.Answered || r.ans.Labels[0] != "SQLite" {
		t.Fatalf("answer %+v", r.ans)
	}
}

// ask_user's sizes are bounded: questions, options, texts, and the calls
// one session may have waiting.
func TestAskUserLimits(t *testing.T) {
	long := strings.Repeat("é", 1001)
	short := strings.Repeat("x", 301)
	opt := []koewire.QuestionOption{{Label: "A"}}
	for name, qs := range map[string][]koewire.QuestionItem{
		"five questions": slices.Repeat([]koewire.QuestionItem{{Question: "Q?", Options: opt}}, 5),
		"nine options":   {{Question: "Q?", Options: slices.Repeat(opt, 9)}},
		"long question":  {{Question: long, Options: opt}},
		"long header":    {{Question: "Q?", Header: &short, Options: opt}},
		"long label":     {{Question: "Q?", Options: []koewire.QuestionOption{{Label: short}}}},
		"long detail":    {{Question: "Q?", Options: []koewire.QuestionOption{{Label: "A", Description: &short}}}},
	} {
		if err := session.ValidQuestions(qs); !errors.Is(err, session.ErrAskInvalid) {
			t.Errorf("%s: %v, want ErrAskInvalid", name, err)
		}
	}
	if err := session.ValidQuestions(slices.Repeat([]koewire.QuestionItem{{Question: "Q?", Options: slices.Repeat(opt, 8)}}, 4)); err != nil {
		t.Errorf("at the limits: %v", err)
	}

	f := askFixture(t, true)
	ctx := testutil.Context(t, 20*time.Second)
	waiting := make([]chan askResult, 4)
	for i := range waiting {
		waiting[i] = f.ask(ctx, askItems()[:1])
	}
	f.asked(t, 4)
	// The session holds as many calls as it may.
	if _, err := f.m.AskUser(ctx, f.id, askItems()[:1]); !errors.Is(err, session.ErrAskBusy) {
		t.Fatalf("a fifth waiting call: %v, want ErrAskBusy", err)
	}
	if err := f.m.Close(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	for _, ch := range waiting {
		receive(t, ch)
	}
}
