// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fakekit

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"time"
)

// mcpTimeout is how long an MCP request waits for its answer.
const mcpTimeout = 20 * time.Second

// MCPServer is a local MCP server an agent was handed (`koecode mcp`): its
// command, arguments and the variables added to the agent's environment.
type MCPServer struct {
	Command string
	Args    []string
	Env     map[string]string
}

// MCPCall is a tools/call: the tool and its arguments.
type MCPCall struct {
	Name      string
	Arguments map[string]any
}

// MCPResult is one request of an MCP session and its answer: Result or
// Error as the server sent them, or Failure when the server could not be
// started or did not answer.
type MCPResult struct {
	Method  string
	Tool    string
	Result  json.RawMessage
	Error   json.RawMessage
	Failure string
}

// RunMCP starts srv as an agent does (a child of the fake, with srv.Env
// added to the fake's environment) and speaks MCP over its stdio:
// initialize, tools/list, then one tools/call per call, stopping at the
// first failure. Every exchange goes to record. client is the name the
// fake gives in initialize. The server's stdin is closed at the end.
func RunMCP(client string, srv MCPServer, calls []MCPCall, record func(MCPResult)) {
	cmd := exec.Command(srv.Command, srv.Args...)
	cmd.Env = os.Environ()
	for k, v := range srv.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		record(MCPResult{Method: "start", Failure: err.Error()})
		return
	}
	defer func() {
		stdin.Close()
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			<-done
		}
	}()
	lines := make(chan []byte, 64)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(lines)
	}()
	id := 0
	request := func(method, tool string, params any) bool {
		id++
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if _, err := stdin.Write(append(b, '\n')); err != nil {
			record(MCPResult{Method: method, Tool: tool, Failure: err.Error()})
			return false
		}
		timeout := time.After(mcpTimeout)
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					record(MCPResult{Method: method, Tool: tool, Failure: "server closed its output"})
					return false
				}
				var resp struct {
					ID     int             `json:"id"`
					Result json.RawMessage `json:"result"`
					Error  json.RawMessage `json:"error"`
				}
				if json.Unmarshal(line, &resp) != nil || resp.ID != id {
					continue // a notification, or not ours
				}
				record(MCPResult{Method: method, Tool: tool, Result: resp.Result, Error: resp.Error})
				return true
			case <-timeout:
				record(MCPResult{Method: method, Tool: tool, Failure: "no answer"})
				return false
			}
		}
	}
	if !request("initialize", "", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": client, "version": "0"},
	}) {
		return
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	stdin.Write(append(b, '\n'))
	if !request("tools/list", "", map[string]any{}) {
		return
	}
	for _, c := range calls {
		args := c.Arguments
		if args == nil {
			args = map[string]any{}
		}
		if !request("tools/call", c.Name, map[string]any{"name": c.Name, "arguments": args}) {
			return
		}
	}
}
