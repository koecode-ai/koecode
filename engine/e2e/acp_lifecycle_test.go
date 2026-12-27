// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// An ACP session over KoeWire with fakeacp installed as Gemini CLI: the agent
// the catalogue finds in the login shell's PATH, its chat with whole
// replies, the `koecode mcp` it got in session/new and launches itself
// (answered as that session), and the messages the app and Koe send it,
// which reach it as session/prompt.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	fakeacp "koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	acpTaskTitle = "Revisar el proveedor ACP"
	// acpAppPrompt is the app's message: multi-line, as typed.
	acpAppPrompt = "Lista las tareas\ndel proyecto, por favor"
	acpKoeAsk    = "Pasa trabajo a gemini-web"
	acpKoeSent   = "Sigue con la revisión del proveedor"
)

// acpReply is the reply the agent gives in many chunks.
var acpReply = []string{"Hay una tarea: ", acpTaskTitle, ". ", "La revisé ", "con list_tasks."}

// installACP puts fakeacp in a folder of its own as the command name,
// running sc with its home and log in that folder, and makes the
// engine's login shell find it first. It returns the fake's log.
func installACP(t *testing.T, e *engine, name string, sc fakeacp.Script) string {
	t.Helper()
	exe := fakeacp.Build(t)
	dir := filepath.Join(filepath.Dir(e.home), "acp")
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	env, log := fakeacp.Env(t, dir, sc)
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		fmt.Fprintf(&b, "export %s=%s\n", k, shellQuote(v))
	}
	fmt.Fprintf(&b, "exec %s \"$@\"\n", shellQuote(exe))
	if err := os.WriteFile(filepath.Join(bin, name), []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	profile := fmt.Sprintf("PATH=%s:%s:\"$PATH\"\nexport PATH\n", shellQuote(bin), shellQuote(binDir))
	if err := os.WriteFile(filepath.Join(e.home, ".profile"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	return log
}

// promptTexts is the text blocks of every session/prompt the fake read.
func promptTexts(t *testing.T, log string) [][]string {
	t.Helper()
	var out [][]string
	for _, m := range fakeacp.Requests(t, log, "session/prompt") {
		var p struct {
			Prompt []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"prompt"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			t.Fatalf("session/prompt %s: %v", m.Params, err)
		}
		var texts []string
		for _, b := range p.Prompt {
			if b.Type == "text" {
				texts = append(texts, b.Text)
			}
		}
		out = append(out, texts)
	}
	return out
}

// TestE2EACPSession: a Gemini session over KoeWire with the fake ACP agent.
func TestE2EACPSession(t *testing.T) {
	koeOut := filepath.Join(t.TempDir(), "koe-mcp.jsonl")
	e := newEngine(t, script.Script{Turns: [][]script.Step{{{
		PromptContains: []script.PromptCase{{When: []string{acpKoeAsk}, Steps: []script.Step{
			{MCP: &script.MCPSession{Out: koeOut, Calls: []script.MCPToolCall{{Name: "send_message", Arguments: map[string]any{
				"to": "gemini-web", "message": acpKoeSent, "reason": "e2e",
			}}}}},
			script.Say("Enviado"),
			script.Stop(),
		}}},
		Default: []script.Step{script.Say("ok"), script.Stop()},
	}}}})
	var steps []fakeacp.Step
	for _, c := range acpReply {
		steps = append(steps, fakeacp.Step{Text: c, MessageID: "reply-1"})
	}
	log := installACP(t, e, "gemini", fakeacp.Script{
		SystemPrompt: true,
		Turns: []fakeacp.Turn{{When: "Lista las tareas", Steps: append([]fakeacp.Step{
			{Thought: "pensando"},
			{MCP: &fakeacp.MCP{Calls: []fakeacp.MCPCall{
				// A session id in the arguments changes nothing.
				{Name: "create_task", Arguments: map[string]any{"title": acpTaskTitle, "session_id": "00000000-0000-4000-8000-000000000000"}},
				{Name: "list_tasks"},
			}}},
		}, steps...)}},
	})
	e.start(t)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("fakeacp log:\n%s\nKoe's MCP calls:\n%s", readFile(log), readFile(koeOut))
		}
	})

	c4, err := client.Dial(koewirectx(t), client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
	if err != nil {
		t.Fatalf("dial KoeWire: %v", err)
	}
	t.Cleanup(func() { c4.Close() })

	// The catalogue finds Gemini CLI in the login shell's PATH.
	agents := call(t, c4, koewire.RPCAgentsList, &koewire.AgentsListParams{}).Agents
	i := slices.IndexFunc(agents, func(a koewire.CatalogAgent) bool { return a.ID == "gemini" })
	if i < 0 || !agents[i].Installed {
		t.Fatalf("gemini in the catalogue: %+v", agents)
	}

	proj := call(t, c4, koewire.RPCProjectCreate, &koewire.ProjectCreateParams{Name: "Web", RootDirectory: e.cwd}).Project
	other := filepath.Join(filepath.Dir(e.cwd), "otro")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	otherProj := call(t, c4, koewire.RPCProjectCreate, &koewire.ProjectCreateParams{Name: "Otro", RootDirectory: other}).Project
	acp := koewire.AgentProviderAcp
	s := call(t, c4, koewire.RPCSessionCreate, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptr("gemini-web"),
		Provider: &acp, Agent: ptr("gemini")}).Session
	e.waitState(t, s.ID, "ready")

	// session/new with the session's folder and the koecode server: this
	// engine's binary with mcp and its socket, nothing of the session.
	news := fakeacp.Requests(t, log, "session/new")
	if len(news) != 1 {
		t.Fatalf("session/new %d times", len(news))
	}
	var params struct {
		Cwd        string `json:"cwd"`
		MCPServers []struct {
			Name    string   `json:"name"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Env     []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(news[0].Params, &params); err != nil {
		t.Fatal(err)
	}
	if !samePath(params.Cwd, e.cwd) || len(params.MCPServers) != 1 {
		t.Fatalf("session/new %s", news[0].Params)
	}
	k := params.MCPServers[0]
	env := map[string]string{}
	for _, v := range k.Env {
		env[v.Name] = v.Value
	}
	// The engine's socket, and ask_user offered to the agent (an ACP agent has no question tool of its own).
	if k.Name != "koecode" || !samePath(k.Command, filepath.Join(binDir, "koecode")) || !slices.Equal(k.Args, []string{"mcp"}) ||
		len(k.Env) != 2 || env["KOECODE_SOCKET"] != e.sock || env["KOECODE_ASK_USER"] != "1" {
		t.Fatalf("the koecode server in session/new: %s", news[0].Params)
	}
	if strings.Contains(strings.ToLower(string(news[0].Params)), strings.ToLower(s.ID)) {
		t.Fatalf("session/new names the session %s: %s", s.ID, news[0].Params)
	}

	// The session: provider acp with its agent, the ACP sessionId as its
	// agent_session_id, and the capabilities of an ACP agent: resume, the
	// engine's messages between sessions, which reach it as a new turn
	// (internal_messages), never through a terminal, and questions.
	shown := clientJSON[koewire.Session](t, e, "session", "show", s.ID)
	if shown.Provider == nil || *shown.Provider != acp || client.Deref(shown.Agent) != "gemini" || client.Deref(shown.AgentSessionID) == "" {
		t.Fatalf("session %+v", shown)
	}
	wantCaps := []koewire.ProviderCapability{
		koewire.ProviderCapabilityResume,
		koewire.ProviderCapabilityCrossSessionMessaging,
		koewire.ProviderCapabilityInternalMessages,
		koewire.ProviderCapabilityAskUserQuestion,
	}
	for _, c := range shown.ProviderCapabilities {
		if !slices.Contains(wantCaps, c) {
			t.Errorf("capability %s: an ACP session announces only %v", c, wantCaps)
		}
	}
	for _, c := range wantCaps {
		if !slices.Contains(shown.ProviderCapabilities, c) {
			t.Errorf("the ACP session does not announce %s: %v", c, shown.ProviderCapabilities)
		}
	}

	// The app's message reaches the agent as session/prompt with its exact
	// text; the turn's reply is the whole of its chunks, once.
	turn := clientJSON[client.Turn](t, e, "send", s.ID, acpAppPrompt, "--wait")
	want := strings.Join(acpReply, "")
	if turn.Outcome != client.OutcomeFinished || turn.Response != want {
		t.Fatalf("turn %+v, want the reply %q\n%s", turn, want, e.logs())
	}
	prompts := promptTexts(t, log)
	if len(prompts) != 1 || !slices.Contains(prompts[0], acpAppPrompt) {
		t.Fatalf("session/prompt texts %q, want one with %q", prompts, acpAppPrompt)
	}
	var assistant []string
	for _, it := range clientJSON[koewire.ChatHistoryResult](t, e, "history", s.ID, "--limit", "500").Items {
		if it.Kind == koewire.ChatItemKindAssistant && it.Assistant != nil {
			assistant = append(assistant, it.Assistant.Text)
		}
		if it.Kind == koewire.ChatItemKindUser && it.User != nil && it.User.Text != acpAppPrompt {
			t.Errorf("a user item %q in the chat", it.User.Text)
		}
	}
	if !slices.Equal(assistant, []string{want}) {
		t.Fatalf("the chat's replies %q, want %q once", assistant, want)
	}

	// The agent launched the koecode mcp it got, and the tools answered as
	// its session: the task is in the session's project and list_tasks
	// (the session's view) lists it.
	var calls []fakeacp.MCPExchange
	for _, x := range fakeacp.MCPExchanges(t, log) {
		if x.Failure != "" {
			t.Fatalf("MCP %s %s failed: %s", x.Method, x.Tool, x.Failure)
		}
		if x.Method == "tools/call" {
			calls = append(calls, x)
		}
	}
	if len(calls) != 2 || calls[0].Tool != "create_task" || calls[1].Tool != "list_tasks" {
		t.Fatalf("MCP calls %+v", calls)
	}
	for _, x := range calls {
		var r mcpToolResult
		if len(x.Error) > 0 || json.Unmarshal(x.Result, &r) != nil || r.IsError {
			t.Fatalf("tools/call %s: result %s error %s", x.Tool, x.Result, x.Error)
		}
		if x.Tool == "list_tasks" && !strings.Contains(r.text(), acpTaskTitle) {
			t.Fatalf("list_tasks as the session: %s", r.text())
		}
	}
	tasks := call(t, c4, koewire.RPCTaskList, &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: proj.ID}).Tasks
	if !slices.ContainsFunc(tasks, func(tk koewire.Task) bool { return tk.Title == acpTaskTitle }) {
		t.Fatalf("the session's project tasks %+v", tasks)
	}
	if others := call(t, c4, koewire.RPCTaskList, &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: otherProj.ID}).Tasks; len(others) != 0 {
		t.Fatalf("tasks in the other project %+v", others)
	}
	// The same command outside every session is refused.
	outside := mcpOutside(t, e,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_tasks","arguments":{}}}`)
	if len(outside) != 2 || strings.Contains(outside[1], acpTaskTitle) {
		t.Fatalf("koecode mcp outside every session: %q", outside)
	}

	// Koe hands it work with send_message: it reaches the agent as
	// session/prompt, exactly the text, as the user's word.
	koe := call(t, c4, koewire.RPCKoeEnsure, &koewire.KoeEnsureParams{}).Session
	e.waitState(t, koe.ID, "ready")
	if code, out, errOut := e.client(t, "send", koe.ID, acpKoeAsk); code != 0 {
		t.Fatalf("send to Koe: %d\n%s%s", code, out, errOut)
	}
	testutil.EventuallyEvery(t, "Koe's prompt in the agent", waitTimeout, 100*time.Millisecond, func() bool {
		for _, texts := range promptTexts(t, log) {
			for _, txt := range texts {
				if txt == acpKoeSent {
					return true
				}
			}
		}
		return false
	})
	// The fake Claude records the exchange only once the tool returns,
	// and send_message hands the prompt to the agent before that: wait
	// for the record too.
	var sent []script.MCPExchange
	testutil.EventuallyEvery(t, "Koe's send_message in its MCP log", waitTimeout, 100*time.Millisecond, func() bool {
		sent = nil
		for _, line := range strings.Split(strings.TrimSpace(readFile(koeOut)), "\n") {
			var x script.MCPExchange
			if json.Unmarshal([]byte(line), &x) == nil && x.Method == "tools/call" && x.Tool == "send_message" {
				sent = append(sent, x)
			}
		}
		return len(sent) > 0
	})
	if len(sent) != 1 {
		t.Fatalf("Koe's send_message calls: %d", len(sent))
	}
	if r := toolResult(t, sent[0]); r.IsError {
		t.Fatalf("send_message refused: %s", r.text())
	}
	// The agent's echo of it ends Koe's turn in it: the session is
	// ready again.
	e.waitState(t, s.ID, "ready")
}
