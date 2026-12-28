// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"errors"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
)

// PasteEditor shares the provider's state lock with status and hook delivery.
type PasteEditor struct {
	Terminal      pasteTerminal
	editorChanged chan struct{}
	Typing        bool
}
type pasteTerminal interface {
	PasteMode() (bracketed, cursorVisible bool)
	NotifyOutput(chan<- struct{}) func()
}

// Attach also handles the first idle arriving before Attach.
func (s *PasteEditor) Attach(pty provider.PTY, mu sync.Locker, check func()) {
	t, ok := pty.(pasteTerminal)
	if !ok {
		return
	}
	output := make(chan struct{}, 1)
	stop := t.NotifyOutput(output)
	mu.Lock()
	s.Terminal = t
	check()
	mu.Unlock()
	go func() {
		defer stop()
		for {
			select {
			case <-pty.Done():
				return
			case <-output:
				mu.Lock()
				check()
				mu.Unlock()
			}
		}
	}()
}

func (s *PasteEditor) Ready() bool {
	if s.Terminal == nil {
		return false
	}
	bracketed, cursor := s.Terminal.PasteMode()
	return bracketed && cursor
}

// Output, status and hooks can change whether a waiting paste is safe.
// Called under mu so registering a waiter cannot miss the notification.
func (s *PasteEditor) Notify() {
	if s.editorChanged != nil {
		close(s.editorChanged)
		s.editorChanged = nil
	}
}

func (s *PasteEditor) Type(ctx context.Context, p provider.Prompt, session *Session, mu sync.Locker, busy func() bool) error {
	mu.Lock()
	for {
		if busy() || s.Typing || session.Gate.Running() || session.Requests.Prompting() || s.Terminal == nil {
			mu.Unlock()
			return provider.ErrBusy
		}
		if p.BindDraft == nil && session.Keyboard.ClientInput() {
			mu.Unlock()
			return provider.ErrInputInUse
		}
		paste, cursor := s.Terminal.PasteMode()
		if !paste {
			mu.Unlock()
			return provider.ErrBusy
		}
		if cursor {
			break
		}
		// OSC done may precede the editor restoring its cursor.
		if s.editorChanged == nil {
			s.editorChanged = make(chan struct{})
		}
		changed := s.editorChanged
		mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-session.Done():
			return provider.ErrBusy
		case <-changed:
		}
		mu.Lock()
	}
	s.Typing = true
	mu.Unlock()
	// Serialize the write only. A successful PTY write is not evidence
	// that the CLI has accepted a prompt or started a turn.
	defer func() { mu.Lock(); s.Typing = false; mu.Unlock() }()
	return session.Keyboard.typePrompt(ctx, p)
}

// SendInitial uses the very same editor checks as later submissions.
func (s *Session) SendInitial() {
	if s.Config.AgentSessionID != "" || s.Config.InitialPrompt == "" {
		return
	}
	p := provider.Prompt{Text: s.Config.InitialPrompt, ID: s.Config.InitialPromptID, NewTurn: true}
	if err := s.SendPrompt(context.Background(), p); err != nil {
		s.Queue.Push(provider.Event{Kind: provider.EvPromptFailed, Time: time.Now(), Text: p.Text, MessageID: p.MessageID, Message: err.Error(), TurnOpened: true})
	}
}

// WaitPermission bounds a caller's wait. Only the agent confirms a key.
func WaitPermission(ctx context.Context, done <-chan struct{}, confirmed <-chan bool, want bool) error {
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case granted, ok := <-confirmed:
		if !ok || granted != want {
			return provider.ErrNotPending
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return provider.ErrNotPending
	case <-timer.C:
		return errors.New("terminal permission key not confirmed")
	}
}
