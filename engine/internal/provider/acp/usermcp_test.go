// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/sessionmcp"
)

// session/new's mcpServers carry the user's stdio servers always, the
// HTTP ones only when the agent announces them, and KoeCode's; a skipped
// server is a status line once per session; a plan agent gets none.
func TestUserMCPServers(t *testing.T) {
	cfg := provider.SessionConfig{
		KoeCodeMCP: &provider.MCPServer{Command: "/k", Args: []string{"mcp"}},
		MCPServers: []provider.SessionMCPServer{
			{Name: "local", Enabled: true, Transport: provider.MCPStdio, Command: "srv", Env: map[string]string{"TOKEN": "t"}},
			{Name: "remote", Enabled: true, Transport: provider.MCPHTTP, URL: "https://x/mcp", Headers: map[string]string{"Authorization": "Bearer t"}},
		},
	}
	open := func(cfg provider.SessionConfig, caps agentCaps) *session {
		s := &session{ServerSession: agentkit.NewServerSession(cfg, nil, nil), agent: Agent{ID: "gemini", Name: "Gemini CLI"}, log: slog.New(slog.DiscardHandler)}
		s.caps = caps
		return s
	}
	names := func(s *session) string {
		b, _ := json.Marshal(s.mcpServers())
		return string(b)
	}
	s := open(cfg, agentCaps{})
	want := `[{"args":[],"command":"srv","env":[{"name":"TOKEN","value":"t"}],"name":"local"},{"args":["mcp"],"command":"/k","env":[],"name":"koecode"}]`
	if got := names(s); got != want {
		t.Fatalf("without http\n got %s\nwant %s", got, want)
	}
	names(s) // a resume: no second status line
	select {
	case ev := <-s.Events():
		if ev.Kind != provider.EvNotification || ev.Source != provider.StatusLineSource || ev.Error.Code != "mcp_server_skipped" {
			t.Fatalf("status line %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no status line")
	}
	select {
	case ev := <-s.Events():
		t.Fatalf("second status line %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}
	want = `[{"args":[],"command":"srv","env":[{"name":"TOKEN","value":"t"}],"name":"local"},{"type":"http","name":"remote","url":"https://x/mcp","headers":[{"name":"Authorization","value":"Bearer t"}]},{"args":["mcp"],"command":"/k","env":[],"name":"koecode"}]`
	if got := names(open(cfg, agentCaps{mcpHTTP: true})); got != want {
		t.Fatalf("with http\n got %s\nwant %s", got, want)
	}
}

// A tool of a user's MCP server asks through session/request_permission,
// as any of the agent's tools: a permission card the person answers, and
// «always» is the agent's allow_always.
func TestUserMCPToolPermission(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{ToolCall: &script.ToolCall{ID: "t1", Title: "mcp__github__create_issue", Kind: "other"}},
		permissionStep(`{"toolCallId":"t1"}`, false),
		{Text: "done"},
	}}}})
	s := r.mustOpen(provider.SessionConfig{MCPServers: []provider.SessionMCPServer{{Name: "github", Enabled: true, Transport: provider.MCPStdio, Command: "/usr/bin/true"}}})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "file it"}); err != nil {
		t.Fatal(err)
	}
	ask := until(t, s, provider.EvPermissionRequested)
	ev := ask[len(ask)-1]
	if ev.ToolCallID != "t1" || ev.ToolUseID == "" || ev.Tool != "mcp__github__create_issue" || !ev.AllowAlways {
		t.Fatalf("card %+v", ev)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ev.ToolUseID, Granted: true, Always: true}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	ans := script.Answers(t, r.log, "session/request_permission")
	if len(ans) != 1 || outcome(t, ans[0]) != "a2" {
		t.Fatalf("answers %+v", ans)
	}
	if news := script.Requests(t, r.log, "session/new"); len(news) != 1 || !json.Valid(news[0].Params) ||
		!strings.Contains(string(news[0].Params), `"name":"github"`) {
		t.Fatalf("session/new %+v", news)
	}
}

// session/new, load and resume carry the servers the engine resolves that
// are on: the folder's local copy in place of the user's server, the
// approved .mcp.json one, not the one the folder turned off.
func TestResolvedMCPServers(t *testing.T) {
	cfg := provider.SessionConfig{MCPServers: sessionmcp.Resolved(t)}
	s := &session{ServerSession: agentkit.NewServerSession(cfg, nil, nil), agent: Agent{ID: "gemini", Name: "Gemini CLI"}, log: slog.New(slog.DiscardHandler)}
	b, _ := json.Marshal(s.mcpServers())
	var got []struct {
		Name    string `json:"name"`
		Command string `json:"command"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	commands := map[string]string{}
	for _, g := range got {
		commands[g.Name] = g.Command
	}
	sessionmcp.Check(t, commands)
}
