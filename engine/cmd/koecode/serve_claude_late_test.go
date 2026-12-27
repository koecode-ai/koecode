// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Claude Code on an engine that started without a CLI it runs: what the
// engine knows of it is not what it found when it started.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/builtin"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testbin"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// claudeInstall is the `claude` of an engine that runs the built-in
// agents: the path the engine looks it up at, where the test puts no CLI,
// one the engine does not run, or fakeclaude.
type claudeInstall struct {
	exe  string
	fake *fakeprovider.Fake
}

func newClaudeInstall(t *testing.T) claudeInstall {
	t.Helper()
	return claudeInstall{exe: filepath.Join(t.TempDir(), testbin.ExeName("claude")), fake: fakeprovider.New(t, script.Script{})}
}

// hooks makes the engine run the built-in agents themselves: Claude Code
// at c.exe, and no CLI of OpenCode or Codex.
func (c claudeInstall) hooks(t *testing.T, path agentPath) func(*serveHooks) {
	missing := t.TempDir()
	return func(h *serveHooks) {
		path.hooks(h)
		acp := h.agents
		h.providers = nil
		h.reopenGap = 10 * time.Millisecond
		h.agents = func(o *builtin.Options) {
			acp(o)
			o.ClaudeCode = c.fake.Options()
			o.ClaudeCode.Executable = c.exe
			o.OpenCode.Executable = filepath.Join(missing, "opencode")
			o.Codex.Executable = filepath.Join(missing, "codex")
		}
	}
}

// remove leaves no CLI.
func (c claudeInstall) remove(t *testing.T) {
	t.Helper()
	if err := os.Remove(c.exe); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// answers installs a `claude` that prints version for --version and runs
// nothing else.
func (c claudeInstall) answers(t *testing.T, version string) {
	t.Helper()
	c.install(t, fakecli.Spec{Stdout: version + "\n"})
}

// install puts at c.exe a CLI that does s, a program of its own bytes (the
// engine knows a CLI it has read by its file).
func (c claudeInstall) install(t *testing.T, s fakecli.Spec) {
	t.Helper()
	c.remove(t)
	if err := os.WriteFile(c.exe, fakecli.Binary(t, s), 0o755); err != nil {
		t.Fatal(err)
	}
}

// runs installs fakeclaude, a CLI the engine runs.
func (c claudeInstall) runs(t *testing.T) {
	t.Helper()
	c.install(t, fakecli.Spec{Exec: []string{script.Build(t)}})
}

// unread installs fakeclaude behind a `claude` that prints no version
// while the file it returns is there: the same install answers its version
// once the file is gone.
func (c claudeInstall) unread(t *testing.T) string {
	t.Helper()
	flag := c.exe + ".unread"
	if err := os.WriteFile(flag, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c.install(t, fakecli.Spec{
		Cases: []fakecli.Case{{Prefix: []string{"--version"}, Exists: flag, Spec: fakecli.Spec{Stdout: "claude, some build\n"}}},
		Exec:  []string{script.Build(t)},
	})
	return flag
}

// launched reports whether fakeclaude was started with the conversation
// agentID (--resume with its transcript, --session-id without one).
func (c claudeInstall) launched(agentID string) bool {
	b, _ := os.ReadFile(c.fake.Log)
	return agentID != "" && (strings.Contains(string(b), "start --resume "+agentID) || strings.Contains(string(b), "start --session-id "+agentID))
}

// An engine that starts without a Claude Code it runs (no CLI, one older
// than the minimum, or one whose version it cannot read) offers no Claude
// Code and starts no session of it, with the catalogue's text, and loses
// none of its saved sessions. Once the CLI is one it runs, without a
// restart: the catalogue offers it, a new session starts, and the saved
// ones continue their conversations, the one that was open at the stop
// and the one that was closed.
func TestServeClaudeCodeInstalledAfterStart(t *testing.T) {
	n := claudecode.MinVersion.Numbers()
	old := agentkit.NewVersion(n[0], n[1], n[2]-1)
	installs := func(t *testing.T, c claudeInstall) { c.runs(t) }
	for _, tc := range []struct {
		name string
		// atStart leaves the CLI the second engine starts with, and gives
		// what makes it one the engine runs.
		atStart func(*testing.T, claudeInstall) (mend func(*testing.T, claudeInstall))
		code    string
	}{
		{name: "no CLI", code: texts.CodeAgentNotFound, atStart: func(t *testing.T, c claudeInstall) func(*testing.T, claudeInstall) {
			c.remove(t)
			return installs
		}},
		{name: "too old", code: texts.CodeAgentVersionTooOld, atStart: func(t *testing.T, c claudeInstall) func(*testing.T, claudeInstall) {
			c.answers(t, old.String()+" (Claude Code)")
			return installs
		}},
		// The same install, which later answers its version: the file
		// does not change.
		{name: "version not read", code: texts.CodeAgentVersionUnknown, atStart: func(t *testing.T, c claudeInstall) func(*testing.T, claudeInstall) {
			flag := c.unread(t)
			return func(t *testing.T, _ claudeInstall) {
				if err := os.Remove(flag); err != nil {
					t.Fatal(err)
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := newAgentPath(t)
			cli := newClaudeInstall(t)
			data, cwd := t.TempDir(), t.TempDir()
			hooks := cli.hooks(t, path)

			// An engine with the CLI saves two sessions: one open when it
			// stops, one the user closed.
			cli.runs(t)
			r := startServeAt(t, data, cwd, script.Script{}, hooks)
			startAllOnLaunch(t, r)
			c := r.dialKoeWire(t)
			// The open one is the project's main session, made and started with it.
			made := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{
				Name: "Proyecto", RootDirectory: cwd, MainSession: &koewire.ProjectMainSession{Name: ptrTo("abierta"), Start: ptrTo(true)},
			}))
			proj, open := made.Project, made.Session.ID
			closed := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptrTo("cerrada")}).ID
			for _, id := range []string{open, closed} {
				waitState(t, r, id, "ready")
			}
			if res := c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: closed}); res.Error != nil {
				t.Fatal(res.Error)
			}
			conversation := map[string]string{}
			for _, rec := range r.engine.mgr.Store().Sessions() {
				conversation[rec.ID()] = rec.AgentSessionID
			}
			c.Close()
			r.stopServe(t)

			// The engine starts again without a CLI it runs.
			mend := tc.atStart(t, cli)
			if err := os.Truncate(cli.fake.Log, 0); err != nil {
				t.Fatal(err)
			}
			r = startServeAt(t, data, cwd, script.Script{}, hooks)
			c = r.dialKoeWire(t)
			// The start tries the session that was open, which does not
			// start: it is no longer open once that try is over.
			testutil.Eventually(t, "the start tried the open session", 20*time.Second, func() bool {
				rec, _ := r.engine.mgr.Store().Session(open)
				return !rec.Open
			})
			list, _ := listAgents(t, c)
			claude := agentOf(t, list, "claude_code")
			if claude.Installed != (tc.code != texts.CodeAgentNotFound) || claude.Unavailable == nil || claude.Unavailable.Code != tc.code {
				t.Fatalf("Claude Code at the start: %+v, want %s", claude, tc.code)
			}
			named := "claude_code"
			for what, params := range map[string]*koewire.SessionCreateParams{
				"no agent":    {ProjectID: proj.ID},
				"Claude Code": {ProjectID: proj.ID, Agent: &named},
			} {
				res := c.Call(koewire.MethodSessionCreate, params)
				wantRPCError(t, "create, "+what, res, koewire.RPCErrorCodeUnavailable, tc.code)
				if res.Error.Detail.Text != claude.Unavailable.Text {
					t.Errorf("create, %s: %q, want the catalogue's %q", what, res.Error.Detail.Text, claude.Unavailable.Text)
				}
			}
			// A saved session does not start, and says why as the
			// catalogue does.
			for _, id := range []string{open, closed} {
				res := c.Call(koewire.MethodSessionStart, &koewire.SessionStartParams{SessionID: id})
				if res.Error == nil || res.Error.Detail == nil || res.Error.Detail.Text != claude.Unavailable.Text {
					t.Errorf("start of a saved session: %+v, want the catalogue's %q", res.Error, claude.Unavailable.Text)
				}
			}
			// Both are still there, with their conversations.
			saved := r.engine.mgr.Store().Sessions()
			if len(saved) != 2 {
				t.Fatalf("%d sessions saved, want the 2 of before", len(saved))
			}
			for _, rec := range saved {
				if rec.AgentSessionID == "" || rec.AgentSessionID != conversation[rec.ID()] {
					t.Errorf("session %s: conversation %q, was %q", rec.Session.Name, rec.AgentSessionID, conversation[rec.ID()])
				}
			}
			if b, _ := os.ReadFile(cli.fake.Log); len(b) != 0 {
				t.Fatalf("an agent was started without a CLI the engine runs:\n%s", b)
			}

			// The CLI is now one the engine runs: nothing restarts.
			mend(t, cli)
			res, before := c.CallKeep(koewire.MethodSessionStart, &koewire.SessionStartParams{SessionID: closed})
			if res.Error != nil {
				t.Errorf("start of the closed session with the CLI: %+v", res.Error)
			} else {
				waitState(t, r, closed, "ready")
				// The clients are told Claude Code can be chosen again.
				changedWith(t, c, before, "claude_code", func(a koewire.CatalogAgent) bool { return a.Installed && a.Unavailable == nil })
			}
			list, _ = listAgents(t, c)
			if claude := agentOf(t, list, "claude_code"); !claude.Installed || claude.Unavailable != nil {
				t.Errorf("Claude Code with the CLI: %+v, want it installed", claude)
			}
			if res := c.Call(koewire.MethodSessionStart, &koewire.SessionStartParams{SessionID: open}); res.Error != nil {
				t.Errorf("start of the session open at the stop, with the CLI: %+v", res.Error)
			} else {
				waitState(t, r, open, "ready")
			}
			for _, id := range []string{open, closed} {
				if !cli.launched(conversation[id]) {
					t.Errorf("session %s did not continue its conversation %s", id, conversation[id])
				}
			}
			for what, params := range map[string]*koewire.SessionCreateParams{
				"no agent":    {ProjectID: proj.ID, Name: ptrTo("nueva")},
				"Claude Code": {ProjectID: proj.ID, Name: ptrTo("nueva de Claude Code"), Agent: &named},
			} {
				res := c.Call(koewire.MethodSessionCreate, params)
				if res.Error != nil {
					t.Errorf("create with the CLI, %s: %+v", what, res.Error)
					continue
				}
				s := rpctest.Decode[koewire.SessionCreateResult](t, res).Session
				if s.Provider == nil || *s.Provider != koewire.AgentProviderClaudeCode {
					t.Errorf("create with the CLI, %s: provider %v", what, s.Provider)
				}
				waitState(t, r, s.ID, "ready")
			}
		})
	}
}
