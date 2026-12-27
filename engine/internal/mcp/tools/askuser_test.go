// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

type fakeQuestions struct {
	got []koewire.QuestionItem
	ans session.AskAnswer
	err error
}

func (f *fakeQuestions) AskUser(_ context.Context, _ string, qs []koewire.QuestionItem) (session.AskAnswer, error) {
	f.got = qs
	return f.ans, f.err
}

func askArgs() Args {
	var a Args
	_ = json.Unmarshal([]byte(`{"questions":[
		{"question":"Which database?","header":"DB","options":[{"label":"Postgres","description":"server"},{"label":"SQLite"}]},
		{"question":"Migrate?","options":[{"label":"Yes"},{"label":"No"}]}]}`), &a)
	return a
}

func askText(t *testing.T, r *koewire.McpCallResult) (string, bool) {
	t.Helper()
	if r == nil || len(r.Content) != 1 || r.Content[0].Text == nil {
		t.Fatalf("result %+v", r)
	}
	return *r.Content[0].Text, r.IsError != nil && *r.IsError
}

// ask_user hands the session layer the questions as sent and gives the
// agent the label chosen for each, with the engine's context; «no answer»
// says so; an invalid call or a caller that is no session is an error.
func TestAskUserTool(t *testing.T) {
	q := &fakeQuestions{ans: session.AskAnswer{Answered: true, Labels: []string{"SQLite", "Yes"}, Context: "Koe answered."}}
	tl := New(Deps{Questions: q})
	text, isErr := askText(t, tl.Run(Call{Session: "s1"}, "ask_user", askArgs()))
	if isErr || len(q.got) != 2 || q.got[0].Header == nil || *q.got[0].Header != "DB" || len(q.got[0].Options) != 2 ||
		q.got[0].Options[0].Description == nil {
		t.Fatalf("%s %+v", text, q.got)
	}
	var out struct {
		Answered bool
		Answers  []struct{ Question, Answer string }
		Context  string
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil || !out.Answered || len(out.Answers) != 2 ||
		out.Answers[0].Answer != "SQLite" || out.Answers[1].Question != "Migrate?" || out.Context != "Koe answered." {
		t.Fatalf("result %s", text)
	}

	q.ans = session.AskAnswer{}
	text, isErr = askText(t, tl.Run(Call{Session: "s1"}, "ask_user", askArgs()))
	if isErr || json.Unmarshal([]byte(text), &out) != nil || out.Answered {
		t.Fatalf("no answer: %s", text)
	}

	q.err = session.ErrAskInvalid
	if _, isErr = askText(t, tl.Run(Call{Session: "s1"}, "ask_user", Args{"questions": []any{}})); !isErr {
		t.Error("invalid questions are not an error")
	}
	q.err = nil
	if _, isErr = askText(t, tl.Run(Call{Job: "job-1"}, "ask_user", askArgs())); !isErr {
		t.Error("a plan agent may ask")
	}
	if _, isErr = askText(t, New(Deps{}).Run(Call{Session: "s1"}, "ask_user", askArgs())); !isErr {
		t.Error("ask_user without questions answers")
	}
}
