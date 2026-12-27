// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/codex/protocol"
)

// promptIDPrefix starts the ids the provider gives prompts (Codex's
// clientUserMessageId, which the user message item carries back as
// clientId: agentkit.PromptIDs pairs them with the client's ids).
const promptIDPrefix = "koecode-"

// newPromptID is a new id for a prompt the engine sends.
func newPromptID() string { return promptIDPrefix + ids.Token(16) }

// errNoThread is a prompt for a session without a thread (opened only to
// read its history).
var errNoThread = errors.New("codex: the session has no thread")

// SendPrompt implements provider.Session. The engine's
// provenance is taken first, by the prompt's id (Host.PromptSent): its context (the
// voice context and Extra) goes to the model before the prompt as a
// developer message (thread/inject_items, measured with 0.167.2: the
// model reads it and the history does not show it). With no turn in
// progress the prompt is a turn/start; with one, it goes into that turn
// (turn/steer with its id), and when the server refuses the steer (the
// turn ended meanwhile) it is a turn/start after all. A NewTurn prompt
// is never steered: with a turn in progress it is provider.ErrBusy.
func (s *session) SendPrompt(ctx context.Context, p provider.Prompt) error {
	thread := s.AgentSessionID()
	bp, err := s.BeginPrompt(p, func() error {
		if thread == "" || s.srv == nil {
			return errNoThread
		}
		if p.NewTurn && s.mapper.inTurn() {
			return provider.ErrBusy
		}
		return nil
	})
	if err != nil {
		return err
	}
	switch bp.Slash {
	case provider.ClearCommand:
		return s.clear(ctx)
	case agentkit.CompactCommand:
		// thread/compact/start takes no instructions: they are dropped.
		return s.compact(ctx, thread)
	}
	if bp.Slash != "" {
		// Codex's app-server runs no other command: it is not sent.
		return &provider.CommandUnsupportedError{Command: bp.Slash}
	}
	text, clientID := bp.Text, bp.ClientID
	if extra := bp.Context(); extra != "" {
		if err := s.inject(ctx, thread, extra); err != nil {
			return err
		}
	}
	id := newPromptID()
	if p.BindImages != nil {
		if err := p.BindImages(id); err != nil {
			return err
		}
	}
	s.Prompts.Put(id, clientID)
	input := promptInputs(text, p.Images)
	if _, turn := s.mapper.activeTurn(); turn != "" && !p.NewTurn {
		var res protocol.TurnSteerResponse
		err := s.srv.Conn.Call(ctx, protocol.MethodTurnSteer, protocol.TurnSteerParams{
			ThreadID: thread, ExpectedTurnID: turn, Input: input, ClientUserMessageID: &id,
		}, &res)
		if err == nil {
			s.deliver(s.mapper.steered(id, clientID, text))
			return nil
		}
		var rpcErr *jsonrpc.Error
		if !errors.As(err, &rpcErr) {
			return err
		}
		s.log.Debug("codex: turn/steer refused, starting a turn", "err", rpcErr.Message)
	}
	s.mapper.expect(id, clientID, text)
	var res protocol.TurnStartResponse
	params := protocol.TurnStartParams{ThreadID: thread, Input: input, ClientUserMessageID: &id}
	s.turnPolicy(&params)
	err = s.srv.Conn.Call(ctx, protocol.MethodTurnStart, params, &res)
	if err != nil {
		s.mapper.drop(id)
		return err
	}
	// The turn opens on turn/started and closes on turn/completed, which
	// the handler already got when they came before this answer.
	return nil
}

// InTurn implements provider.InTurnSender: turn/steer takes a message at
// once.
func (s *session) InTurn() provider.InTurnMode { return provider.InTurnNow }

// SendInTurn implements provider.InTurnSender: the message goes into the
// turn in progress with turn/steer and its expectedTurnId, as the user's
// prompt written during a turn (SendPrompt), after its provenance's
// context (the developer message). It never starts a turn: with none in
// progress, or when the server refuses the steer because the turn ended
// meanwhile, nothing reached the turn (provider.ErrNoTurn) and the engine
// sends it when the session is free; a context injected before a refused
// steer stays in the thread, and the later turn gets its own. A command
// never goes in a turn (provider.ErrInTurnUnfit).
func (s *session) SendInTurn(ctx context.Context, p provider.Prompt, admit func() error) error {
	thread := s.AgentSessionID()
	var turn string
	bp, err := s.BeginPrompt(p, func() error {
		if thread == "" || s.srv == nil {
			return errNoThread
		}
		if agentkit.Slash(p.Text) != "" {
			return provider.ErrInTurnUnfit
		}
		if _, turn = s.mapper.activeTurn(); turn == "" {
			return provider.ErrNoTurn
		}
		return admit()
	})
	if err != nil {
		return err
	}
	text, clientID := bp.Text, bp.ClientID
	if extra := bp.Context(); extra != "" {
		if err := s.inject(ctx, thread, extra); err != nil {
			return err
		}
	}
	id := newPromptID()
	s.Prompts.Put(id, clientID)
	input := promptInputs(text, nil)
	var res protocol.TurnSteerResponse
	err = s.srv.Conn.Call(ctx, protocol.MethodTurnSteer, protocol.TurnSteerParams{
		ThreadID: thread, ExpectedTurnID: turn, Input: input, ClientUserMessageID: &id,
	}, &res)
	if err == nil {
		s.deliver(s.mapper.steered(id, clientID, text))
		return nil
	}
	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) {
		s.log.Debug("codex: turn/steer refused, the message waits for the turn's end", "err", rpcErr.Message)
		return provider.ErrNoTurn
	}
	return err
}

var _ provider.InTurnSender = (*session)(nil)

// clear is /clear: the approvals still open are closed, the turn
// in progress, if any, is interrupted, and a new thread starts on the same
// server (thread/start with sessionStartSource clear). The old
// conversation ends (EvEnded, reason clear) and the new one starts
// (EvStarted, source clear), as Claude Code's /clear, so the chat and the
// history start empty.
func (s *session) clear(ctx context.Context) error {
	s.closeApprovals()
	old, turn := s.mapper.activeTurn()
	if turn != "" {
		if err := s.interrupt(ctx, old, turn); err != nil {
			return err
		}
	}
	var res protocol.ThreadStartResponse
	cfg := s.cfgNow()
	if cfg.CurrentPromptBlocks != nil {
		// What Koe wrote in its memory, among the rest, counts from this
		// conversation on.
		cfg.PromptBlocks = cfg.CurrentPromptBlocks()
	}
	settings := settingsOf(cfg, s.mcpServers())
	if err := s.srv.Conn.Call(ctx, protocol.MethodThreadStart, settings.start(protocol.ThreadStartSourceClear), &res); err != nil {
		return err
	}
	s.checkPolicy(settings, protocol.MethodThreadStart, res.ApprovalPolicy, res.ApprovalsReviewer, res.Sandbox)
	if res.Thread.ID == "" {
		return errors.New("codex: the server gave no thread id")
	}
	s.nameThread(ctx, res.Thread.ID)
	// The old thread's turn is over for the session. Its end, if it comes, is another thread's.
	s.deliver(s.mapper.endThread())
	s.follow(res.Thread.ID, res.Model)
	s.Cleared(old, res.Thread.ID, s.startedModel())
	return nil
}

// compact is /compact: thread/compact/start of the session's
// thread, after closing the approvals still open. Codex compacts in a
// turn of its own, whose contextCompaction item gives compacting_started
// and compacting_finished. Text after /compact is dropped: Codex takes no
// instructions for it.
func (s *session) compact(ctx context.Context, thread string) error {
	s.closeApprovals()
	return s.srv.Conn.Call(ctx, protocol.MethodThreadCompactStart, protocol.ThreadCompactStartParams{ThreadID: thread}, nil)
}

// inject gives the model text as a developer message before the next
// prompt (thread/inject_items).
func (s *session) inject(ctx context.Context, thread, text string) error {
	item, err := json.Marshal(map[string]any{
		"type": "message",
		"role": "developer",
		"content": []map[string]string{
			{"type": "input_text", "text": text},
		},
	})
	if err != nil {
		return err
	}
	return s.srv.Conn.Call(ctx, protocol.MethodThreadInjectItems, protocol.ThreadInjectItemsParams{
		ThreadID: thread, Items: []json.RawMessage{item},
	}, nil)
}

// Cancel implements provider.Session: turn/interrupt of the turn
// in progress. Codex ends the turn (turn/completed interrupted) and the
// answer keeps the text it had. A turn asked for (turn/start sent) whose
// id is not known yet is interrupted once its prompt's user message names
// it, by the handler (Notification); with no turn at all nothing is sent:
// provider.ErrNoTurn.
//
// A turn interrupted before any output keeps its prompt: Codex records the
// user's input (its userMessage item) as the turn starts, and thread/read
// lists it in the interrupted turn (the recording steer_interrupt_reopen
// of the real server). So no dropped EvTurnInterrupted: the prompt stays delivered.
func (s *session) Cancel(ctx context.Context) error {
	if s.srv == nil {
		return provider.ErrNoTurn
	}
	thread, turn, asked := s.mapper.cancel()
	switch {
	case asked:
		return nil
	case thread == "" || turn == "":
		return provider.ErrNoTurn
	}
	return s.interrupt(ctx, thread, turn)
}

// interrupt is turn/interrupt of thread's turn; a refusal (the turn ended
// meanwhile) is not an error.
func (s *session) interrupt(ctx context.Context, thread, turn string) error {
	err := s.srv.Conn.Call(ctx, protocol.MethodTurnInterrupt, protocol.TurnInterruptParams{ThreadID: thread, TurnID: turn}, nil)
	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) {
		s.log.Debug("codex: turn/interrupt refused", "err", rpcErr.Message)
		return nil
	}
	return err
}

// AnswerQuestion implements provider.Session: Codex asks no questions
// without its experimental API, so none is ever open.
func (s *session) AnswerQuestion(context.Context, provider.QuestionAnswer) error {
	return fmt.Errorf("codex: no questions: %w", provider.ErrNotPending)
}

func promptInputs(text string, images []provider.PromptImage) []protocol.UserInput {
	var input []protocol.UserInput
	if text != "" {
		input = append(input, protocol.TextUserInput{Text: text, TextElements: []protocol.TextElement{}}.UserInput())
	}
	for _, im := range images {
		input = append(input, protocol.LocalImageUserInput{Path: im.Path}.UserInput())
	}
	return input
}
