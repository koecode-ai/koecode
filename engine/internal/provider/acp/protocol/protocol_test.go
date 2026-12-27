// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package protocol

import (
	"encoding/json"
	"testing"
)

// A session/update decodes to its variant, with the fields of the type
// the variant's allOf refers to (ContentChunk, ToolCall…).
func TestSessionUpdateUnion(t *testing.T) {
	var n SessionNotification
	raw := `{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","messageId":"m1","content":{"type":"text","text":"hola"}}}`
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		t.Fatal(err)
	}
	if n.SessionID != "s1" || n.Update.SessionUpdate != SessionUpdateSessionUpdateAgentMessageChunk {
		t.Fatalf("%+v", n)
	}
	chunk, ok := n.Update.AsSessionUpdateAgentMessageChunk()
	if !ok || chunk.MessageID == nil || *chunk.MessageID != "m1" {
		t.Fatalf("%+v %v", chunk, ok)
	}
	text, ok := chunk.Content.AsContentBlockText()
	if !ok || text.Text != "hola" {
		t.Fatalf("%+v %v", text, ok)
	}
	if _, ok := n.Update.AsSessionUpdateToolCall(); ok {
		t.Fatal("decoded as another variant")
	}

	raw = `{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Edit","kind":"edit","status":"pending","content":[{"type":"diff","path":"/p/a.go","oldText":null,"newText":"x"}]}`
	var u SessionUpdate
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	call, ok := u.AsSessionUpdateToolCall()
	if !ok || call.ToolCallID != "t1" || call.Title != "Edit" || call.Kind == nil || *call.Kind != ToolKindEdit || len(call.Content) != 1 {
		t.Fatalf("%+v %v", call, ok)
	}
	diff, ok := call.Content[0].AsToolCallContentDiff()
	if !ok || diff.Path != "/p/a.go" || diff.OldText != nil || diff.NewText != "x" {
		t.Fatalf("%+v %v", diff, ok)
	}

	// An update this schema does not know keeps its tag and value.
	if err := json.Unmarshal([]byte(`{"sessionUpdate":"future_thing","x":1}`), &u); err != nil {
		t.Fatal(err)
	}
	if u.SessionUpdate != "future_thing" || string(u.Raw) != `{"sessionUpdate":"future_thing","x":1}` {
		t.Fatalf("%+v", u)
	}
}

// A content block and a tool call's content are built with their tag set,
// and an unset union is left out.
func TestContentUnions(t *testing.T) {
	p := PromptRequest{SessionID: "s1", Prompt: []ContentBlock{ContentBlockText{Text: "hola"}.ContentBlock()}}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	_ = json.Unmarshal(b, &back)
	first := back["prompt"].([]any)[0].(map[string]any)
	if first["type"] != "text" || first["text"] != "hola" || back["sessionId"] != "s1" {
		t.Fatalf("%s", b)
	}

	c := ToolCallContentTerminal{TerminalID: "term1"}.ToolCallContent()
	if c.Type != ToolCallContentTypeTerminal {
		t.Fatalf("%+v", c)
	}
	b, _ = json.Marshal(c)
	if string(b) != `{"terminalId":"term1","type":"terminal"}` {
		t.Fatalf("%s", b)
	}
	b, _ = json.Marshal(ToolCallContentContent{Content: ContentBlockText{Text: "out"}.ContentBlock()}.ToolCallContent())
	var tc ToolCallContent
	if err := json.Unmarshal(b, &tc); err != nil {
		t.Fatal(err)
	}
	inner, ok := tc.AsToolCallContentContent()
	if !ok {
		t.Fatalf("%s", b)
	}
	if text, ok := inner.Content.AsContentBlockText(); !ok || text.Text != "out" {
		t.Fatalf("%s", b)
	}

	// A wrapped variant built from SessionUpdate's own tag field.
	u := SessionUpdateAgentMessageChunk{Content: ContentBlockText{Text: "x"}.ContentBlock()}.ToSessionUpdate()
	b, _ = json.Marshal(SessionNotification{SessionID: "s1", Update: u})
	if string(b) != `{"sessionId":"s1","update":{"content":{"text":"x","type":"text"},"sessionUpdate":"agent_message_chunk"}}` {
		t.Fatalf("%s", b)
	}
}

// A permission outcome tells cancelled from selected, and the engine's
// own MCP server goes as a stdio server.
func TestPermissionOutcomeAndMcpServer(t *testing.T) {
	b, _ := json.Marshal(RequestPermissionResponse{Outcome: RequestPermissionOutcomeSelected{OptionID: "allow"}.RequestPermissionOutcome()})
	if string(b) != `{"outcome":{"optionId":"allow","outcome":"selected"}}` {
		t.Fatalf("%s", b)
	}
	b, _ = json.Marshal(RequestPermissionResponse{Outcome: RequestPermissionOutcomeCancelled{}.RequestPermissionOutcome()})
	if string(b) != `{"outcome":{"outcome":"cancelled"}}` {
		t.Fatalf("%s", b)
	}
	s := NewMcpServer(McpServerStdio{Name: "koecode", Command: "/bin/koecode", Args: []string{"mcp"}, Env: []EnvVariable{}})
	b, _ = json.Marshal(NewSessionRequest{Cwd: "/p", McpServers: []McpServer{s}})
	if string(b) != `{"cwd":"/p","mcpServers":[{"args":["mcp"],"command":"/bin/koecode","env":[],"name":"koecode"}]}` {
		t.Fatalf("%s", b)
	}
}
