// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The agent catalogue over KoeWire (agents.*, agents.changed, session.create's
// agent) on a whole engine whose ACP agents are looked up in a PATH the
// test controls: the fake ACP agent is installed in it under an agent's
// command while the engine runs.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/builtin"
	fakeacp "koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// agentPath is a PATH of the test's for the ACP agents: the folder bin and
// the system's folders, and on Unix a login shell that reads no profile
// (so the agents are looked up in the test's PATH). Windows reads no
// profile: the engine looks a CLI up in the user's PATH of the registry,
// and then in its own.
type agentPath struct {
	shell, bin, dir string
}

func newAgentPath(t *testing.T) agentPath {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	var shell string
	system := []string{"/usr/bin", "/bin"}
	if runtime.GOOS == "windows" {
		root := os.Getenv("SystemRoot")
		system = []string{filepath.Join(root, "System32"), root}
		// And git's, which is in no system folder there; Git for
		// Windows' cmd folder holds only git.
		if git, err := exec.LookPath("git"); err == nil {
			system = append(system, filepath.Dir(git))
		}
	} else {
		shell = filepath.Join(dir, "sh")
		// It drops -l (a profile would reset PATH) and runs the rest with sh.
		if err := os.WriteFile(shell, []byte("#!/bin/sh\nshift\nexec /bin/sh \"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", strings.Join(append([]string{bin}, system...), string(os.PathListSeparator)))
	return agentPath{shell: shell, bin: bin, dir: dir}
}

// acpStart bounds an ACP agent's start in the tests' engines. The first
// run of a test double just built can take most of it on Windows, whose
// antivirus scans a new program before it runs.
const acpStart = 15 * time.Second

// hooks makes the engine look its ACP agents up in p.
func (p agentPath) hooks(h *serveHooks) {
	h.agents = func(o *builtin.Options) {
		o.Catalog.Shell = p.shell
		o.ACP.StartTimeout = acpStart
	}
}

// install puts the fake ACP agent in the PATH as name, running sc with
// its own home and log (returned).
func (p agentPath) install(t *testing.T, name string, sc fakeacp.Script) string {
	t.Helper()
	exe := fakeacp.Build(t)
	dir := filepath.Join(p.dir, "agent-"+name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	env, log := fakeacp.Env(t, dir, sc)
	fakecli.Write(t, filepath.Join(p.bin, name), fakecli.Spec{Exec: []string{exe}, ExecEnv: env})
	return log
}

// includedACP are the ACP agents the engine ships with, in order.
var includedACP = []string{"gemini", "antigravity", "copilot", "grok", "qwen", "goose", "kimi", "mistral-vibe", "cline", "kiro", "junie", "auggie"}

func agentIDs(list []koewire.CatalogAgent) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.ID)
	}
	return out
}

func agentOf(t *testing.T, list []koewire.CatalogAgent, id string) koewire.CatalogAgent {
	t.Helper()
	for _, a := range list {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no agent %s in %v", id, agentIDs(list))
	return koewire.CatalogAgent{}
}

func listAgents(t *testing.T, c *testclient.KoeWire) ([]koewire.CatalogAgent, []koewire.Frame) {
	t.Helper()
	res, before := c.CallKeep(koewire.MethodAgentsList, &koewire.AgentsListParams{})
	return rpctest.Decode[koewire.AgentsListResult](t, res).Agents, before
}

// wantRPCError fails unless res is an error of code whose detail is a text
// of detail.
func wantRPCError(t *testing.T, what string, res *koewire.RPCResult, code koewire.RPCErrorCode, detail string) {
	t.Helper()
	if res.Error == nil || res.Error.Code != code || res.Error.Detail == nil || res.Error.Detail.Code != detail {
		t.Fatalf("%s: %+v, want %s with %s", what, res.Error, code, detail)
	}
}

// changedWith waits for an agents.changed (after the frames before, a
// CallKeep's) whose agent id ok accepts; a nil ok wants id gone.
func changedWith(t *testing.T, c *testclient.KoeWire, before []koewire.Frame, id string, ok func(koewire.CatalogAgent) bool) *koewire.AgentsChanged {
	t.Helper()
	m, _ := testclient.ExpectKoeWireAfter(t, c, before, func(m *koewire.AgentsChanged) bool {
		i := slices.IndexFunc(m.Agents, func(a koewire.CatalogAgent) bool { return a.ID == id })
		if ok == nil {
			return i < 0
		}
		return i >= 0 && ok(m.Agents[i])
	})
	return m
}

// The catalogue over KoeWire: the native agents, then the ACP agents the engine
// ships with in their order, then the user's; an agent not installed shows
// so and cannot start a session (unavailable), one installed while the
// engine runs shows at once and is told in agents.changed; a
// session of an agent nobody logged in to marks it login required.
func TestServeAgentCatalog(t *testing.T) {
	path := newAgentPath(t)
	data, cwd := t.TempDir(), t.TempDir()
	r := startServeAt(t, data, cwd, script.Script{}, path.hooks)
	c := r.dialKoeWire(t)

	list, _ := listAgents(t, c)
	ids := agentIDs(list)
	natives := len(ids) - len(includedACP)
	if natives < 1 || !slices.Equal(ids[natives:], includedACP) {
		t.Fatalf("agents %v: want the native ones, then %v", ids, includedACP)
	}
	for _, a := range list[:natives] {
		if a.Provider == koewire.AgentProviderAcp || a.ID != string(a.Provider) || a.Origin != koewire.AgentOriginIncluded {
			t.Errorf("native agent %+v", a)
		}
	}
	for _, a := range list[natives:] {
		if a.Provider != koewire.AgentProviderAcp || a.Origin != koewire.AgentOriginIncluded || a.Login != koewire.AgentLoginUnchecked {
			t.Errorf("%s: provider %s origin %s login %s", a.ID, a.Provider, a.Origin, a.Login)
		}
		if a.Installed || a.Unavailable == nil || a.Unavailable.Code != texts.CodeAgentNotFound {
			t.Errorf("%s installed without its CLI: %+v", a.ID, a)
		}
	}
	if g := agentOf(t, list, "gemini"); g.Command == nil || *g.Command != "gemini" || !slices.Equal(g.Args, []string{"--acp"}) {
		t.Errorf("gemini runs %v %v", g.Command, g.Args)
	}
	if cp := agentOf(t, list, "copilot"); cp.Preview != nil && *cp.Preview || cp.Limitations == nil {
		t.Errorf("copilot preview %v limitations %v", cp.Preview, cp.Limitations)
	}

	// session.create with an agent: one not installed is unavailable, one
	// not in the catalogue or of another provider invalid_params; nothing
	// is saved.
	proj := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: cwd})).Project
	create := func(agent string, prv *koewire.AgentProvider) *koewire.RPCResult {
		return c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: &agent, Provider: prv})
	}
	wantRPCError(t, "agent not installed", create("gemini", nil), koewire.RPCErrorCodeUnavailable, texts.CodeAgentNotFound)
	if res := create("nadie", nil); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("unknown agent: %+v", res.Error)
	}
	codex := koewire.AgentProviderCodex
	if res := create("gemini", &codex); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("agent of another provider: %+v", res.Error)
	}
	if n := len(r.engine.mgr.Sessions()); n != 1 {
		t.Fatalf("%d sessions saved, want the project's main one alone: the refused creates save none", n)
	}

	// Gemini installed while the engine runs, nobody logged in: the next
	// read finds it, without a restart, and agents.changed tells.
	path.install(t, "gemini", fakeacp.Script{AuthRequired: true})
	list, before := listAgents(t, c)
	if g := agentOf(t, list, "gemini"); !g.Installed || g.Unavailable != nil {
		t.Fatalf("gemini installed, listed as %+v", g)
	}
	changedWith(t, c, before, "gemini", func(a koewire.CatalogAgent) bool { return a.Installed })

	// Its session is saved with its agent but does not start: the error
	// says to sign in, and the agent is marked login required, and told.
	// The engine answers once the agent started, within acpStart: the
	// first run of fakeacp in this test binary.
	res, before := c.CallKeepWithin(acpStart+testclient.CallWait, koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("gemini")})
	wantRPCError(t, "session of gemini without login", res, koewire.RPCErrorCodeInternal, texts.CodeAcpLoginRequired)
	sessions := slices.DeleteFunc(r.engine.mgr.Sessions(), func(x koewire.Session) bool { return x.ID == *proj.MainSessionID })
	if len(sessions) != 1 || sessions[0].Agent == nil || *sessions[0].Agent != "gemini" || sessions[0].Provider == nil || *sessions[0].Provider != koewire.AgentProviderAcp {
		t.Errorf("session of gemini: %+v", sessions)
	}
	changedWith(t, c, before, "gemini", func(a koewire.CatalogAgent) bool {
		return a.Login == koewire.AgentLoginRequired && a.LastError != nil
	})
	list, _ = listAgents(t, c)
	if g := agentOf(t, list, "gemini"); g.Login != koewire.AgentLoginRequired || g.LastError == nil || g.LastError.Code != texts.CodeAcpLoginRequired {
		t.Fatalf("gemini after a session without login: %+v", g)
	}
}

// An engine that finds no native agent when it starts (no Claude Code, no
// OpenCode, no Codex) runs only ACP agents. session.create without an
// agent nor a provider has no agent to start: it is unavailable, with the
// text the catalogue gives for Claude Code, the default agent of sessions,
// as when the call names it, and nothing is saved.
func TestServeSessionCreateWithNoNativeAgent(t *testing.T) {
	path := newAgentPath(t)
	data, cwd, missing := t.TempDir(), t.TempDir(), t.TempDir()
	r := startServeAt(t, data, cwd, script.Script{}, func(h *serveHooks) {
		path.hooks(h)
		acp := h.agents
		// The built-in agents themselves, with no CLI of theirs to find.
		h.providers = nil
		h.agents = func(o *builtin.Options) {
			acp(o)
			o.ClaudeCode.Shell, o.ClaudeCode.Executable = path.shell, filepath.Join(missing, "claude")
			o.OpenCode.Executable = filepath.Join(missing, "opencode")
			o.Codex.Executable = filepath.Join(missing, "codex")
		}
	})
	c := r.dialKoeWire(t)

	list, _ := listAgents(t, c)
	claude := agentOf(t, list, "claude_code")
	if claude.Installed || claude.Unavailable == nil || claude.Unavailable.Code != texts.CodeAgentNotFound {
		t.Fatalf("Claude Code without its CLI: %+v", claude)
	}

	proj := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: cwd})).Project
	named := "claude_code"
	for what, params := range map[string]*koewire.SessionCreateParams{
		"no agent":    {ProjectID: proj.ID},
		"Claude Code": {ProjectID: proj.ID, Agent: &named},
	} {
		res := c.Call(koewire.MethodSessionCreate, params)
		wantRPCError(t, what, res, koewire.RPCErrorCodeUnavailable, texts.CodeAgentNotFound)
		if res.Error.Detail.Text != claude.Unavailable.Text {
			t.Errorf("%s: %q, want the catalogue's %q", what, res.Error.Detail.Text, claude.Unavailable.Text)
		}
	}
	if n := len(r.engine.mgr.Sessions()); n != 1 {
		t.Fatalf("%d sessions saved, want the project's main one alone: the refused creates save none", n)
	}
}

// An agent the user adds by its command: validated (no empty name or
// command, no package launcher or adapter, no id taken), listed after the
// included ones, kept in the engine's state (0700/0600, no environment)
// across a restart, its sessions created and started; removing it leaves
// its session saved, which then fails to start with agent_removed. An
// included agent cannot be removed.
func TestServeUserAgents(t *testing.T) {
	path := newAgentPath(t)
	data, cwd := t.TempDir(), t.TempDir()
	r := startServeAt(t, data, cwd, script.Script{}, path.hooks)
	c := r.dialKoeWire(t)

	add := func(name, command string, args ...string) *koewire.RPCResult {
		res, _ := c.CallKeep(koewire.MethodAgentsAdd, &koewire.AgentsAddParams{Name: name, Command: command, Args: args})
		return res
	}
	refused := []struct {
		name, command string
		args          []string
		detail        string
	}{
		{"", "miagente", nil, texts.CodeAgentNameRequired},
		{"Mi agente", " ", nil, texts.CodeAgentCommandRequired},
		{"Mi agente", "miagente", nil, texts.CodeAgentNotFound},
		{"Lanzado", "npx", []string{"algo-acp"}, texts.CodeAgentLauncherRejected},
		{"Lanzado", "/usr/local/bin/pnpm", []string{"dlx", "algo-acp"}, texts.CodeAgentLauncherRejected},
		{"Adaptado", "codex-acp", nil, texts.CodeAgentAdapterRejected},
	}
	for _, x := range refused {
		wantRPCError(t, fmt.Sprintf("add %q %q %v", x.name, x.command, x.args), add(x.name, x.command, x.args...), koewire.RPCErrorCodeInvalidParams, x.detail)
	}

	path.install(t, "miagente", fakeacp.Script{})
	res, before := c.CallKeep(koewire.MethodAgentsAdd, &koewire.AgentsAddParams{Name: "Mi agente", Command: "miagente", Args: []string{"--acp"}})
	added := rpctest.Decode[koewire.AgentsAddResult](t, res).Agent
	if added.ID != acp.UserIDPrefix+"mi-agente" || added.Origin != koewire.AgentOriginUser || added.Provider != koewire.AgentProviderAcp || !added.Installed {
		t.Fatalf("added %+v", added)
	}
	changedWith(t, c, before, added.ID, func(koewire.CatalogAgent) bool { return true })
	wantRPCError(t, "same id again", add("MI AGENTE", "otro"), koewire.RPCErrorCodeInvalidParams, texts.CodeAgentIDTaken)
	list, _ := listAgents(t, c)
	if ids := agentIDs(list); ids[len(ids)-1] != added.ID || ids[len(ids)-2] != includedACP[len(includedACP)-1] {
		t.Fatalf("agents %v: want the user's after the included ones", ids)
	}

	// Kept in the state, without any environment.
	file := filepath.Join(data, AgentsDir, builtin.UserAgentsFile)
	private.Check(t, file, filepath.Dir(file))
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string][]map[string]any
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved["agents"]) != 1 || saved["agents"][0]["command"] != "miagente" || saved["agents"][0]["env"] != nil {
		t.Fatalf("user agents file %s", raw)
	}

	// It runs a session.
	proj := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: cwd})).Project
	id := rpctest.Decode[koewire.SessionCreateResult](t, c.Call(koewire.MethodSessionCreate,
		&koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptrTo("mía"), Agent: &added.ID})).Session.ID
	waitState(t, r, id, "ready")
	rpctest.Decode[koewire.SessionCloseResult](t, c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id}))
	waitState(t, r, id, "stopped")
	c.Close()

	// After a restart it is still there, and so is its session's agent.
	r.stopServe(t)
	r = startServeAt(t, data, cwd, script.Script{}, path.hooks)
	c = r.dialKoeWire(t)
	list, _ = listAgents(t, c)
	if a := agentOf(t, list, added.ID); !a.Installed || a.Name != "Mi agente" || !slices.Equal(a.Args, []string{"--acp"}) {
		t.Fatalf("user agent after a restart: %+v", a)
	}

	// Only the user's agents can be removed.
	wantRPCError(t, "remove gemini", c.Call(koewire.MethodAgentsRemove, &koewire.AgentsRemoveParams{ID: "gemini"}),
		koewire.RPCErrorCodeInvalidParams, texts.CodeAgentIncludedNotRemovable)
	natives := list[0].ID
	wantRPCError(t, "remove "+natives, c.Call(koewire.MethodAgentsRemove, &koewire.AgentsRemoveParams{ID: natives}),
		koewire.RPCErrorCodeInvalidParams, texts.CodeAgentIncludedNotRemovable)
	if res := c.Call(koewire.MethodAgentsRemove, &koewire.AgentsRemoveParams{ID: "user-nadie"}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Fatalf("remove an unknown agent: %+v", res.Error)
	}
	res, before = c.CallKeep(koewire.MethodAgentsRemove, &koewire.AgentsRemoveParams{ID: added.ID})
	rpctest.Decode[koewire.AgentsRemoveResult](t, res)
	changedWith(t, c, before, added.ID, nil)
	list, _ = listAgents(t, c)
	if slices.Contains(agentIDs(list), added.ID) {
		t.Fatalf("removed agent still listed: %v", agentIDs(list))
	}

	// Its session stays saved, and fails to start with agent_removed.
	if !slices.ContainsFunc(r.engine.mgr.Sessions(), func(s koewire.Session) bool { return s.ID == id }) {
		t.Fatal("the removed agent's session is gone")
	}
	res = c.Call(koewire.MethodSessionStart, &koewire.SessionStartParams{SessionID: id})
	if res.Error == nil || res.Error.Detail == nil || res.Error.Detail.Code != texts.CodeAgentRemoved {
		t.Fatalf("start of a removed agent's session: %+v", res.Error)
	}
}
