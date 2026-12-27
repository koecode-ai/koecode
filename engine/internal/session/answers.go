// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"fmt"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
)

// An open session without an agent has no outstanding request. An
// answer from an old notification has the same result as a second answer.
func (m *Manager) answerTarget(ctx context.Context, id string) (*liveSession, error) {
	l, err := m.running(ctx, id)
	if err == ErrNotRunning && m.IsOpen(id) {
		return nil, ErrNoPendingQuery
	}
	return l, err
}

// AnswerPermission answers the open request requestID of the session, its
// Pending.RequestID; a.ToolUseID is the engine's to fill in. A request that
// is not open (answered meanwhile from another device or the agent's
// terminal, another session's) is ErrNoPendingQuery, and nothing reaches the
// agent.
//
// A request that is no question is answered with one of its options
// (Pending.Options): the one a.OptionID names, else the one of its decision
// (chooseOption, the one place a decision becomes an option). The provider
// gets the option's id and the Granted and Always of its kind, and the
// request's chat item records the option chosen and the outcome of its
// kind. An option that is not the open request's, or a decision whose kind
// it does not offer, is provider.ErrInvalidAnswer: nothing reaches the
// agent, and the request stays open with its chat item as it was.
//
// On a question only a refusal is an answer (it cancels the question); an
// allow is ErrQuestionOpen and types nothing, since it would pick an option
// the user did not see, and an option id is provider.ErrInvalidAnswer. An
// engine question (ask_user) is answered in the engine; any other request
// goes to the provider, and closes only once the provider took the answer:
// its error leaves the request open and its chat item without an outcome.
// A tool the session's role is asked about every time
// (provider.AlwaysAskedTools) offers no allow_always option, and an
// «always» decision on it reaches the agent as once.
func (m *Manager) AnswerPermission(ctx context.Context, id, requestID string, a provider.PermissionAnswer) error {
	id = ids.Norm(id)
	l, err := m.answerTarget(ctx, id)
	if err != nil {
		return err
	}
	l.answering.Lock()
	defer l.answering.Unlock()
	l.answerGate.Lock()
	defer l.answerGate.Unlock()
	p, _, ok := l.openRequest(requestID)
	if !ok {
		return ErrNoPendingQuery
	}
	a.ToolUseID = p.ToolUseID
	question := p.IsQuestion() || p.Kind == PendingEngineQuestion
	if question && a.OptionID != "" {
		return fmt.Errorf("session: option %q answers no question: %w", a.OptionID, provider.ErrInvalidAnswer)
	}
	if a.Granted && a.Option == nil && a.OptionID == "" && question {
		return ErrQuestionOpen
	}
	if p.Kind == PendingEngineQuestion {
		// The engine's own question: a refusal (or any answer that is not
		// an option of it) leaves it unanswered; the agent is not told.
		// Its call ends as the entry closes (closeAsk).
		answered := false
		if q := p.Question; a.Option != nil && q != nil && len(q.Questions) == 1 {
			full := cloneQuestion(q)
			full.Answers = []int64{int64(*a.Option)}
			answered = l.answerAsk(p.ToolUseID, full)
		}
		l.apply(PermissionResponded(p.ToolUseID, answered, false), nil)
		return nil
	}
	if question || a.Option != nil {
		// A question's refusal, or a numbered option of the agent's own:
		// no permission option.
		if a.OptionID != "" {
			return fmt.Errorf("session: an answer names both a numbered option and option %q: %w", a.OptionID, provider.ErrInvalidAnswer)
		}
		if err := l.ps.AnswerPermission(ctx, a); err != nil {
			return err
		}
		l.apply(PermissionResponded(p.ToolUseID, a.Option != nil, false), nil)
		return nil
	}
	if a.OptionID == "" && a.Always && l.alwaysAsked(p.Tool) {
		// Asked every time: «always» is answered as once.
		a.Always = false
	}
	opt, err := chooseOption(p.Options, a)
	if err != nil {
		return err
	}
	a.OptionID = opt.OptionID
	a.Granted, a.Always = optionAnswer(opt.Kind)
	if p.Kind == PendingEngineApproval {
		// A call the engine holds: the agent is not told, and the call goes
		// on or not as the entry closes (closeApproval).
		if a.Granted {
			l.approveCall(p.ToolUseID)
		}
	} else {
		// Before the agent knows: its call may come at once.
		l.consentTo(p.ToolUseID, a.Granted)
		if err := l.ps.AnswerPermission(ctx, a); err != nil {
			l.consentTo(p.ToolUseID, false)
			return err
		}
	}
	in := PermissionResponded(p.ToolUseID, a.Granted, a.Always)
	in.OptionID = opt.OptionID
	l.apply(in, nil)
	return nil
}

// AnswerQuestion answers question index (its current_index) of the open
// question requestID with the chosen option: the option's number is typed,
// the answer recorded and the question moves to the next one, still open. The
// last answer also submits them when there are several (the CLI's «Submit
// answers» screen) and closes the request. ErrNoPendingQuery, with nothing
// typed, when requestID is not the question the session shows (it closed,
// another is open now, it is a permission) or index is not its current one.
func (m *Manager) AnswerQuestion(ctx context.Context, id, requestID string, index, option int) error {
	id = ids.Norm(id)
	l, err := m.answerTarget(ctx, id)
	if err != nil {
		return err
	}
	l.answering.Lock()
	defer l.answering.Unlock()
	l.answerGate.Lock()
	defer l.answerGate.Unlock()
	p, shown, ok := l.openRequest(requestID)
	open := p.Question
	if !ok || !shown || open == nil || int(open.CurrentIndex) != index || index >= len(open.Questions) {
		return ErrNoPendingQuery
	}
	next := cloneQuestion(open)
	next.Answers = append(next.Answers, int64(option))
	next.CurrentIndex++
	last := int(next.CurrentIndex) >= len(next.Questions)
	if p.Kind == PendingEngineQuestion {
		// The engine's own question (ask_user): the call gets the answers
		// when the last one closes the entry, the agent nothing. Only one
		// of its options is an answer.
		if option < 0 || option >= len(open.Questions[index].Options) {
			return ErrNoPendingQuery
		}
		if last && !l.answerAsk(p.ToolUseID, next) {
			return ErrNoPendingQuery
		}
	} else {
		answer := provider.QuestionAnswer{Option: option, Submit: last && len(next.Questions) > 1, ToolUseID: p.ToolUseID}
		if err := l.ps.AnswerQuestion(ctx, answer); err != nil {
			return err
		}
	}
	if !last {
		l.apply(QuestionAnswered(p.ToolUseID, next), nil)
		return nil
	}
	l.apply(PermissionResponded(p.ToolUseID, true, false), nil)
	return nil
}
