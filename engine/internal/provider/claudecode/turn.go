// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// TypePrompt types the prompt into the CLI so it arrives whole and as one
// turn (typing.go; tuihooks.Extension, the core's SendPrompt). The first prompt of a new conversation goes on the
// command line instead (SessionConfig.InitialPrompt). While the CLI shows a
// dialog of its own, or asks for a permission or an answer, the prompt
// waits, and goes once the user closed it (dialogs.go); one of the engine's
// own (NewTurn) is refused with provider.ErrBusy while it asks. Its MessageID comes back in EvPromptSubmitted through the
// engine's provenance record (Host.PromptSubmitted), which knows the text.
func (s *session) TypePrompt(ctx context.Context, p provider.Prompt) error {
	if strings.TrimSpace(tuihooks.TypedKeys(p.Text)) == "" {
		return tuihooks.ErrEmptyPrompt
	}
	undo := s.ownPrompt(p)
	if agentkit.Slash(p.Text) != "" {
		// A slash command may open no turn: the CLI's record of it ends
		// the one the engine opened (localcommand.go).
		s.commands.add(p.Text)
		ownUndo := undo
		undo = func() { ownUndo(); s.commands.remove(p.Text) }
	}
	// The engine's own messages (NewTurn) are never glued to a draft of the
	// user's (guarded, typePrompt).
	_, err := s.dialogs.send(ctx, p.Text, p.NewTurn, func(opened bool, err error) {
		// It waited, and could not be typed once nothing held it, or a
		// cancel withdrew it: the engine hears it, as it would have from SendPrompt.
		undo()
		s.Queue.Push(provider.Event{Kind: provider.EvPromptFailed, Time: time.Now(), Text: p.Text, MessageID: p.MessageID,
			Message: err.Error(), TurnOpened: opened, Stopped: errors.Is(err, tuihooks.ErrStoppedByCancel)})
	})
	if err != nil {
		undo()
	}
	return err
}

// ownPrompt pairs a prompt of the engine's own (a digest, a delegation,
// with the id the engine gave it) before it is typed: its transcript line
// may be read (History) before its UserPromptSubmit, and both must name it
// as the live chat does. undo withdraws it when the typing fails.
func (s *session) ownPrompt(p provider.Prompt) (undo func()) {
	kind, body, _ := injectedPrompt(p.Text)
	if kind == injectedNone || p.MessageID == "" {
		return func() {}
	}
	s.prompts().submitted(s.Config.SessionID, body, p.MessageID)
	return func() { s.prompts().withdraw(s.Config.SessionID, body, p.MessageID) }
}

// reloadSkillsCommand makes the CLI load its plugin folders' skills again.
const reloadSkillsCommand = "/reload-skills"

// ReloadKnowledge implements provider.KnowledgeReloader: /reload-skills,
// typed as a prompt is, so the CLI picks up the procedures changed since it
// started. A local command never reaches the model. While the CLI shows a
// dialog of its own or asks the user something it waits, as a prompt does.
func (s *session) ReloadKnowledge(ctx context.Context) error {
	_, err := s.dialogs.send(ctx, reloadSkillsCommand, false, nil)
	return err
}

// typePrompt types a prompt and submits it (tuihooks.Keyboard.TypeText):
// the CLI starts a turn on it. Its line breaks are typed as Ctrl+J, the
// CLI's «new line» key, which does not submit it (tuihooks.TypedKeys).
// Typing cut off once a piece was written may leave part of the prompt in
// the input box: the box is then dirty, and the next prompt empties it
// first. guarded is a message the engine sends on its own, never submitted
// glued to the user's draft. opened tells whether the prompt could have
// opened one: a slash command
// (/reload-skills, /clear) may start none, and one that does says so with
// its hook. The session's state machine decides what a prompt not typed
// ends.
func (s *session) typePrompt(ctx context.Context, text string, guarded bool) (opened bool, err error) {
	opened = !strings.HasPrefix(strings.TrimSpace(text), "/")
	s.drop.typing(text)
	if err := s.kb.TypeText(ctx, text, guarded); err != nil {
		return opened, err
	}
	s.drop.took(text, "", "", false)
	return opened, nil
}

// CancelTurn interrupts the agent's turn, once the core's Cancel stopped a
// prompt being typed or found none (stopped; tuihooks.Extension).
//
// A prompt still being typed, or waiting behind a dialog of the CLI's
// or something it asks, is stopped before its Enter instead: nothing reached the agent, what was
// typed of it is erased, and Cancel reports provider.ErrPromptStopped with
// no Escape typed (the prompt's SendPrompt reports provider.ErrNoTurn). On
// an idle CLI a lone Escape only clears a draft, or joins what is typed
// next; the engine, which knows whether the agent runs a turn, calls
// Cancel again when it does.
//
// Otherwise it reads the transcript up to date and types Escape. The CLI
// then sends its Interrupt hook (interrupt.go), or a Stop comes when the
// turn ended first. A turn the model answered nothing in
// the CLI drops, putting its prompt back in its input box: the session
// watches the box for it (dropwatch.go), and the next prompt checks the
// box first (keyboard.dirty).
func (s *session) CancelTurn(ctx context.Context, stopped bool) error {
	if s.dialogs.drop(tuihooks.ErrStoppedByCancel) > 0 {
		stopped = true
	}
	if stopped {
		return errCancelStoppedPrompt
	}
	s.flushTranscript()
	// Armed before the Escape, so the output it causes is never missed.
	s.watchDropped()
	if err := s.kb.cancel(ctx); err != nil {
		s.drop.disarm()
		return err
	}
	return nil
}
