// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

// Sources of EvStarted (and EvEnded's reasons for SourceClear and
// SourceResume, the ends of an in-place restart): how the agent's
// conversation began, as Claude Code's SessionStart and SessionEnd name
// them.
const (
	SourceStartup = "startup"
	SourceResume  = "resume"
	SourceClear   = "clear"
	// SourceCompact: the conversation was compacted; it goes on, maybe
	// under a new id.
	SourceCompact = "compact"
)

// ClearCommand is the agent's command that clears its context: a new
// conversation in the same agent (Claude Code's /clear). Every provider
// takes it as a prompt: Claude Code types it, the agents with a server of
// their own do it through their API (agentkit.Slash).
const ClearCommand = "/clear"

// CommandUnsupportedError is a slash command the session's agent does not
// support (SendPrompt): nothing was sent to it and no turn began. The
// session shows a status line that says so and marks the prompt
// discarded.
type CommandUnsupportedError struct {
	// Command is the command as typed ("/foo").
	Command string
}

func (e *CommandUnsupportedError) Error() string {
	return "the agent does not support the command " + e.Command
}

// HistoryItemLimit is how many items a provider's History returns at most
// (the last ones).
const HistoryItemLimit = 500

// StartError is an agent (its CLI or its server) that did not start, or a
// conversation that did not open: Message is its text for the person (a
// ChatError's); Output is the end of what the agent wrote, "" when there is
// none.
type StartError struct {
	Message koewire.Text
	Output  string
	Err     error
}

func (e *StartError) Error() string {
	if e.Output == "" {
		return e.Message.Text
	}
	return e.Message.Text + "\n" + e.Output
}

func (e *StartError) Unwrap() error { return e.Err }

// RelPath is how the engine publishes path, a file an agent names (a diff,
// a tool's location, a changed file), for the session's folder cwd: a path
// inside the folder is relative to it, clean and written with /, on every
// system, as git writes the paths of the same folder's changes, so the
// same file is one path for the clients whatever the engine's system; any
// other path is absolute and clean. A relative path is the agent's, so it
// is read from cwd (AgentPath): "../../x" and "a/../../x" are outside and
// come out absolute. A relative path RelPath publishes never starts with
// ".." nor has a ".." part.
//
// Without an absolute cwd, an absolute path comes out clean and a relative
// one clean when it stays below its folder; one that leaves it (or a path
// that names no file the engine can tell, as C:x on Windows) is "".
func RelPath(cwd, path string) string {
	if path == "" {
		return ""
	}
	if cwd == "" || !filepath.IsAbs(cwd) {
		switch {
		case filepath.IsAbs(path):
			return filepath.Clean(path)
		case filepath.IsLocal(path):
			return filepath.ToSlash(filepath.Clean(path))
		}
		return ""
	}
	abs := AgentPath(cwd, path)
	if abs == "" {
		return ""
	}
	abs = filepath.Clean(abs)
	// Rel's result is clean, so a ".." part can only lead it.
	r, err := filepath.Rel(cwd, abs)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return abs
	}
	return filepath.ToSlash(r)
}

// JSONObject is raw (a tool's input) as an object, nil when it is not one.
func JSONObject(raw []byte) map[string]any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}
