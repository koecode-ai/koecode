// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"context"
	"os"
	"testing"

	"koecode.ai/engine/internal/testutil/launchrec"
	"koecode.ai/engine/internal/wire/koewire"
)

// A stdio server keeps getting the same argv and environment from the
// user's shell when its tools are listed (launchrec).
func TestLaunchGoldenStdio(t *testing.T) {
	r := launchrec.New(t)
	launchrec.FixedEnv(t, "MCP_TEST_SECRET=s3cret", "KEPT=yes")
	folder := t.TempDir()
	l := &Lister{Shell: r.Shell, Environ: func() []string { return append(os.Environ(), "LISTER=1") }}
	got := l.List(context.Background(), koewire.McpServerDefinition{
		Type:    koewire.McpTransportStdio,
		Command: new(r.Exe),
		Args:    []string{"--flag", "it's two", "${MCP_TEST_SECRET}", "$HOME"},
		Env:     map[string]string{"FROM_DEF": "${MCP_TEST_SECRET}", "KEPT": "def"},
	}, folder, true)
	if got.Status == koewire.McpToolsStatusListed {
		t.Fatalf("the recording executable listed tools: %+v", got)
	}
	r.Check(t, "mcp-stdio", r.Result(t, true), map[string]string{folder: "$FOLDER"})
}
