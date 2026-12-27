// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"sync"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
)

// SendPrompt implements provider.Session. /clear and /compact are done
// through the API; any other text is posted as it is (POST …/prompt),
// after its context as a synthetic message that waits for it. The
// prompt's user message gets an id of the provider's, by which its
// EvPromptSubmitted carries the client's message id. A prompt sent during
// a turn steers it, as OpenCode's own terminal does; the engine's own
// messages (NewTurn) wait for the turn to end.
func (s *session) SendPrompt(ctx context.Context, p provider.Prompt) error {
	bp, err := s.BeginPrompt(p, func() error {
		if p.NewTurn && s.mapper.Running() {
			return provider.ErrBusy
		}
		return nil
	})
	if err != nil {
		return err
	}
	switch bp.Slash {
	case provider.ClearCommand:
		// /clear is a new OpenCode session on the same server.
		return s.clear(ctx)
	case agentkit.CompactCommand:
		// POST …/compact, which takes no instructions: they are dropped.
		return s.compact(ctx)
	}
	if bp.Slash != "" {
		return s.command(ctx, bp)
	}
	sid := s.AgentSessionID()
	c := s.srv.client
	if extra := bp.Context(); extra != "" {
		// The voice context and the engine's extra reach the model as a
		// message the user did not type, delivered with the prompt: it
		// does not start the agent on its own (resume false), and it is
		// not shown as a prompt.
		no := false
		if err := c.synthetic(ctx, sid, promptBody{Text: extra, Description: contextDescription, Delivery: deliverySteer, Resume: &no}); err != nil {
			return err
		}
	}
	msgID := NewMessageID()
	if p.BindImages != nil {
		if err := p.BindImages(msgID); err != nil {
			return err
		}
	}
	s.Prompts.Put(msgID, bp.ClientID)
	s.mapper.Asked(true)
	err = c.prompt(ctx, sid, promptBody{ID: msgID, Files: imageFiles(p.Images), Text: bp.Text, Delivery: deliverySteer})
	if err != nil {
		s.mapper.Asked(false)
	}
	return err
}

// contextDescription labels the synthetic message with a prompt's context
// in OpenCode's own terminal, instead of its whole text.
const contextDescription = "KoeCode context"

// command is a slash command other than /clear and /compact: one the
// server lists (GET /api/command) runs through its command API; any other
// is not sent (provider.CommandUnsupportedError).
func (s *session) command(ctx context.Context, bp agentkit.Prompt) error {
	names, err := s.srv.client.commands(ctx)
	if err != nil {
		return err
	}
	name := strings.TrimPrefix(bp.Slash, "/")
	if !slices.Contains(names, name) {
		return &provider.CommandUnsupportedError{Command: bp.Slash}
	}
	s.SendsAsPrompt(&bp)
	s.mapper.Asked(true)
	err = s.srv.client.command(ctx, s.AgentSessionID(), commandBody{Name: name, Text: agentkit.CommandArgs(bp.Text)})
	if err != nil {
		s.mapper.Asked(false)
	}
	return err
}

// clear is /clear: a new OpenCode session on the same server. The turn of
// the old one, if any, is stopped; its conversation ends (EvEnded) and the
// new one starts (EvStarted, source clear), as Claude Code's /clear, so
// the chat starts empty.
func (s *session) clear(ctx context.Context) error {
	s.moving.Lock()
	defer s.moving.Unlock()
	c := s.srv.client
	old := s.AgentSessionID()
	info, err := s.newConversation(ctx)
	if err != nil {
		return err
	}
	if old != "" {
		// Its events are no longer ours once the mapper follows the new one.
		_ = c.interrupt(ctx, old)
	}
	s.SetAgentSessionID(info.ID)
	s.resetAnswers()
	// The old session's turn, if one is open, ends before it does
	// (mapper.Reset).
	for _, ev := range s.mapper.Reset(info.ID) {
		s.Emit(ev)
	}
	s.Cleared(old, info.ID, s.Cfg.Model)
	return nil
}

// follow moves the session to the OpenCode session id, where the user's
// message was just queued (mapper.TakeStranger) and the engine never sent
// one: the user started a conversation in OpenCode's terminal (its /new,
// its «+», whose first message creates it) or chose another one there and
// typed in it. The terminal shows that conversation from then on, so the
// session follows it, as it follows a /resume typed in Claude Code's: the
// prompts of the apps, of the voice and of the other sessions go where
// the user sees them. It is a /clear done in the terminal (clear): the
// old conversation's turn is stopped and ends, and the new one starts
// (source clear for a conversation the server created now, resume for
// one it had), but the terminal stays (Event.FromTerminal). Only a root
// session of the server counts (GET /api/session/:id without a parent):
// a subagent's is never the conversation. It reports whether it moved.
func (s *session) follow(id string, created bool) bool {
	info, err := s.srv.client.getSession(s.Ctx, id)
	if err != nil || info.ID != id || info.ParentID != "" {
		return false
	}
	s.moving.Lock()
	defer s.moving.Unlock()
	old := s.AgentSessionID()
	if old == id {
		return false
	}
	if old != "" {
		_ = s.srv.client.interrupt(s.Ctx, old)
	}
	s.SetAgentSessionID(id)
	s.resetAnswers()
	for _, ev := range s.mapper.Reset(id) {
		s.Emit(ev)
	}
	source := provider.SourceResume
	if created {
		source = provider.SourceClear
	}
	if old != "" {
		s.Emit(provider.Event{Kind: provider.EvEnded, AgentSessionID: old, Reason: source, Restart: true})
	}
	s.Emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: id, Source: source, Model: s.Cfg.Model, FromTerminal: true})
	return true
}

// compact is /compact: POST …/compact, which queues the summary and
// answers at once; it runs at once on an idle session, else before the
// turn's next model call. Its progress comes on /api/event (compaction
// started, ended or failed).
func (s *session) compact(ctx context.Context) error {
	s.mapper.Asked(true)
	if err := s.srv.client.compact(ctx, s.AgentSessionID()); err != nil {
		s.mapper.Asked(false)
		return err
	}
	return nil
}

// AnswerPermission implements provider.Session: POST
// …/permission/:requestID/reply with once, always or reject for the
// request the answer names, any open one. A refusal of a question cancels
// its form (DELETE …/form/:formID). OpenCode has no per-option answers:
// ErrInvalidAnswer. An answer to no open request (answered meanwhile from
// OpenCode's own terminal, or naming none) sends nothing: ErrNotPending.
func (s *session) AnswerPermission(ctx context.Context, a provider.PermissionAnswer) error {
	if a.Option != nil {
		return fmt.Errorf("opencode: permission answered with option %d: %w", *a.Option, provider.ErrInvalidAnswer)
	}
	req, open := s.mapper.Open(a.ToolUseID)
	if !open {
		return fmt.Errorf("opencode: no request %q open: %w", a.ToolUseID, provider.ErrNotPending)
	}
	c := s.srv.client
	if req.Question != nil {
		if a.Granted {
			return fmt.Errorf("opencode: a question is answered with its options: %w", provider.ErrInvalidAnswer)
		}
		s.resetAnswers()
		return c.cancelForm(ctx, req.sessionID, req.ID)
	}
	reply := replyReject
	switch {
	case a.Granted && a.Always:
		reply = replyAlways
	case a.Granted:
		reply = replyOnce
	}
	return c.replyPermission(ctx, req.sessionID, req.ID, reply)
}

// answers are the options chosen so far for the open question request:
// OpenCode takes every answer of a form at once.
type answers struct {
	mu        sync.Mutex
	requestID string
	labels    []string
}

func (s *session) resetAnswers() {
	s.answers.mu.Lock()
	s.answers.requestID, s.answers.labels = "", nil
	s.answers.mu.Unlock()
}

// AnswerQuestion implements provider.Session: the engine answers a
// question at a time (Manager.AnswerQuestion); the chosen option is kept
// until the form's last question has one, and then all of them go in POST
// …/form/:formID/reply, each field's value by its key (a list for a
// multiselect field).
func (s *session) AnswerQuestion(ctx context.Context, a provider.QuestionAnswer) error {
	req, open := s.mapper.Open(a.ToolUseID)
	if !open {
		return fmt.Errorf("opencode: no question %q open: %w", a.ToolUseID, provider.ErrNotPending)
	}
	if req.Question == nil {
		return fmt.Errorf("opencode: request %s is not a question: %w", req.ID, provider.ErrInvalidAnswer)
	}
	qs := req.Question.Questions
	s.answers.mu.Lock()
	defer s.answers.mu.Unlock()
	if s.answers.requestID != req.ID {
		s.answers.requestID, s.answers.labels = req.ID, nil
	}
	i := len(s.answers.labels)
	if i >= len(qs) || i >= len(req.Fields) {
		return fmt.Errorf("opencode: question %s already answered: %w", req.ID, provider.ErrInvalidAnswer)
	}
	if a.Option < 0 || a.Option >= len(req.Fields[i].Options) {
		return fmt.Errorf("opencode: question %d has no option %d: %w", i, a.Option, provider.ErrInvalidAnswer)
	}
	values := append(s.answers.labels, req.Fields[i].Options[a.Option].Value)
	if len(values) < len(qs) {
		s.answers.labels = values
		return nil
	}
	answer := make(map[string]any, len(values))
	byQuestion := make(map[string]string, len(qs))
	for i, f := range req.Fields {
		byQuestion[qs[i].Question] = values[i]
		if f.Type == fieldMultiselect {
			answer[f.Key] = []string{values[i]}
		} else {
			answer[f.Key] = values[i]
		}
	}
	// What the engine adds for the agent (Koe answered for the user,
	// provider.QuestionHost) goes with the answer, the agent's own way of
	// getting it: the last question's answer, which the question tool's
	// result shows the model, carries it after the option.
	if qh, ok := s.Host.(provider.QuestionHost); ok {
		if extra := qh.QuestionAnswered(s.Cfg.SessionID, byQuestion); extra != "" {
			last := req.Fields[len(req.Fields)-1]
			if last.Type == fieldMultiselect {
				answer[last.Key] = []string{values[len(values)-1], extra}
			} else {
				answer[last.Key] = values[len(values)-1] + "\n" + extra
			}
		}
	}
	if err := s.srv.client.replyForm(ctx, req.sessionID, req.ID, answer); err != nil {
		return err
	}
	s.answers.requestID, s.answers.labels = "", nil
	return nil
}

// Cancel implements provider.Session: POST …/interrupt. OpenCode ends the
// turn (session.execution.interrupted, the interrupted end). With no turn
// running nor asked for it sends nothing: provider.ErrNoTurn.
//
// A turn interrupted before any output keeps its prompt: OpenCode stores
// the user's message before the model answers, and the interrupt does not
// remove it. So no dropped EvTurnInterrupted: the prompt stays delivered.
func (s *session) Cancel(ctx context.Context) error {
	if !s.mapper.Running() {
		return provider.ErrNoTurn
	}
	s.resetAnswers()
	return s.srv.client.interrupt(ctx, s.AgentSessionID())
}

func imageFiles(images []provider.PromptImage) []fileAttachment {
	var files []fileAttachment
	for _, im := range images {
		files = append(files, fileAttachment{URI: "data:" + im.MIMEType + ";base64," + base64.StdEncoding.EncodeToString(im.Data)})
	}
	return files
}
