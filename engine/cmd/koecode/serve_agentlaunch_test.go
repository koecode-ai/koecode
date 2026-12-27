// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The agent settings applied at launch, on a whole engine: a Codex session
// (fakecodex) without its own mode opens in Codex's default mode of the
// settings, one with its own keeps it, a change of the default reaches the
// first on its resume, also after an engine restart; session.create
// without an agent runs the default session agent.

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// lastSandbox is the sandbox of the last thread/start or thread/resume
// fakecodex got for thread (any thread when empty).
func lastSandbox(t *testing.T, log, method, thread string) string {
	t.Helper()
	reqs := cxscript.Requests(t, log, method)
	for i := len(reqs) - 1; i >= 0; i-- {
		p := string(reqs[i].Params)
		if thread != "" && !strings.Contains(p, thread) {
			continue
		}
		for _, s := range []string{"read-only", "workspace-write", "danger-full-access"} {
			if strings.Contains(p, `"sandbox":"`+s+`"`) {
				return s
			}
		}
		return "none in " + p
	}
	return ""
}

func createSession(t *testing.T, c *testclient.KoeWire, p *koewire.SessionCreateParams) koewire.Session {
	t.Helper()
	return rpctest.Decode[koewire.SessionCreateResult](t, c.Call(koewire.MethodSessionCreate, p)).Session
}

func TestServeAgentSettingsAtLaunch(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	opts, log := cxprovider.Options(t, "")
	start := func() (*serveRun, *testclient.KoeWire) {
		r := startServeAt(t, data, cwd, script.Script{}, nil, []provider.Provider{codex.New(opts)}...)
		return r, r.dialKoeWire(t)
	}
	r, c := start()
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)

	// Codex's default mode is plan (read only); the default session agent
	// Codex.
	plan, auto, bypass := koewire.PermissionModePlan, koewire.PermissionModeAutoMode, koewire.PermissionModeBypassPermissions
	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		SessionAgent: ptrTo("codex"),
		Agents:       []koewire.AgentConfigUpdate{{ID: "codex", PermissionMode: &plan}},
	}))

	// Without an agent: the default session agent, in its default mode.
	def := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID})
	if def.Provider == nil || *def.Provider != koewire.AgentProviderCodex {
		t.Fatalf("session without an agent runs %v, want codex", def.Provider)
	}
	if got := lastSandbox(t, log, "thread/start", ""); got != "read-only" {
		t.Fatalf("default session's thread/start sandbox %q, want read-only (plan)", got)
	}
	// Its own mode: kept, the setting unchanged.
	own := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("codex"), PermissionMode: &auto})
	if got := lastSandbox(t, log, "thread/start", ""); got != "workspace-write" {
		t.Fatalf("own session's thread/start sandbox %q, want workspace-write (autoMode)", got)
	}
	if cx := settingsConfig(t, readSettings(t, c), "codex"); cx.PermissionMode == nil || *cx.PermissionMode != plan {
		t.Fatalf("codex settings after a session with its own mode: %+v", cx)
	}
	// A hidden agent is still created.
	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		SessionAgent: ptrTo("claude_code"),
		Agents:       []koewire.AgentConfigUpdate{{ID: "codex", NewSession: ptrTo(false)}},
	}))
	hidden := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("codex")})
	if hidden.Provider == nil || *hidden.Provider != koewire.AgentProviderCodex {
		t.Fatalf("hidden agent's session runs %v", hidden.Provider)
	}
	threads := map[string]string{}
	for _, s := range []koewire.Session{def, own} {
		threads[s.ID] = client.Deref(waitShow(t, r, s.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) }).AgentSessionID)
	}

	// The default changes to full access; after an engine restart the
	// session without its own resumes in it, the other keeps its own.
	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "codex", PermissionMode: &bypass}},
	}))
	c.Close()
	r.stopServe(t)
	r, c = start()
	defer c.Close()
	for _, s := range []koewire.Session{def, own} {
		if code, _, errOut := r.clientCLI(t, "restart", s.ID); code != 0 {
			t.Fatalf("restart %s: %s", s.ID, errOut)
		}
		waitShow(t, r, s.ID, "running again", func(x koewire.Session) bool { return client.Ready(&x) })
	}
	if got := lastSandbox(t, log, "thread/resume", threads[def.ID]); got != "danger-full-access" {
		t.Errorf("default session resumed with sandbox %q, want danger-full-access (bypassPermissions)", got)
	}
	if got := lastSandbox(t, log, "thread/resume", threads[own.ID]); got != "workspace-write" {
		t.Errorf("own session resumed with sandbox %q, want workspace-write (its autoMode)", got)
	}
	// The default session agent back on Claude Code: a session without an
	// agent is Claude Code's.
	if s := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID}); s.Provider == nil || *s.Provider != koewire.AgentProviderClaudeCode {
		t.Errorf("session without an agent runs %v, want claude_code", s.Provider)
	}
}
