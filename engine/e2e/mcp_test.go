// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// `koecode mcp`: the sessions' Claude Code (fakeclaude) gets the koecode
// server in --mcp-config and starts it as the CLI does, a descendant of the
// session's agent; the engine tells which session calls by that ancestry.
// From outside every session the same command is refused.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// mcpToolResult is a tools/call result.
type mcpToolResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

func (r mcpToolResult) text() string {
	var parts []string
	for _, c := range r.Content {
		parts = append(parts, c.Text)
	}
	return strings.Join(parts, "\n")
}

// mcpExchanges are the exchanges fakeclaude recorded for prompt.
func mcpExchanges(t *testing.T, path, prompt string) map[string]script.MCPExchange {
	t.Helper()
	out := map[string]script.MCPExchange{}
	for _, line := range strings.Split(strings.TrimSpace(readFile(path)), "\n") {
		var x script.MCPExchange
		if line == "" || json.Unmarshal([]byte(line), &x) != nil || x.Prompt != prompt {
			continue
		}
		if x.Failure != "" {
			t.Fatalf("MCP %s %s failed: %s", x.Method, x.Tool, x.Failure)
		}
		key := x.Method
		if x.Tool != "" {
			key += " " + x.Tool
		}
		out[key] = x
	}
	return out
}

func toolResult(t *testing.T, x script.MCPExchange) mcpToolResult {
	t.Helper()
	var r mcpToolResult
	if len(x.Error) > 0 || json.Unmarshal(x.Result, &r) != nil {
		t.Fatalf("tools/call %s: result %s error %s", x.Tool, x.Result, x.Error)
	}
	return r
}

// TestE2EKoeCodeMCP: each session's agent calls the tools as its session,
// whatever the arguments say; the same command outside every session is
// refused.
func TestE2EKoeCodeMCP(t *testing.T) {
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	e := startEngineTCP(t, script.Script{Turns: [][]script.Step{{
		{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{
			{Name: "list_sessions"},
			// A session id in the arguments changes nothing.
			{Name: "create_task", Arguments: map[string]any{"title": "{{prompt}}", "session_id": "00000000-0000-4000-8000-000000000000"}},
		}}},
		script.Say("Hecho: {{prompt}}"),
		script.Stop(),
	}}})
	docsDir := filepath.Join(filepath.Dir(e.cwd), "docs")
	if err := os.MkdirAll(docsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	shop := clientJSON[koewire.Project](t, e, "project", "create", "Tienda", e.cwd)
	docs := clientJSON[koewire.Project](t, e, "project", "create", "Docs", docsDir)
	sa := clientJSON[koewire.Session](t, e, "session", "create", "Tienda", "--name", "web")
	sb := clientJSON[koewire.Session](t, e, "session", "create", "Docs", "--name", "guia")
	e.waitState(t, sa.ID, "ready")
	e.waitState(t, sb.ID, "ready")

	// --mcp-config with the koecode server, this engine's binary with
	// mcp and its socket, and nothing of the session.
	configs := fakeLines(e, "mcp-config ")
	if len(configs) != 2 {
		t.Fatalf("fakeclaude got --mcp-config %d times:\n%s", len(configs), readFile(e.fakeLog))
	}
	for _, c := range configs {
		var cfg struct {
			MCPServers map[string]struct {
				Command string            `json:"command"`
				Args    []string          `json:"args"`
				Env     map[string]string `json:"env"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal([]byte(c), &cfg); err != nil {
			t.Fatalf("--mcp-config %q: %v", c, err)
		}
		k, ok := cfg.MCPServers["koecode"]
		if len(cfg.MCPServers) != 1 || !ok || !samePath(k.Command, filepath.Join(binDir, "koecode")) ||
			!slices.Equal(k.Args, []string{"mcp"}) || len(k.Env) != 1 || k.Env["KOECODE_SOCKET"] != e.sock {
			t.Fatalf("--mcp-config %s", c)
		}
		for _, id := range []string{sa.ID, sb.ID} {
			if strings.Contains(strings.ToLower(c), strings.ToLower(id)) {
				t.Fatalf("--mcp-config names session %s: %s", id, c)
			}
		}
	}
	for _, dir := range []string{e.cwd, docsDir} {
		for _, name := range []string{".mcp.json", ".claude"} {
			if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
				t.Fatalf("%s written in the project %s (%v)", name, dir, err)
			}
		}
	}
	// The --settings file allows the app's KoeCode tools.
	settings, err := filepath.Glob(filepath.Join(e.data, "claude-settings", "*.json"))
	if err != nil || len(settings) != 2 || !strings.Contains(readFile(settings[0]), `"mcp__koecode__create_task"`) {
		t.Fatalf("settings %v %v", settings, err)
	}

	// The web session gets a task area. No method sets it: the registry is
	// edited with the engine stopped.
	if code := e.stop(t); code != 0 {
		t.Fatalf("the engine ended with %d:\n%s", code, e.logs())
	}
	setTaskArea(t, filepath.Join(e.data, session.RegistryFile), sa.ID, "web")
	e.start(t)
	for _, id := range []string{sa.ID, sb.ID} {
		if code, o, errOut := e.client(t, "restart", id); code != 0 {
			t.Fatalf("restart %s: %d\n%s%s", id, code, o, errOut)
		}
		e.waitState(t, id, "ready")
	}
	// The system prompt has the project, the area and the knowledge.
	var prompts []string
	for _, l := range fakeLines(e, "system-prompt-b64 ") {
		if p, err := base64.StdEncoding.DecodeString(l); err == nil {
			prompts = append(prompts, string(p))
		}
	}
	if !slices.ContainsFunc(prompts, func(p string) bool {
		return strings.Contains(p, `## Project: Tienda`) && strings.Contains(p, session.TaskAreaPrompt("web")) &&
			strings.Contains(p, "## Knowledge base") && strings.Contains(p, "list_tasks, create_task, update_task, delete_task")
	}) {
		t.Fatalf("no system prompt with the project, the area and the tools:\n%s", strings.Join(prompts, "\n----\n"))
	}

	// Each session's agent calls the tools.
	for _, s := range []koewire.Session{sa, sb} {
		prompt := "Tarea de " + s.Name
		turn := clientJSON[client.Turn](t, e, "send", s.ID, prompt, "--wait")
		if turn.Outcome != client.OutcomeFinished || turn.Response != "Hecho: "+prompt {
			t.Fatalf("turn %+v\n%s", turn, e.logs())
		}
	}
	for _, c := range []struct {
		s       koewire.Session
		project koewire.Project
		place   string
	}{
		{sa, shop, "project 'Tienda', area 'web'"},
		{sb, docs, "project 'Docs'"},
	} {
		prompt := "Tarea de " + c.s.Name
		xs := mcpExchanges(t, out, prompt)
		var init struct {
			ServerInfo struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
			Instructions string `json:"instructions"`
		}
		if err := json.Unmarshal(xs["initialize"].Result, &init); err != nil || init.ServerInfo.Name != "koecode" || init.Instructions != catalog.Instructions {
			t.Fatalf("initialize: %s %v", xs["initialize"].Result, err)
		}
		var list struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(xs["tools/list"].Result, &list); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tl := range list.Tools {
			names = append(names, tl.Name)
		}
		var standard []string
		for _, tl := range catalog.ForRole(catalog.RoleStandard) {
			standard = append(standard, tl.Name)
		}
		if !slices.Equal(names, standard) {
			t.Fatalf("tools/list = %v, want %v", names, standard)
		}
		// The engine took the call as the session's (the tool itself comes
		// with the sessions' tools).
		if r := toolResult(t, xs["tools/call list_sessions"]); strings.Contains(r.text(), mcp.NotInSession) {
			t.Fatalf("list_sessions from a session: %+v", r)
		}
		r := toolResult(t, xs["tools/call create_task"])
		if r.IsError || !strings.HasPrefix(r.text(), "Task created in "+c.place+": "+prompt+" (id: ") {
			t.Fatalf("create_task of %s: %+v", c.s.Name, r)
		}
	}

	// Each task is in its session's project and area, seen by a client.
	android := newKoeWireDevice(t, "android de prueba")
	c4 := android.dial(t, android.pairPIN(t, e))
	for _, c := range []struct {
		project, title string
		area           *string
	}{
		{shop.ID, "Tarea de web", ptr("web")},
		{docs.ID, "Tarea de guia", nil},
	} {
		tasks := call(t, c4, koewire.RPCTaskList,
			&koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: c.project}).Tasks
		if len(tasks) != 1 || tasks[0].Title != c.title || client.Deref(tasks[0].Area) != client.Deref(c.area) {
			t.Fatalf("tasks of %s: %+v", c.project, tasks)
		}
	}

	// The same command from outside every session is refused, and
	// nothing is done.
	res := mcpOutside(t, e, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"e2e","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"create_task","arguments":{"title":"Desde fuera","project":"Tienda"}}}`)
	if len(res) != 3 {
		t.Fatalf("outside: %d answers %v", len(res), res)
	}
	var outside struct {
		Result mcpToolResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(res[2]), &outside); err != nil || !outside.Result.IsError || outside.Result.text() != mcp.NotInSession {
		t.Fatalf("outside a session: %s", res[2])
	}
	tasks := call(t, c4, koewire.RPCTaskList,
		&koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: shop.ID}).Tasks
	if len(tasks) != 1 {
		t.Fatalf("a task was created from outside: %+v", tasks)
	}
}

// mcpOutside runs `koecode mcp` as a process of no session (a child of the
// test, told the socket as a session would be), sends lines and returns its
// answers.
func mcpOutside(t *testing.T, e *engine, lines ...string) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(binDir, "koecode"), "mcp")
	cmd.Env = append(e.env(), "KOECODE_SOCKET="+e.sock)
	cmd.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("koecode mcp: %v\n%s", err, stderr.String())
	}
	return strings.Split(strings.TrimSpace(stdout.String()), "\n")
}

// setTaskArea sets a session's task_area in the engine's registry.
func setTaskArea(t *testing.T, path, sessionID, area string) {
	t.Helper()
	var reg map[string]any
	if err := json.Unmarshal([]byte(readFile(path)), &reg); err != nil {
		t.Fatalf("registry: %v", err)
	}
	found := false
	for _, r := range reg["sessions"].([]any) {
		s := r.(map[string]any)["session"].(map[string]any)
		if strings.EqualFold(s["id"].(string), sessionID) {
			s["task_area"] = area
			found = true
		}
	}
	if !found {
		t.Fatalf("session %s not in the registry", sessionID)
	}
	b, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
