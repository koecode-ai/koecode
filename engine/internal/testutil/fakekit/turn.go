// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fakekit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// EnvTurnCases names a JSON file of TurnCases, the plan agent a fake agent
// without a script of its own plays (fakecodex, fakeopencode): a turn
// whose prompt holds every string of a case's When writes the case's files
// and calls the tools of the MCP server it was handed (`koecode mcp`)
// before it ends. The first matching case plays; a prompt no case matches
// plays the fake's own turn.
const EnvTurnCases = "FAKEKIT_TURN_CASES"

// TurnCase is one case of EnvTurnCases. Paths and string arguments are
// expanded with the working directory ({{cwd}}).
type TurnCase struct {
	When   []string    `json:"when"`
	Writes []TurnWrite `json:"writes,omitempty"`
	// Server is the MCP server's name; "" is "koecode".
	Server string     `json:"server,omitempty"`
	Calls  []TurnCall `json:"calls,omitempty"`
	// Out is the file every MCP exchange is appended to (TurnExchange).
	Out string `json:"out"`
	// Hold, when set, is a file the turn waits for (up to MaxHold) after
	// its writes and before its calls: the turn stays in progress until
	// the test creates it.
	Hold string `json:"hold,omitempty"`
	// HoldAfter, when set, is a file the turn waits for (up to MaxHold)
	// after its calls: the turn stays in progress, with its calls'
	// answers back, until the test creates it.
	HoldAfter string `json:"hold_after,omitempty"`
}

// MaxHold bounds how long a case waits for its Hold file.
const MaxHold = 2 * time.Minute

// TurnWrite is a file a case writes.
type TurnWrite struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// TurnCall is a tools/call of a case.
type TurnCall struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

// TurnExchange is one MCP request of a case and its answer, a line of its
// Out. Prompt is the turn's prompt.
type TurnExchange struct {
	Client  string          `json:"client"`
	Prompt  string          `json:"prompt"`
	Method  string          `json:"method"`
	Tool    string          `json:"tool,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
	Failure string          `json:"failure,omitempty"`
}

// Expand replaces every {{name}} of vars in s.
func Expand(s string, vars map[string]string) string {
	for k, v := range vars {
		s = strings.ReplaceAll(s, "{{"+k+"}}", v)
	}
	return s
}

// PlayTurn plays the first case of EnvTurnCases whose When prompt holds,
// in cwd, with the MCP servers the fake was handed (by name). It reports
// whether a case played; without EnvTurnCases, or with no case matching,
// none does.
func PlayTurn(client, prompt, cwd string, servers map[string]MCPServer) bool {
	path := os.Getenv(EnvTurnCases)
	if path == "" {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var cases []TurnCase
	if json.Unmarshal(b, &cases) != nil {
		return false
	}
	for _, c := range cases {
		if !holdsAll(prompt, c.When) {
			continue
		}
		vars := map[string]string{"cwd": cwd}
		for _, w := range c.Writes {
			p := Expand(w.Path, vars)
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			_ = os.WriteFile(p, []byte(Expand(w.Text, vars)), 0o644)
		}
		if c.Hold != "" {
			waitFile(c.Hold)
			if len(c.Calls) == 0 {
				return true
			}
		}
		record := func(r MCPResult) {
			_ = AppendJSON(c.Out, TurnExchange{Client: client, Prompt: prompt, Method: r.Method, Tool: r.Tool, Result: r.Result, Error: r.Error, Failure: r.Failure})
		}
		name := c.Server
		if name == "" {
			name = "koecode"
		}
		srv, ok := servers[name]
		if !ok {
			record(MCPResult{Method: "start", Failure: "no MCP server " + name})
			return true
		}
		calls := make([]MCPCall, len(c.Calls))
		for i, call := range c.Calls {
			args := map[string]any{}
			for k, v := range call.Arguments {
				if s, ok := v.(string); ok {
					v = Expand(s, vars)
				}
				args[k] = v
			}
			calls[i] = MCPCall{Name: call.Name, Arguments: args}
		}
		RunMCP(client, srv, calls, record)
		if c.HoldAfter != "" {
			waitFile(c.HoldAfter)
		}
		return true
	}
	return false
}

// waitFile waits until path exists, up to MaxHold.
func waitFile(path string) {
	for end := time.Now().Add(MaxHold); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
	}
}

func holdsAll(s string, subs []string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
