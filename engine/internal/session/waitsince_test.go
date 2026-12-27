// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// waitFixture is a manager on the stub provider with a clock of its own
// and the MCP tools on it, as the engine gives them list_sessions.
type waitFixture struct {
	m     *session.Manager
	p     *stubProvider
	clock *clock
	tools *tools.Tools
}

func newWaitFixture(t *testing.T) *waitFixture {
	t.Helper()
	f := &waitFixture{p: newStubProvider(), clock: &clock{t: time.Unix(1_800_000_000, 0)}}
	f.m = newStubManager(t, f.p, func(c *session.Config) { c.Now = f.clock.now })
	f.tools = tools.New(tools.Deps{Sessions: f.m})
	t.Cleanup(f.tools.Close)
	return f
}

// start creates and starts a session named name, running and idle.
func (f *waitFixture) start(t *testing.T, name string) string {
	t.Helper()
	ctx := context.Background()
	rec, err := f.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: name, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if err := f.m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	f.p.session(id).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent-" + name})
	testutil.Eventually(t, name+" ready", 10*time.Second, func() bool {
		st, err := state(f.m, id)
		return err == nil && st.Status == koewire.SessionStatusRunning
	})
	f.p.session(id).emit(provider.Event{Kind: provider.EvProcessingStarted})
	return id
}

// ask has session id's agent ask permission for tool use tu.
func (f *waitFixture) ask(id, tu string) {
	f.p.session(id).emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: tu, Permission: texts.PermissionRun(tu)})
}

// shown waits until session id shows request tu, or none when tu is "".
func (f *waitFixture) shown(t *testing.T, id, tu string) {
	t.Helper()
	testutil.Eventually(t, "request "+tu+" shown", 10*time.Second, func() bool {
		s, _ := f.m.Session(id)
		pp := s.PendingPermission
		if tu == "" {
			return pp == nil && s.Activity == koewire.SessionActivityWorking
		}
		return pp != nil && pp.ToolUseID != nil && *pp.ToolUseID == tu
	})
}

// queued waits until session id holds request tu, shown or not.
func (f *waitFixture) queued(t *testing.T, id, tu string) {
	t.Helper()
	testutil.Eventually(t, "request "+tu+" queued", 10*time.Second, func() bool {
		o, _ := f.m.OpenRequests(id)
		request := f.m.RequestID(id, tu)
		return slices.Contains(o.Permissions, request) || slices.Contains(o.Questions, request)
	})
}

func (f *waitFixture) answer(t *testing.T, id, tu string) {
	t.Helper()
	if err := f.m.AnswerPermission(testutil.Context(t, 10*time.Second), id, f.m.RequestID(id, tu), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
}

// list is list_sessions' answer at the clock's time now, by session name.
func (f *waitFixture) list(t *testing.T, now time.Time) map[string]map[string]any {
	t.Helper()
	f.clock.set(now)
	res := f.tools.Run(tools.Call{Ctx: context.Background()}, "list_sessions", tools.Args{})
	if res == nil || len(res.Content) != 1 || res.Content[0].Text == nil || res.IsError != nil && *res.IsError {
		t.Fatalf("list_sessions = %+v", res)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(*res.Content[0].Text), &list); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, d := range list {
		out[d["name"].(string)] = d
	}
	return out
}

func iso(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// The session layer notes, on its own clock, when each session began waiting
// (session.WaitOf), keeps the date while it goes on waiting, whatever for,
// and drops it when the wait ends; list_sessions dates and orders by it, not
// by when a call first saw the wait.
func TestListSessionsDatesWaitsWhenTheyBegin(t *testing.T) {
	f := newWaitFixture(t)
	t0 := f.clock.now()
	// The later wait is listed first (created first).
	later := f.start(t, "later")
	early := f.start(t, "early")

	// early asks twice at T0, later once ten minutes after.
	f.ask(early, "tu_1")
	f.ask(early, "tu_2")
	f.shown(t, early, "tu_1")
	f.queued(t, early, "tu_2")
	f.clock.set(t0.Add(10 * time.Minute))
	f.ask(later, "tu_9")
	f.shown(t, later, "tu_9")

	// First call an hour after: each wait keeps the date it began.
	got := f.list(t, t0.Add(time.Hour))
	e, l := got["early"], got["later"]
	if e["waiting_since"] != iso(t0) || e["attention_rank"] != float64(1) || e["is_next_needing_attention"] != true {
		t.Errorf("early = %v, want waiting since %s, first and next", e, iso(t0))
	}
	if l["waiting_since"] != iso(t0.Add(10*time.Minute)) || l["attention_rank"] != float64(2) || l["is_next_needing_attention"] != nil {
		t.Errorf("later = %v, want waiting since %s, second", l, iso(t0.Add(10*time.Minute)))
	}

	// Answered, early shows its next request at once: one wait, one date.
	f.answer(t, early, "tu_1")
	f.shown(t, early, "tu_2")
	if e := f.list(t, t0.Add(2*time.Hour))["early"]; e["waiting_since"] != iso(t0) || e["attention_rank"] != float64(1) {
		t.Errorf("early after the first answer = %v, want still waiting since %s", e, iso(t0))
	}

	// Its wait ends; a new one later has its own date.
	f.answer(t, early, "tu_2")
	f.shown(t, early, "")
	if e := f.list(t, t0.Add(2*time.Hour))["early"]; e["needs_attention"] != nil || e["waiting_since"] != nil {
		t.Errorf("early working = %v, want no wait", e)
	}
	f.clock.set(t0.Add(3 * time.Hour))
	f.ask(early, "tu_3")
	f.shown(t, early, "tu_3")
	got = f.list(t, t0.Add(4*time.Hour))
	if e := got["early"]; e["waiting_since"] != iso(t0.Add(3*time.Hour)) || e["attention_rank"] != float64(2) {
		t.Errorf("early's new wait = %v, want since %s, after later", e, iso(t0.Add(3*time.Hour)))
	}
	if l := got["later"]; l["waiting_since"] != iso(t0.Add(10*time.Minute)) || l["is_next_needing_attention"] != true {
		t.Errorf("later = %v, want next, still since %s", l, iso(t0.Add(10*time.Minute)))
	}
}

// A wait whose reason changes is still one wait: a question asked behind a
// permission, shown once the permission is answered, keeps the
// permission's date.
func TestWaitKeepsItsDateAcrossReasons(t *testing.T) {
	f := newWaitFixture(t)
	t0 := f.clock.now()
	id := f.start(t, "s")
	f.ask(id, "tu_1")
	f.shown(t, id, "tu_1")
	_, since := f.m.SessionWaits()
	if !since[id].Equal(t0) {
		t.Fatalf("since %v, want %v", since[id], t0)
	}
	f.p.session(id).emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: provider.QuestionTool, ToolUseID: "q_1",
		Question: &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which?", Options: []koewire.QuestionOption{{Label: "A"}, {Label: "B"}}}}, Answers: []int64{}}})
	f.queued(t, id, "q_1")
	f.clock.set(t0.Add(time.Minute))
	f.answer(t, id, "tu_1")
	testutil.Eventually(t, "question shown", 10*time.Second, func() bool {
		s, _ := f.m.Session(id)
		w, _ := session.WaitOf(s)
		return w == session.WaitQuestion
	})
	if _, since := f.m.SessionWaits(); !since[id].Equal(t0) {
		t.Fatalf("since %v after the reason changed, want %v", since[id], t0)
	}
	// The Session carries the same date, with the wait it gives now.
	s, _ := f.m.Session(id)
	if s.WaitingSince == nil || *s.WaitingSince != t0.UnixMilli() || s.State == nil ||
		*s.State != koewire.SessionStateWaitingForUser || s.WaitingFor == nil || s.WaitingFor.Kind != koewire.SessionWaitKindQuestion {
		t.Fatalf("session state %v, waiting_for %+v, waiting_since %v; want waiting_for_user, question, %d",
			s.State, s.WaitingFor, s.WaitingSince, t0.UnixMilli())
	}
	// Once the wait ends, its date goes with it.
	if err := f.m.AnswerQuestion(testutil.Context(t, 10*time.Second), id, f.m.RequestID(id, ""), 0, 0); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "wait over", 10*time.Second, func() bool {
		s, _ := f.m.Session(id)
		return s.WaitingFor == nil && s.WaitingSince == nil && s.State != nil && *s.State != koewire.SessionStateWaitingForUser
	})
}
