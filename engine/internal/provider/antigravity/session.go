// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
)

type Session struct {
	tuihooks.EditorSession

	bound   time.Duration
	root    brain
	started chan struct{}
	// delivery serializes log replacement and drains. Never drain under mu.
	delivery                                              sync.Mutex
	log                                                   *tuihooks.LogFile[step]
	mu                                                    sync.Mutex
	editor                                                tuihooks.PasteEditor
	closed, announced, ready, idle, blocked, confirmation bool
	prompt, request                                       string
	calls                                                 map[string]hook
	last, planner                                         int
	batch                                                 []struct{ Name string }
	stop                                                  *tuihooks.HookEvent
	canceled, final                                       bool
}

func Start(server *tuihooks.HookServer, host provider.Host, in tuihooks.LaunchInput, bound time.Duration) (*Session, error) {
	cfg := in.Config
	if cfg.GrantTerminalTrust == nil {
		return nil, provider.ErrFolderUntrusted
	}
	if err := cfg.GrantTerminalTrust(""); err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(home, ".gemini", "antigravity-cli")
	data, err := os.ReadFile(filepath.Join(root, "settings.json"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var settings userSettings
	if len(data) > 0 && json.Unmarshal(data, &settings) != nil {
		return nil, errors.New("agy: unreadable settings")
	}
	s := &Session{last: -1, bound: bound, root: newBrain(filepath.Join(root, "brain")), started: make(chan struct{}), calls: map[string]hook{}}
	var url string
	p := &tuihooks.Profile{App: "antigravity", AtRest: []string{"idle", "done"}, MinVersion: MinVersion, Systems: Systems(),
		Hooks:    tuihooks.HookInstall{Dir: "agy-sessions", File: ".agents/hooks.json"},
		Launch:   func(in tuihooks.LaunchInput) (term.Spec, error) { return launch(in, url, settings) },
		Requests: tuihooks.PairByCallID, Questions: tuihooks.QuestionsEngine, Keys: tuihooks.TerminalKeys{Cancel: "\x1b", Permission: tuihooks.OnceOrEscape},
		Restarts: tuihooks.Restarts{FollowPrompt: func(ev tuihooks.HookEvent) bool {
			return ev.AgentID == "" && (ev.HookEventName == "SessionStart" || ev.HookEventName == "UserPromptSubmit")
		}},
		Answers: tuihooks.Answers{Decode: decode, Encode: func(ev tuihooks.HookEvent, context, decision, reason string) ([]byte, error) {
			if ev.HookEventName == "UserPromptSubmit" && ev.PromptID == ev.SessionID+"/0" {
				context = agenttext.Generic.Compose(cfg.SystemPrompt, cfg.DisableCommitAttribution, cfg.PromptBlocks) + "\n" + context
			}
			return encode(ev, context, decision, reason)
		}, InTurnHook: "PreInvocation"}}
	s.Current = cfg.AgentSessionID
	typing := tuihooks.DefaultTyping
	typing.BracketedPaste = true
	typing.DraftEnd = "\x05" // Ctrl+E moves to the end of the input line.
	typing.SubmitDelay = 0
	s.Session = tuihooks.NewSession(p, cfg, tuihooks.SessionOptions{Extension: s, Keyboard: tuihooks.NewKeyboard(typing, nil)})
	s.Host = host
	in.Resume = cfg.AgentSessionID
	if err = s.Session.Start(server, in.Resume, map[string]tuihooks.SideHandler{"status": s.status}, func(u string) ([]byte, error) { url = u; return hooks(u) }, in); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Session) Attached(pty provider.PTY) { s.editor.Attach(pty, &s.mu, s.check) }
func (s *Session) WaitStarted(ctx context.Context) error {
	return tuihooks.WaitStarted(ctx, s.started, s.Done(), s.bound, "Antigravity CLI", "terminal readiness")
}
func (s *Session) TypePrompt(ctx context.Context, p provider.Prompt) error {
	if err := s.WaitStarted(ctx); err != nil {
		return err
	}
	return s.editor.Type(ctx, p, s.Session, &s.mu, func() bool { return s.closed || !s.ready })
}
func (s *Session) check() {
	s.editor.Notify()
	if s.closed || s.announced || !s.ready || !s.idle || !s.editor.Ready() {
		return
	}
	s.announced = true
	s.Emit(provider.Event{Kind: provider.EvStarted})
	close(s.started)
	go s.SendInitial()
}
func (s *Session) Closing() {
	s.delivery.Lock()
	defer s.delivery.Unlock()
	if s.log != nil {
		s.log.Finish()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.reset()
	s.editor.Notify()
}

func (s *Session) ReceiveHook(ev tuihooks.HookEvent) {
	s.delivery.Lock()
	defer s.delivery.Unlock()
	if s.closed {
		return
	}
	var h hook
	if json.Unmarshal(ev.Raw, &h) != nil {
		return
	}
	if s.log != nil {
		s.log.Flush()
	}
	if ev.HookEventName == "UserPromptSubmit" && (ev.SessionID != s.Current || s.prompt == "") {
		if s.log != nil {
			s.log.Finish()
			s.log = nil
		}
		s.mu.Lock()
		if s.Gate.InTurn() {
			s.interrupt()
		}
		if ev.SessionID != s.Current {
			s.Current = ev.SessionID
			s.Emit(provider.Event{Kind: provider.EvStarted, FromTerminal: true})
		}
		s.last = h.InitialNumSteps - 1
		s.mu.Unlock()
	}
	if ev.SessionID != s.Current {
		return
	}
	s.mu.Lock()
	if ev.HookEventName == "UserPromptSubmit" {
		if s.prompt == ev.PromptID {
			s.mu.Unlock()
			return
		}
		s.Keyboard.InputAccepted()
		if s.Gate.InTurn() {
			s.final = false
			s.stop = nil
			s.prompt = ev.PromptID
			s.Emit(provider.Event{Kind: provider.EvPromptAbsorbed, MessageID: ev.MessageID, Text: ev.Prompt})
		} else {
			s.prompt = ev.PromptID
			s.ready = false
			s.reset()
			s.OnHook(ev)
		}
	}
	s.mu.Unlock()
	if s.log == nil && ev.AgentID == "" && s.prompt != "" {
		if path, err := s.root.transcript(h); err == nil {
			s.log = tuihooks.ReplayLog(path, parse, s.reduce)
			s.log.Flush()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch ev.HookEventName {
	case "UserPromptSubmit", "PreInvocation", "SessionStart":
		return
	case "Stop":
		if h.FullyIdle && !h.ContinuationActive && s.Gate.InTurn() {
			ev.PromptID = s.prompt
			s.ready = false // require a new terminal report after Stop
			s.stop = &ev
			if h.Error != "" {
				ev.HookEventName = "StopFailure"
				ev.Error = h.Error
			}
		}
		return
	case "PreToolUse":
		s.calls[ev.ToolCallID] = h
	case "PostToolUse":
		delete(s.calls, ev.ToolCallID)
		if s.request == ev.ToolCallID {
			s.request = ""
			s.ConfirmPermission(ev.ToolCallID, true)
		}
	}
	s.OnHook(ev)
	s.settle()
}

func (s *Session) reset() {
	s.ClearConfirmation()
	s.stop = nil
	s.final = false
	s.canceled = false
	s.confirmation = false
	s.request = ""
	s.batch = nil
	clear(s.calls)
}
func (s *Session) interrupt() {
	if s.canceled {
		s.ConfirmPermission(s.request, false)
	}
	s.TurnInterrupted(s.prompt, false, nil)
	s.reset()
	s.Emit(provider.Event{Kind: provider.EvTurnInterrupted})
}
func (s *Session) reduce(r step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Index <= s.last || !s.Gate.InTurn() {
		return
	}
	if r.Status == "CANCELED" {
		s.canceled = true
	} else if r.Status == "DONE" && r.Type == "PLANNER_RESPONSE" {
		s.canceled = false
		s.planner = r.Index
		s.batch = r.Calls
		s.final = len(r.Calls) == 0
		s.Emit(provider.Event{Kind: provider.EvUsage, Usage: &provider.TokenUsage{Model: r.Model, Input: r.Input, Output: r.Output, CacheRead: r.Cached, Unknown: provider.CountCacheWrite}})
		if s.final && r.Content != "" {
			s.Emit(provider.Event{Kind: provider.EvResponse, Text: r.Content, Model: r.Model, ID: s.prompt})
		}
	} else if r.Status != "DONE" {
		return
	}
	s.last = r.Index
	s.settle()
}
func (s *Session) settle() {
	if s.ready && s.Gate.InTurn() {
		switch {
		case s.stop != nil && (s.stop.Reason != "NO_TOOL_CALL" || s.final || s.stop.Error != ""):
			s.OnHook(*s.stop)
			s.reset()
		case s.canceled:
			s.interrupt()
		}
	}
	if s.request == "" {
		if id := s.candidate(); id != "" {
			s.request = id
			s.PermissionAsked(id, id, false)
		}
	}
	s.check()
}

func (s *Session) StatusReported(r tuihooks.StatusReport) {
	if r.App != "antigravity" {
		return
	}
	s.delivery.Lock()
	defer s.delivery.Unlock()
	if s.closed {
		return
	}
	if s.log != nil {
		s.log.Flush()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready = r.State == term.StatusIdle || s.announced && r.State == term.StatusDone
	s.blocked = r.State == term.StatusBlocked && r.Kind == "permission"
	if !s.blocked {
		s.confirmation = false
	}
	// Only delivery owns log. Save the failure on the pending Stop so
	// callbacks under mu never need to inspect the watcher.
	if s.ready && s.stop != nil && s.stop.Reason == "NO_TOOL_CALL" && !s.final && s.log == nil && s.stop.Error == "" {
		s.stop.HookEventName = "StopFailure"
		s.stop.Error = "missing_transcript"
	}
	if r.State == term.StatusError && s.Gate.InTurn() {
		s.OnHook(tuihooks.HookEvent{SessionID: s.Current, HookEventName: "StopFailure", PromptID: s.prompt, Error: "agent_error"})
		s.reset()
	}
	s.settle()
}
func (s *Session) status(_ string, b []byte) error {
	var st struct {
		State   string `json:"agent_state"`
		ID      string `json:"conversation_id"`
		Pending bool   `json:"tool_confirmation_pending"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.idle = st.State == "idle"
	s.confirmation = st.Pending && st.ID != "" && st.ID == s.Current
	s.settle()
	return nil
}

// The planner can issue two calls before even the second PreToolUse arrives.
func (s *Session) candidate() string {
	if !s.blocked || !s.confirmation || !s.Gate.InTurn() || len(s.calls) != 1 || len(s.batch) != 1 {
		return ""
	}
	for id, h := range s.calls {
		if h.ConversationID == s.Current && h.StepIdx == s.planner+1 && h.ToolCall.Name == "run_command" && s.batch[0].Name == h.ToolCall.Name {
			return id
		}
	}
	return ""
}
func (s *Session) AnswerPermission(ctx context.Context, a provider.PermissionAnswer) error {
	confirmed, err := s.press(ctx, a)
	if err != nil {
		return err
	}
	return tuihooks.WaitPermission(ctx, s.Done(), confirmed, a.Granted)
}

func (s *Session) press(ctx context.Context, a provider.PermissionAnswer) (<-chan bool, error) {
	s.delivery.Lock()
	defer s.delivery.Unlock()
	if s.closed {
		return nil, provider.ErrNotPending
	}
	if s.log != nil {
		s.log.Flush()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.request == "" || s.candidate() != s.request {
		return nil, provider.ErrNotPending
	}
	return s.PressPermission(ctx, a)
}

var _ provider.Session = (*Session)(nil)
