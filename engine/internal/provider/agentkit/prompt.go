// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"errors"
	"strings"
	"unicode"

	"koecode.ai/engine/internal/provider"
)

// CompactCommand is /compact, whatever follows it (dropped: the agents take
// no instructions for it). It and provider.ClearCommand are the slash
// commands an agent with a server of its own has no prompt for: the
// provider does them through its API.
const CompactCommand = "/compact"

// Slash is the command text is, "" for a prompt: /clear only alone (text
// after it is a prompt), /compact with anything after it, and any other
// text with the form of a slash command (CommandName) is that command
// ("/foo"), which the provider runs, sends or refuses
// (provider.CommandUnsupportedError).
func Slash(text string) string {
	text = strings.TrimSpace(text)
	cmd := CommandName(text)
	switch cmd {
	case "":
		return ""
	case provider.ClearCommand:
		if text != provider.ClearCommand {
			return ""
		}
	}
	return cmd
}

// CommandName is the command of a text with the form of a slash command:
// "/" and a name, without another "/", as its first word ("/review x" is
// "/review"); "" for any other text ("/src/app does not build", "/",
// "a /b").
func CommandName(text string) string {
	text = strings.TrimSpace(text)
	word := text
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		word = text[:i]
	}
	name, ok := strings.CutPrefix(word, "/")
	if !ok || name == "" {
		return ""
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_:.", r) {
			return ""
		}
	}
	return word
}

// CommandArgs is what follows the command in text, trimmed.
func CommandArgs(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		return strings.TrimSpace(text[i:])
	}
	return ""
}

// ErrEmptyPrompt is a prompt with nothing to send.
var ErrEmptyPrompt = errors.New("provider: empty prompt")

// Empty tells whether text has nothing to send.
func Empty(text string) bool { return strings.TrimSpace(text) == "" }

// ClientID is the client's message id of a prompt: the engine's
// provenance's, else the prompt's own.
func ClientID(pc provider.PromptContext, p provider.Prompt) string {
	if pc.MessageID != "" {
		return pc.MessageID
	}
	return p.MessageID
}

// TypedPromptID is the client's message id of a prompt the engine did not
// send (typed in the agent's own terminal), whose item is itemID: the
// engine's provenance's when it knows the text, else itemID, as the
// agent's history names it, so the live chat shows the prompt.
func TypedPromptID(h provider.Host, sessionID, text, itemID string) string {
	if id := h.PromptSubmitted(sessionID, text).MessageID; id != "" {
		return id
	}
	return itemID
}

// CheckConfig checks what every session of a provider with a server of its
// own needs: a session id, a state folder and a spawner for the server.
func CheckConfig(cfg provider.SessionConfig, name string) error {
	if cfg.StateDir == "" || cfg.SessionID == "" {
		return errors.New(name + ": session id and state directory are required")
	}
	if cfg.Spawner == nil {
		return errors.New(name + ": the session needs a spawner for its server")
	}
	return nil
}
