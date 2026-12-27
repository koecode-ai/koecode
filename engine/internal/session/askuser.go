// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The engine's own questions: the `ask_user` tool of the koecode MCP
// server (catalog.AskUserTool), which a session whose agent has no
// question tool of its own (provider.EngineQuestions: Codex, ACP agents)
// calls. The engine holds the question, not the agent: it is an entry of
// its own kind (PendingEngineQuestion) in the session's one queue of open
// requests, in arrival order with the agent's, shown as an AskUserQuestion
// is when it is the oldest (pending_permission with its question, the
// attention tray, Koe's answer_question) and answered with question.answer,
// which never reaches the provider. The tool call waits until its entry
// leaves the queue: the last answer answers it; a refusal, a cancel, the
// end of the call or of the session leave it with «no answer». Nothing the
// agent or its provider reports closes it.

// ErrAskUnavailable: the session's agent has questions of its own (or the
// caller is no session), so ask_user is not for it.
var ErrAskUnavailable = errors.New("ask_user is only for sessions whose agent has no questions of its own")

// ErrAskInvalid: a question without text or without options, or over the
// limits below.
var ErrAskInvalid = errors.New("every question needs its text and 1 to 8 options with a label; at most 4 questions, 1000 characters per question and 300 per header, label or description")

// ErrAskBusy: the session already has as many ask_user calls waiting as it
// may.
var ErrAskBusy = errors.New("too many questions are already waiting for the user in this session")

// The limits of an ask_user call: what every client, the watch's too,
// receives and shows.
const (
	maxAskQuestions = 4
	maxAskOptions   = 8
	maxAskText      = 1000
	maxAskShort     = 300
	// maxAskWaiting is how many ask_user calls of one session may wait at
	// once; each holds one of its connection's parallel calls.
	maxAskWaiting = 4
)

// AskAnswer is what an ask_user call gets back.
type AskAnswer struct {
	// Answered is false when the user did not answer (cancel, refusal, the
	// session closed).
	Answered bool
	// Labels are the chosen option's label of each question, in order.
	Labels []string
	// Context is what the engine adds for the agent
	// (provider.QuestionHost.QuestionAnswered), "" for nothing.
	Context string
}

// engineAsk is the handle of one ask_user call: its question is an entry
// of the session's queue (PendingEngineQuestion) by toolUseID, and the call
// waits on done. The session keeps the handles by toolUseID under l.mu
// (liveSession.asks); the queue is the only record of which are open.
type engineAsk struct {
	toolUseID string
	// answer is what the user's last answer gave, set (under l.mu) just
	// before the entry closes as answered; nil until then.
	answer *AskAnswer
	done   chan struct{}
	// result is the call's outcome, set before done closes.
	result AskAnswer
}

// engineQuestions reports whether rec's agent asks with ask_user.
func (m *Manager) engineQuestions(rec Record) bool {
	p, err := m.providerOf(rec)
	if err != nil {
		return false
	}
	eq, ok := p.(provider.EngineQuestions)
	return ok && eq.EngineQuestions()
}

// ValidQuestions checks ask_user's questions: 1 to maxAskQuestions, each
// with its text and 1 to maxAskOptions options, each with a label, and no
// text over its limit (ErrAskInvalid otherwise).
func ValidQuestions(qs []koewire.QuestionItem) error {
	if len(qs) == 0 || len(qs) > maxAskQuestions {
		return ErrAskInvalid
	}
	for _, q := range qs {
		if strings.TrimSpace(q.Question) == "" || len(q.Options) == 0 || len(q.Options) > maxAskOptions ||
			tooLong(q.Question, maxAskText) || q.Header != nil && tooLong(*q.Header, maxAskShort) {
			return ErrAskInvalid
		}
		for _, o := range q.Options {
			if strings.TrimSpace(o.Label) == "" || tooLong(o.Label, maxAskShort) ||
				o.Description != nil && tooLong(*o.Description, maxAskShort) {
				return ErrAskInvalid
			}
		}
	}
	return nil
}

// tooLong reports whether s has more than n characters.
func tooLong(s string, n int) bool { return utf8.RuneCountInString(s) > n }

// AskUser asks the user the questions of an ask_user call of session id
// and waits for the answers. Its question joins the session's queue at
// once, after the requests already open, and is shown when it is the
// oldest. The call ends when its entry leaves the queue: answered by the
// last answer, or unanswered by a refusal, a cancel or the session's end;
// or when ctx ends (the agent dropped the call), which refuses the entry.
// Its error is for a call that cannot be asked: ErrAskInvalid,
// ErrAskUnavailable, ErrAskBusy, or the session not running.
func (m *Manager) AskUser(ctx context.Context, id string, qs []koewire.QuestionItem) (AskAnswer, error) {
	id = ids.Norm(id)
	if err := ValidQuestions(qs); err != nil {
		return AskAnswer{}, err
	}
	l, err := m.running(ctx, id)
	if err != nil {
		return AskAnswer{}, err
	}
	rec, ok := m.store.Session(id)
	if !ok || !m.engineQuestions(rec) {
		return AskAnswer{}, ErrAskUnavailable
	}
	ask := &engineAsk{toolUseID: "koecode-ask-" + ids.UUID(), done: make(chan struct{})}
	l.mu.Lock()
	if len(l.asks) >= maxAskWaiting {
		l.mu.Unlock()
		return AskAnswer{}, ErrAskBusy
	}
	if l.asks == nil {
		l.asks = make(map[string]*engineAsk)
	}
	l.asks[ask.toolUseID] = ask
	l.mu.Unlock()
	if !l.askRequested(ask.toolUseID, &koewire.Question{Questions: qs, Answers: []int64{}}) {
		// The session is no longer active (it ended meanwhile).
		l.mu.Lock()
		delete(l.asks, ask.toolUseID)
		l.mu.Unlock()
		return AskAnswer{}, ErrNotRunning
	}
	select {
	case <-ask.done:
		return ask.result, nil
	case <-l.stopped:
		return AskAnswer{}, nil
	case <-ctx.Done():
	}
	// The agent dropped the call: its question goes, refused.
	l.answering.Lock()
	defer l.answering.Unlock()
	if _, ok := l.pending(ask.toolUseID); ok {
		l.apply(PermissionResponded(ask.toolUseID, false, false), nil)
	}
	return AskAnswer{}, nil
}

// refuseEngineRequests refuses every open request the engine holds, so
// each ask_user call ends with «no answer» and each call that waits for the
// user's yes does not run (a cancel of the turn).
func (l *liveSession) refuseEngineRequests() {
	l.answering.Lock()
	defer l.answering.Unlock()
	for _, p := range l.openRequests() {
		if p.Kind != PendingAgent {
			l.apply(PermissionResponded(p.ToolUseID, false, false), nil)
		}
	}
}

// askRequested queues the ask_user question toolUseID as the session's
// request, as the provider's AskUserQuestion is, with its chat item. It
// reports whether the session took it.
func (l *liveSession) askRequested(toolUseID string, q *koewire.Question) bool {
	l.answerGate.RLock()
	defer l.answerGate.RUnlock()
	return l.permissionRequested(provider.Event{
		Kind: provider.EvPermissionRequested,
		// The engine's own question, asked through its MCP tool.
		Signal:     provider.SignalProtocol,
		Tool:       provider.QuestionTool,
		ToolUseID:  toolUseID,
		ToolCallID: toolUseID,
		Permission: texts.PermissionMessage(q.Questions[0].Question),
		Question:   q,
		Time:       l.m.cfg.Now(),
	}, PendingEngineQuestion)
}

// answerAsk records the user's answer to the ask_user question q (the
// entry's question with every answer, the last one included) on its call,
// which gets it when the entry closes as answered. It reports false when
// the call is gone or an answer is not one of its question's options:
// that is no answer.
func (l *liveSession) answerAsk(toolUseID string, q *koewire.Question) bool {
	qs := q.Questions
	if len(q.Answers) != len(qs) {
		return false
	}
	labels := make([]string, len(qs))
	byQuestion := make(map[string]string, len(qs))
	for i, it := range qs {
		o := int(q.Answers[i])
		if o < 0 || o >= len(it.Options) {
			return false
		}
		labels[i] = it.Options[o].Label
		byQuestion[it.Question] = labels[i]
	}
	ctx := l.m.ProvenanceHost().QuestionAnswered(l.id, byQuestion)
	l.mu.Lock()
	defer l.mu.Unlock()
	ask := l.asks[toolUseID]
	if ask == nil {
		return false
	}
	ask.answer = &AskAnswer{Answered: true, Labels: labels, Context: ctx}
	return true
}

// closeAsk ends the ask_user call whose entry c left the queue: with its
// answer when the user answered it, else unanswered (a refusal, a cancel,
// the session's end, the agent dropping the call). l.mu held.
func (l *liveSession) closeAsk(c Closed) {
	ask := l.asks[c.ToolUseID]
	if ask == nil {
		return
	}
	delete(l.asks, c.ToolUseID)
	if c.Outcome != koewire.ChatPermissionOutcomeDenied && ask.answer != nil {
		ask.result = *ask.answer
	}
	close(ask.done)
}
