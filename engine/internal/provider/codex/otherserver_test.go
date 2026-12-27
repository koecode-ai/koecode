// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
)

// otherServerRecording is a turn where the user's github server asks
// for its create_issue tool, and again once answered.
func otherServerRecording(t *testing.T) string {
	req := func(id int, params string) string {
		b, _ := json.Marshal(map[string]any{"kind": "server", "message": map[string]any{"id": id, "method": "mcpServer/elicitation/request", "params": json.RawMessage(params)}})
		return string(b)
	}
	ask := `{"threadId":"{{thread}}","turnId":"t1","serverName":"github","mode":"form","message":"Allow the github MCP server to run tool \"create_issue\"?","requestedSchema":{"type":"object","properties":{}},"_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"create_issue","tool_params":{"title":"Bug"}}}`
	return writeRecording(t,
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		req(21, ask),
		// The second ask comes once the first is answered.
		`{"kind":"client","message":{"id":21,"result":{"action":"accept","content":{}}}}`,
		req(22, ask),
		`{"kind":"server","message":{"method":"turn/completed","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"completed","error":null}}}}`,
	)
}

// A user server's elicitation is a permission card of its tool with its
// params; «always» answers accept and is remembered for the session: the
// second ask of the same tool is accepted without a card.
func TestOtherServerElicitationAlways(t *testing.T) {
	r := newRig(t, otherServerRecording(t))
	s := r.mustOpen("s1", provider.SessionConfig{MCPServers: []provider.SessionMCPServer{{Name: "github", Enabled: true, Transport: provider.MCPStdio, Command: "/usr/bin/true"}}})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "file it"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvPermissionRequested)
	perm := evs[len(evs)-1]
	if perm.Tool != "mcp__github__create_issue" || perm.Permission.Text != `{"title":"Bug"}` || !perm.AllowAlways {
		t.Fatalf("card %+v", perm)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, Always: true, ToolUseID: perm.ToolUseID}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, provider.EvProcessingFinished)
	if n := len(permissions(evs)); n != 0 {
		t.Fatalf("the second ask was shown: %v", kinds(evs))
	}
	for _, id := range []string{"21", "22"} {
		if got := result(t, answer(t, r.log, id)); got != `{"action":"accept","content":{}}` {
			t.Errorf("request %s answered %s", id, got)
		}
	}
}

// A plan agent's elicitations of another server are declined without a
// card: nobody watches it, and it runs its role's tools only.
func TestOtherServerElicitationPlanAgent(t *testing.T) {
	r := newRig(t, otherServerRecording(t))
	s := r.mustOpen("s1", provider.SessionConfig{PlanAgent: &provider.PlanPolicy{}})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "file it"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	if n := len(permissions(evs)); n != 0 {
		t.Fatalf("a plan agent's ask was shown: %v", kinds(evs))
	}
	for _, id := range []string{"21", "22"} {
		if got := result(t, answer(t, r.log, id)); got != `{"action":"decline"}` {
			t.Errorf("request %s answered %s", id, got)
		}
	}
}
