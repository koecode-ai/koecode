// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"errors"
	"strings"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Questions asks the user an ask_user call's questions
// (session.Manager.AskUser).
type Questions interface {
	AskUser(ctx context.Context, sessionID string, qs []koewire.QuestionItem) (session.AskAnswer, error)
}

// askUserTool is ask_user: the engine's question for a session whose agent
// has none of its own (Codex, ACP agents). A plan agent never gets here
// (its roles do not allow the tool); a session whose agent has its own
// questions is refused by the session layer. The call waits for the user.
func (t *Tools) askUserTool(c Call, args Args) *koewire.McpCallResult {
	if t.deps.Questions == nil {
		return Failure("ask_user failed: questions are not available")
	}
	if c.Session == "" {
		return Failure("ask_user failed: " + session.ErrAskUnavailable.Error())
	}
	qs := askQuestions(args["questions"])
	ans, err := t.deps.Questions.AskUser(c.Ctx, c.Session, qs)
	switch {
	case errors.Is(err, session.ErrAskInvalid), errors.Is(err, session.ErrAskUnavailable), errors.Is(err, session.ErrAskBusy):
		return Failure("ask_user failed: " + err.Error())
	case err != nil:
		return Failure("ask_user failed: " + errorText(err))
	}
	if !ans.Answered {
		return Text(jsonText(map[string]any{
			"answered": false,
			"message":  "The user did not answer (they dismissed the question or cancelled the turn). Do not assume an answer.",
		}))
	}
	answers := make([]map[string]any, len(qs))
	for i, q := range qs {
		answers[i] = map[string]any{"question": q.Question, "answer": ans.Labels[i]}
	}
	out := map[string]any{"answered": true, "answers": answers}
	if ans.Context != "" {
		out["context"] = ans.Context
	}
	return Text(jsonText(out))
}

// askQuestions are the questions of ask_user's arguments, as the agent
// sent them; what is not a question is left out, so an empty list is
// refused by the session layer.
func askQuestions(v any) []koewire.QuestionItem {
	list, _ := v.([]any)
	out := make([]koewire.QuestionItem, 0, len(list))
	for _, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		q := koewire.QuestionItem{Question: strings.TrimSpace(Args(m).str("question")), Options: []koewire.QuestionOption{}}
		if h := strings.TrimSpace(Args(m).str("header")); h != "" {
			q.Header = &h
		}
		opts, _ := m["options"].([]any)
		for _, o := range opts {
			om, ok := o.(map[string]any)
			if !ok {
				continue
			}
			opt := koewire.QuestionOption{Label: strings.TrimSpace(Args(om).str("label"))}
			if d := strings.TrimSpace(Args(om).str("description")); d != "" {
				opt.Description = &d
			}
			q.Options = append(q.Options, opt)
		}
		out = append(out, q)
	}
	return out
}
