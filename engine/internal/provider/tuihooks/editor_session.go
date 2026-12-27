// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// EditorSession is an ACP agent running its own editor, with history over
// ACP and questions through the engine. The provider holds its state lock
// when changing the foreground conversation, emitting or confirming keys.
type EditorSession struct {
	*Session
	NoExtension
	HistoryReader func(context.Context, provider.SessionConfig) ([]koewire.ChatItem, error)
	Current       string
	confirming    string
	confirmed     chan bool
}

func (s *EditorSession) OpenedCapabilities() []koewire.ProviderCapability {
	return []koewire.ProviderCapability{koewire.ProviderCapabilityAgentTerminal, koewire.ProviderCapabilityPTYTerminal, koewire.ProviderCapabilityHooks, koewire.ProviderCapabilityToolDeny, koewire.ProviderCapabilityResume, koewire.ProviderCapabilityCrossSessionMessaging, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAskUserQuestion}
}
func (s *EditorSession) ReadHistory(ctx context.Context) ([]koewire.ChatItem, error) {
	cfg := s.Config
	cfg.AgentSessionID = s.AgentSessionID()
	if s.HistoryReader == nil || cfg.AgentSessionID == "" {
		return nil, nil
	}
	return s.HistoryReader(ctx, cfg)
}
func (s *EditorSession) AnswerQuestion(context.Context, provider.QuestionAnswer) error {
	return provider.ErrNotPending
}

func (s *EditorSession) Emit(e provider.Event) {
	e.Time = time.Now()
	e.AgentSessionID = s.Current
	s.Queue.Push(e)
}

func OnceOrEscape(a provider.PermissionAnswer, question, _ bool) (string, []string, error) {
	if question || a.Option != nil || a.Always {
		return "", nil, provider.ErrInvalidAnswer
	}
	if a.Granted {
		return "1", nil, nil
	}
	return "\x1b", nil, nil
}

// PressPermission is called only after the provider has identified the
// single visible request and drained any changes to its log.
func (s *EditorSession) PressPermission(ctx context.Context, a provider.PermissionAnswer) (<-chan bool, error) {
	if s.confirmed != nil {
		return nil, provider.ErrNotPending
	}
	keys, _, err := s.Profile.Keys.Permission(a, false, false)
	if err != nil {
		return nil, err
	}
	key, req, err := s.Requests.Claim(a.ToolUseID)
	if err != nil {
		return nil, err
	}
	if err = s.Keyboard.Press(ctx, keys); err != nil {
		s.Requests.Unclaim(key)
		return nil, err
	}
	s.confirming = req.Ref
	s.confirmed = make(chan bool, 1)
	return s.confirmed, nil
}

func (s *EditorSession) Confirming(ref string) bool { return s.confirmed != nil && ref == s.confirming }

func (s *EditorSession) ConfirmPermission(ref string, granted bool) {
	if s.Confirming(ref) {
		s.confirmed <- granted
		s.ClearConfirmation()
	}
}

func (s *EditorSession) ClearConfirmation() {
	if s.confirmed != nil {
		close(s.confirmed)
		s.confirmed = nil
		s.confirming = ""
	}
}
