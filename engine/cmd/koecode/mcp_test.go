// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/mcp/catalog"
)

// koecode mcp answers initialize and tools/list on its own, and a tool call
// with no engine is an isError result: the server does not stop.
func TestMcpCommandWithoutEngine(t *testing.T) {
	t.Setenv(SocketEnv, filepath.Join(t.TempDir(), "none.sock"))
	t.Setenv(catalog.RoleEnv, "")
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_tasks","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"ping"}`,
	}, "\n") + "\n"
	var out, errb bytes.Buffer
	code := dispatch(&cliEnv{hooks: testHooks, stdin: strings.NewReader(in), stdout: &out, stderr: &errb}, []string{"mcp"})
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("%d answers:\n%s", len(lines), out.String())
	}
	joined := out.String()
	for _, want := range []string{`"name":"koecode"`, `"name":"list_tasks"`, `"isError":true`, `the KoeCode engine is not running`, `"id":4`} {
		if !strings.Contains(joined, want) {
			t.Errorf("no %s in:\n%s", want, joined)
		}
	}
}

// KOECODE_SESSION_ROLE filters what koecode mcp lists and lets through
// (standard when unset); a tool outside the role answers catalog.NotAvailable
// before reaching the engine.
func TestMcpCommandFiltersByRole(t *testing.T) {
	t.Setenv(SocketEnv, filepath.Join(t.TempDir(), "none.sock"))
	for _, c := range []struct {
		role     string
		listed   []string
		unlisted []string
	}{
		{"", []string{"create_task", "get_plan", "archive_plan"}, []string{"delete_plan"}},
		{"standard", []string{"create_task", "get_plan"}, []string{"delete_plan"}},
		{"orchestrator", []string{"create_task", "get_plan", "delete_plan"}, nil},
		{"contract_writer", []string{"get_plan", "finish_step"}, []string{"create_task", "delete_plan"}},
		{"worker", []string{"get_plan", "add_steps", "finish_step"}, []string{"create_task", "delete_plan"}},
		{"reviewer", []string{"finish_step"}, []string{"get_plan", "create_task", "delete_plan"}},
		{"admin", nil, []string{"get_plan", "create_task", "delete_plan"}},
	} {
		t.Setenv(catalog.RoleEnv, c.role)
		in := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delete_plan","arguments":{"plan":"p"}}}` + "\n"
		var out, errb bytes.Buffer
		if code := dispatch(&cliEnv{hooks: testHooks, stdin: strings.NewReader(in), stdout: &out, stderr: &errb}, []string{"mcp"}); code != 0 {
			t.Fatalf("%q: code %d, stderr %q", c.role, code, errb.String())
		}
		var list struct {
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"result"`
		}
		var call struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != 2 {
			t.Fatalf("%q: %d answers:\n%s", c.role, len(lines), out.String())
		}
		// tools/list answers at once; the call may come first or second.
		for _, line := range lines {
			if strings.Contains(line, `"id":1`) {
				if err := json.Unmarshal([]byte(line), &list); err != nil {
					t.Fatal(err)
				}
			} else if err := json.Unmarshal([]byte(line), &call); err != nil {
				t.Fatal(err)
			}
		}
		var names []string
		for _, tool := range list.Result.Tools {
			names = append(names, tool.Name)
		}
		for _, name := range c.listed {
			if !slices.Contains(names, name) {
				t.Errorf("%q: %s not listed: %v", c.role, name, names)
			}
		}
		for _, name := range c.unlisted {
			if slices.Contains(names, name) {
				t.Errorf("%q: %s listed", c.role, name)
			}
		}
		// delete_plan: outside the role, NotAvailable; inside it, the call goes to
		// the engine, which is not running.
		text := ""
		if len(call.Result.Content) > 0 {
			text = call.Result.Content[0].Text
		}
		want := catalog.NotAvailable("delete_plan")
		if c.role == "orchestrator" {
			want = "the KoeCode engine is not running"
		}
		if !call.Result.IsError || !strings.Contains(text, want) {
			t.Errorf("%q: delete_plan answered %q, want %q", c.role, text, want)
		}
	}
}
