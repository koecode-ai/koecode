// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
)

// Slash commands that open no turn. The CLI runs its local commands
// (/usage, /context, /model, /config…) without the model and fires no hook
// for them: no UserPromptSubmit, no Stop. Some print at once (/context);
// others open a panel in the terminal (/usage, /model with no argument)
// that takes every key until the user closes it with Escape. Their only
// trace is two "system" lines of subtype "local_command" in the transcript,
// written once the command is over (a panel's when it closed): its name
// (`<command-name>/usage</command-name>…`), then its output
// (`<local-command-stdout>Settings dialog dismissed</…>`), which carries
// the command run as a field (`commandRun: {command: "usage"}`). A command
// it does not know gets an "informational" line, «Unknown command: /x»,
// and no hook either (testdata/localcommand, Claude Code 2.1.331).
//
// A slash command the engine types for a prompt (SendPrompt) opens a turn
// in the session, which only the agent may end. So the session keeps the
// commands it typed (commandWatch) and, when the CLI's record of one comes,
// reports the prompt taken and its turn finished. A command the CLI starts
// a turn for (a skill, a custom command: its UserPromptSubmit names it),
// /compact and a conversation that ends (/clear, /resume) leave the watch
// instead. A /compact the engine typed is reported taken at its manual
// PreCompact, and its turn finished at its manual PostCompact, which sends
// no Stop. A cancel's Escape closes an open panel, and the
// record that follows ends the turn waiting in cancelling.
//
// The «Unknown command: » text is the CLI's, matched exactly as its
// interruption records are (transcript.go): a fragile dependency. If it
// changes, an unknown command keeps its turn open until a cancel.

// unknownCommandPrefix opens the CLI's record of a command it does not know.
const unknownCommandPrefix = "Unknown command: "

// localCommandRecord is the command a "system" line records as done: a
// local command's output line (commandRun) or the line of a command the
// CLI did not know; false for any other line, a command's name line
// included (its output line follows).
func (l *transcriptLine) localCommandRecord() (string, bool) {
	if l.Type != "system" {
		return "", false
	}
	switch l.Subtype {
	case "local_command":
		if l.CommandRun != nil && l.CommandRun.Command != "" {
			return "/" + l.CommandRun.Command, true
		}
	case "informational":
		var text string
		if json.Unmarshal(l.Content, &text) != nil {
			return "", false
		}
		if name, ok := strings.CutPrefix(strings.TrimSpace(text), unknownCommandPrefix); ok && strings.HasPrefix(name, "/") {
			return name, true
		}
	}
	return "", false
}

// commandWatch keeps the slash commands the engine typed for prompts whose
// fate the CLI has not given yet, in the order typed: the CLI takes one
// input at a time, so its next record is the oldest one's.
type commandWatch struct {
	mu    sync.Mutex
	typed []string
}

// add keeps text, a slash command about to be typed.
func (w *commandWatch) add(text string) {
	w.mu.Lock()
	w.typed = append(w.typed, strings.TrimSpace(text))
	w.mu.Unlock()
}

// remove drops the oldest command equal to text: it was not typed after
// all, or the CLI took it as a prompt (its UserPromptSubmit). It reports
// whether there was one.
func (w *commandWatch) remove(text string) bool {
	text = strings.TrimSpace(text)
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, t := range w.typed {
		if t == text {
			w.typed = append(w.typed[:i:i], w.typed[i+1:]...)
			return true
		}
	}
	return false
}

// done takes the oldest command: the CLI's record of a command came. False
// when the engine typed none (one typed in the terminal by the user).
func (w *commandWatch) done() (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.typed) == 0 {
		return "", false
	}
	text := w.typed[0]
	w.typed = w.typed[1:]
	return text, true
}

// reset forgets every command: the conversation ended (/clear, /resume),
// and the records of a new one are not theirs.
func (w *commandWatch) reset() {
	w.mu.Lock()
	w.typed = nil
	w.mu.Unlock()
}

// localCommandDone reports what became of the oldest slash command the
// engine typed, now that the CLI recorded a command done with no turn (by
// the name the CLI gives it, which for an alias is not the one typed): the prompt
// was taken (its provenance consumed, as by a hook) and its turn ended. A
// record of a command the user typed in the terminal changes nothing: it
// opened no turn of the engine's.
func (s *session) localCommandDone() {
	text, ok := s.commands.done()
	if !ok {
		return
	}
	// No prompt waits to be put back in the box: the command is over.
	s.drop.disarm()
	s.promptTaken(text)
	s.endCommandTurn()
}

// promptTaken reports text, a slash command the engine typed, taken by the
// CLI, with the provenance the engine recorded it with: no
// UserPromptSubmit says so.
func (s *session) promptTaken(text string) {
	var pc provider.PromptContext
	if s.Host != nil {
		pc = s.Host.PromptSubmitted(s.Config.SessionID, text)
	}
	s.Queue.Push(provider.Event{Kind: provider.EvPromptSubmitted, Time: time.Now(), AgentSessionID: s.AgentSessionID(), Text: text, MessageID: pc.MessageID})
}

// endCommandTurn ends the turn a slash command the engine typed opened: no
// Stop comes for it.
func (s *session) endCommandTurn() {
	s.Queue.Push(provider.Event{Kind: provider.EvProcessingFinished, Time: time.Now(), AgentSessionID: s.AgentSessionID()})
}

// compactEnded is a manual PostCompact's end of the /compact's turn, after
// its own events (the compaction's end), when the engine typed it.
func (s *session) compactEnded() {
	if s.compactTurn.Swap(false) {
		s.endCommandTurn()
	}
}
