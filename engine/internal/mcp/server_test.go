// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/wire/koewire"
)

// fakeEngine answers mcp.call from a function and records the calls.
type fakeEngine struct {
	mu    sync.Mutex
	calls []string
	fn    func(ctx context.Context, tool string, args map[string]any) (*koewire.McpCallResult, error)
}

func (e *fakeEngine) Call(ctx context.Context, tool string, args map[string]any) (*koewire.McpCallResult, error) {
	e.mu.Lock()
	e.calls = append(e.calls, tool)
	fn := e.fn
	e.mu.Unlock()
	return fn(ctx, tool, args)
}

func (e *fakeEngine) called() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.calls...)
}

// mcpClient is the agent's side of a Serve.
type mcpClient struct {
	t    *testing.T
	in   *io.PipeWriter
	out  *bufio.Reader
	done chan error
}

func startServer(t *testing.T, e Engine) *mcpClient {
	t.Helper()
	return startServerAs(t, e, "")
}

// startServerAs starts a Serve whose KOECODE_SESSION_ROLE is role.
func startServerAs(t *testing.T, e Engine, role catalog.Role) *mcpClient {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &mcpClient{t: t, in: inW, out: bufio.NewReader(outR), done: make(chan error, 1)}
	go func() {
		err := Serve(context.Background(), inR, outW, Options{Engine: e, Version: "1.2.3", Role: role})
		outW.Close()
		c.done <- err
	}()
	t.Cleanup(func() {
		inW.Close()
		select {
		case <-c.done:
		case <-time.After(5 * time.Second):
			t.Error("Serve did not end when its input did")
		}
	})
	return c
}

func (c *mcpClient) send(msg string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, msg+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

type reply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

func (c *mcpClient) read() reply {
	c.t.Helper()
	type res struct {
		line string
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		line, err := c.out.ReadString('\n')
		ch <- res{line, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			c.t.Fatal(r.err)
		}
		var rep reply
		if err := json.Unmarshal([]byte(r.line), &rep); err != nil {
			c.t.Fatalf("%v: %q", err, r.line)
		}
		if rep.JSONRPC != "2.0" {
			c.t.Fatalf("jsonrpc %q", rep.JSONRPC)
		}
		return rep
	case <-time.After(5 * time.Second):
		c.t.Fatal("no answer from the MCP server")
	}
	return reply{}
}

func (c *mcpClient) call(name string, args any) callResult {
	c.t.Helper()
	params, _ := json.Marshal(map[string]any{"name": name, "arguments": args})
	c.send(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":` + string(params) + `}`)
	rep := c.read()
	if rep.Error != nil || string(rep.ID) != "7" {
		c.t.Fatalf("tools/call %s: %+v", name, rep)
	}
	var r callResult
	if err := json.Unmarshal(rep.Result, &r); err != nil {
		c.t.Fatal(err)
	}
	return r
}

func text(s string) *koewire.McpCallResult {
	return &koewire.McpCallResult{Content: []koewire.McpContent{{Type: koewire.McpContentTypeText, Text: &s}}}
}

func TestInitializeAndToolsList(t *testing.T) {
	e := &fakeEngine{fn: func(context.Context, string, map[string]any) (*koewire.McpCallResult, error) {
		return nil, errors.New("not called")
	}}
	c := startServer(t, e)
	c.send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"claude-code","version":"2"}}}`)
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
		Capabilities    struct {
			Tools *struct {
				ListChanged bool `json:"listChanged"`
			} `json:"tools"`
		} `json:"capabilities"`
		ServerInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
		Instructions string `json:"instructions"`
	}
	rep := c.read()
	if err := json.Unmarshal(rep.Result, &init); err != nil || string(rep.ID) != "1" {
		t.Fatalf("initialize: %+v (%v)", rep, err)
	}
	if init.ProtocolVersion != "2025-03-26" || init.Capabilities.Tools == nil || init.ServerInfo.Name != "koecode" ||
		init.ServerInfo.Version != "1.2.3" || init.Instructions != catalog.Instructions {
		t.Errorf("initialize: %+v", init)
	}
	c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)

	// A version it does not know gets the newest.
	c.send(`{"jsonrpc":"2.0","id":"x","method":"initialize","params":{"protocolVersion":"2099-01-01"}}`)
	if err := json.Unmarshal(c.read().Result, &init); err != nil || init.ProtocolVersion != protocolVersions[len(protocolVersions)-1] {
		t.Errorf("initialize with an unknown version: %+v (%v)", init, err)
	}

	c.send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	var list struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(c.read().Result, &list); err != nil {
		t.Fatal(err)
	}
	// A session with no role sees the standard tools.
	if len(list.Tools) != len(catalog.Tools())-28 {
		t.Fatalf("%d tools", len(list.Tools))
	}
	for i, tool := range catalog.ForRole(catalog.RoleStandard) {
		got := list.Tools[i]
		var want bytes.Buffer
		if err := json.Compact(&want, tool.InputSchema); err != nil {
			t.Fatal(err)
		}
		if got.Name != tool.Name || got.Description != tool.Description || string(got.InputSchema) != want.String() {
			t.Errorf("tool %d: %s, want %s", i, got.Name, tool.Name)
		}
	}

	c.send(`{"jsonrpc":"2.0","id":3,"method":"ping"}`)
	if rep := c.read(); rep.Error != nil || string(rep.ID) != "3" {
		t.Errorf("ping: %+v", rep)
	}
	c.send(`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`)
	if rep := c.read(); rep.Error == nil || rep.Error.Code != codeMethodNotFound {
		t.Errorf("resources/list: %+v", rep)
	}
	c.send(`not json`)
	if rep := c.read(); rep.Error == nil || rep.Error.Code != codeParseError {
		t.Errorf("not json: %+v", rep)
	}
	if calls := e.called(); len(calls) != 0 {
		t.Errorf("the engine was called: %v", calls)
	}
}

// A tool outside the catalogue and arguments that do not fit fail without
// reaching the engine; the server goes on.
func TestCallsCheckedBeforeTheEngine(t *testing.T) {
	e := &fakeEngine{fn: func(_ context.Context, tool string, args map[string]any) (*koewire.McpCallResult, error) {
		return text("Task created: " + args["title"].(string)), nil
	}}
	c := startServer(t, e)
	if r := c.call("post_decision", map[string]any{}); !r.IsError || r.Content[0].Text != "Tool 'post_decision' is not available to this session." {
		t.Errorf("post_decision: %+v", r)
	}
	if r := c.call("create_task", map[string]any{}); !r.IsError || r.Content[0].Text != "Missing required parameter: title" {
		t.Errorf("create_task without title: %+v", r)
	}
	if r := c.call("create_task", map[string]any{"title": 5}); !r.IsError || !strings.Contains(r.Content[0].Text, "'title'") {
		t.Errorf("create_task with a number: %+v", r)
	}
	if calls := e.called(); len(calls) != 0 {
		t.Fatalf("the engine was called: %v", calls)
	}
	if r := c.call("create_task", map[string]any{"title": "Login"}); r.IsError || r.Content[0].Type != "text" || r.Content[0].Text != "Task created: Login" {
		t.Errorf("create_task: %+v", r)
	}
}

// KOECODE_SESSION_ROLE filters tools/list and tools/call; a tool outside the
// role never reaches the engine.
func TestRoleFiltersTheCatalogue(t *testing.T) {
	e := &fakeEngine{fn: func(_ context.Context, tool string, _ map[string]any) (*koewire.McpCallResult, error) {
		return text(tool + " ran"), nil
	}}
	list := func(c *mcpClient) []string {
		t.Helper()
		c.send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		var l struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		rep := c.read()
		if err := json.Unmarshal(rep.Result, &l); err != nil || l.Tools == nil {
			t.Fatalf("tools/list: %s (%v)", rep.Result, err)
		}
		var names []string
		for _, tool := range l.Tools {
			names = append(names, tool.Name)
		}
		return names
	}
	for _, role := range []catalog.Role{catalog.RoleStandard, catalog.RoleOrchestrator, catalog.RoleWorker, catalog.RoleReviewer, catalog.RoleContractWriter, "admin"} {
		c := startServerAs(t, e, role)
		got := list(c)
		var want []string
		for _, tool := range catalog.ForRole(role) {
			want = append(want, tool.Name)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: tools/list %v, want %v", role, got, want)
		}
		// The guide is for the user's sessions and Koe, not for the plan agents.
		if guide := role == catalog.RoleStandard || role == catalog.RoleOrchestrator; slices.Contains(got, "app_guide") != guide {
			t.Errorf("%s: app_guide in tools/list %v, want %v", role, !guide, guide)
		}
		for _, tool := range []string{"delete_plan", "get_plan", "create_task", "list_projects", "answer_step"} {
			r := c.call(tool, map[string]any{"plan": "p", "title": "t", "step": "1", "answer": "a"})
			if _, allowed := catalog.LookupForRole(role, tool); allowed {
				if r.IsError || r.Content[0].Text != tool+" ran" {
					t.Errorf("%s calling %s: %+v", role, tool, r)
				}
			} else if !r.IsError || r.Content[0].Text != catalog.NotAvailable(tool) {
				t.Errorf("%s calling %s: %+v", role, tool, r)
			}
		}
	}
	// What each role reached: only its own tools.
	want := []string{
		"get_plan", "create_task", "answer_step", // standard
		"delete_plan", "get_plan", "create_task", "list_projects", "answer_step", // orchestrator
		"get_plan", "get_plan", // worker and contract writer
	}
	if got := e.called(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("the engine ran %v, want %v", got, want)
	}
}

// The engine's answer reaches the agent as it is: text, images, is_error.
func TestEngineResults(t *testing.T) {
	yes := true
	data, mime := "iVBORw0KGgo=", "image/png"
	e := &fakeEngine{fn: func(_ context.Context, tool string, _ map[string]any) (*koewire.McpCallResult, error) {
		switch tool {
		case "webview_screenshot":
			return &koewire.McpCallResult{Content: []koewire.McpContent{{Type: koewire.McpContentTypeImage, Data: &data, MimeType: &mime}}}, nil
		case "delete_task":
			r := text("Task not found: x")
			r.IsError = &yes
			return r, nil
		case "list_sessions":
			return nil, &koewire.RPCError{Code: koewire.RPCErrorCodeUnauthorized, Message: "not a session"}
		case "list_tasks":
			return nil, &koewire.RPCError{Code: koewire.RPCErrorCodeInternal, Message: "internal error"}
		}
		return nil, errors.New("connection reset")
	}}
	c := startServer(t, e)
	if r := c.call("webview_screenshot", nil); r.IsError || len(r.Content) != 1 || r.Content[0].Type != "image" || r.Content[0].Data != data || r.Content[0].MimeType != mime {
		t.Errorf("screenshot: %+v", r)
	}
	if r := c.call("delete_task", map[string]any{"task_id": "x"}); !r.IsError || r.Content[0].Text != "Task not found: x" {
		t.Errorf("delete_task: %+v", r)
	}
	// A process outside every session.
	if r := c.call("list_sessions", nil); !r.IsError || r.Content[0].Text != NotInSession {
		t.Errorf("list_sessions outside a session: %+v", r)
	}
	if r := c.call("list_tasks", nil); !r.IsError || r.Content[0].Text != "Tool 'list_tasks' failed: internal error" {
		t.Errorf("list_tasks: %+v", r)
	}
	if r := c.call("get_editor_state", nil); !r.IsError || !strings.Contains(r.Content[0].Text, "connection reset") {
		t.Errorf("get_editor_state: %+v", r)
	}
}

// Calls run concurrently: a slow one does not hold the next.
func TestConcurrentCalls(t *testing.T) {
	release := make(chan struct{})
	e := &fakeEngine{fn: func(ctx context.Context, tool string, _ map[string]any) (*koewire.McpCallResult, error) {
		if tool == "webview_screenshot" {
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return text(tool), nil
	}}
	c := startServer(t, e)
	c.send(`{"jsonrpc":"2.0","id":"slow","method":"tools/call","params":{"name":"webview_screenshot"}}`)
	c.send(`{"jsonrpc":"2.0","id":"fast","method":"tools/call","params":{"name":"list_tasks"}}`)
	if rep := c.read(); string(rep.ID) != `"fast"` {
		t.Fatalf("first answer: %+v", rep)
	}
	close(release)
	if rep := c.read(); string(rep.ID) != `"slow"` {
		t.Fatalf("second answer: %+v", rep)
	}
	// A cancelled call ends.
	c.send(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"webview_screenshot"}}`)
	c.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":9}}`)
	// (release is closed: it may also finish first; either way it answers.)
	if rep := c.read(); string(rep.ID) != "9" {
		t.Fatalf("cancelled call: %+v", rep)
	}
}
