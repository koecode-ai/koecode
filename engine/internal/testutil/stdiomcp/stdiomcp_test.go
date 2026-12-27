// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package stdiomcp

import (
	"bytes"
	"strings"
	"testing"
)

func TestServe(t *testing.T) {
	var methods []string
	s := Server{
		Name:  "test",
		Tools: []Tool{{Name: "echo", Description: "Echoes."}, {Name: "plain"}},
		Call: func(tool string, args map[string]any) string {
			if tool == "echo" {
				return "echo: " + args["text"].(string)
			}
			return "plain"
		},
		Log: func(m string) { methods = append(methods, m) },
	}
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hi"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
		`not json`,
	}, "\n")
	var out bytes.Buffer
	s.Serve(strings.NewReader(in), &out)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	for i, want := range []string{
		`"protocolVersion":"2025-11-25"`,
		`{"description":"Echoes.","inputSchema":{"properties":{},"type":"object"},"name":"echo"}`,
		`"text":"echo: hi"`,
		`"code":-32601`,
	} {
		if i >= len(lines) || !strings.Contains(lines[i], want) {
			t.Errorf("answer %d: no %s in %q", i+1, want, lines)
		}
	}
	if len(lines) != 4 || strings.Join(methods, ",") != "initialize,notifications/initialized,tools/list,tools/call,resources/list" {
		t.Errorf("answers %d, methods %q", len(lines), methods)
	}
	// With no Call, a call says which tool ran.
	out.Reset()
	Server{Name: "x"}.Serve(strings.NewReader(`{"id":1,"method":"tools/call","params":{"name":"t"}}`), &out)
	if !strings.Contains(out.String(), `"text":"done: t"`) {
		t.Errorf("default call: %s", out.String())
	}
}
