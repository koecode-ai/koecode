// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/testbin"
)

// TestMain removes the test doubles the tests built (testbin). The engine
// under test starts its own executable as the koecode MCP server (`<exe>
// mcp`, koecodeMCPServer in serve.go); in a test that executable is this test
// binary, which then acts as koecode instead of running every test again.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		runMain(false)
	}
	// Parallel serve tests share the shell setting and keep their hooks local.
	if err := os.Setenv("SHELL", "/bin/sh"); err != nil {
		panic(err)
	}
	testbin.Main(m)
}

// testHooks are the hooks of the commands the tests run: the helpers that
// make a cliEnv give it these (cliEnv.hooks).
var testHooks cliHooks

func ptrTo[T any](v T) *T { return &v }

// countOf is a count of a result, 0 when absent.
func countOf(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
