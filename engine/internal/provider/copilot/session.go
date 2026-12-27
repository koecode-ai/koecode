// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
)

// Session serializes hook delivery and log changes. Never wait for a log
// reader with mu held: its callback takes mu too.
type Session struct {
	tuihooks.EditorSession
	StartTimeout time.Duration

	initial sync.Once
	hooks   sync.Mutex
	root    string
	log     *tuihooks.LogFile[record]
	closed  bool

	mu sync.Mutex

	started                   chan struct{}
	ready, announced, blocked bool
	steering, chosenModel     string
	pending                   map[string]string

	stop                *tuihooks.HookEvent
	steered, steerEnded bool
	nextModel           string
	editor              tuihooks.PasteEditor
}

// Start prepares the command and registers its private hooks. stateRoot
// is the CLI's session-state directory. The caller owns the hook server.
func Start(server *tuihooks.HookServer, host provider.Host, in tuihooks.LaunchInput, stateRoot string) (*Session, error) {
	id := in.Resume
	if id == "" {
		id = in.New
	}
	if !ids.IsUUID(id) || stateRoot == "" {
		return nil, errors.New("copilot: invalid conversation or session-state directory")
	}
	s := &Session{root: stateRoot, started: make(chan struct{}), pending: map[string]string{}}
	s.Current = id
	typing := tuihooks.DefaultTyping
	typing.BracketedPaste = true
	p := profile(in.Config)
	s.Session = tuihooks.NewSession(p, in.Config, tuihooks.SessionOptions{Extension: s, Keyboard: tuihooks.NewKeyboard(typing, nil)})
	s.Host = host
	side := map[string]tuihooks.SideHandler{"SubagentStart": s.subagent}
	if err := s.Session.Start(server, id, side, func(url string) ([]byte, error) { return pluginHooks(p, url) }, in); err != nil {
		return nil, err
	}
	s.watch(id)
	return s, nil
}

func (s *Session) watch(id string) {
	path := filepath.Join(s.root, id, "events.jsonl")
	s.log = tuihooks.WatchLog(path, 0, parseRecord, func(r record) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.Current == id {
			s.reduce(r)
		}
	})
}

func (s *Session) Closing() {
	s.hooks.Lock()
	defer s.hooks.Unlock()
	s.closed = true
	s.log.Finish()
	s.finishStop()
}

func (s *Session) WaitStarted(ctx context.Context) error {
	s.mu.Lock()
	started := s.started
	s.mu.Unlock()
	bound := s.StartTimeout
	if bound <= 0 {
		bound = time.Minute
	}
	return tuihooks.WaitStarted(ctx, started, s.Done(), bound, "GitHub Copilot CLI", "terminal readiness")
}

func (s *Session) StatusReported(r tuihooks.StatusReport) {
	if r.App != "copilot" {
		return
	}
	s.hooks.Lock()
	defer s.hooks.Unlock()
	if s.closed {
		return
	}
	if r.AtRest || r.State == term.StatusError {
		s.log.Flush()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocked = r.State == term.StatusBlocked && r.Kind == "permission"
	s.ready = r.State == term.StatusIdle || s.announced && r.State == term.StatusDone
	if r.AtRest || r.State == term.StatusError {
		s.finishStopLocked()
	}
	if (r.AtRest || r.State == term.StatusError) && !s.Gate.InTurn() && len(s.pending) > 0 {
		clear(s.pending)
		s.ClearConfirmation()
		s.Resolved(nil, provider.PermissionClosed, s.Requests.CloseAll(false))
	}
	s.checkStart()
}

func (s *Session) Attached(pty provider.PTY) {
	s.editor.Attach(pty, &s.mu, s.checkStart)
}
func (s *Session) TypePrompt(ctx context.Context, p provider.Prompt) error {
	if err := s.WaitStarted(ctx); err != nil {
		return err
	}
	return s.editor.Type(ctx, p, s.Session, &s.mu, func() bool { return !s.ready || len(s.pending) > 0 })
}

// checkStart runs under mu. Idle and DECSET 2004 can both precede the
// input handler. Copilot shows its cursor when the editor takes focus.
func (s *Session) checkStart() {
	s.editor.Notify()
	if s.ready && !s.announced && s.editor.Ready() {
		s.announced = true
		s.Emit(provider.Event{Kind: provider.EvStarted})
		select {
		case <-s.started:
		default:
			close(s.started)
			s.initial.Do(func() {
				if s.Config.AgentSessionID == "" && s.Config.InitialPrompt != "" {
					go s.SendInitial()
				}
			})
		}
	}
}

func (s *Session) subagent(id string, body []byte) error {
	var h struct {
		SessionID string
		AgentID   string `json:"agent_id"`
		AgentType string `json:"agent_type"`
	}
	if err := json.Unmarshal(body, &h); err != nil {
		return err
	}
	if id == h.SessionID {
		s.ReceiveHook(tuihooks.HookEvent{HookEventName: "SubagentStart", SessionID: id, AgentID: h.AgentID, AgentType: h.AgentType})
	}
	return nil
}

// ReceiveHook drains the file before Stop, and before the core can close
// a request on a tool hook. Only a top-level prompt proves a focus change.
func (s *Session) ReceiveHook(h tuihooks.HookEvent) {
	s.hooks.Lock()
	defer s.hooks.Unlock()
	if s.closed || !ids.IsUUID(h.SessionID) {
		return
	}
	if h.SessionID != s.Current {
		if h.HookEventName != "UserPromptSubmit" || h.AgentID != "" {
			return
		}
		s.log.Finish()
		s.finishStop()
		s.mu.Lock()
		s.EndTurn("", "")
		s.Resolved(nil, provider.PermissionClosed, s.Requests.CloseAll(true))
		clear(s.pending)
		s.ClearConfirmation()
		s.steered, s.steerEnded = false, false
		s.Current = h.SessionID
		s.chosenModel, s.nextModel = "", ""
		s.steering = ""
		s.blocked = false
		s.Emit(provider.Event{Kind: provider.EvStarted, FromTerminal: true})
		s.mu.Unlock()
		s.watch(h.SessionID)
	} else {
		s.log.Flush()
		if h.AgentID == "" && (h.HookEventName == "UserPromptSubmit" || h.HookEventName == "SessionEnd") {
			s.finishStop()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.editor.Notify()
	h.ToolCallID = h.ToolUseID
	switch h.HookEventName {
	case "SessionStart", "PermissionRequest", "Notification":
		return
	case "SessionEnd":
		s.steered, s.steerEnded = false, false
		s.Keyboard.InputAccepted()
		if s.announced {
			s.started = make(chan struct{})
		}
		clear(s.pending)
		s.ClearConfirmation()
		s.ready, s.announced, s.blocked = false, false, false
	case "UserPromptSubmit":
		if h.AgentID != "" {
			return
		}
		s.Keyboard.InputAccepted()
		if s.Gate.InTurn() || s.steering != "" && s.steering == h.Prompt {
			s.steering = ""
			if h.MessageID == "" {
				h.MessageID = ids.UUID()
			}
			s.Emit(provider.Event{Kind: provider.EvPromptAbsorbed, MessageID: h.MessageID, Text: h.Prompt})
			return
		}
		s.steered, s.steerEnded = false, false
		s.ready = false
	case "Stop":
		s.steering = ""
		if h.AgentID != "" || !s.Gate.InTurn() {
			return
		}
		// The CLI can buffer the final assistant.message until HTTP Stop
		// returns. Acknowledge now and drain again before publishing the end.
		s.stop = &h
		s.finishSteer()
		return
	case "PostToolUse", "PostToolUseFailure":
		// A tool hook is not evidence of a permission decision.
		for _, call := range s.pending {
			if call == h.ToolUseID {
				for _, e := range s.Translator.Translate(h) {
					s.Queue.Emit(e)
				}
				return
			}
		}
	}
	s.OnHook(h)
}

// finishStop runs under hooks, after draining the log.
func (s *Session) finishStop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finishStopLocked()
}

// A steered turn can lack a final OSC report. Its log can drain on
// either side of Stop. Intermediate tool rounds also have turn_end.
func (s *Session) finishSteer() {
	if s.stop != nil && s.steerEnded {
		s.ready = true
		s.finishStopLocked()
	}
}

func (s *Session) finishStopLocked() {
	if h := s.stop; h != nil {
		s.steered, s.steerEnded = false, false
		s.stop = nil
		if s.Gate.InTurn() {
			s.OnHook(*h)
		}
	}
}

func (s *Session) reduce(r record) {
	d := r.Data
	switch r.Type {
	case "assistant.turn_start":
		s.steerEnded = false
	case "assistant.turn_end":
		s.steerEnded = s.steered
		s.finishSteer()
	case "user.message":
		// Subagents also write idle user messages to the root log.
		// Steering belongs to the whole root turn.
		s.steerEnded = false
		if d.Delivery == "steering" {
			s.steered = true
			s.steering = d.Content
		} else {
			s.ready = false
			s.chosenModel, s.nextModel = s.nextModel, ""
			s.steering = ""
		}
	case "assistant.message":
		s.nextModel = ""
		if d.Model != "" {
			s.model(d.Model)
		} else {
			d.Model = s.chosenModel
		}
		if d.Content != "" {
			s.Emit(provider.Event{Kind: provider.EvResponse, Text: d.Content, ID: r.ID, Model: d.Model})
		}
	case "session.auto_mode_resolved":
		s.nextModel = d.ChosenModel
		s.chosenModel = d.ChosenModel
		s.model(d.ChosenModel)
	case "session.usage_record":
		s.Emit(provider.Event{Kind: provider.EvUsage, Usage: r.usage()})
	case "permission.requested":
		call := d.PermissionRequest.ToolCallID
		if call != "" && d.RequestID != "" && s.pending[d.RequestID] == "" {
			s.pending[d.RequestID] = call
			s.PermissionAsked(call, d.RequestID, false)
		}
	case "permission.completed":
		call, ok := s.pending[d.RequestID]
		if !ok || d.ToolCallID != "" && call != d.ToolCallID {
			return
		}
		delete(s.pending, d.RequestID)
		if !s.Confirming(d.RequestID) {
			s.Keyboard.InputAccepted()
		}
		if key, _, ok := s.Requests.Responded(d.RequestID); ok {
			outcome := provider.PermissionDenied
			if d.Result.Kind == "approved" {
				outcome = provider.PermissionGranted
			}
			s.Resolved(nil, outcome, []string{key})
			s.ConfirmPermission(d.RequestID, outcome == provider.PermissionGranted)
		}
	case "abort", "session.error":
		s.steered, s.steerEnded = false, false
		if !s.Gate.Running() && !s.editor.Typing {
			return
		}
		s.EndTurn("", "")
		if len(s.pending) == 0 {
			s.Requests.CloseAll(false)
		}
		if r.Type == "abort" {
			// Escape can precede permission.completed. Retain the request by id.
			s.Emit(provider.Event{Kind: provider.EvTurnInterrupted, Reason: d.Reason})
		} else {
			failure := http.StatusText(d.StatusCode)
			if failure == "" {
				failure = "unknown"
			}
			s.Emit(provider.Event{Kind: provider.EvProcessingFinished, Failure: failure, External: provider.HTTPStatusCause(d.StatusCode), Message: d.Message})
		}
	case "session.compaction_complete":
		s.Emit(provider.Event{Kind: provider.EvCompactingFinished})
	}
}

func (s *Session) model(name string) {
	if name != "" {
		s.Emit(provider.Event{Kind: provider.EvUsage, Usage: &provider.TokenUsage{Model: name, Unknown: provider.CountsAll}})
	}
}

// AnswerPermission succeeds only after the runtime confirms the key. A
// missing confirmation leaves the request visible for a manual answer.
func (s *Session) AnswerPermission(ctx context.Context, a provider.PermissionAnswer) error {
	confirmed, err := s.pressPermission(ctx, a)
	if err != nil {
		return err
	}
	return tuihooks.WaitPermission(ctx, s.Done(), confirmed, a.Granted)
}

func (s *Session) pressPermission(ctx context.Context, a provider.PermissionAnswer) (<-chan bool, error) {
	s.hooks.Lock()
	defer s.hooks.Unlock()
	if s.closed {
		return nil, provider.ErrNotPending
	}
	s.log.Flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.blocked || len(s.pending) != 1 || !s.Gate.InTurn() {
		return nil, provider.ErrNotPending
	}
	return s.PressPermission(ctx, a)
}

var _ provider.Session = (*Session)(nil)
