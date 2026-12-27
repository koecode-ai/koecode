// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package fakeprovider wires fakeclaude into the Claude Code provider for
// in-process tests: the binary built once, a script written, quick typing,
// and the fake's log shown when the test fails.
package fakeprovider

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/enginetest"
)

// Fake is fakeclaude set up to play a script.
type Fake struct {
	// Home is the agent's home directory; Script the script's path; Log the
	// file where fakeclaude logs what it did; Dir a scratch directory that
	// holds both.
	Home, Script, Log, Dir string
	opts                   claudecode.Options
}

// New builds fakeclaude (once per test binary) and writes sc for it.
func New(t testing.TB, sc script.Script) *Fake {
	t.Helper()
	fake := script.Build(t)
	f := &Fake{Home: t.TempDir(), Dir: t.TempDir()}
	f.Script = filepath.Join(f.Dir, "script.json")
	f.Log = filepath.Join(f.Dir, "fake.log")
	if err := sc.Write(f.Script); err != nil {
		t.Fatal(err)
	}
	typing := claudecode.DefaultTyping
	typing.SubmitDelay, typing.ConfirmDelay = 20*time.Millisecond, 20*time.Millisecond
	f.opts = claudecode.Options{
		Executable: fake,
		Shell:      "/bin/sh",
		Home:       f.Home,
		// The home of every system (USERPROFILE on Windows), so the fake
		// writes its ~/.claude there.
		Env:        append(enginetest.HomeEnv(f.Home), script.EnvScript+"="+f.Script, script.EnvLog+"="+f.Log),
		Typing:     typing,
		DialogPoll: 50 * time.Millisecond,
	}
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := os.ReadFile(f.Log)
			t.Logf("fakeclaude log:\n%s", b)
		}
	})
	return f
}

// SetTyping changes how the provider types prompts, for a test that
// needs a prompt held between its pieces; set it before Provider.
func (f *Fake) SetTyping(adjust func(*claudecode.Typing)) { adjust(&f.opts.Typing) }

// Options are the options of a Claude Code provider that runs the fake,
// for an engine that composes its own agents.
func (f *Fake) Options() claudecode.Options { return f.opts }

// Provider is a new Claude Code provider that runs the fake.
func (f *Fake) Provider() provider.Provider { return claudecode.New(f.opts) }

// Providers is the fake's provider alone, as an engine's provider list.
func (f *Fake) Providers() []provider.Provider { return []provider.Provider{f.Provider()} }
