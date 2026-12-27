// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build codex_record

package recordings

import (
	"os"
	"testing"

	"koecode.ai/engine/internal/testutil/stdiomcp"
)

// envMCP makes the test binary a stdio MCP server (koecode-test) with one
// tool, echo, instead of running the tests: the recorder's threads load it
// from their config as the engine loads `koecode mcp`.
const envMCP = "FAKECODEX_RECORD_MCP"

func TestMain(m *testing.M) {
	if os.Getenv(envMCP) != "" {
		serveMCP()
		return
	}
	os.Exit(m.Run())
}

func serveMCP() {
	stdiomcp.Server{
		Name: "koecode-test",
		Tools: []stdiomcp.Tool{{Name: "echo", Description: "Returns the text it is given.",
			Schema: map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []string{"text"}}}},
		Call: func(_ string, args map[string]any) string {
			text, _ := args["text"].(string)
			return "echo: " + text
		},
	}.Serve(os.Stdin, os.Stdout)
}
