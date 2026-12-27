// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package sessionmcp gives the providers' tests a session's MCP servers as
// the engine resolves them (mcpconfig.Resolver.ForSession), so each
// provider's test checks its delivery of the real list.
package sessionmcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The servers of Resolved and what each provider must do with them.
const (
	// Shared is defined by the user with UserCommand and copied in the
	// folder's local scope with LocalCommand: the agent gets the copy.
	Shared       = "shared"
	UserCommand  = "user-shared"
	LocalCommand = "local-shared"
	// Off is the user's, turned off in the folder (disabledMcpServers):
	// the agent does not get it.
	Off = "off"
	// Repo is an approved .mcp.json server with a secret in its env
	// (RepoSecret): the agent gets it.
	Repo       = "repo"
	RepoSecret = "repo-secret-123"
	// Own is the project's own server (origin engine), with OwnCommand
	// and a secret in its env (OwnSecret): every agent gets it, Claude
	// Code in its session file.
	Own        = "own"
	OwnCommand = "own-srv"
	OwnSecret  = "own-secret-456"
	// ProjectOff is the user's, turned off by the project: the agent does
	// not get it.
	ProjectOff = "project-off"
	// Project is the id of the project the session is of.
	Project = "5f0c3a1e-7b2d-4c8e-9a6f-1d2e3f4a5b6c"
)

// Resolved is the list a session of Project in a folder of a temporary
// home gets: Own, the project's; Shared, from the folder's local scope over
// the user's; Off, listed off by the folder and ProjectOff by the project;
// Repo, from the folder's approved .mcp.json. All stdio.
func Resolved(t testing.TB) []provider.SessionMCPServer {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, folder := filepath.Join(base, "home"), filepath.Join(base, "work")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".claude.json"), map[string]any{
		"mcpServers": map[string]any{
			Shared:     map[string]any{"command": UserCommand},
			Off:        map[string]any{"command": "user-off"},
			ProjectOff: map[string]any{"command": "user-project-off"},
		},
		"projects": map[string]any{
			folderkey.ClaudeProject(folder): map[string]any{
				"mcpServers":         map[string]any{Shared: map[string]any{"command": LocalCommand}},
				"disabledMcpServers": []any{Off},
			},
		},
	})
	write(t, filepath.Join(folder, ".mcp.json"), map[string]any{"mcpServers": map[string]any{
		Repo: map[string]any{"command": "repo-srv", "env": map[string]any{"TOKEN": RepoSecret}},
	}})
	write(t, mcpconfig.LocalSettings(folder), map[string]any{"enabledMcpjsonServers": []any{Repo}})
	store := mcpconfig.Store{Dir: filepath.Join(base, "store")}
	if err := store.Save(Project, mcpconfig.Own{
		Servers:  map[string]koewire.McpServerDefinition{Own: {Type: koewire.McpTransportStdio, Command: new(OwnCommand), Env: map[string]string{"TOKEN": OwnSecret}}},
		Disabled: []string{ProjectOff},
	}); err != nil {
		t.Fatal(err)
	}
	return mcpconfig.Resolver{Files: mcpconfig.Files{Home: home}, Store: store, Environ: func() []string { return nil }}.ForSession(Project, folder)
}

func write(t testing.TB, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Check fails t unless commands, the command an agent got for each server
// by name (the engine's own aside), are what it must get from Resolved:
// the project's Own, Shared's local copy and Repo, and neither Off nor
// ProjectOff.
func Check(t testing.TB, commands map[string]string) {
	t.Helper()
	delete(commands, provider.KoeCodeMCPName)
	if c := commands[Shared]; c != LocalCommand {
		t.Errorf("%s: command %q, want the folder's copy %q", Shared, c, LocalCommand)
	}
	if _, ok := commands[Repo]; !ok {
		t.Errorf("the approved .mcp.json server %s did not arrive", Repo)
	}
	if c := commands[Own]; c != OwnCommand {
		t.Errorf("the project's own %s: command %q, want %q", Own, c, OwnCommand)
	}
	if _, ok := commands[Off]; ok {
		t.Errorf("the server turned off in the folder, %s, arrived", Off)
	}
	if _, ok := commands[ProjectOff]; ok {
		t.Errorf("the server turned off in the project, %s, arrived", ProjectOff)
	}
	if len(commands) != 3 {
		t.Errorf("servers %v, want %s, %s and %s", commands, Own, Shared, Repo)
	}
}
