// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build qwen_record

package recordings

import (
	"os"
	"testing"

	"koecode.ai/engine/internal/testutil/stdiomcp"
)

// envMCP makes the test binary the `koecode` MCP server the recorder's
// sessions get, with list_tasks, instead of running the tests.
const envMCP = "FAKEQWEN_RECORD_MCP"

func TestMain(m *testing.M) {
	if os.Getenv(envMCP) != "" {
		stdiomcp.KoeCodeTest.Serve(os.Stdin, os.Stdout)
		return
	}
	os.Exit(m.Run())
}
