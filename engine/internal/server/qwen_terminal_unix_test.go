// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package server_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/builtin"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	qwscript "koecode.ai/engine/internal/testutil/fakeqwen/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// An ACP agent with a terminal of its own, over KoeWire: a session of the
// included agent qwen, created as any ACP agent's, opens in Qwen Code's
// terminal (fakeqwen, its catalogue choosing it as on macOS) and stays
// provider acp, agent qwen, announcing agent_terminal, pty_terminal,
// hooks, tool_deny and resume; its agent terminal runs in the session's
// agent slot. A Claude Code session of the same engine registers its hook
// route on the same hook server: the engine has one, shared.
func TestACPAgentTerminalOverKoeWire(t *testing.T) {
	bin := qwscript.Build(t)
	dir := t.TempDir()
	shell := filepath.Join(dir, "sh")
	// The login shell reads no profile, so qwen is looked up in the test's
	// PATH, where fakeqwen is.
	if err := os.WriteFile(shell, []byte("#!/bin/sh\nshift\nexec /bin/sh \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", strings.Join([]string{filepath.Dir(bin), "/usr/bin", "/bin"}, string(os.PathListSeparator)))
	claude := fakeprovider.New(t, script.Script{}).Provider()
	eng, err := builtin.New(builtin.Options{
		Catalog: builtin.CatalogOptions{Shell: shell, System: "darwin"},
		ACP: acp.Options{Env: []string{"HOME=" + t.TempDir(), qwscript.EnvRecording + "=text", qwscript.EnvInputPoll + "=20ms",
			qwscript.EnvLog + "=" + filepath.Join(t.TempDir(), "fake.log"),
			"QWEN_CODE_SYSTEM_DEFAULTS_PATH=" + filepath.Join(t.TempDir(), "none.json")}},
	}, func() []provider.Provider { return []provider.Provider{claude} })
	if err != nil {
		t.Fatal(err)
	}
	var stateDir string
	f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.Providers = eng.Providers
		cfg.Agents = eng.Catalog
		stateDir = cfg.StateDir
	})
	c, _ := f.koewireWelcome(t)
	proj := koewireCreateProject(t, c, f.cwd)
	kind, agent := koewire.AgentProviderAcp, "qwen"
	created, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &kind, Agent: &agent}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Session.ID
	running := func(id string) func() bool {
		return func() bool {
			s, ok := f.m.Session(id)
			return ok && s.Status == koewire.SessionStatusRunning && s.AgentSessionID != nil
		}
	}
	testutil.Eventually(t, "the Qwen Code session running", 15*time.Second, running(id))
	s, _ := f.m.Session(id)
	if s.Provider == nil || *s.Provider != kind || s.Agent == nil || *s.Agent != agent {
		t.Fatalf("session's provider %v, agent %v; want acp, qwen", s.Provider, s.Agent)
	}
	for _, want := range []koewire.ProviderCapability{koewire.ProviderCapabilityAgentTerminal, koewire.ProviderCapabilityPTYTerminal,
		koewire.ProviderCapabilityHooks, koewire.ProviderCapabilityToolDeny, koewire.ProviderCapabilityResume} {
		if !slices.Contains(s.ProviderCapabilities, want) {
			t.Errorf("capabilities %q lack %s", s.ProviderCapabilities, want)
		}
	}
	if f.m.Host().Get(host.SessionOwner(id), string(term.SlotAgent)) == nil {
		t.Fatal("no agent terminal runs")
	}

	// A Claude Code session, on the same hook server.
	cc := koewire.AgentProviderClaudeCode
	other, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &cc}))
	if err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the Claude Code session running", 15*time.Second, running(other.Session.ID))
	port := regexp.MustCompile(`http://127\.0\.0\.1:(\d+)/`)
	hookPort := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		m := port.FindSubmatch(data)
		if m == nil {
			t.Fatalf("no hook URL in %s:\n%s", path, data)
		}
		return string(m[1])
	}
	qwenPort := hookPort(filepath.Join(stateDir, "qwen-sessions", id, "system-defaults.json"))
	claudePort := hookPort(filepath.Join(stateDir, "claude-settings", other.Session.ID+".json"))
	if qwenPort != claudePort {
		t.Fatalf("Qwen Code's hooks go to port %s, Claude Code's to %s: two hook servers", qwenPort, claudePort)
	}
}
