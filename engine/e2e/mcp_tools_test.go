// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// The domain tools of `koecode mcp`: a session's agent (fakeclaude)
// manages tasks, knowledge and project processes with the app's tools, and
// a KoeWire device that observes the project gets each area's event.

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// mcpCalls are the tools/call exchanges fakeclaude recorded for prompt, in
// order.
func mcpCalls(t *testing.T, path, prompt string) []script.MCPExchange {
	t.Helper()
	var out []script.MCPExchange
	for _, line := range strings.Split(strings.TrimSpace(readFile(path)), "\n") {
		var x script.MCPExchange
		if line == "" || json.Unmarshal([]byte(line), &x) != nil || x.Prompt != prompt || x.Method != "tools/call" {
			continue
		}
		if x.Failure != "" {
			t.Fatalf("MCP %s failed: %s", x.Tool, x.Failure)
		}
		out = append(out, x)
	}
	return out
}

// TestE2EKoeCodeMCPDomainTools: tasks, knowledge and processes through the
// tools, each seen by the observing device.
func TestE2EKoeCodeMCPDomainTools(t *testing.T) {
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	unknown := "0a4f9a8e-0000-4000-8000-0000000000ee"
	calls := []script.MCPToolCall{
		{Name: "create_task", Arguments: map[string]any{"title": "{{prompt}}"}},
		{Name: "list_tasks"},
		{Name: "update_task", Arguments: map[string]any{"task_id": unknown, "status": "done"}},
		{Name: "delete_task", Arguments: map[string]any{"task_id": unknown}},
		{Name: "knowledge", Arguments: map[string]any{"action": "save", "kind": "note", "title": "Despliegue",
			"description": "Cuando se despliega la tienda", "body": "Primero las migraciones."}},
		{Name: "knowledge", Arguments: map[string]any{"action": "search", "query": "migraciones"}},
		{Name: "knowledge", Arguments: map[string]any{"action": "read", "entry": "project:despliegue"}},
		{Name: "define_process", Arguments: map[string]any{"name": "web", "command": "echo hola-mcp; exec sleep 300"}},
		{Name: "start_process", Arguments: map[string]any{"process": "web"}},
		{Name: "get_process_output", Arguments: map[string]any{"process": "web"}},
		{Name: "stop_process", Arguments: map[string]any{"process": "web"}},
	}
	e := startEngineTCP(t, script.Script{Turns: [][]script.Step{{
		{MCP: &script.MCPSession{Out: out, Calls: calls}},
		script.Say("Hecho: {{prompt}}"),
		script.Stop(),
	}}})
	shop := clientJSON[koewire.Project](t, e, "project", "create", "Tienda", e.cwd)
	s := clientJSON[koewire.Session](t, e, "session", "create", "Tienda", "--name", "web")
	e.waitState(t, s.ID, "ready")
	// The session's task area, set in the registry with the engine stopped
	// (no method sets it yet).
	if code := e.stop(t); code != 0 {
		t.Fatalf("the engine ended with %d:\n%s", code, e.logs())
	}
	setTaskArea(t, filepath.Join(e.data, session.RegistryFile), s.ID, "web")
	e.start(t)
	if code, o, errOut := e.client(t, "restart", s.ID); code != 0 {
		t.Fatalf("restart: %d\n%s%s", code, o, errOut)
	}
	e.waitState(t, s.ID, "ready")

	// A device observes the project; it leaves a general task and one of
	// another area.
	android := newKoeWireDevice(t, "android de prueba")
	c4 := android.dial(t, android.pairPIN(t, e))
	for title, area := range map[string]*string{"Tarea general": nil, "Tarea de api": ptr("api")} {
		call(t, c4, koewire.RPCTaskCreate,
			&koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: shop.ID, Title: title, Area: area})
	}

	prompt := "Trabajo de web"
	turn := clientJSON[client.Turn](t, e, "send", s.ID, prompt, "--wait")
	if turn.Outcome != client.OutcomeFinished || turn.Response != "Hecho: "+prompt {
		t.Fatalf("turn %+v\n%s", turn, e.logs())
	}

	// Each area's event reached the device, in the order of the calls.
	task := koewireTaskUpsert(t, c4, shop.ID, "task.upsert of the agent's task", func(tk koewire.Task) bool { return tk.Title == prompt })
	if client.Deref(task.Area) != "web" {
		t.Fatalf("the agent's task: %+v", task)
	}
	know := koewireUntil(t, c4, "knowledge.upsert", func(m koewire.Message) bool {
		k, ok := m.(*koewire.KnowledgeUpsert)
		return ok && k.Scope == koewire.KnowledgeScopeProject && client.Deref(k.ProjectID) == shop.ID
	}).(*koewire.KnowledgeUpsert)
	if know.Entry.Slug != "despliegue" || know.Entry.Author != koewire.KnowledgeAuthorSession || client.Deref(know.Entry.AuthorSession) != "web" {
		t.Fatalf("knowledge.upsert %+v", know.Entry)
	}
	proc := koewireUntil(t, c4, "process.upsert running", func(m koewire.Message) bool {
		u, ok := m.(*koewire.ProcessUpsert)
		return ok && u.Process.ProjectID == shop.ID && u.Process.State == koewire.ProjectProcessStateRunning
	}).(*koewire.ProcessUpsert).Process
	if proc.Name != "web" || client.Deref(proc.WorkingDirectory) == "" {
		t.Fatalf("process.upsert %+v", proc)
	}

	// What the agent read.
	xs := mcpCalls(t, out, prompt)
	if len(xs) != len(calls) {
		t.Fatalf("%d tools/call recorded, want %d", len(xs), len(calls))
	}
	results := make([]mcpToolResult, len(xs))
	for i, x := range xs {
		if x.Tool != calls[i].Name {
			t.Fatalf("call %d is %s, want %s", i, x.Tool, calls[i].Name)
		}
		results[i] = toolResult(t, x)
	}
	if r := results[0]; r.IsError || r.text() != "Task created in project 'Tienda', area 'web': "+prompt+" (id: "+task.ID+")" {
		t.Errorf("create_task: %+v", r)
	}
	var listed []struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal([]byte(results[1].text()), &listed); err != nil {
		t.Fatalf("list_tasks %q: %v", results[1].text(), err)
	}
	var titles []string
	for _, l := range listed {
		titles = append(titles, l.Title)
	}
	slices.Sort(titles)
	if !slices.Equal(titles, []string{"Tarea general", prompt}) {
		t.Errorf("list_tasks: %v, want the general task and the session's area", titles)
	}
	for i, want := range map[int]string{
		2: "Failed to update task: task " + unknown + " not found in any project",
		3: "Failed to delete task: task " + unknown + " not found in any project",
	} {
		if r := results[i]; !r.IsError || r.text() != want {
			t.Errorf("%s: %+v, want %q", calls[i].Name, r, want)
		}
	}
	for i, want := range map[int]string{
		4:  `"created": true`,
		5:  `"slug": "despliegue"`,
		6:  "\n\nPrimero las migraciones.",
		7:  `"created": true`,
		8:  "hola-mcp",
		9:  "hola-mcp",
		10: `"state": "stopped"`,
	} {
		if r := results[i]; r.IsError || !strings.Contains(r.text(), want) {
			t.Errorf("%s %v: %q, want %q in it", calls[i].Name, calls[i].Arguments, r.text(), want)
		}
	}
}
