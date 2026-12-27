// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/testbin"
)

// TestMain removes the test doubles the tests built (testbin).
func TestMain(m *testing.M) { testbin.Main(m) }

// client is a JSON-RPC client of a running fakecodex.
type client struct {
	t    *testing.T
	cmd  *exec.Cmd
	conn *jsonrpc.Conn
	log  string

	mu       sync.Mutex
	notes    []recordings.Message
	requests []string
	answers  map[string]any
	changed  chan struct{}
}

func (c *client) Notification(_ context.Context, method string, params json.RawMessage) {
	c.mu.Lock()
	c.notes = append(c.notes, recordings.Message{Method: method, Params: params})
	c.mu.Unlock()
	select {
	case c.changed <- struct{}{}:
	default:
	}
}

func (c *client) Request(_ context.Context, req *jsonrpc.Request) {
	c.mu.Lock()
	c.requests = append(c.requests, req.Method)
	a, ok := c.answers[req.Method]
	c.mu.Unlock()
	if !ok {
		_ = req.Fail(jsonrpc.CodeMethodNotFound, "not handled")
		return
	}
	_ = req.Reply(a)
}

func start(t *testing.T, dir, recording string, env ...string) *client {
	t.Helper()
	full, log := script.Env(dir, recording, env...)
	cmd := exec.Command(script.Build(t), "app-server")
	cmd.Dir = t.TempDir()
	cmd.Env = full
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, cmd: cmd, log: log, answers: map[string]any{}, changed: make(chan struct{}, 1)}
	c.conn = jsonrpc.New(stdout, stdin, jsonrpc.Options{Handler: c, Timeout: 10 * time.Second})
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})
	return c
}

func (c *client) call(method string, params any) json.RawMessage {
	c.t.Helper()
	var res json.RawMessage
	if err := c.conn.Call(context.Background(), method, params, &res); err != nil {
		c.t.Fatalf("%s: %v", method, err)
	}
	return res
}

func (c *client) open(cwd string) string {
	c.t.Helper()
	c.call("initialize", map[string]any{"clientInfo": map[string]any{"name": "test", "version": "0"}})
	if err := c.conn.Notify("initialized", nil); err != nil {
		c.t.Fatal(err)
	}
	var res struct {
		Thread struct{ ID, Cwd string } `json:"thread"`
	}
	_ = json.Unmarshal(c.call("thread/start", map[string]any{"cwd": cwd, "approvalPolicy": "untrusted", "sandbox": "workspace-write"}), &res)
	if res.Thread.ID == "" || strings.Contains(res.Thread.ID, "{{") || res.Thread.Cwd != cwd {
		c.t.Fatalf("thread/start: %+v", res)
	}
	return res.Thread.ID
}

// waitTurn waits for the n-th turn/completed and returns its status.
func (c *client) waitTurn(n int) string {
	c.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		c.mu.Lock()
		var statuses []string
		for _, m := range c.notes {
			if m.Method == "turn/completed" {
				var p struct {
					Turn struct{ Status string } `json:"turn"`
				}
				_ = json.Unmarshal(m.Params, &p)
				statuses = append(statuses, p.Turn.Status)
			}
		}
		c.mu.Unlock()
		if len(statuses) >= n {
			return statuses[n-1]
		}
		select {
		case <-c.changed:
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			c.t.Fatalf("no turn/completed #%d", n)
		}
	}
}

func (c *client) notifications(method string) []recordings.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []recordings.Message
	for _, m := range c.notes {
		if m.Method == method {
			out = append(out, m)
		}
	}
	return out
}

func TestVersion(t *testing.T) {
	bin := script.Build(t)
	out, err := exec.Command(bin, "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "codex-cli "+recordings.Version() {
		t.Fatalf("--version = %q, %v", out, err)
	}
	cmd := exec.Command(bin, "--version")
	cmd.Env = []string{script.EnvVersion + "=0.100.0"}
	out, err = cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != "codex-cli 0.100.0" {
		t.Fatalf("--version with %s = %q, %v", script.EnvVersion, out, err)
	}
}

func TestReplayApprovals(t *testing.T) {
	c := start(t, t.TempDir(), "command_edit")
	c.answers = map[string]any{
		"mcpServer/elicitation/request":         map[string]any{"action": "accept"},
		"item/commandExecution/requestApproval": map[string]any{"decision": "accept"},
		"item/fileChange/requestApproval":       map[string]any{"decision": "decline"},
	}
	cwd := "/work/project"
	thread := c.open(cwd)
	c.call("turn/start", map[string]any{"threadId": thread, "input": []any{map[string]any{"type": "text", "text": "go"}}})
	if s := c.waitTurn(1); s != "completed" {
		t.Fatalf("turn %s", s)
	}
	c.mu.Lock()
	got := strings.Join(c.requests, " ")
	c.mu.Unlock()
	if got != "mcpServer/elicitation/request item/commandExecution/requestApproval item/fileChange/requestApproval" {
		t.Errorf("server requests %s", got)
	}
	for _, m := range c.notifications("item/completed") {
		if strings.Contains(string(m.Params), "{{") {
			t.Errorf("a placeholder was not filled in: %s", m.Params)
		}
		if !strings.Contains(string(m.Params), `"threadId":"`+thread+`"`) {
			t.Errorf("item of another thread: %s", m.Params)
		}
	}
	var edited bool
	for _, m := range c.notifications("item/completed") {
		edited = edited || strings.Contains(string(m.Params), cwd+"/notes.txt")
	}
	if !edited {
		t.Error("the file change does not name the thread's folder")
	}
	// The log has every message the client sent, the answers included.
	var answers []string
	for _, r := range script.ReadLog(t, c.log) {
		if m := r.Decode(); m.IsResponse() {
			answers = append(answers, string(m.Result))
		}
	}
	if len(answers) != 3 || !strings.Contains(answers[2], "decline") {
		t.Errorf("logged answers %v", answers)
	}
}

func TestReplaySteerAndInterrupt(t *testing.T) {
	c := start(t, t.TempDir(), "steer_interrupt")
	thread := c.open("/work/p")
	var res struct {
		Turn struct{ ID string } `json:"turn"`
	}
	_ = json.Unmarshal(c.call("turn/start", map[string]any{"threadId": thread, "input": []any{}}), &res)
	// A steer of a turn that is not the active one fails as the real one.
	err := c.conn.Call(context.Background(), "turn/steer", map[string]any{"threadId": thread, "expectedTurnId": "not-the-turn", "input": []any{}}, nil)
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) || !strings.Contains(rpcErr.Message, "expected active turn id") {
		t.Fatalf("wrong steer: %v", err)
	}
	c.call("turn/steer", map[string]any{"threadId": thread, "expectedTurnId": res.Turn.ID, "input": []any{}})
	c.call("turn/interrupt", map[string]any{"threadId": thread, "turnId": res.Turn.ID})
	if s := c.waitTurn(1); s != "interrupted" {
		t.Fatalf("turn %s, want interrupted", s)
	}
	// The recorder's late steer is passed over; past the recording's last
	// step a turn gets the default answer.
	c.call("turn/start", map[string]any{"threadId": thread, "input": []any{}})
	if s := c.waitTurn(2); s != "completed" {
		t.Fatalf("second turn %s", s)
	}
}

func TestReplayHistoryOnly(t *testing.T) {
	c := start(t, t.TempDir(), "steer_interrupt_reopen")
	c.call("initialize", map[string]any{"clientInfo": map[string]any{"name": "test", "version": "0"}})
	var res struct {
		Thread struct {
			ID    string
			Turns []struct{ Status string }
		} `json:"thread"`
	}
	_ = json.Unmarshal(c.call("thread/read", map[string]any{"threadId": "th-1", "includeTurns": true}), &res)
	if res.Thread.ID != "th-1" || len(res.Thread.Turns) != 1 || res.Thread.Turns[0].Status != "interrupted" {
		t.Fatalf("thread/read: %+v", res)
	}
	var items struct {
		Data []struct {
			TurnID string `json:"turnId"`
		} `json:"data"`
	}
	_ = json.Unmarshal(c.call("thread/items/list", map[string]any{"threadId": "th-1"}), &items)
	if len(items.Data) == 0 {
		t.Fatal("thread/items/list is empty")
	}
	if m := script.Methods(t, c.log); strings.Join(m, " ") != "initialize thread/read thread/items/list" {
		t.Errorf("logged %v", m)
	}
}

func TestDefaultTurnsAreKept(t *testing.T) {
	dir := t.TempDir()
	c := start(t, dir, "")
	thread := c.open("/work/p")
	prompt := "hola «ñ»\n\"quoted\""
	c.call("turn/start", map[string]any{"threadId": thread, "clientUserMessageId": "m1", "input": []any{map[string]any{"type": "text", "text": prompt}}})
	if s := c.waitTurn(1); s != "completed" {
		t.Fatalf("turn %s", s)
	}
	var answer string
	for _, m := range c.notifications("item/completed") {
		var p struct {
			Item struct{ Type, Text string } `json:"item"`
		}
		_ = json.Unmarshal(m.Params, &p)
		if p.Item.Type == "agentMessage" {
			answer = p.Item.Text
		}
	}
	if answer != "echo: "+prompt {
		t.Errorf("answer %q", answer)
	}
	if got := script.Requests(t, c.log, "turn/start"); len(got) != 1 || !strings.Contains(string(got[0].Params), `hola «ñ»\n\"quoted\"`) {
		t.Errorf("logged turn/start %v", got)
	}

	// A new server of the same CODEX_HOME resumes the thread and reads it.
	c2 := start(t, dir, "")
	c2.call("initialize", map[string]any{"clientInfo": map[string]any{"name": "test", "version": "0"}})
	err := c2.conn.Call(context.Background(), "thread/resume", map[string]any{"threadId": "unknown"}, nil)
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) || !strings.Contains(rpcErr.Message, "no rollout found") {
		t.Fatalf("resume of an unknown thread: %v", err)
	}
	var read struct {
		Thread struct {
			Turns []struct{ Items []json.RawMessage } `json:"turns"`
		} `json:"thread"`
	}
	_ = json.Unmarshal(c2.call("thread/read", map[string]any{"threadId": thread, "includeTurns": true}), &read)
	if len(read.Thread.Turns) != 1 || len(read.Thread.Turns[0].Items) != 2 {
		t.Fatalf("thread/read %+v", read)
	}
	c2.call("thread/resume", map[string]any{"threadId": thread})
}

func TestModes(t *testing.T) {
	bin := script.Build(t)
	cmd := exec.Command(bin, "app-server")
	cmd.Env, _ = script.Env(t.TempDir(), "", script.EnvMode+"="+script.ModeFail)
	if err := cmd.Run(); err == nil {
		t.Error("mode fail did not fail")
	}

	c := start(t, t.TempDir(), "", script.EnvMode+"="+script.ModeDieOnTurn)
	thread := c.open("/w")
	_ = c.conn.Call(context.Background(), "turn/start", map[string]any{"threadId": thread, "input": []any{}}, nil)
	select {
	case <-c.conn.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not die on turn/start")
	}
}
