// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"errors"
	"os"
	"testing"

	"koecode.ai/engine/internal/mcp"
	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// newMcpFixture is an engine whose registry has mcp.call; with session, this
// test process is a process of session s-1.
func newMcpFixture(t *testing.T, session bool) *fixture {
	f := newFixture(t, func(c *server.Config) {
		if session {
			c.SessionOf = func(pid int) (string, bool) { return "s-1", pid == os.Getpid() }
		}
	})
	mcptools.Register(f.srv.Registry(), mcptools.Deps{})
	return f
}

// koecode mcp's connection to the engine. A session's process gets the
// tool's result; once the engine is gone the call fails with a clear text,
// and the next one, with the engine back, works.
func TestKoecodeMcpOverTheSocket(t *testing.T) {
	f := newMcpFixture(t, true)
	e := &mcp.SocketEngine{Socket: f.socket, Version: "test"}
	t.Cleanup(func() { e.Close() })
	res, err := e.Call(ctxT(t), "list_tasks", map[string]any{})
	if err != nil || len(res.Content) == 0 {
		t.Fatalf("list_tasks from a session: %+v, %v", res, err)
	}
	// A tool outside the catalogue never runs.
	if _, err := e.Call(ctxT(t), "no_such_tool", nil); mcp.ErrorText("no_such_tool", err) != "Tool 'no_such_tool' is not available to this session." {
		t.Errorf("no_such_tool: %v", err)
	}
	// One outside the session's role (standard) answers the app's
	// text as an error result, never a success.
	if res, err := e.Call(ctxT(t), "delete_plan", map[string]any{"plan": "p"}); err != nil || res.IsError == nil || !*res.IsError ||
		*res.Content[0].Text != "Tool 'delete_plan' is not available to this session." {
		t.Errorf("delete_plan from a standard session: %+v, %v", res, err)
	}

	f.srv.Close()
	_, err = e.Call(ctxT(t), "list_tasks", nil)
	if err == nil {
		t.Fatal("a call with the engine stopped worked")
	}
	if text := mcp.ErrorText("list_tasks", err); text == mcp.NotInSession || text == "" {
		t.Errorf("engine stopped: %q", text)
	}

	// The engine is back (here, on another socket).
	g := newMcpFixture(t, true)
	e.Socket = g.socket
	if res, err := e.Call(ctxT(t), "list_tasks", nil); err != nil || len(res.Content) == 0 {
		t.Fatalf("after the engine came back: %+v, %v", res, err)
	}
	// Nothing listens: the call says the engine cannot be reached.
	e.Close()
	e.Socket = f.socket + ".none"
	_, err = e.Call(ctxT(t), "list_tasks", nil)
	var de *mcp.DialError
	if !errors.As(err, &de) {
		t.Fatalf("no engine: %v", err)
	}
}

// A local process that belongs to no session (role cli) is
// refused mcp.call, and koecode mcp tells the agent why.
func TestKoecodeMcpOutsideASession(t *testing.T) {
	f := newMcpFixture(t, false)
	e := &mcp.SocketEngine{Socket: f.socket}
	t.Cleanup(func() { e.Close() })
	_, err := e.Call(ctxT(t), "list_tasks", nil)
	var re *koewire.RPCError
	if !errors.As(err, &re) || re.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("cli: %v", err)
	}
	if mcp.ErrorText("list_tasks", err) != mcp.NotInSession {
		t.Errorf("text: %q", mcp.ErrorText("list_tasks", err))
	}
	// The same with the raw client.
	c, _ := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	if res := c.Call(koewire.MethodMcpCall, &koewire.McpCallParams{Tool: "list_tasks"}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Errorf("mcp.call by the local client: %+v", res)
	}
}
