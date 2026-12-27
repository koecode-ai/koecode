// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's question tools through MCP: in Assistant answer_question chooses
// only in a turn the user opened, whatever else opened it; pass_question
// hands the question on with Koe's note and is Koe's alone.

// handQuestion is the session layer's HandQuestion over the rig's
// sessions: a stale id is refused, a koe route becomes user, the note is
// set.
func (k *koeRig) handQuestion(id, qid, reason string, note *string) (session.QuestionRoute, error) {
	k.live.mu.Lock()
	defer k.live.mu.Unlock()
	for i := range k.live.sessions {
		s := &k.live.sessions[i]
		if s.ID != id {
			continue
		}
		pp := s.PendingPermission
		switch {
		case pp == nil:
			return session.QuestionRoute{}, session.ErrNoQuestion
		case pp.Question == nil:
			return session.QuestionRoute{}, session.ErrNotAQuestion
		case pp.RequestID != qid:
			return session.QuestionRoute{}, &session.StaleQuestionError{Asked: qid, Open: pp.RequestID}
		}
		cp := *pp
		moved := cp.Route != nil && *cp.Route == koewire.QuestionRouteKoe
		if moved {
			cp.Route = new(koewire.QuestionRouteUser)
		}
		if note != nil {
			cp.KoeNote = koewire.OptString(*note)
		}
		s.PendingPermission = &cp
		return session.QuestionRoute{QuestionID: qid, Route: *cp.Route, Moved: moved}, nil
	}
	return session.QuestionRoute{}, session.ErrNotFound
}

// openQuestion opens a two-question dialog in the Codex session with id
// qid and route.
func (k *koeRig) openQuestion(qid string, route koewire.QuestionRoute) {
	q := &koewire.Question{Questions: []koewire.QuestionItem{
		{Question: "Which database?", Options: []koewire.QuestionOption{{Label: "Postgres"}, {Label: "SQLite"}}},
		{Question: "Migrate now?", Options: []koewire.QuestionOption{{Label: "Yes"}, {Label: "Later"}}},
	}, Answers: []int64{}}
	k.live.mu.Lock()
	for i := range k.live.sessions {
		if k.live.sessions[i].ID == msgCodex {
			k.live.sessions[i].PendingPermission = &koewire.PendingPermission{Tool: "AskUserQuestion", Question: q,
				RequestID: qid, Route: new(route)}
		}
	}
	k.live.mu.Unlock()
	k.setHold(msgCodex, session.HoldAwaiting)
}

func (k *koeRig) pendingOf(id string) koewire.PendingPermission {
	k.live.mu.Lock()
	defer k.live.mu.Unlock()
	for _, s := range k.live.sessions {
		if s.ID == id && s.PendingPermission != nil {
			return *s.PendingPermission
		}
	}
	return koewire.PendingPermission{}
}

func (k *koeRig) asKoe(tool string, args Args) *koewire.McpCallResult {
	return k.tools.Run(Call{Ctx: context.Background(), Session: msgKoe, Role: catalog.RoleOrchestrator}, tool, args)
}

// answer_question is accepted in a turn the user did not open: there is
// no Assistant refusal any more. Each turn of Koe's that is not the
// user's answers, for any origin; the call is logged, not refused.
func TestAnswerQuestionOutsideUserTurn(t *testing.T) {
	for name, o := range map[string]session.TurnOpening{
		"digest":          {Origin: provenance.Digest()},
		"plan notice":     {Origin: provenance.Plan("p1")},
		"session message": {Origin: provenance.Session(msgOpen, "Worker")},
		"answered wake":   {Origin: provenance.App()},
		"mixed":           {Origin: provenance.Device("iphone", "iPhone"), Mixed: true},
		"local":           {Origin: provenance.Local("c1", "desktop")},
	} {
		t.Run(name, func(t *testing.T) {
			k := newKoeRig(t)
			k.openQuestion("q-1", koewire.QuestionRouteUser)
			k.clockMu.Lock()
			k.opening = &o
			k.clockMu.Unlock()
			args := Args{"session": "Web/worker", "question_id": "q-1", "answers": []any{"Postgres", "Later"}, "reason": "it is obvious"}
			// Without question_id: the refusal says where Koe reads it.
			noID := Args{"session": "Web/worker", "answers": []any{"Postgres", "Later"}, "reason": "it is obvious"}
			if res := k.asKoe("answer_question", noID); !isError(res) || !strings.Contains(text(res), "get_sessions_overview") {
				t.Errorf("no id: %s", text(res))
			}
			if res := k.asKoe("answer_question", args); isError(res) || !strings.Contains(text(res), "Postgres") {
				t.Fatalf("answer: %s", text(res))
			}
			steps := k.steps(t)
			if len(steps) == 0 {
				t.Fatal("not logged")
			}
			if s := steps[len(steps)-1]; s.Outcome == autonomy.OutcomeRefused || s.QuestionID != "q-1" || s.Action != autonomy.ActionAnswerQuestion {
				t.Fatalf("log %+v", s)
			}
		})
	}
}

// pass_question hands a question routed to Koe to the user with the note,
// sets the note on the user's question without moving it, and
// refuses an unresolved session, a stale id and an empty note, every call
// logged. Only Koe has it.
func TestPassQuestionTool(t *testing.T) {
	k := newKoeRig(t)
	k.openQuestion("q-1", koewire.QuestionRouteKoe)
	res := k.asKoe("pass_question", Args{"session": "Web/worker", "question_id": "q-1", "note": "Postgres: it is what prod runs"})
	if isError(res) || !strings.Contains(text(res), "is the user's now") || !strings.Contains(text(res), `"route": "user"`) {
		t.Fatalf("pass: %s", text(res))
	}
	if pp := k.pendingOf(msgCodex); *pp.Route != koewire.QuestionRouteUser || *pp.KoeNote != "Postgres: it is what prod runs" {
		t.Fatalf("pending %+v", pp)
	}
	res = k.asKoe("pass_question", Args{"session": "Web/worker", "question_id": "q-1", "note": "SQLite after all"})
	if isError(res) || !strings.Contains(text(res), "no new notification") || *k.pendingOf(msgCodex).KoeNote != "SQLite after all" {
		t.Fatalf("second pass: %s", text(res))
	}
	for name, args := range map[string]Args{
		"no session of this engine": {"session": "nowhere", "question_id": "q-1", "note": "n"},
		"the open question is now":  {"session": "Web/worker", "question_id": "old", "note": "n"},
		"missing `note`":            {"session": "Web/worker", "question_id": "q-1"},
	} {
		if res := k.asKoe("pass_question", args); !isError(res) || !strings.Contains(text(res), name) {
			t.Errorf("%s: %s", name, text(res))
		}
	}
	steps := k.steps(t)
	if len(steps) != 5 {
		t.Fatalf("log %+v", steps)
	}
	for i, s := range steps {
		want := autonomy.OutcomeRefused
		if i < 2 {
			want = autonomy.OutcomeDone
		}
		if s.Action != autonomy.ActionPassQuestion || s.Outcome != want {
			t.Errorf("step %d: %+v", i, s)
		}
	}
	if _, ok := catalog.LookupForRole(catalog.RoleStandard, "pass_question"); ok {
		t.Error("a standard session may call pass_question")
	}
	if _, ok := catalog.LookupForRole(catalog.RoleOrchestrator, "pass_question"); !ok {
		t.Error("Koe has no pass_question")
	}
}
