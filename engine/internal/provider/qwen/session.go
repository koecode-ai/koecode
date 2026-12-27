// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// session is a Qwen Code session: the core's session (tuihooks.Session)
// of Qwen Code's profile (qwenProfile), and its extension, which reads
// what Qwen Code tells besides its hooks, each fact from its one source:
//
//   - A turn starts at UserPromptSubmit (the core). One the CLI opens
//     itself, with no hook (a background subagent's task-notification),
//     starts at its dual output's user line (userLine).
//   - A turn ends at Stop or StopFailure (the core); at a refused
//     control_response, which ends it with no Stop; or, cancelled, at OSC
//     idle, or at the first Notification idle_prompt after the engine's
//     own Ctrl+C (tuihooks.TurnGate.CancelSent). OSC done and an
//     idle_prompt in the middle of a turn end nothing. Without OSC reports,
//     a Ctrl+C typed in the terminal is not seen until the next
//     UserPromptSubmit or SessionEnd.
//   - A request opens at control_request (can_use_tool), named by its
//     request_id, about the call its tool_use_id names (the model's id,
//     PreToolUse's tool_call_id); it closes at its control_response.
//   - The replies and their usage come from the dual output's assistant
//     lines; when Stop comes first, from its last_assistant_message (the
//     core's FinalReply), which the line then does not repeat.
//   - A dual output that ends without session_end while the CLI runs ends
//     the session (agent_server_disconnected).
//   - The history is the reader the provider was given (ACP), never Qwen
//     Code's own files.
//
// Prompts and answers go on the input file and the cancel is one Ctrl+C,
// all the core's (the profile's channels): nothing else is typed into the
// terminal.
type session struct {
	*tuihooks.Session
	// What Qwen Code has nothing of its own for (its terminal is reached
	// through the core alone).
	tuihooks.NoExtension
	log     *slog.Logger
	history HistoryFunc

	// initial is a new conversation's first prompt, submitted once the CLI
	// started it (its first SessionStart); sent once.
	initial     provider.Prompt
	initialOnce sync.Once

	// started is closed at the CLI's first SessionStart (WaitStarted);
	// startBound is how long it may take (Options.StartTimeout).
	started     chan struct{}
	startedOnce sync.Once
	startBound  time.Duration

	// endMu makes the turn's end on an agent's signal (interrupted) one:
	// the cancel's two signals come on different goroutines.
	endMu sync.Mutex

	mu sync.Mutex
	// pending is the text of a user line that opens a turn with no hook
	// yet, while no turn runs: a prompt typed in the terminal, whose
	// UserPromptSubmit comes next, or a turn the CLI opens itself, which
	// none follows (startPending).
	pending *string
	// hooked are the prompts of the UserPromptSubmits whose user line has
	// not been read yet (the channels' order varies), oldest first.
	hooked []string
	// calls are the calls the model made in the running turn, as the dual
	// output names them (streamCall), by their id.
	calls map[string]streamCall
}

// hookedMax bounds hooked: a line comes for each prompt soon after.
const hookedMax = 8

var (
	_ tuihooks.StreamExtension    = (*session)(nil)
	_ provider.Session            = (*session)(nil)
	_ provider.StartWatcher       = (*session)(nil)
	_ provider.OpenedCapabilities = (*session)(nil)
)

// newSession is a session of cfg, before its hook route and command: the
// core's session of Qwen Code's profile, with itself as its extension.
func newSession(cfg provider.SessionConfig, opts Options) *session {
	s := &session{log: opts.Logger, history: opts.History, started: make(chan struct{}), startBound: opts.StartTimeout}
	if s.startBound <= 0 {
		s.startBound = DefaultStartTimeout
	}
	s.Session = tuihooks.NewSession(qwenProfile(), cfg, tuihooks.SessionOptions{
		Keyboard: tuihooks.NewKeyboard(opts.Typing, nil), Logger: opts.Logger, Extension: s})
	return s
}

// BeforeHook is what Qwen Code's session does on an accepted hook before
// the core follows its requests and translates it (tuihooks.Extension).
func (s *session) BeforeHook(ev tuihooks.HookEvent) bool {
	if ev.AgentID != "" {
		return true
	}
	switch ev.HookEventName {
	case "UserPromptSubmit":
		s.promptHooked(ev.Prompt)
	case "PreToolUse", "StopFailure":
		s.startPending(true)
	case "Stop":
		// The core ended the turn already (EndTurn): one the CLI opened
		// itself is reported started before its end.
		s.startPending(false)
	case "Notification":
		if ev.NotificationType == notificationIdle && s.Gate.CancelSent() {
			// The first idle_prompt after the engine's Ctrl+C: the CLI is at
			// rest, the turn cancelled. One in the middle of a turn, with no
			// cancel, ends nothing.
			s.interrupted(&ev, false)
		}
	case "SessionEnd":
		s.mu.Lock()
		s.pending, s.hooked, s.calls = nil, nil, nil
		s.mu.Unlock()
	}
	return true
}

// notificationIdle is the Notification Qwen Code sends when it waits for
// input: after a cancel, and between a model answer with calls and the
// calls.
const notificationIdle = "idle_prompt"

// AfterHook submits a new conversation's first prompt once its
// SessionStart's events went (tuihooks.Extension): the CLI reads its input
// file from then on.
func (s *session) AfterHook(ev tuihooks.HookEvent) {
	if ev.HookEventName != "SessionStart" {
		return
	}
	s.startedOnce.Do(func() { close(s.started) })
	if s.initial.Text == "" {
		return
	}
	s.initialOnce.Do(func() {
		if err := s.SendPrompt(context.Background(), s.initial); err != nil {
			s.log.Warn("qwen: the first prompt could not be sent", "session", s.Config.SessionID, "err", err)
			s.Queue.Push(provider.Event{Kind: provider.EvPromptFailed, Time: time.Now(), Text: s.initial.Text,
				MessageID: s.initial.MessageID, Message: err.Error(), TurnOpened: true})
		}
	})
}

// WaitStarted implements provider.StartWatcher: nil once the CLI started
// its conversation (its first SessionStart hook). A CLI that ends before
// it (one that refused an option, say) or that sends none within the
// start bound (Options.StartTimeout: hooks that never reach the engine)
// is a *provider.FallbackError, and the engine opens the same conversation
// through ACP. The bound is the ACP start's, the one timer of the start: it
// decides no state of the session, only that this terminal is given up.
func (s *session) WaitStarted(ctx context.Context) error {
	return tuihooks.WaitStarted(ctx, s.started, s.Done(), s.startBound, Name, "SessionStart")
}

// OpenedCapabilities implements provider.OpenedCapabilities: a session in
// Qwen Code's terminal has the provider's capabilities (Capabilities),
// whatever an ACP session of the agent would announce.
func (s *session) OpenedCapabilities() []koewire.ProviderCapability { return capabilities() }

// TurnEnding forgets the calls of the turn that ends (tuihooks.Extension).
func (s *session) TurnEnding() {
	s.mu.Lock()
	s.calls = nil
	s.mu.Unlock()
}

// StatusReported ends the running turn at OSC idle (tuihooks.Extension):
// Qwen Code reports idle only at rest, when a turn was cancelled (a
// completed one reports done, and its Stop ends it). At its start, before
// any turn, it ends nothing.
func (s *session) StatusReported(r tuihooks.StatusReport) {
	if r.State == term.StatusIdle && s.Gate.InTurn() {
		s.interrupted(nil, false)
	}
}

// interrupted ends the main thread's running turn on a signal of the
// agent's with no Stop: a cancel (OSC idle, the idle_prompt after the
// engine's Ctrl+C) or a refusal (refused). The requests it showed close
// (tuihooks.Session.TurnInterrupted), and the turn ends interrupted
// (EvTurnInterrupted). by is the hook that said so, nil for another
// signal. Once: a turn already ended ends nothing.
func (s *session) interrupted(by *tuihooks.HookEvent, refused bool) {
	s.endMu.Lock()
	defer s.endMu.Unlock()
	if !s.Gate.InTurn() {
		return
	}
	s.TurnInterrupted("", refused, by)
	e := provider.Event{Kind: provider.EvTurnInterrupted, Time: time.Now(), AgentSessionID: s.AgentSessionID()}
	if by != nil {
		e.HookName, e.Raw = by.HookEventName, by.Raw
	}
	s.Queue.Push(e)
}

// StreamStarted is the dual output's session_start (tuihooks.StreamExtension):
// only logged. After /clear the stream goes on with none.
func (s *session) StreamStarted(st tuihooks.StreamStart) {
	s.log.Debug("qwen: dual output started", "session", s.Config.SessionID, "version", st.Version, "protocol", st.ProtocolVersion)
}

// StreamLine reads a line of the dual output (tuihooks.StreamExtension).
func (s *session) StreamLine(l tuihooks.StreamLine) {
	switch l.Type {
	case lineUser:
		if m, ok := readMessage(l.Raw); ok {
			if text, ok := m.text(); ok {
				s.userLine(text)
			}
		}
	case lineAssistant:
		if m, ok := readMessage(l.Raw); ok {
			s.assistantLine(m)
		}
	case lineControlRequest:
		s.controlRequest(l.Raw)
	case lineControlResponse:
		s.controlResponse(l.Raw)
	}
}

// StreamEnded ends the session when the dual output was lost while the
// CLI runs (tuihooks.StreamExtension): the engine no longer follows it.
func (s *session) StreamEnded(end tuihooks.StreamEnd, err error) {
	if end != tuihooks.StreamLost {
		return
	}
	s.log.Warn("qwen: the dual output ended without its end while the CLI runs; stopping the session", "session", s.Config.SessionID, "err", err)
	s.Disconnected(provider.Event{Kind: provider.EvFailed, Error: texts.AgentServerDisconnected(Name)})
}

// userLine reads a user line of the main thread with text: a prompt to
// the model. A new turn's replies start (FinalReply). A prompt whose
// UserPromptSubmit came is that prompt's. One that comes while no turn
// runs nor was asked for is pending: its UserPromptSubmit opens its turn
// if one comes (a prompt typed in the terminal), else the CLI's next
// signal of the turn does (startPending).
func (s *session) userLine(text string) {
	s.Reply.PromptRead()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = nil
	if i := slices.Index(s.hooked, text); i >= 0 {
		s.hooked = slices.Delete(s.hooked, i, i+1)
		return
	}
	if s.Gate.Running() {
		return
	}
	s.pending = &text
}

// promptHooked takes a UserPromptSubmit of the main thread: the pending
// line it opens no longer waits; one whose line has not come is
// remembered, so its line opens nothing.
func (s *session) promptHooked(prompt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != nil && *s.pending == prompt {
		s.pending = nil
		return
	}
	s.hooked = append(s.hooked, prompt)
	if len(s.hooked) > hookedMax {
		s.hooked = s.hooked[1:]
	}
}

// startPending opens the turn of a pending user line once a signal of its
// turn other than UserPromptSubmit came (an assistant line, a call, a
// request, Stop): the CLI opened it itself (EvBackgroundTurnStarted with
// the line's text). open: the turn runs on (TurnGate); false when the
// signal is its end (Stop), which the core reports next.
func (s *session) startPending(open bool) {
	s.mu.Lock()
	p := s.pending
	s.pending = nil
	s.mu.Unlock()
	if p == nil {
		return
	}
	if open {
		s.Gate.Opened()
	}
	now := time.Now()
	id := s.AgentSessionID()
	s.Queue.Push(provider.Event{Kind: provider.EvBackgroundTurnStarted, Time: now, AgentSessionID: id, Text: *p})
	s.Queue.Push(provider.Event{Kind: provider.EvProcessingStarted, Time: now, AgentSessionID: id})
}

// assistantLine reads a message of the model's in the main thread: its
// text is a reply, unless Stop gave it already (FinalReply.Read); its
// usage is reported; its calls are remembered by id (streamCall).
func (s *session) assistantLine(m message) {
	s.startPending(true)
	if calls := m.calls(); len(calls) > 0 {
		s.mu.Lock()
		if s.calls == nil {
			s.calls = map[string]streamCall{}
		}
		for _, c := range calls {
			s.calls[c.ID] = c
		}
		s.mu.Unlock()
	}
	id := s.AgentSessionID()
	if text, ok := m.text(); ok && text != "" {
		s.Reply.Read(provider.Event{Kind: provider.EvResponse, Time: time.Now(), AgentSessionID: id, Text: text, ID: m.Message.ID},
			s.Queue.Push, func(string, string) {})
	}
	if u, ok := m.usage(); ok {
		s.Queue.Push(provider.Event{Kind: provider.EvUsage, Time: time.Now(), AgentSessionID: id, Usage: &u})
	}
}

// controlRequest opens a permission request (can_use_tool) about the call
// the model named (tool_use_id, PreToolUse's tool_call_id), known by the
// request's own id (request_id), which the answer names. A call no hook
// started (its PreToolUse failed) is opened first as the dual output named
// it (a deferred tool by its own name), else as the request does, so the
// request shows its tool. «Always» is not offered: the input file answers
// once or refuses.
func (s *session) controlRequest(raw []byte) {
	var r controlRequest
	if err := json.Unmarshal(raw, &r); err != nil || r.Request.Subtype != canUseTool || r.RequestID == "" {
		s.log.Debug("qwen: control_request not read", "session", s.Config.SessionID, "err", err)
		return
	}
	s.startPending(true)
	callID := r.Request.ToolUseID
	if tool, _ := s.Requests.Call(callID); tool == "" && callID != "" {
		call := streamCall{ID: callID, Tool: r.Request.ToolName, Input: r.Request.Input}
		s.mu.Lock()
		if c, ok := s.calls[callID]; ok {
			call = c
		}
		s.mu.Unlock()
		s.Requests.Started(tuihooks.HookEvent{HookEventName: "PreToolUse", ToolCallID: call.ID, ToolName: call.Tool, ToolInput: call.Input})
	}
	s.PermissionAsked(callID, r.RequestID, false)
}

// controlResponse closes the request a control_response names by its own
// id, when it was answered in the terminal (the engine's answer closed it
// already): granted, or denied. A refusal ends the turn with no Stop
// (interrupted). An error (an answer that came for no open request) closes
// nothing.
func (s *session) controlResponse(raw []byte) {
	var r controlResponse
	if err := json.Unmarshal(raw, &r); err != nil || r.Response.Subtype != responseSuccess || r.Response.Response.Allowed == nil {
		s.log.Debug("qwen: control_response not read", "session", s.Config.SessionID, "err", err)
		return
	}
	allowed := *r.Response.Response.Allowed
	key, req, open := s.Requests.Responded(r.Response.RequestID)
	if open {
		outcome := provider.PermissionDenied
		if allowed {
			outcome = provider.PermissionGranted
		}
		s.Resolved(nil, outcome, []string{key})
	}
	if allowed || req.AgentID != "" {
		return
	}
	// The refused request closed above; the others the turn showed close
	// with it.
	s.interrupted(nil, false)
}

// AnswerQuestion implements provider.Session: Qwen Code asks through the
// engine's ask_user, which the engine answers; its own question tool is
// excluded, so no question of the agent's is ever open here.
func (s *session) AnswerQuestion(context.Context, provider.QuestionAnswer) error {
	return fmt.Errorf("qwen: questions go through the engine's ask_user: %w", provider.ErrNotPending)
}

// ReadHistory is the conversation through the reader the provider was
// given (tuihooks.Extension), never Qwen Code's own files.
func (s *session) ReadHistory(ctx context.Context) ([]koewire.ChatItem, error) {
	if s.history == nil {
		return nil, nil
	}
	cfg := s.Config
	cfg.AgentSessionID = s.AgentSessionID()
	return s.history(ctx, cfg)
}

// TerminalYesKeys implements provider.TerminalYes: an MCP tool is allowed
// once, always in the project or always for the user; «4» refuses it.
func (s *session) TerminalYesKeys() string { return "123" }
