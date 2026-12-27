// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"errors"
	"sync"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/provider"
)

// A message of the engine's goes into the running turn as the
// additionalContext of the answer to the main thread's next PostToolUse
// hook: the documented hook output, which the agent gives the model with
// the tool's result. A subagent's PostToolUse (it carries agent_id) never takes it:
// the message is for the main thread. A turn that runs no tool never
// reaches that point, and the engine sends the message when the turn ends.

// InTurnSlot is the one message waiting for the turn's next safe point.
// Its zero value is empty.
type InTurnSlot struct {
	mu sync.Mutex
	w  *InTurnWait
}

// InTurnWait is a message waiting in the slot: its text for the model,
// the engine's admit, and taken, closed once a hook answered with it.
type InTurnWait struct {
	p     provider.Prompt
	admit func() error
	// failed is admit's error other than ErrNotAdmitted: nothing is sent.
	failed error
	taken  chan struct{}
	ended  chan struct{}
}

// errInTurnBusy: another message already waits for the turn's safe point
// (the engine sends one at a time).
var errInTurnBusy = errors.New("tuihooks: a message already waits for the turn's safe point")

// Park puts p in the slot, for the next safe point.
func (s *InTurnSlot) Park(p provider.Prompt, admit func() error) (*InTurnWait, error) {
	w := &InTurnWait{p: p, admit: admit, taken: make(chan struct{}), ended: make(chan struct{})}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.w != nil {
		return nil, errInTurnBusy
	}
	s.w = w
	return w, nil
}

// Await waits until a hook takes w, the admit fails, or ctx or done (the
// agent's end) ends; then w leaves the slot.
func (s *InTurnSlot) Await(ctx context.Context, w *InTurnWait, done <-chan struct{}) error {
	select {
	case <-w.taken:
		return nil
	case <-w.ended:
		return w.failed
	case <-ctx.Done():
	case <-done:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-w.taken:
		// A hook took it as the wait ended: it reached the agent.
		return nil
	case <-w.ended:
		return w.failed
	default:
	}
	s.w = nil
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return provider.ErrNoTurn
}

// Take gives the hook ev the waiting message when ev is the main thread's
// PostToolUse and the engine admits the message now. sent is called with
// it before its sender is released; then it leaves the slot. It runs on
// the hook's handler, before the answer is written.
func (s *InTurnSlot) Take(ev HookEvent, sent func(provider.Prompt)) (provider.Prompt, bool) {
	return s.take(ev, "PostToolUse", sent)
}
func (s *InTurnSlot) take(ev HookEvent, hook string, sent func(provider.Prompt)) (provider.Prompt, bool) {
	if ev.HookEventName != hook || ev.AgentID != "" {
		return provider.Prompt{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.w
	if w == nil {
		return provider.Prompt{}, false
	}
	if err := w.admit(); err != nil {
		if errors.Is(err, provider.ErrNotAdmitted) {
			return provider.Prompt{}, false
		}
		w.failed = err
		s.w = nil
		close(w.ended)
		return provider.Prompt{}, false
	}
	sent(w.p)
	s.w = nil
	close(w.taken)
	return w.p, true
}

// InTurn implements provider.InTurnSender: after the main thread's next
// tool.
func (s *Session) InTurn() provider.InTurnMode { return provider.InTurnSafePoint }

// SendInTurn implements provider.InTurnSender. The message is checked to
// fit first (Profile.InTurnLimit), with the context its provenance will
// give it.
func (s *Session) SendInTurn(ctx context.Context, p provider.Prompt, admit func() error) error {
	w, err := s.parkInTurn(p, admit)
	if err != nil {
		return err
	}
	return s.awaitInTurn(ctx, w)
}

// parkInTurn puts p in the slot, for the next safe point, once it fits.
func (s *Session) parkInTurn(p provider.Prompt, admit func() error) (*InTurnWait, error) {
	if limit := s.Profile.InTurnLimit; limit > 0 && utf8.RuneCountInString(s.inTurnText(p, s.previewContext(p))) > limit {
		return nil, provider.ErrInTurnUnfit
	}
	return s.inTurn.Park(p, admit)
}

// awaitInTurn waits until a hook takes w, the admit fails, or ctx or the
// agent ends; then w leaves the slot.
func (s *Session) awaitInTurn(ctx context.Context, w *InTurnWait) error {
	return s.inTurn.Await(ctx, w, s.done)
}

// TakeInTurn is the additionalContext for the main thread's PostToolUse
// ev (HookRouteConfig.InTurn): the waiting message when the engine admits
// it now, "" otherwise. A message taken is reported (EvPromptAbsorbed)
// and its provenance taken. It runs on the hook's handler, before the
// answer is written.
func (s *Session) TakeInTurn(ev HookEvent) string {
	hook := "PostToolUse"
	if s.Profile != nil && s.Profile.Answers.InTurnHook != "" {
		hook = s.Profile.Answers.InTurnHook
	}
	var pc provider.PromptContext
	p, ok := s.inTurn.take(ev, hook, func(p provider.Prompt) {
		if s.Host != nil {
			pc = s.Host.PromptSent(s.Config.SessionID, p)
		}
	})
	if !ok {
		return ""
	}
	s.Queue.Push(provider.Event{Kind: provider.EvPromptAbsorbed, Time: time.Now(), Text: p.Text, MessageID: p.MessageID})
	return s.inTurnText(p, pc.Extra)
}

// previewContext is the provenance context p will get (its note), without
// taking its record.
func (s *Session) previewContext(p provider.Prompt) string {
	if pv, ok := s.Host.(provider.PromptPreviewer); ok {
		return pv.PromptPreview(s.Config.SessionID, p).Extra
	}
	return ""
}

// inTurnText is what the model reads for p in the turn: the message, then
// its provenance's note (another session's, the app's) when it has one.
// Koe's has none: the user's word, as when it is typed.
func (s *Session) inTurnText(p provider.Prompt, note string) string {
	if note == "" {
		return p.Text
	}
	return p.Text + "\n\n" + note
}

var _ provider.InTurnSender = (*Session)(nil)
