// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"sync"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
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

	historyMu sync.Mutex
	prompts   agentkit.Recent[string, editorPrompt]
}

func (s *EditorSession) OpenedCapabilities() []koewire.ProviderCapability {
	return []koewire.ProviderCapability{koewire.ProviderCapabilityAgentTerminal, koewire.ProviderCapabilityPTYTerminal, koewire.ProviderCapabilityHooks, koewire.ProviderCapabilityToolDeny, koewire.ProviderCapabilityResume, koewire.ProviderCapabilityCrossSessionMessaging, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAskUserQuestion}
}

// ACP replays user messages by conversation, text and occurrence. Its
// transcript keys are independent of the IDs assigned by terminal hooks.
type editorPrompt struct{ conversation, hash string }

func (s *EditorSession) rememberPrompt(e provider.Event) {
	if (e.Kind != provider.EvPromptSubmitted && e.Kind != provider.EvPromptAbsorbed) || e.MessageID == "" {
		return
	}
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	s.prompts.Max = agentkit.PromptRecordMax
	s.prompts.Set(e.MessageID, editorPrompt{e.AgentSessionID, provenance.Hash(e.Text)})
}

func (s *EditorSession) Translated(_ HookEvent, e *provider.Event) {
	s.rememberPrompt(*e)
}

func (s *EditorSession) ReadHistory(ctx context.Context) ([]koewire.ChatItem, error) {
	cfg := s.Config
	cfg.AgentSessionID = s.AgentSessionID()
	if s.HistoryReader == nil || cfg.AgentSessionID == "" {
		return nil, nil
	}
	// Snapshot before the read so a submission during replay cannot
	// claim an earlier identical prompt in the snapshot.
	s.historyMu.Lock()
	ids := make(map[string][]string)
	for _, id := range s.prompts.Keys() {
		p := s.prompts.Value(id)
		if p.conversation == cfg.AgentSessionID {
			ids[p.hash] = append(ids[p.hash], id)
		}
	}
	s.historyMu.Unlock()
	items, err := s.HistoryReader(ctx, cfg)
	// A resumed session may already contain the same text. Pair from
	// the end, using each live ID only once.
	for i := len(items) - 1; i >= 0 && len(ids) > 0; i-- {
		if items[i].User == nil {
			continue
		}
		hash := provenance.Hash(items[i].User.Text)
		if matches := ids[hash]; len(matches) > 0 {
			items[i].ID = matches[len(matches)-1]
			if len(matches) == 1 {
				delete(ids, hash)
			} else {
				ids[hash] = matches[:len(matches)-1]
			}
		}
	}
	return items, err
}
func (s *EditorSession) AnswerQuestion(context.Context, provider.QuestionAnswer) error {
	return provider.ErrNotPending
}

func (s *EditorSession) Emit(e provider.Event) {
	e.Time = time.Now()
	e.AgentSessionID = s.Current
	s.rememberPrompt(e)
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
