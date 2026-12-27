// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"os"
	"testing"

	"koecode.ai/engine/internal/testutil/stdiomcp"
	"koecode.ai/engine/internal/testutil/testbin"
)

// envMCP makes the test binary the `koecode` MCP server the recorder's
// sessions get, with list_tasks, instead of running the tests.
const envMCP = "FAKECLAUDE_RECORD_MCP"

// TestMain also serves the engine's commands the CLI runs of the test
// binary (its hooks and status line: testbin).
func TestMain(m *testing.M) {
	if os.Getenv(envMCP) != "" {
		stdiomcp.KoeCodeTest.Serve(os.Stdin, os.Stdout)
		return
	}
	testbin.Main(m)
}
