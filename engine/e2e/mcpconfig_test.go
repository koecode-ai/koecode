// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// MCP server configuration against `koecode serve`: a paired device reads a
// project's servers with the secrets masked, turns one on and off, and can
// neither define nor remove a project server. A local client turns one off,
// and the next read shows it.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestE2EMcpConfig(t *testing.T) {
	e := startEngineTCP(t, script.Script{})
	const secret = "secreto-e2e"
	conf := `{"mcpServers": {"docs": {"command": "docs-mcp", "env": {"TOKEN": "` + secret + `"}}}, "projects": {}}`
	if err := os.WriteFile(filepath.Join(e.home, ".claude.json"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}

	android := newKoeWireDevice(t, "android de prueba")
	dev := android.dial(t, android.pairPIN(t, e))
	project := call(t, dev, koewire.RPCProjectCreate,
		&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: e.cwd}).Project.ID

	docs := func(c *client.Conn) koewire.McpServer {
		t.Helper()
		res := call(t, c, koewire.RPCMcpConfigGet, &koewire.McpConfigGetParams{ProjectID: project})
		if len(res.Folders) == 0 || !samePath(res.Folders[0], e.cwd) {
			t.Fatalf("mcp_config.get folders %q, want %s first", res.Folders, e.cwd)
		}
		for _, s := range res.Servers {
			if s.Name == "docs" {
				return s
			}
		}
		t.Fatalf("mcp_config.get servers %+v, want docs", res.Servers)
		return koewire.McpServer{}
	}

	// The device reads, with the value of env masked.
	s := docs(dev)
	if !s.Enabled || s.Definition.Env["TOKEN"] == secret || s.Definition.Env["TOKEN"] == "" {
		t.Fatalf("device sees docs %+v", s)
	}
	// It switches it off and on, and the next read shows each.
	call(t, dev, koewire.RPCMcpConfigSetEnabled,
		&koewire.McpConfigSetEnabledParams{ProjectID: project, Name: "docs", Enabled: false})
	if s := docs(dev); s.Enabled {
		t.Fatalf("device sees docs %+v after its own switch", s)
	}
	call(t, dev, koewire.RPCMcpConfigSetEnabled,
		&koewire.McpConfigSetEnabledParams{ProjectID: project, Name: "docs", Enabled: true})
	// User settings allow edits only to user servers. Project definitions remain protected.
	var re *koewire.RPCError
	def := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("other-mcp")}
	_, err := client.Call(koewirectx(t), dev, koewire.RPCMcpConfigSave,
		&koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: &project, Name: "other", Definition: def})
	if !errors.As(err, &re) || re.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("device mcp_config.save: %v, want unauthorized", err)
	}
	_, err = client.Call(koewirectx(t), dev, koewire.RPCMcpConfigRemove,
		&koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginEngine, ProjectID: &project, Name: "docs"})
	if !errors.As(err, &re) || re.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("device mcp_config.remove: %v, want unauthorized", err)
	}

	// A local client (cli) turns it off; both read it off, the cli with the
	// secret in clear.
	cli, err := client.Dial(koewirectx(t), client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
	if err != nil {
		t.Fatalf("dial: %v\n%s", err, e.logs())
	}
	t.Cleanup(func() { cli.Close() })
	call(t, cli, koewire.RPCMcpConfigSetEnabled,
		&koewire.McpConfigSetEnabledParams{ProjectID: project, Name: "docs", Enabled: false})
	if s := docs(cli); s.Enabled || s.Definition.Env["TOKEN"] != secret {
		t.Fatalf("cli sees docs %+v after turning it off", s)
	}
	if s := docs(dev); s.Enabled {
		t.Fatalf("device sees docs %+v after turning it off", s)
	}
	if strings.Contains(e.logs(), secret) {
		t.Fatalf("the engine's log holds the secret:\n%s", e.logs())
	}
}
