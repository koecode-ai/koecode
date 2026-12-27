// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's inbox tools on a real decision service and plans' service.

type decisionFixture struct {
	*planFixture
	dec  *autonomy.DecisionService
	turn session.TurnOpening
	// dir holds the decision store and the autonomy log.
	dir string
}

func newDecisionFixture(t *testing.T) *decisionFixture {
	t.Helper()
	f := &decisionFixture{planFixture: newPlanFixture(t), dir: t.TempDir()}
	store, err := autonomy.OpenStore(autonomy.StoreConfig{Dir: f.dir})
	if err != nil {
		t.Fatal(err)
	}
	f.dec = autonomy.NewDecisionService(autonomy.DecisionDeps{Store: store, Log: autonomy.OpenLog(autonomy.LogConfig{Dir: f.dir})})
	f.tl.deps.Decisions = f.dec
	f.tl.deps.TurnOpening = func(id string) (session.TurnOpening, bool) {
		if id != f.koe.Session {
			return session.TurnOpening{}, false
		}
		return f.turn, true
	}
	return f
}

func (f *decisionFixture) item(t *testing.T, id string) autonomy.Decision {
	t.Helper()
	b := f.dec.Book()
	d, ok := b.Item(id)
	if !ok {
		t.Fatalf("no item %s", id)
	}
	return d
}

func TestDecisionToolsPost(t *testing.T) {
	f := newDecisionFixture(t)
	out, failure := f.call(t, f.koe, "post_decision", Args{
		"title": "¿Telemetría?", "context": "Hay que elegir", "session": "WEB",
		"options":        []any{"HTTPS", map[string]any{"label": "MQTT", "detail": "menos consumo"}},
		"recommendation": "mqtt", "recommendation_reason": "batería", "urgency": "blocking",
	})
	if failure != "" {
		t.Fatal(failure)
	}
	id, _ := out["id"].(string)
	if !ids.IsUUID(id) || id != strings.ToUpper(id) || out["status"] != "open" || out["success"] != true || out["note"] != nil {
		t.Fatalf("post_decision %v", out)
	}
	d := f.item(t, id)
	if d.Cause.SessionID != "s-1" || d.ProjectID != planProjA || *d.Recommendation != 1 || d.Options[0] != (autonomy.DecisionOption{Label: "HTTPS"}) || d.Options[1].Detail != "menos consumo" || d.Urgency != autonomy.UrgencyBlocking {
		t.Errorf("item %+v", d)
	}
	// The same title and origin: updated, not duplicated.
	again, _ := f.call(t, f.koe, "post_decision", Args{"title": "¿telemetría?", "context": "otra", "session": "web", "options": []any{"a", "b"}})
	if again["id"] != id || again["note"] == nil {
		t.Errorf("repost %v", again)
	}

	for _, c := range []struct {
		args Args
		want string
	}{
		{Args{"title": "x", "context": "y", "session": "nadie"}, "post_decision failed: session 'nadie' not found (use UUID or exact name)"},
		{Args{"title": "x", "context": "y", "project": "Gamma"}, "post_decision failed: project 'Gamma' not found (use UUID or exact name)"},
		{Args{"title": "x", "context": "y", "options": []any{"a", "b"}, "recommendation": 5.0}, "post_decision failed: recommendation must be an option's index (0-based) or label"},
		{Args{"title": "x", "context": "y", "options": []any{"a", "b"}, "urgency": "now"}, "post_decision failed: urgency must be normal or blocking"},
		{Args{"title": "x", "context": "y", "options": []any{"a"}}, "post_decision failed: a decision needs 2 to 5 options"},
		{Args{"title": "x", "context": "y", "plan_series": []any{1.0}}, "post_decision failed: plan_series needs `project` (or a `session` of the project)"},
	} {
		f.fails(t, f.koe, "post_decision", c.args, c.want)
	}
	f.fails(t, f.koe, "post_user_action", Args{"title": "x", "context": "y", "request": "permission"},
		"post_user_action failed: `request` needs `session`")
	f.fails(t, f.koe, "post_user_action", Args{"title": "x", "context": "y", "session": "web", "request": "soon"},
		"post_user_action failed: request must be permission or question")
	f.fails(t, f.koe, "post_decision", Args{"title": "x", "context": "y", "options": []any{"a", "b"}, "plan": 1.0},
		"post_decision failed: `plan` needs `project` (or a `session` of the project)")
	f.fails(t, f.koe, "post_user_action", Args{"title": "x", "context": "y", "plan_series": []any{1.0}, "project": "Alpha"},
		"post_user_action failed: plan_series goes with post_decision")
	f.fails(t, f.koe, "post_user_action", Args{"topic": strings.Repeat("t", 41), "title": "x", "context": "y"},
		"post_user_action failed: topic is longer than 40 characters: give it in a few words")
}

// An escalation's topic is kept, heads its title, and list_decisions says
// it; one posted without it has none.
func TestDecisionToolsTopic(t *testing.T) {
	f := newDecisionFixture(t)
	out, failure := f.call(t, f.koe, "post_user_action", Args{"topic": "Versión 2.2", "title": "Reinicia la app del Mac", "context": "c"})
	if failure != "" {
		t.Fatal(failure)
	}
	d := f.item(t, out["id"].(string))
	if d.Topic != "Versión 2.2" || d.Title != "Versión 2.2: Reinicia la app del Mac" {
		t.Errorf("item %q / %q", d.Topic, d.Title)
	}
	if _, failure := f.call(t, f.koe, "post_decision", Args{"title": "¿Sin tema?", "context": "c", "options": []any{"a", "b"}}); failure != "" {
		t.Fatal(failure)
	}
	list, _ := f.call(t, f.koe, "list_decisions", Args{"state": "all"})
	topics := map[any]any{}
	for _, it := range list["decisions"].([]any) {
		m := it.(map[string]any)
		topics[m["title"]] = m["topic"]
	}
	if topics["Versión 2.2: Reinicia la app del Mac"] != "Versión 2.2" || topics["¿Sin tema?"] != nil {
		t.Errorf("topics %v", topics)
	}
}

// A plan series: the engine words the options (option 0 approves) by id,
// stored as such in the inbox and the autonomy log; the answer still names
// the option, by index, label or id.
func TestDecisionToolsPlanSeries(t *testing.T) {
	f := newDecisionFixture(t)
	first := f.basic(t)
	second := f.createSteps(t, Args{"title": "API", "goal": "The API"})["plan"].(map[string]any)["id"].(string)
	out, failure := f.call(t, f.koe, "post_decision", Args{
		"title": "Launch both plans?", "context": "Web and API", "project": "Alpha",
		"options": []any{"ignored", "too"}, "plan_series": []any{1.0, "2"},
	})
	if failure != "" {
		t.Fatal(failure)
	}
	id := out["id"].(string)
	wantOptions := []autonomy.DecisionOption{
		{ID: autonomy.OptionApproveSeries, Label: "Approve the series"},
		{ID: autonomy.OptionNotYet, Label: "Not yet"},
	}
	if d := f.item(t, id); !slices.Equal(d.Series, []string{first, second}) || !slices.Equal(d.Options, wantOptions) {
		t.Errorf("series %+v", d)
	}
	f.fails(t, f.koe, "post_decision", Args{"title": "other", "context": "y", "project": "Alpha", "plan_series": []any{1.0, first}},
		"post_decision failed: a plan appears twice in plan_series")
	f.fails(t, f.koe, "post_decision", Args{"title": "other", "context": "y", "project": "Alpha", "plan_series": []any{9.0}},
		"post_decision failed: plan '9' not found in project 'Alpha' (see list_plans)")

	// Koe records the user's «not yet» by the option's id.
	f.turn = session.TurnOpening{Origin: provenance.Device("d", "iPhone")}
	rec, failure := f.call(t, f.koe, "record_user_answer", Args{"id": id, "option": autonomy.OptionNotYet})
	if failure != "" || rec["answer"] != "Not yet" {
		t.Fatalf("record %v %q", rec, failure)
	}

	// Read back from disk: the inbox and the log keep the ids.
	store, err := autonomy.OpenStore(autonomy.StoreConfig{Dir: f.dir})
	if err != nil {
		t.Fatal(err)
	}
	book := store.Decisions()
	d, ok := book.Item(id)
	if !ok || !slices.Equal(d.Options, wantOptions) || d.Answer == nil || d.Answer.OptionIndex == nil || *d.Answer.OptionIndex != 1 {
		t.Fatalf("stored %+v", d)
	}
	if w := autonomy.DecisionToKoeWire(d); len(w.Options) != 2 || w.Options[0].ID == nil || *w.Options[0].ID != autonomy.OptionApproveSeries ||
		w.Options[1].ID == nil || *w.Options[1].ID != autonomy.OptionNotYet || w.Options[1].Label != "Not yet" {
		t.Errorf("KoeWire options %+v", w.Options)
	}
	entries, err := autonomy.OpenLog(autonomy.LogConfig{Dir: f.dir}).Entries()
	if err != nil {
		t.Fatal(err)
	}
	logged := 0
	for _, e := range entries {
		if e.Decision != nil && e.Decision.ID == d.ID {
			logged++
			if !slices.Equal(e.Decision.Options, wantOptions) {
				t.Errorf("log entry options %+v", e.Decision.Options)
			}
		}
	}
	if logged == 0 {
		t.Errorf("no log entry of the decision in %+v", entries)
	}
}

// The cause an escalation is tied to, which closes it by itself: the
// session's open request, the session, the plan.
func TestDecisionToolsCause(t *testing.T) {
	f := newDecisionFixture(t)
	plan := f.basic(t)
	perm, _ := f.call(t, f.koe, "post_user_action", Args{"title": "Aprueba", "context": "y", "session": "web", "request": "permission"})
	if c := f.item(t, perm["id"].(string)).Cause; c.SessionID != "s-1" || c.Request != autonomy.RequestPermission {
		t.Errorf("permission %+v", c)
	}
	onPlan, failure := f.call(t, f.koe, "post_decision", Args{"title": "¿Integro?", "context": "y", "project": "Alpha", "plan": 1.0, "options": []any{"Sí", "No"}})
	if failure != "" {
		t.Fatal(failure)
	}
	if c := f.item(t, onPlan["id"].(string)).Cause; c.PlanID != plan || c.SessionID != "" || c.Request != "" {
		t.Errorf("plan %+v", c)
	}
}

func TestDecisionToolsListWithdrawAndRecord(t *testing.T) {
	f := newDecisionFixture(t)
	a, _ := f.call(t, f.koe, "post_decision", Args{"title": "A", "context": "c", "session": "web", "options": []any{"Sí", "No"}})
	b, _ := f.call(t, f.koe, "post_user_action", Args{"title": "B", "context": "c"})
	idA, idB := a["id"].(string), b["id"].(string)

	list, _ := f.call(t, f.koe, "list_decisions", Args{})
	items := list["decisions"].([]any)
	if len(items) != 2 {
		t.Fatalf("list %v", list)
	}
	first := items[0].(map[string]any)
	if first["id"] != idA || first["session"] != "web" || first["project"] != "Alpha" || first["kind"] != "decision" ||
		!slices.Equal(anyStrings(first["options"]), []string{"Sí", "No"}) || first["urgency"] != "normal" {
		t.Errorf("summary %v", first)
	}
	f.fails(t, f.koe, "list_decisions", Args{"state": "closed"}, "list_decisions failed: state must be open, answered, resolved, withdrawn or all")

	// record_user_answer: only in a turn the user opened.
	f.fails(t, f.koe, "record_user_answer", Args{"id": idA, "option": "sí"}, "record_user_answer failed: "+notUserTurn)
	f.turn = session.TurnOpening{Origin: provenance.Device("d", "iPhone"), Mixed: true}
	f.fails(t, f.koe, "record_user_answer", Args{"id": idA, "option": "sí"}, "record_user_answer failed: "+notUserTurn)
	f.turn = session.TurnOpening{Origin: provenance.Digest()}
	f.fails(t, f.koe, "record_user_answer", Args{"id": idA, "option": "sí"}, "record_user_answer failed: "+notUserTurn)
	f.turn = session.TurnOpening{Origin: provenance.Device("d", "iPhone")}
	f.fails(t, f.koe, "record_user_answer", Args{"id": idA, "option": "quizá"}, "record_user_answer failed: option must be an option's index (0-based) or label")
	f.fails(t, f.koe, "record_user_answer", Args{"id": "nope"}, "record_user_answer failed: missing or invalid id")
	missing := strings.ToUpper(ids.UUID())
	f.fails(t, f.koe, "record_user_answer", Args{"id": missing}, "record_user_answer failed: no decision "+missing)
	rec, failure := f.call(t, f.koe, "record_user_answer", Args{"id": strings.ToLower(idA), "option": "sí", "answer": "cuanto antes"})
	if failure != "" || rec["answer"] != "Sí — cuanto antes" || rec["id"] != idA {
		t.Fatalf("record %v %q", rec, failure)
	}
	if d := f.item(t, idA); d.Answer.Device != "Koe" || d.DeliveredAt == nil {
		t.Errorf("recorded %+v", d)
	}

	w, failure := f.call(t, f.koe, "withdraw_decision", Args{"id": idB})
	if failure != "" || w["status"] != "withdrawn" {
		t.Fatalf("withdraw %v %q", w, failure)
	}
	if d := f.item(t, idB); d.ClosedReason != "withdrawn by Koe" {
		t.Errorf("reason %q", d.ClosedReason)
	}
	f.fails(t, f.koe, "withdraw_decision", Args{"id": idB}, "withdraw_decision failed: decision «B» is already withdrawn")
	f.fails(t, f.koe, "withdraw_decision", Args{"id": "B"}, "withdraw_decision failed: missing or invalid id")

	answered, _ := f.call(t, f.koe, "list_decisions", Args{"state": "answered"})
	if items := answered["decisions"].([]any); len(items) != 1 || items[0].(map[string]any)["answer_delivered"] != true {
		t.Errorf("answered %v", answered)
	}
	all, _ := f.call(t, f.koe, "list_decisions", Args{"state": "all"})
	if items := all["decisions"].([]any); len(items) != 2 {
		t.Errorf("all %v", all)
	}
	if open, _ := f.call(t, f.koe, "list_decisions", Args{}); len(open["decisions"].([]any)) != 0 {
		t.Errorf("open %v", open)
	}
}

// Only the orchestrator, by its ancestry, reaches the inbox; a standard
// session is told the tool is not available, whatever it claims.
func TestDecisionToolsOnlyKoe(t *testing.T) {
	f := newDecisionFixture(t)
	f.tl.deps.SessionRole = func(id string) catalog.Role {
		if id == "koe" {
			return catalog.RoleOrchestrator
		}
		return catalog.RoleStandard
	}
	for _, tool := range []string{"post_decision", "post_user_action", "list_decisions", "withdraw_decision", "record_user_answer"} {
		res, err := f.tl.handle(rpc.Call{Ctx: context.Background(), Principal: &rpc.Principal{Role: rpc.RoleSession, Session: "s-1"}},
			&koewire.McpCallParams{Tool: tool, Arguments: map[string]any{"title": "x", "context": "y", "id": ids.UUID()}})
		if err != nil || !isError(res) || text(res) != catalog.NotAvailable(tool) {
			t.Errorf("%s from a standard session: %+v %v", tool, res, err)
		}
		res, err = f.tl.handle(rpc.Call{Ctx: context.Background(), Principal: &rpc.Principal{Role: rpc.RoleSession, Session: "koe"}},
			&koewire.McpCallParams{Tool: tool, Arguments: map[string]any{"title": "x", "context": "y", "id": ids.UUID()}})
		if err != nil || res == nil || text(res) == catalog.NotAvailable(tool) {
			t.Errorf("%s from Koe: %+v %v", tool, res, err)
		}
	}
	// Without the inbox, the tools say so.
	f.tl.deps.Decisions = nil
	f.fails(t, f.koe, "list_decisions", Args{}, "list_decisions failed: escalations are not available")
}

func anyStrings(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, it := range items {
		s, _ := it.(string)
		out = append(out, s)
	}
	return out
}
