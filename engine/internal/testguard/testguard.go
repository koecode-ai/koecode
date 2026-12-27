// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package testguard keeps the engine's tests away from the developer's
// real agents (docs/agent-tests.md, «The guard»): in a test binary, a
// lookup does not find a real agent CLI (Hidden), as on a machine without
// it, and the engine panics when it would start one (Program) or write in
// an agent's folder of the account's real home (Write). The tests run the
// fakes of internal/testutil; the real CLIs run only in the tests that ask
// for them on purpose, by build tag or switch (realOptIn).
//
// It is the single place of that policy: the places that look up, start
// or write only ask it. Outside a test binary (the engine itself) every
// check returns at once. It imports only the standard library, so the
// lowest packages (platform, term) may ask it.
package testguard

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// Agents are the agent CLIs a test must not run: the executables of the
// built-in providers and the commands of the ACP catalogue (a test of
// internal/provider/builtin keeps them in step).
var Agents = []string{"claude", "codex", "opencode", "gemini", "agy", "copilot", "grok", "qwen",
	"goose", "kimi", "vibe-acp", "cline", "kiro-cli", "junie", "auggie"}

// HomeEntries are the agents' files and folders of the home, relative to
// it, that a test must not write in.
var HomeEntries = []string{
	".claude", ".claude.json",
	".codex",
	".config/opencode", ".local/share/opencode", ".local/state/opencode", ".opencode",
	".gemini", ".antigravity",
	".grok",
	".copilot", ".config/github-copilot",
	".qwen",
	".config/goose", ".local/share/goose", ".local/state/goose",
	".kimi", ".kimi-code",
	".vibe",
	".cline",
	".kiro",
	".junie",
	".augment",
}

// RealTags are the build tags of the tests that run the real agents
// (realtags_on.go): built with one, a test binary is not guarded.
var RealTags = []string{"claude_real", "claude_record", "codex_real", "codex_record", "opencode_real", "opencode_record", "acp_real", "acp_record", "qwen_real", "qwen_record", "copilot_record"}

// The switches of the real Claude Code tests, which no build tag turns on:
// EnvRealClaude=1 runs them, and EnvRecordClaude, a folder, runs the
// recorder of its cancels (internal/testutil/realtests says which tests
// each one runs).
const (
	EnvRealClaude   = "KOECODE_REAL_CLAUDE"
	EnvRecordClaude = "KOECODE_RECORD_CLAUDE"
)

// fake: this program is a fake agent (Fake), guarded whatever its build.
var fake atomic.Bool

// Fake turns the guard on in a fake agent, a program the tests run in
// place of a real one: its writes in the real home fail (Write) even
// though it is not a test binary. Call it first in its main.
func Fake() { fake.Store(true) }

// On reports whether the guard is on: in a fake agent, and in a test
// binary that did not ask for the real agents.
func On() bool {
	if fake.Load() {
		return true
	}
	return testing.Testing() && !realOptIn()
}

// realOptIn: this test binary runs the real agents on purpose, by a real
// agent's build tag (realTags) or the switches of the real Claude Code
// tests and their recorder.
func realOptIn() bool {
	if realTags {
		return true
	}
	return os.Getenv(EnvRealClaude) == "1" || os.Getenv(EnvRecordClaude) != ""
}

// Hidden reports whether the guard is on and path, what a lookup found,
// is a real agent CLI (realAgent): the lookup then finds nothing, so a
// test sees the machine as one without the agent, on the developer's
// computer as in CI.
func Hidden(path string) bool {
	return path != "" && On() && realAgent(path) != ""
}

// Program panics when the guard is on and path, a program about to be
// started, is a real agent CLI (realAgent).
func Program(path string) {
	if path == "" || !On() {
		return
	}
	if name := realAgent(path); name != "" {
		panic(fmt.Sprintf("testguard: a test reached the real %s CLI (%s). "+
			"Unit tests run the fakes of internal/testutil (pass the fake's path, or use providertest); "+
			"the real agents run only under their build tags (claude_record, codex_real, opencode_real, acp_real, …) "+
			"or %s=1. See docs/agent-tests.md.", name, path, EnvRealClaude))
	}
}

// Write panics when the guard is on and path, a file about to be written,
// is in one of HomeEntries of the account's real home. A test with a home
// of its own (a temporary HOME) is not affected: the real home is the
// user database's, not $HOME.
func Write(path string) {
	if path == "" || !On() {
		return
	}
	if entry := homeEntry(path); entry != "" {
		panic(fmt.Sprintf("testguard: a test wrote in %s of the real home (%s). "+
			"Give the code under test a temporary home (t.TempDir) instead. See docs/agent-tests.md.", entry, path))
	}
}

// realAgent is the name of Agents path names when it is a real agent
// CLI: bare, or outside the system's temporary folder, where the tests put
// their fakes (testbin, t.TempDir). "" otherwise.
func realAgent(path string) string {
	if name := agentName(path); name != "" && !isTemp(path) {
		return name
	}
	return ""
}

// agentName is the name of Agents path names (without its extension),
// "" when none.
func agentName(path string) string {
	base := filepath.Base(path)
	if runtime.GOOS == "windows" {
		base = strings.ToLower(base)
		for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
			base = strings.TrimSuffix(base, ext)
		}
	}
	if slices.Contains(Agents, base) {
		return base
	}
	return ""
}

// isTemp reports whether path is absolute and under the system's
// temporary folder as the program started (startTemp), symbolic links
// resolved on both sides.
func isTemp(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	p := resolved(path)
	for _, root := range tempRoots() {
		if within(root, p) {
			return true
		}
	}
	return false
}

// startTemp is the system's temporary folder when the program started:
// the fakes are built there, and a test that points TMPDIR at a folder of
// its own later still runs them.
var startTemp = os.TempDir()

var tempRoots = sync.OnceValue(func() []string {
	t := filepath.Clean(startTemp)
	return uniq(t, resolved(t))
})

// homeEntry is the entry of HomeEntries path is in (the entry itself or
// below it), in the real home; "" when none.
func homeEntry(path string) string {
	if !filepath.IsAbs(path) {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
	}
	p := resolved(path)
	for _, home := range realHomes() {
		for _, e := range HomeEntries {
			if within(filepath.Join(home, filepath.FromSlash(e)), p) {
				return "~/" + e
			}
		}
	}
	return ""
}

// realHomes is the account's home from the user database (both spellings
// when it is behind a symbolic link), else $HOME as the program started
// (realHome).
var realHomes = sync.OnceValue(func() []string {
	db := ""
	if u, err := user.Current(); err == nil {
		db = u.HomeDir
	}
	home := realHome(db, os.UserHomeDir, fake.Load())
	if home == "" {
		return nil
	}
	return uniq(home, resolved(home))
})

// realHome is the real home: db, the user database's, else $HOME (env)
// but in a fake agent. A test starts its fakes with a temporary $HOME, so
// a fake's $HOME is no real home: where the account is missing from the
// user database (a container run with a uid of no user) the guard of a
// fake knows no home rather than take the test's for it. "" when none.
func realHome(db string, env func() (string, error), isFake bool) string {
	home := db
	if home == "" && !isFake {
		home, _ = env()
	}
	if home == "" || !filepath.IsAbs(home) {
		return ""
	}
	return filepath.Clean(home)
}

// resolved is path with the symbolic links of its nearest existing parent
// resolved, the rest after it.
func resolved(path string) string {
	path = filepath.Clean(path)
	rest := ""
	for p := path; ; p = filepath.Dir(p) {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(p) == p {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
	}
}

// within reports whether path is root or below it (both clean, absolute).
func within(root, path string) bool {
	if runtime.GOOS == "windows" {
		root, path = strings.ToLower(root), strings.ToLower(path)
	}
	if path == root {
		return true
	}
	return strings.HasPrefix(path, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator))
}

func uniq(a, b string) []string {
	if a == b {
		return []string{a}
	}
	return []string{a, b}
}
