// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build codex_real

package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/stdiomcp"
	"koecode.ai/engine/internal/wire/koewire"
)

// envRealUserMCP makes the test binary a stdio MCP server with one tool,
// user_echo, instead of running the tests: it appends each method it gets
// to the file the variable names, so TestRealUserMCPServer sees that the
// real Codex started it and listed its tools.
const envRealUserMCP = "KOECODE_TEST_CODEX_USER_MCP"

func init() {
	if path := os.Getenv(envRealUserMCP); path != "" {
		serveUserMCP(path)
		os.Exit(0)
	}
}

func serveUserMCP(path string) {
	stdiomcp.Server{
		Name:  "user-test",
		Tools: []stdiomcp.Tool{{Name: "user_echo", Description: "Echoes."}},
		Call:  func(string, map[string]any) string { return "echo" },
		Log: func(method string) {
			if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
				_, _ = f.WriteString(method + "\n")
				_ = f.Close()
			}
		},
	}.Serve(os.Stdin, os.Stdout)
}

// TestRealUserMCPServer: an MCP server of the session's repository (an
// approved .mcp.json in its folder) reaches the real Codex as the engine
// resolves it (mcpconfig.Resolver.ForSession) by thread/start's config,
// without touching its config.toml: Codex starts it and lists its tools,
// its env reaching the server's process. A server the folder turned off
// does not start.
//
//	go test -tags codex_real -run RealUserMCPServer -v ./internal/provider/codex/
func TestRealUserMCPServer(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	marker, offMarker := filepath.Join(dir, "repo-mcp.log"), filepath.Join(dir, "off-mcp.log")
	r := openReal(t, koewire.PermissionModeDefault, realOpts{config: func(sc *provider.SessionConfig) {
		sc.MCPServers = repositoryServers(t, sc.Cwd, exe, marker, offMarker)
	}})
	r.Turn("[text]")
	deadline := time.Now().Add(realWait)
	for {
		b, _ := os.ReadFile(marker)
		methods := string(b)
		if strings.Contains(methods, "initialize") && strings.Contains(methods, "tools/list") {
			t.Logf("MEASURED the repository's server got: %q", strings.Fields(methods))
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Codex did not start the repository's MCP server and list its tools; it got %q", methods)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if b, err := os.ReadFile(offMarker); err == nil {
		t.Fatalf("the server turned off in the folder started: %q", b)
	}
}

// repositoryServers are the servers the engine resolves for a session in
// folder, with a home of its own: "repo-test", from the folder's approved
// .mcp.json, and "off-test", the user's, turned off in the folder; both
// are the test binary as a server logging to its marker.
func repositoryServers(t *testing.T, folder, exe, marker, offMarker string) []provider.SessionMCPServer {
	t.Helper()
	home := t.TempDir()
	server := func(marker string) map[string]any {
		return map[string]any{"command": exe, "env": map[string]any{envRealUserMCP: marker}}
	}
	write := func(path string, v any) {
		b, err := json.Marshal(v)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(path), 0o700)
		}
		if err == nil {
			err = os.WriteFile(path, b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".claude.json"), map[string]any{
		"mcpServers": map[string]any{"off-test": server(offMarker)},
		"projects":   map[string]any{folderkey.ClaudeProject(folder): map[string]any{"disabledMcpServers": []any{"off-test"}}},
	})
	write(filepath.Join(folder, ".mcp.json"), map[string]any{"mcpServers": map[string]any{"repo-test": server(marker)}})
	write(mcpconfig.LocalSettings(folder), map[string]any{"enabledMcpjsonServers": []any{"repo-test"}})
	return mcpconfig.Resolver{Files: mcpconfig.Files{Home: home}}.ForSession("project", folder)
}
