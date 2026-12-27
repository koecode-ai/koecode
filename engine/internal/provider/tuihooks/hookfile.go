// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/selfcmd"
)

// HookSpec is one row of an agent's event table: a hook it is given, and
// the first version of its CLI that knows it; zero Since is every version
// the profile runs. Which of them the translation maps is the
// Translator's (by name), and the rest go to the agent's own translation
// (Translation.OwnHooks) or are only logged.
type HookSpec struct {
	Name  string
	Since agentkit.Version
}

// HooksFor are the names of the hooks of events a CLI of version v gets:
// those it knows.
func HooksFor(events []HookSpec, v agentkit.Version) []string {
	out := make([]string, 0, len(events))
	for _, h := range events {
		if !h.Since.Known() || v.AtLeast(h.Since) {
			out = append(out, h.Name)
		}
	}
	return out
}

// HookInstall is how an agent's hooks reach it: a file of the session's,
// in the schema of hook settings the agents share, which the agent's CLI
// is told of by an option (Option) or otherwise, as its Launch says. What
// the file holds beyond its hooks is the agent's.
type HookInstall struct {
	// Option is the CLI option that names the file; "" when the agent is
	// told of it otherwise.
	Option string
	// Dir is the folder of the sessions' files under the engine's state
	// directory.
	Dir string
	// File, when set, gives each session a folder of its own in Dir, named
	// by its id, whose file this is: the session's other files for the
	// agent go beside it (Folder), and Remove takes the whole folder. ""
	// keeps one file per session in Dir, named by its id.
	File string
	// Timeout is every hook's timeout, in seconds.
	Timeout int
	// CommandOnly are the events the CLI refuses HTTP hooks for: they POST
	// from a command hook, `koecode hook` (selfcmd.HookCommand).
	CommandOnly []string
	// Matchers are the matcher of an event's hooks, for the events given
	// one.
	Matchers map[string]string
}

// HookHandler is one hook of an event in the settings: an HTTP POST to
// URL, or a command line.
type HookHandler struct {
	Type    string `json:"type"`
	URL     string `json:"url,omitempty"`
	Command string `json:"command,omitempty"`
	Timeout int    `json:"timeout"`
}

// HookMatcher is the hooks of an event, for the tools or types its
// matcher names (none: all).
type HookMatcher struct {
	Matcher string        `json:"matcher,omitempty"`
	Hooks   []HookHandler `json:"hooks"`
}

// Hooks is the settings' hooks for a session whose hooks POST to url, for
// a CLI of version v (HooksFor): an HTTP hook per event, a command hook for
// the events in CommandOnly, each with its matcher.
func (h HookInstall) Hooks(url string, events []HookSpec, v agentkit.Version) (map[string][]HookMatcher, error) {
	names := HooksFor(events, v)
	var hookCmd string
	if slices.ContainsFunc(names, func(n string) bool { return slices.Contains(h.CommandOnly, n) }) {
		var err error
		if hookCmd, err = selfcmd.HookCommand(url); err != nil {
			return nil, fmt.Errorf("tuihooks: the command hook: %w", err)
		}
	}
	hooks := make(map[string][]HookMatcher, len(names))
	for _, name := range names {
		m := HookMatcher{Matcher: h.Matchers[name]}
		if slices.Contains(h.CommandOnly, name) {
			m.Hooks = []HookHandler{{Type: "command", Command: hookCmd, Timeout: h.Timeout}}
		} else {
			m.Hooks = []HookHandler{{Type: "http", URL: url, Timeout: h.Timeout}}
		}
		hooks[name] = []HookMatcher{m}
	}
	return hooks, nil
}

// Path is the file of session sessionID under the state directory.
func (h HookInstall) Path(stateDir, sessionID string) string {
	if h.File != "" {
		return filepath.Join(h.Folder(stateDir, sessionID), h.File)
	}
	return filepath.Join(stateDir, h.Dir, sessionID+".json")
}

// Folder is the folder of session sessionID's files, when the install
// gives each session one (File); else the folder of every session's file.
func (h HookInstall) Folder(stateDir, sessionID string) string {
	if h.File != "" {
		return filepath.Join(stateDir, h.Dir, sessionID)
	}
	return filepath.Join(stateDir, h.Dir)
}

// Write writes the session's file (0600, its folders 0700) and returns
// its path.
func (h HookInstall) Write(stateDir, sessionID string, data []byte) (string, error) {
	if sessionID == "" || sessionID != filepath.Base(sessionID) || sessionID[0] == '.' {
		return "", fmt.Errorf("tuihooks: invalid session id %q", sessionID)
	}
	path := h.Path(stateDir, sessionID)
	if h.File != "" {
		if err := platform.EnsureDir(filepath.Join(stateDir, h.Dir)); err != nil {
			return "", err
		}
	}
	if err := platform.EnsureDir(filepath.Dir(path)); err != nil {
		return "", err
	}
	if err := platform.WriteFileAtomic(path, data); err != nil {
		return "", err
	}
	return path, nil
}

// Remove deletes the session's file, if any, and with File its whole
// folder.
func (h HookInstall) Remove(stateDir, sessionID string) error {
	if h.File != "" {
		if sessionID == "" || sessionID != filepath.Base(sessionID) || sessionID[0] == '.' {
			return fmt.Errorf("tuihooks: invalid session id %q", sessionID)
		}
		return os.RemoveAll(h.Folder(stateDir, sessionID))
	}
	err := os.Remove(h.Path(stateDir, sessionID))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
