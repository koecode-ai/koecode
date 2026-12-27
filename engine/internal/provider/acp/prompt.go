// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// The envelope of the engine's context in a prompt: a text block of its
// own, after the user's, that the history drops. It never changes: saved
// conversations depend on it.
const (
	envelopeOpen  = "<koecode-context>\n"
	envelopeClose = "\n</koecode-context>"
)

// envelope wraps the engine's context.
func envelope(context string) string { return envelopeOpen + context + envelopeClose }

// userText is a user message as the user wrote it: without the engine's
// enveloped context (an agent may replay the blocks of a prompt joined).
func userText(text string) string {
	for {
		i := strings.Index(text, envelopeOpen)
		if i < 0 {
			break
		}
		j := strings.Index(text[i:], envelopeClose)
		if j < 0 {
			break
		}
		text = text[:i] + text[i+j+len(envelopeClose):]
	}
	return strings.TrimSpace(text)
}

// errNoSession is a prompt for a session without a conversation (opened
// only to read its history).
var errNoSession = errors.New("acp: the session has no conversation")

// errBusy is a prompt while a turn runs: ACP has one prompt at a time.
var errBusy = fmt.Errorf("acp: a turn is running: %w", provider.ErrBusy)

// errRestarting is a prompt while the agent restarts (session.restart).
var errRestarting = fmt.Errorf("acp: the agent is restarting: %w", provider.ErrBusy)

// SendPrompt implements provider.Session: the user's text in a text block
// of its own, as written; the engine's context (the voice context and
// Extra, and on the first prompt of a conversation the system prompt
// and its blocks when the agent has no systemPrompt) in another, in the
// envelope. The provider reports the prompt (EvPromptSubmitted, with the
// user's text) and the turn's start, then waits for session/prompt's
// answer: the replies still open are handed and the turn ends. /clear
// starts a new conversation; any other slash command goes as a prompt.
func (s *session) SendPrompt(ctx context.Context, p provider.Prompt) error {
	id := s.AgentSessionID()
	if len(p.Images) > 0 && !s.ImageInput() {
		return provider.ErrImageChannel
	}
	bp, err := s.BeginPrompt(p, func() error {
		if id == "" || s.agentServer() == nil {
			return errNoSession
		}
		// While the agent restarts nothing goes to it, /clear included:
		// the engine keeps the prompt and sends it once the restart ends.
		if s.mapper.isRestarting() {
			return errRestarting
		}
		// Before the provenance is taken: a NewTurn prompt the turn
		// refuses is sent again later, with its record.
		if p.NewTurn && s.mapper.inTurn() {
			return errBusy
		}
		return nil
	})
	if err != nil {
		return err
	}
	if bp.Slash == provider.ClearCommand {
		return s.clear(ctx)
	}
	if bp.Slash != "" {
		// A command goes as a prompt, which is how ACP carries them, when
		// the agent announced it (or announced no list).
		if !s.commandOffered(bp.Slash) {
			return &provider.CommandUnsupportedError{Command: bp.Slash}
		}
		s.SendsAsPrompt(&bp)
	}
	key, call, ok := s.mapper.beginTurn(s.Ctx, userText(bp.Text))
	if !ok {
		if s.mapper.isRestarting() {
			return errRestarting
		}
		return errBusy
	}
	if p.BindImages != nil {
		if err := p.BindImages(key); err != nil {
			call.finish(err)
			s.mapper.endTurn(nil, provider.Event{Kind: provider.EvTurnInterrupted})
			return err
		}
	}
	var context []string
	s.mu.Lock()
	if s.system != "" {
		context = append(context, s.system)
		s.system = ""
	}
	s.mu.Unlock()
	if c := bp.Context(); c != "" {
		context = append(context, c)
	}
	blocks := imagePrompt(bp.Text, p.Images)
	if len(context) > 0 {
		blocks = append(blocks, protocol.ContentBlockText{Text: envelope(strings.Join(context, "\n\n")), Type: "text"}.ContentBlock())
	}
	s.Prompts.Put(key, bp.ClientID)
	s.Emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: bp.Text, MessageID: bp.ClientID, ID: key, AgentSessionID: id})
	s.Emit(provider.Event{Kind: provider.EvProcessingStarted, AgentSessionID: id})
	go s.runTurn(call, id, blocks)
	return nil
}

// errCancelBound ends a turn's call when the agent did not answer
// session/prompt within the cancel bound after session/cancel.
var errCancelBound = errors.New("acp: the agent did not end the cancelled turn within the cancel bound")

// promptCall is the session/prompt call of one turn, made with the turn
// (mapper.beginTurn): its context, which lives until the call returns,
// the session closes or the cancel bound passes; written, closed once its
// request is written (or the call ended without writing it); and the
// bound's timer once Cancel armed it. A Cancel holds the call of the turn
// it cancelled, so its bound never falls on a later turn's call.
type promptCall struct {
	ctx     context.Context
	end     context.CancelCauseFunc
	written chan struct{}
	once    sync.Once
	// handled is closed once runTurn handled the call's outcome: the turn
	// ended at its answer, or was left to the server's watch.
	handled chan struct{}

	// mu guards bound and over.
	mu    sync.Mutex
	bound *time.Timer
	// over: the call returned (finish); no bound is armed on it any more.
	over bool
}

func newPromptCall(parent context.Context) *promptCall {
	ctx, end := context.WithCancelCause(parent)
	return &promptCall{ctx: ctx, end: end, written: make(chan struct{}), handled: make(chan struct{})}
}

// wrote tells that the request is written, or that the call ended
// without writing it.
func (c *promptCall) wrote() { c.once.Do(func() { close(c.written) }) }

// live tells whether the call has not returned yet.
func (c *promptCall) live() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.over
}

// armBound starts the call's cancel bound d, once: past it the call ends
// with errCancelBound. A call not cancelled has no timer, and one that
// returned (its turn ended, maybe before the cancel was sent) gets none.
func (c *promptCall) armBound(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.over || c.bound != nil {
		return
	}
	c.bound = time.AfterFunc(d, func() { c.end(errCancelBound) })
}

// boundArmed tells whether the call's cancel bound was armed.
func (c *promptCall) boundArmed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bound != nil
}

// finish disarms the bound of a call that returned with err, and tells
// whether it returned because the bound passed.
func (c *promptCall) finish(err error) bool {
	c.mu.Lock()
	c.over = true
	if c.bound != nil {
		c.bound.Stop()
	}
	c.mu.Unlock()
	passed := err != nil && errors.Is(context.Cause(c.ctx), errCancelBound)
	c.end(nil)
	return passed
}

// runTurn sends session/prompt and ends the turn at its answer, which
// comes when the agent ends the turn, however long it works: the call has
// no timeout (jsonrpc.Conn.CallUntilAnswered). A cancel ends it through
// session/cancel, and the agent then has the cancel bound to answer
// (cancelBoundPassed: past it the agent is restarted). A call that failed
// because the connection ended reports nothing: the server's watch ends
// the turn (watchServer).
// The turn ends through the one end of a turn (mapper.endTurn): the
// replies still open, the error a refused turn failed with, the tool calls
// left open failed, then the turn's end with the stop reason. An answer
// with stopReason cancelled is the agent's interrupted end of the turn
// (EvTurnInterrupted); any other answer, also one after a cancel the agent
// came too late for (end_turn), is a normal end (EvProcessingFinished).
// The call's written is closed once session/prompt is written, or when the
// call ends without writing it: a Cancel waits for it (Cancel). Its
// handled is closed once runTurn returns: the server's watch waits for it
// (serverEnded).
func (s *session) runTurn(call *promptCall, id string, blocks []protocol.ContentBlock) {
	defer close(call.handled)
	srv := s.agentServer()
	var res protocol.PromptResponse
	err := srv.Conn.CallUntilAnswered(call.ctx, protocol.MethodSessionPrompt, protocol.PromptRequest{SessionID: protocol.SessionId(id), Prompt: blocks}, &res, call.wrote)
	call.wrote()
	if call.finish(err) {
		s.cancelBoundPassed(srv, id)
		return
	}
	if errors.Is(err, jsonrpc.ErrClosed) {
		// The connection ended under the call (the agent exited, or its
		// output closed): the server's watch ends the turn and reports
		// why (watchServer), or nothing when the session is closing.
		return
	}
	// The answer comes after every update the agent sent before it
	// (jsonrpc.Conn hands them in order): the turn's state is complete.
	s.closePermissions()
	var closing []provider.Event
	if err != nil {
		s.log.Warn("acp: session/prompt failed", "err", err)
		// Any error fails the turn, with why when its service refused it
		// (a quota, its sign-in): never a normal end.
		closing = append(closing, promptFailed(err, id))
	}
	for _, ev := range s.mapper.endTurn(closing, provider.Event{Kind: turnEnd(err, res.StopReason), AgentSessionID: id, Reason: string(res.StopReason)}) {
		s.Emit(ev)
	}
}

// turnEnd is the event the answer to session/prompt (err, reason) ends
// the turn with: interrupted for stopReason cancelled, else finished.
func turnEnd(err error, reason protocol.StopReason) provider.EventKind {
	if err == nil && reason == protocol.StopReasonCancelled {
		return provider.EvTurnInterrupted
	}
	return provider.EvProcessingFinished
}

// clear is /clear: the turn in progress, if any, is cancelled, and a new
// conversation starts in the same process (session/new). The old one
// ends (EvEnded, reason clear) and the new one starts (EvStarted, source
// clear). A restart waits for it, and reopens the new one.
func (s *session) clear(ctx context.Context) error {
	s.convMu.Lock()
	defer s.convMu.Unlock()
	old := s.AgentSessionID()
	if s.mapper.inTurn() {
		if err := s.Cancel(ctx); err != nil && !errors.Is(err, provider.ErrNoTurn) {
			return err
		}
	}
	opened, err := s.newConversation(ctx)
	if err != nil {
		return err
	}
	s.follow(opened.id)
	if err := s.applyMode(ctx, opened, false); err != nil {
		return err
	}
	s.applyEffort(ctx, opened)
	model, line := s.applyModel(ctx, opened)
	s.Cleared(old, opened.id, model)
	if line != nil {
		s.StatusLine(*line)
	}
	return nil
}

// Cancel implements provider.Session: session/cancel of the turn in
// progress, and the permission requests still open are answered
// cancelled; the agent ends the turn (stopReason cancelled) and its
// replies keep the text they had. With no turn nothing is sent:
// provider.ErrNoTurn.
//
// The agent got the prompt in session/prompt and the protocol has it end
// the turn, not forget the prompt, so no dropped EvTurnInterrupted: the prompt stays
// delivered. Whether a real agent keeps a cancelled prompt in the history
// it replays (session/load) is not measured yet.
//
// session/cancel goes after the turn's session/prompt: a Cancel right
// after SendPrompt, whose call writes the prompt on its own goroutine
// (runTurn), waits until the prompt is written, so the agent never gets
// the cancel of a prompt it has not read (and ignores it). ctx ends that
// wait.
//
// The agent gets the cancel bound (Options.CancelBound) to answer
// session/prompt; the bound starts here, once session/cancel is sent, and
// only here, on the call of the turn cancelled: an agent that answered at
// once ended that turn, and the next prompt's call gets no bound.
func (s *session) Cancel(ctx context.Context) error {
	srv := s.agentServer()
	if srv == nil {
		return provider.ErrNoTurn
	}
	call, ok := s.mapper.cancel()
	if !ok {
		return provider.ErrNoTurn
	}
	s.closePermissions()
	select {
	case <-call.written:
	case <-ctx.Done():
		return ctx.Err()
	}
	err := srv.Conn.Notify(protocol.MethodSessionCancel, protocol.CancelNotification{SessionID: protocol.SessionId(s.AgentSessionID())})
	call.armBound(s.p.cancelBound())
	return err
}

// cancel marks the turn cancelled, and is its session/prompt call; false
// when none runs, or the agent restarts (the turn is ending already).
func (m *mapper) cancel() (*promptCall, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.turn.IsOpen() || m.restarting {
		return nil, false
	}
	m.cancelled = true
	return m.call, true
}

// AnswerQuestion implements provider.Session: ACP agents ask no
// questions the engine shows (elicitation is not offered).
func (s *session) AnswerQuestion(context.Context, provider.QuestionAnswer) error {
	return fmt.Errorf("acp: no questions: %w", provider.ErrNotPending)
}

// applyModel sets the model the session asked for, through the agent's
// model option (a configOption of category model) when it offers that
// value; else the agent's own model runs and a status line says so. It
// returns the model the conversation runs ("" when not known) and the
// status line to show once the conversation started (nil: none).
func (s *session) applyModel(ctx context.Context, opened sessionOpened) (string, *koewire.Text) {
	opt, ok := modelOption(opened.options)
	want := s.Cfg.Model
	if want == "" {
		return opt.current, nil
	}
	if ok && opt.offers(want) {
		if opt.current == want {
			return want, nil
		}
		err := s.agentServer().Conn.Call(ctx, protocol.MethodSessionSetConfigOption,
			protocol.NewSetSessionConfigOptionRequest(map[string]any{"sessionId": opened.id, "configId": opt.id, "value": want}), nil)
		if err == nil {
			return want, nil
		}
		var rpcErr *jsonrpc.Error
		if !errors.As(err, &rpcErr) {
			s.log.Debug("acp: the model was not set", "err", err)
		}
	}
	line := ModelNotAppliedText(s.agent.Name, want)
	return opt.current, &line
}

// applyEffort reports the effort levels the agent announced (a
// configOption of category thought_level) to the catalogue, and sets the
// session's effort (SessionConfig.Effort) when the agent offers it. A
// level it does not offer is ignored: the agent's own runs.
func (s *session) applyEffort(ctx context.Context, opened sessionOpened) {
	opt, ok := effortOption(opened.options)
	if ok {
		s.p.reportEfforts(s.agent.ID, opt.values)
	}
	want := s.Cfg.Effort
	if want == "" || opt.current == want {
		return
	}
	if !ok || !opt.offers(want) {
		s.log.Info("acp: the agent does not offer the effort; its own applies", "effort", want)
		return
	}
	err := s.agentServer().Conn.Call(ctx, protocol.MethodSessionSetConfigOption,
		protocol.NewSetSessionConfigOptionRequest(map[string]any{"sessionId": opened.id, "configId": opt.id, "value": want}), nil)
	if err != nil {
		s.log.Info("acp: the effort was not set", "effort", want, "err", err)
	}
}

// Close implements provider.Session: the open requests are dropped, the
// commands the agent runs end (terminal/*), then the agent and its
// children stop (agentkit.ServerSession.Close).
func (s *session) Close() error {
	s.closeTerminals()
	return s.ServerSession.Close()
}

func (s *session) ImageInput() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.caps.images
}

func imagePrompt(text string, images []provider.PromptImage) []protocol.ContentBlock {
	var blocks []protocol.ContentBlock
	if text != "" {
		blocks = append(blocks, protocol.ContentBlockText{Text: text, Type: "text"}.ContentBlock())
	}
	for _, im := range images {
		blocks = append(blocks, protocol.ContentBlockImage{Type: "image", MimeType: im.MIMEType, Data: base64.StdEncoding.EncodeToString(im.Data)}.ContentBlock())
	}
	return blocks
}
