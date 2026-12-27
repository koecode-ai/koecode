// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/stdiomcp"
	"koecode.ai/engine/internal/testutil/testbin"
)

// envMCP makes the test binary the MCP server TestMCP hands the fake,
// instead of running the tests: koecode, whose list_tasks answers the
// value of KC_SESSION in its environment.
const envMCP = "KOECODE_TEST_FAKEACP_MCP"

func TestMain(m *testing.M) {
	if os.Getenv(envMCP) != "" {
		stdiomcp.Server{Name: "koecode", Tools: []stdiomcp.Tool{{Name: "list_tasks"}},
			Call: func(string, map[string]any) string { return os.Getenv("KC_SESSION") }}.Serve(os.Stdin, os.Stdout)
		os.Exit(0)
	}
	testbin.Main(m)
}

// client is a test's ACP client of the fake: it answers the fake's
// requests as answers says and keeps the updates it gets.
type client struct {
	t    *testing.T
	cmd  *exec.Cmd
	conn *jsonrpc.Conn

	mu       sync.Mutex
	updates  []map[string]any
	requests []string
	answers  map[string]any
}

func (c *client) Notification(_ context.Context, method string, params json.RawMessage) {
	var p struct {
		Update map[string]any `json:"update"`
	}
	_ = json.Unmarshal(params, &p)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updates = append(c.updates, p.Update)
}

func (c *client) Request(_ context.Context, req *jsonrpc.Request) {
	c.mu.Lock()
	c.requests = append(c.requests, req.Method)
	ans, ok := c.answers[req.Method]
	c.mu.Unlock()
	if !ok {
		_ = req.Fail(jsonrpc.CodeMethodNotFound, "Method not found")
		return
	}
	if f, ok := ans.(func() any); ok {
		ans = f()
	}
	_ = req.Reply(ans)
}

func (c *client) kinds() []string {
	var out []string
	for _, u := range c.got() {
		out = append(out, u["sessionUpdate"].(string))
	}
	return out
}

// got is the updates so far.
func (c *client) got() []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.updates)
}

// wait is the updates once there are n (the handler gets them after the
// response that follows them may have come).
func (c *client) wait(n int) []map[string]any {
	c.t.Helper()
	testutil.Eventually(c.t, "the updates", 5*time.Second, func() bool { return len(c.got()) >= n })
	return c.got()
}

// start runs the fake with env and connects to it.
func start(t *testing.T, env []string, answers map[string]any) *client {
	t.Helper()
	cmd := exec.Command(script.Build(t), "--acp")
	cmd.Env = append(os.Environ(), env...)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, cmd: cmd, answers: answers}
	c.conn = jsonrpc.New(stdout, stdin, jsonrpc.Options{Handler: c, Version: "2.0", Timeout: 15 * time.Second})
	t.Cleanup(func() {
		stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return c
}

func (c *client) call(method string, params any) map[string]any {
	c.t.Helper()
	var res map[string]any
	if err := c.conn.Call(context.Background(), method, params, &res); err != nil {
		c.t.Fatalf("%s: %v", method, err)
	}
	return res
}

func (c *client) callErr(method string, params any) *jsonrpc.Error {
	c.t.Helper()
	err := c.conn.Call(context.Background(), method, params, nil)
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) {
		c.t.Fatalf("%s: %v, want a JSON-RPC error", method, err)
	}
	return rpcErr
}

func (c *client) open(cwd string, mcp ...any) string {
	c.t.Helper()
	c.call("initialize", map[string]any{"protocolVersion": 1})
	if mcp == nil {
		mcp = []any{}
	}
	return c.call("session/new", map[string]any{"cwd": cwd, "mcpServers": mcp})["sessionId"].(string)
}

func (c *client) prompt(id string, texts ...string) string {
	c.t.Helper()
	var blocks []any
	for _, t := range texts {
		blocks = append(blocks, map[string]any{"type": "text", "text": t})
	}
	return c.call("session/prompt", map[string]any{"sessionId": id, "prompt": blocks})["stopReason"].(string)
}

func TestEchoAndLoad(t *testing.T) {
	dir := t.TempDir()
	env, log := script.Env(t, dir, script.Script{})
	c := start(t, env, nil)
	init := c.call("initialize", map[string]any{"protocolVersion": 1})
	if init["protocolVersion"] != 1.0 {
		t.Fatalf("initialize: %v", init)
	}
	caps := init["agentCapabilities"].(map[string]any)
	if caps["loadSession"] != true || caps["sessionCapabilities"].(map[string]any)["resume"] == nil {
		t.Fatalf("capabilities: %v", caps)
	}
	id := c.call("session/new", map[string]any{"cwd": dir, "mcpServers": []any{}})["sessionId"].(string)
	if got := c.prompt(id, "hello", "<context>voice</context>"); got != "end_turn" {
		t.Fatalf("stopReason %q", got)
	}
	c.wait(1)
	if k := c.kinds(); !slices.Equal(k, []string{"agent_message_chunk"}) {
		t.Fatalf("updates %v", k)
	}
	if got := c.callErr("session/close", map[string]any{"sessionId": id}); got.Code != jsonrpc.CodeMethodNotFound {
		t.Fatalf("session/close: %v", got)
	}
	if m := script.Methods(t, log); !slices.Equal(m, []string{"initialize", "session/new", "session/prompt", "session/close"}) {
		t.Fatalf("methods %v", m)
	}

	// A new process of the same home loads the conversation.
	c2 := start(t, env, nil)
	c2.call("initialize", map[string]any{"protocolVersion": 1})
	c2.call("session/load", map[string]any{"sessionId": id, "cwd": dir, "mcpServers": []any{}})
	want := []string{"user_message_chunk", "user_message_chunk", "agent_message_chunk"}
	loaded := c2.wait(3)
	if k := c2.kinds(); !slices.Equal(k, want) {
		t.Fatalf("loaded %v, want %v", k, want)
	}
	if text := loaded[2]["content"].(map[string]any)["text"]; text != "echo: hello" {
		t.Fatalf("reply %v", text)
	}
	c2.call("session/resume", map[string]any{"sessionId": id, "cwd": dir})
	if got := c2.callErr("session/load", map[string]any{"sessionId": "nope", "cwd": dir, "mcpServers": []any{}}); got.Code != codeResourceNotFound {
		t.Fatalf("unknown session: %v", got)
	}
}

func TestInitializeAndAuth(t *testing.T) {
	dir := t.TempDir()
	env, _ := script.Env(t, dir, script.Script{ProtocolVersion: 2, NoLoad: true, NoResume: true, SystemPrompt: true, AuthRequired: true})
	c := start(t, env, nil)
	init := c.call("initialize", map[string]any{"protocolVersion": 1})
	caps := init["agentCapabilities"].(map[string]any)
	sc := caps["sessionCapabilities"].(map[string]any)
	if init["protocolVersion"] != 2.0 || caps["loadSession"] != false || sc["resume"] != nil || sc["systemPrompt"] == nil {
		t.Fatalf("initialize: %v", init)
	}
	if got := c.callErr("session/new", map[string]any{"cwd": dir, "mcpServers": []any{}}); got.Code != codeAuthRequired {
		t.Fatalf("session/new: %v", got)
	}
	for _, m := range []string{"session/load", "session/resume"} {
		if got := c.callErr(m, map[string]any{"sessionId": "x", "cwd": dir}); got.Code != jsonrpc.CodeMethodNotFound {
			t.Fatalf("%s: %v", m, got)
		}
	}
}

func TestAnswersAndExit(t *testing.T) {
	dir := t.TempDir()
	env, _ := script.Env(t, dir, script.Script{
		Banner: []string{"Loaded cached credentials."},
		Answers: map[string]script.Answer{
			"session/set_config_option": {Error: &script.Error{Code: -32602, Message: "bad option"}},
			"session/close":             {Result: json.RawMessage(`{"closed":true}`)},
			"session/prompt":            {Exit: script.Int(7)},
		},
	})
	c := start(t, env, nil)
	id := c.open(dir)
	if got := c.callErr("session/set_config_option", map[string]any{"sessionId": id}); got.Code != -32602 || got.Message != "bad option" {
		t.Fatalf("set_config_option: %v", got)
	}
	if got := c.call("session/close", map[string]any{"sessionId": id}); got["closed"] != true {
		t.Fatalf("session/close: %v", got)
	}
	_ = c.conn.Call(context.Background(), "session/prompt", map[string]any{"sessionId": id, "prompt": []any{}}, nil)
	<-c.conn.Done()
	err := c.cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("exit: %v", err)
	}
}

func TestTurnUpdates(t *testing.T) {
	dir := t.TempDir()
	old := "a\n"
	env, _ := script.Env(t, dir, script.Script{
		Modes: json.RawMessage(`{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"},{"id":"plan","name":"Plan"}]}`),
		Turns: []script.Turn{{When: "edit", Steps: []script.Step{
			{Thought: "thinking"},
			{Plan: json.RawMessage(`[{"content":"step","priority":"high","status":"pending"}]`)},
			{Text: "Editing ", MessageID: "m1"},
			{Text: "now."},
			{Stdout: "not json-rpc"},
			{ToolCall: &script.ToolCall{ID: "t1", Title: "Edit main.go", Kind: "edit", Paths: []string{"{{cwd}}/main.go"}}},
			{ToolUpdate: &script.ToolCall{ID: "t1", Status: "completed", Diff: &script.Diff{Path: "{{cwd}}/main.go", OldText: &old, NewText: "b\n"}}},
			{Update: json.RawMessage(`{"sessionUpdate":"usage_update","used":1,"size":2}`)},
		}}},
	})
	c := start(t, env, nil)
	id := c.open(dir)
	c.call("session/set_mode", map[string]any{"sessionId": id, "modeId": "plan"})
	if got := c.prompt(id, "please edit"); got != "end_turn" {
		t.Fatalf("stopReason %q", got)
	}
	want := []string{"current_mode_update", "agent_thought_chunk", "plan", "agent_message_chunk", "agent_message_chunk", "tool_call", "tool_call_update", "usage_update"}
	ups := c.wait(len(want))
	if k := c.kinds(); !slices.Equal(k, want) {
		t.Fatalf("updates %v, want %v", k, want)
	}
	if ups[3]["messageId"] != "m1" || ups[4]["messageId"] != nil {
		t.Fatalf("messageIds %v %v", ups[3], ups[4])
	}
	diff := ups[6]["content"].([]any)[0].(map[string]any)
	if diff["type"] != "diff" || diff["path"] != filepath.Join(dir, "main.go") || diff["oldText"] != old {
		t.Fatalf("diff %v", diff)
	}
	// The When of the played turn is used up: the next prompt echoes.
	c.prompt(id, "edit again")
	ups = c.wait(len(want) + 1)
	if last := ups[len(ups)-1]; last["content"].(map[string]any)["text"] != "echo: edit again" {
		t.Fatalf("second turn %v", last)
	}
}

func TestClientRequests(t *testing.T) {
	dir := t.TempDir()
	permission := json.RawMessage(`{"toolCall":{"toolCallId":"t1","title":"mcp__koecode__list_tasks"},"options":[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"reject","name":"Reject","kind":"reject_once"}]}`)
	env, log := script.Env(t, dir, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{Request: &script.Request{Method: "session/request_permission", Params: permission}},
		{Request: &script.Request{Method: "fs/read_text_file", Params: json.RawMessage(`{"path":"{{cwd}}/a.txt","line":2,"limit":1}`)}},
		{Request: &script.Request{Method: "terminal/create", Params: json.RawMessage(`{"command":"echo","args":["hi"],"outputByteLimit":10}`)}},
		{Request: &script.Request{Method: "terminal/output", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "elicitation/create", Params: json.RawMessage(`{"message":"?"}`)}},
	}}}})
	c := start(t, env, map[string]any{
		"session/request_permission": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "allow"}},
		"fs/read_text_file":          map[string]any{"content": "two"},
		"terminal/create":            map[string]any{"terminalId": "term-9"},
		"terminal/output":            map[string]any{"output": "hi\n", "truncated": false},
	})
	id := c.open(dir)
	c.prompt(id, "go")
	want := []string{"session/request_permission", "fs/read_text_file", "terminal/create", "terminal/output", "elicitation/create"}
	c.mu.Lock()
	requests := slices.Clone(c.requests)
	c.mu.Unlock()
	if !slices.Equal(requests, want) {
		t.Fatalf("requests %v", requests)
	}
	read := script.Answers(t, log, "fs/read_text_file")
	var params struct{ Path, SessionID string }
	if len(read) == 1 {
		_ = json.Unmarshal(read[0].Params, &params)
	}
	if len(read) != 1 || params.Path != filepath.Join(dir, "a.txt") || params.SessionID != id || !strings.Contains(string(read[0].Result), "two") {
		t.Fatalf("fs answer %+v", read)
	}
	out := script.Answers(t, log, "terminal/output")
	if len(out) != 1 || !strings.Contains(string(out[0].Params), `"terminalId":"term-9"`) {
		t.Fatalf("terminal/output %+v", out)
	}
	el := script.Answers(t, log, "elicitation/create")
	if len(el) != 1 || el[0].Error == nil || el[0].Error.Code != jsonrpc.CodeMethodNotFound {
		t.Fatalf("elicitation %+v", el)
	}
}

func TestCancelWhileAsking(t *testing.T) {
	dir := t.TempDir()
	env, log := script.Env(t, dir, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{Text: "part"},
		{Request: &script.Request{Method: "session/request_permission", Params: json.RawMessage(`{"toolCall":{"toolCallId":"t1"},"options":[]}`)}},
		{Text: "never sent"},
	}}}})
	var c *client
	var id string
	// The client cancels the turn while the permission is open, and
	// answers it "cancelled", as ACP says.
	c = start(t, env, map[string]any{"session/request_permission": func() any {
		_ = c.conn.Notify("session/cancel", map[string]any{"sessionId": id})
		return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}
	}})
	id = c.open(dir)
	if got := c.prompt(id, "go"); got != "cancelled" {
		t.Fatalf("stopReason %q", got)
	}
	if k := c.kinds(); slices.Contains(k, "tool_call") || len(c.wait(1)) != 1 {
		t.Fatalf("updates after the cancel: %v", k)
	}
	if n := len(script.Requests(t, log, "session/cancel")); n != 1 {
		t.Fatalf("%d cancels logged", n)
	}
}

func TestMCP(t *testing.T) {
	dir := t.TempDir()
	env, log := script.Env(t, dir, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{MCP: &script.MCP{Calls: []script.MCPCall{{Name: "list_tasks"}}}},
		{MCP: &script.MCP{Server: "other"}},
	}}}})
	c := start(t, env, nil)
	id := c.open(dir, map[string]any{"name": "koecode", "command": os.Args[0], "args": []string{}, "env": []any{
		map[string]any{"name": "KC_SESSION", "value": "s-1"}, map[string]any{"name": envMCP, "value": "1"},
	}})
	c.prompt(id, "go")
	x := script.MCPExchanges(t, log)
	if len(x) != 4 {
		t.Fatalf("exchanges %+v", x)
	}
	if x[2].Method != "tools/call" || x[2].Tool != "list_tasks" || !strings.Contains(string(x[2].Result), "s-1") || x[2].SessionID != id {
		t.Fatalf("tools/call %+v", x[2])
	}
	if x[3].Method != "start" || x[3].Failure == "" {
		t.Fatalf("missing server %+v", x[3])
	}
}

func TestRepliesScripts(t *testing.T) {
	for _, ids := range []bool{true, false} {
		for _, s := range []providertest.Script{providertest.ScriptChunked, providertest.ScriptToolBetween, providertest.ScriptCut} {
			sc, err := script.Replies(s, ids)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			env, _ := script.Env(t, dir, sc)
			c := start(t, env, nil)
			id := c.open(dir)
			done := make(chan string, 1)
			go func() { done <- c.prompt(id, "go") }()
			if s == providertest.ScriptCut {
				testutil.Eventually(t, "the cut part", 5*time.Second, func() bool { return len(c.kinds()) > 0 })
				_ = c.conn.Notify("session/cancel", map[string]any{"sessionId": id})
			}
			stop := <-done
			n := map[providertest.Script]int{providertest.ScriptChunked: providertest.MinChunks, providertest.ScriptToolBetween: 4, providertest.ScriptCut: 1}[s]
			var text strings.Builder
			chunks := 0
			for _, u := range c.wait(n) {
				if u["sessionUpdate"] == "agent_message_chunk" {
					chunks++
					text.WriteString(u["content"].(map[string]any)["text"].(string))
					if (u["messageId"] != nil) != ids {
						t.Errorf("%s ids=%v: chunk %v", s, ids, u)
					}
				}
			}
			switch s {
			case providertest.ScriptChunked:
				if text.String() != providertest.ChunkedReply || chunks < providertest.MinChunks || stop != "end_turn" {
					t.Errorf("chunked: %q in %d, %s", text.String(), chunks, stop)
				}
			case providertest.ScriptToolBetween:
				if text.String() != providertest.ToolBetween[0]+providertest.ToolBetween[1] || !slices.Contains(c.kinds(), "tool_call_update") {
					t.Errorf("tool-between: %q %v", text.String(), c.kinds())
				}
			case providertest.ScriptCut:
				if text.String() != script.CutText || stop != "cancelled" {
					t.Errorf("cut: %q, %s", text.String(), stop)
				}
			}
		}
	}
	if _, err := script.Replies("other", true); err == nil {
		t.Fatal("an unknown script has no error")
	}
}

// TestIgnoreCancel: an agent that ignores session/cancel never answers the
// cancelled prompt; the prompts it answers are logged with its process.
func TestIgnoreCancel(t *testing.T) {
	dir := t.TempDir()
	env, log := script.Env(t, dir, script.Script{IgnoreCancel: true, Turns: []script.Turn{
		{When: "stuck", Steps: []script.Step{{Text: "working"}, {WaitCancel: true}}},
	}})
	c := start(t, env, nil)
	id := c.open(dir)
	if got := c.prompt(id, "hello"); got != "end_turn" {
		t.Fatalf("stopReason %q", got)
	}
	replies := script.Replied(t, log, "session/prompt")
	if len(replies) != 1 || replies[0].PID != c.cmd.Process.Pid || !strings.Contains(string(replies[0].Reply.Result), "end_turn") {
		t.Fatalf("replies %+v, want one end_turn of pid %d", replies, c.cmd.Process.Pid)
	}

	stuck := make(chan error, 1)
	go func() {
		stuck <- c.conn.Call(context.Background(), "session/prompt", map[string]any{
			"sessionId": id, "prompt": []any{map[string]any{"type": "text", "text": "stuck"}},
		}, nil)
	}()
	c.wait(2)
	if err := c.conn.Notify("session/cancel", map[string]any{"sessionId": id}); err != nil {
		t.Fatal(err)
	}
	// The fake handles what it reads in order: once a request after the
	// cancel is answered, the cancel was handled.
	c.call("initialize", map[string]any{"protocolVersion": 1})
	select {
	case err := <-stuck:
		t.Fatalf("the cancelled prompt was answered: %v", err)
	default:
	}
	if n := len(script.Replied(t, log, "session/prompt")); n != 1 {
		t.Fatalf("%d prompt answers logged, want 1", n)
	}
	if n := len(script.Requests(t, log, "session/cancel")); n != 1 {
		t.Fatalf("%d cancels logged", n)
	}
	_ = c.cmd.Process.Kill()
	if err := <-stuck; !errors.Is(err, jsonrpc.ErrClosed) {
		t.Fatalf("the cancelled prompt ended with %v, want the connection closed", err)
	}
}
