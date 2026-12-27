// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// The e2e of the whole domain over KoeWire: against one `koecode
// serve`, every area of the project's domain from two devices, each
// seeing what the other did:
//
//	area                      Android device (TCP+mTLS)       iPhone (TCP+mTLS)
//	tasks                     task.list                      task.create → task.upsert
//	knowledge                 knowledge.search                knowledge.list
//	MCP server configuration  mcp_config.get (masked)         (none: the iPhone has no such function)
//	git and files             git.repos/changes, files.*      git.repos, files.read by the session
//	project processes         process.list/output             process.stop → process.upsert
//	koecode mcp               a turn's tools (domain, sessions and device)
//	device rpcs               clipboard.copy answered by the Android device
//	                                                          clipboard.copy answered by the iPhone
//
// The session's agent is fakeclaude, which runs `koecode mcp` (the engine's
// own binary, from --mcp-config) and calls the tools. The areas' own e2e
// tests (domain, repo, processes, mcp*, mcpconfig) go deeper; this one
// proves they hold together on one engine.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestE2EDomainAllAreas: the whole domain on one engine, from two devices.
func TestE2EDomainAllAreas(t *testing.T) {
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	// The first turn comes from the Android device: its device tools go
	// there. The second comes from the iPhone: its copy goes there. A
	// session alerts the user only through the engine.
	turn1 := []script.MCPToolCall{
		{Name: "list_sessions"},
		{Name: "create_task", Arguments: map[string]any{"title": "{{prompt}}"}},
		{Name: "knowledge", Arguments: map[string]any{"action": "save", "kind": "note", "title": "Puerta del dominio",
			"description": "Cuando se cierra la fase", "body": "La puerta junta todas las áreas."}},
		{Name: "define_process", Arguments: map[string]any{"name": "web", "command": "echo hola-puerta; exec sleep 300"}},
		{Name: "start_process", Arguments: map[string]any{"process": "web"}},
		{Name: "get_process_output", Arguments: map[string]any{"process": "web"}},
		{Name: "copy_to_clipboard", Arguments: map[string]any{"text": "{{prompt}}"}},
	}
	turn2 := []script.MCPToolCall{
		{Name: "copy_to_clipboard", Arguments: map[string]any{"text": "{{prompt}}"}},
	}
	turn := func(calls []script.MCPToolCall) []script.Step {
		return []script.Step{{MCP: &script.MCPSession{Out: out, Calls: calls}}, script.Say("Hecho: {{prompt}}"), script.Stop()}
	}
	e := startEngineTCP(t, script.Script{Turns: [][]script.Step{turn(turn1), turn(turn2)}})
	initRepo(t, e)
	const secret = "secreto-puerta"
	conf := `{"mcpServers": {"docs": {"command": "docs-mcp", "env": {"TOKEN": "` + secret + `"}}}, "projects": {}}`
	if err := os.WriteFile(filepath.Join(e.home, ".claude.json"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}

	// The Android device and the iPhone both answer the clipboard.
	android := newKoeWireDevice(t, "android de prueba")
	cert, err := android.cfg.Identity(android.name)
	if err != nil {
		t.Fatal(err)
	}
	eng := android.pairPIN(t, e)
	c4, err := client.Dial(koewirectx(t), client.Options{Engine: &eng, Certificate: &cert, DeviceName: android.name, AppVersion: "e2e",
		DeviceCapabilities: []koewire.DeviceCapability{koewire.DeviceCapabilityClipboard}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c4.Close() })
	iphone := newKoeWireDevice(t, "iphone de prueba")
	iphoneCert, err := iphone.cfg.Identity(iphone.name)
	if err != nil {
		t.Fatal(err)
	}
	iphoneEng := iphone.pairPIN(t, e)
	ci, err := client.Dial(koewirectx(t), client.Options{Engine: &iphoneEng, Certificate: &iphoneCert, DeviceName: iphone.name, AppVersion: "e2e",
		DeviceCapabilities: []koewire.DeviceCapability{koewire.DeviceCapabilityClipboard}})
	if err != nil {
		t.Fatalf("dial the iPhone: %v", err)
	}
	t.Cleanup(func() { ci.Close() })

	s := createSession(t, e, c4, "puerta")
	pid := client.Deref(s.ProjectID)
	sid := s.ID

	// ---- koecode mcp and the Android device's rpcs (first turn) ----
	prompt1 := "Puerta desde Android"
	call(t, c4, koewire.RPCSessionSend,
		&koewire.SessionSendParams{SessionID: s.ID, MessageID: "puerta-1", Text: prompt1})
	var (
		task    koewire.Task
		know    *koewire.KnowledgeUpsert
		running *koewire.ProjectProcess
		clipped bool
	)
	for task.ID == "" || know == nil || running == nil || !clipped {
		switch m := koewireUntil(t, c4, "the first turn's events and device rpcs", func(koewire.Message) bool { return true }).(type) {
		case *koewire.TaskUpsert:
			if m.ScopeID == pid && m.Task.Title == prompt1 {
				task = m.Task
			}
		case *koewire.KnowledgeUpsert:
			if client.Deref(m.ProjectID) == pid {
				know = m
			}
		case *koewire.ProcessUpsert:
			if m.Process.ProjectID == pid && m.Process.State == koewire.ProjectProcessStateRunning {
				running = &m.Process
			}
		case *koewire.RPC:
			var result map[string]any
			switch m.Method {
			case koewire.MethodClipboardCopy:
				if m.Params["text"] != prompt1 {
					t.Errorf("clipboard.copy %v", m.Params)
				}
				result, clipped = map[string]any{"copied": true}, true
			default:
				t.Fatalf("unexpected device rpc %s %v", m.Method, m.Params)
			}
			if err := c4.Send(koewirectx(t), &koewire.RPCResult{ID: m.ID, Result: result}); err != nil {
				t.Fatal(err)
			}
		}
	}
	testutil.Eventually(t, "the first turn's tool calls", waitTimeout, func() bool {
		return len(mcpCalls(t, out, prompt1)) == len(turn1)
	})
	results := map[string]mcpToolResult{}
	for _, x := range mcpCalls(t, out, prompt1) {
		results[x.Tool] = toolResult(t, x)
	}
	for tool, want := range map[string]string{
		"list_sessions":      `"name": "puerta"`,
		"create_task":        "Task created in project 'Proyecto': " + prompt1 + " (id: " + task.ID + ")",
		"knowledge":          `"created": true`,
		"define_process":     `"created": true`,
		"start_process":      "hola-puerta",
		"get_process_output": "hola-puerta",
		"copy_to_clipboard":  "android de prueba",
	} {
		if r := results[tool]; r.IsError || !strings.Contains(r.text(), want) {
			t.Errorf("%s: %+v, want %q in it", tool, r, want)
		}
	}
	if know.Entry.Author != koewire.KnowledgeAuthorSession || client.Deref(know.Entry.AuthorSession) != "puerta" {
		t.Errorf("knowledge.upsert of the agent's note %+v", know.Entry)
	}
	e.waitState(t, s.ID, "ready")

	// ---- tasks ----
	list := call(t, c4, koewire.RPCTaskList,
		&koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: pid}).Tasks
	if len(list) != 1 || list[0].ID != task.ID {
		t.Fatalf("KoeWire task.list %+v, want the agent's task", list)
	}
	call(t, ci, koewire.RPCTaskCreate,
		&koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: pid, Title: "Desde el iPhone"})
	koewireTaskUpsert(t, c4, pid, "the task added by the iPhone", func(x koewire.Task) bool { return x.Title == "Desde el iPhone" })

	// ---- knowledge ----
	hits := call(t, c4, koewire.RPCKnowledgeSearch,
		&koewire.KnowledgeSearchParams{Query: "puerta", ProjectID: &pid}).Hits
	if len(hits) != 1 || hits[0].Entry.ID != know.Entry.ID {
		t.Fatalf("KoeWire knowledge.search %+v, want the agent's note", hits)
	}
	entries := call(t, ci, koewire.RPCKnowledgeList,
		&koewire.KnowledgeListParams{Scope: koewire.KnowledgeScopeProject, ProjectID: &pid}).Entries
	if len(entries) != 1 || entries[0].ID != know.Entry.ID || entries[0].Title != "Puerta del dominio" {
		t.Fatalf("the iPhone's knowledge.list %+v", entries)
	}

	// ---- MCP server configuration (KoeWire only) ----
	mc := call(t, c4, koewire.RPCMcpConfigGet, &koewire.McpConfigGetParams{ProjectID: pid})
	i := slices.IndexFunc(mc.Servers, func(s koewire.McpServer) bool { return s.Name == "docs" })
	if i < 0 || !mc.Servers[i].Enabled || mc.Servers[i].Definition.Env["TOKEN"] == "" || mc.Servers[i].Definition.Env["TOKEN"] == secret {
		t.Fatalf("KoeWire mcp_config.get %+v, want docs with its secret masked", mc.Servers)
	}

	// ---- git and files ----
	repos := call(t, c4, koewire.RPCGitRepos, &koewire.GitReposParams{ProjectID: &pid}).Repos
	if len(repos) != 1 || !sameDir(t, repos[0].Root, e.cwd) {
		t.Fatalf("KoeWire git.repos %+v", repos)
	}
	root := repos[0].Root
	ch := call(t, c4, koewire.RPCGitChanges, &koewire.GitChangesParams{ProjectID: &pid, RepoRoot: root})
	if !strings.Contains(ch.UnstagedDiff, "+dos") || !slices.Contains(ch.Untracked, "nuevo.txt") {
		t.Fatalf("KoeWire git.changes %+v", ch)
	}
	notes := filepath.Join(root, "notas.md")
	call(t, c4, koewire.RPCFilesWrite, &koewire.FilesWriteParams{ProjectID: &pid, Path: notes, Content: "puerta\n"})
	if rd := call(t, c4, koewire.RPCFilesRead, &koewire.FilesReadParams{ProjectID: &pid, Path: notes}); client.Deref(rd.Content) != "puerta\n" {
		t.Fatalf("KoeWire files.read %+v", rd)
	}
	// files.read_range: a range of the file, its size and the end.
	if rr := call(t, c4, koewire.RPCFilesReadRange,
		&koewire.FilesReadRangeParams{SessionID: &sid, Path: notes, Offset: 2, Length: 100}); rr.Kind != koewire.FileRangeKindFile ||
		string(rr.Data) != "erta\n" || rr.Size == nil || *rr.Size != 7 || rr.Eof == nil || !*rr.Eof || rr.ModifiedAt == nil || *rr.ModifiedAt == 0 {
		t.Fatalf("KoeWire files.read_range %+v", rr)
	}
	if r := call(t, ci, koewire.RPCGitRepos, &koewire.GitReposParams{SessionID: &sid}).Repos; len(r) != 1 || r[0].Root != root {
		t.Fatalf("the iPhone's git.repos by the session %+v", r)
	}
	if rd := call(t, ci, koewire.RPCFilesRead,
		&koewire.FilesReadParams{SessionID: &sid, Path: filepath.Join(root, "a.txt")}); client.Deref(rd.Content) != "uno\ndos\n" {
		t.Fatalf("the iPhone's files.read by the session %+v", rd)
	}

	// ---- project processes: the agent's process, seen and stopped ----
	procs := call(t, c4, koewire.RPCProcessList, &koewire.ProcessListParams{ProjectID: &pid}).Processes
	if len(procs) != 1 || procs[0].ID != running.ID || procs[0].Name != "web" || procs[0].State != koewire.ProjectProcessStateRunning {
		t.Fatalf("KoeWire process.list %+v", procs)
	}
	po := call(t, c4, koewire.RPCProcessOutput,
		&koewire.ProcessOutputParams{ProjectID: pid, ProcessID: running.ID})
	if !slices.Contains(po.Lines, "hola-puerta") {
		t.Fatalf("KoeWire process.output %q", po.Lines)
	}
	call(t, ci, koewire.RPCProcessStop,
		&koewire.ProcessStopParams{ProjectID: pid, ProcessID: running.ID})
	koewireUntil(t, c4, "process.upsert stopped by the iPhone", func(m koewire.Message) bool {
		u, ok := m.(*koewire.ProcessUpsert)
		return ok && u.Process.ID == running.ID && u.Process.State == koewire.ProjectProcessStateStopped
	})

	// ---- device rpc to the iPhone (second turn, from the iPhone) ----
	prompt2 := "Puerta desde el iPhone"
	call(t, ci, koewire.RPCSessionSend,
		&koewire.SessionSendParams{SessionID: sid, MessageID: "puerta-2", Text: prompt2})
	req := koewireUntil(t, ci, "clipboard.copy on the iPhone", func(m koewire.Message) bool {
		r, ok := m.(*koewire.RPC)
		return ok && r.Method == koewire.MethodClipboardCopy
	}).(*koewire.RPC)
	if req.Params["text"] != prompt2 {
		t.Errorf("clipboard.copy %v", req.Params)
	}
	if err := ci.Send(koewirectx(t), &koewire.RPCResult{ID: req.ID, Result: map[string]any{"copied": true}}); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the second turn's tool call", waitTimeout, func() bool {
		return len(mcpCalls(t, out, prompt2)) == len(turn2)
	})
	if r := toolResult(t, mcpCalls(t, out, prompt2)[0]); r.IsError || !strings.Contains(r.text(), "iphone de prueba") {
		t.Errorf("copy_to_clipboard on the iPhone: %+v", r)
	}
	e.waitState(t, s.ID, "ready")

	// ---- koecode mcp outside every session: refused, nothing done ----
	res := mcpOutside(t, e, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"e2e","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"create_task","arguments":{"title":"Desde fuera","project":"Proyecto"}}}`)
	var outside struct {
		Result mcpToolResult `json:"result"`
	}
	if len(res) != 2 || json.Unmarshal([]byte(res[1]), &outside) != nil || !outside.Result.IsError || outside.Result.text() != mcp.NotInSession {
		t.Fatalf("koecode mcp outside a session: %v", res)
	}
	if n := len(call(t, c4, koewire.RPCTaskList,
		&koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: pid}).Tasks); n != 2 {
		t.Fatalf("%d tasks after the call from outside, want 2", n)
	}
	if strings.Contains(e.logs(), secret) {
		t.Fatalf("the engine's log holds the MCP secret")
	}
}
