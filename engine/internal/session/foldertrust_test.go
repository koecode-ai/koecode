// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/domain/foldertrust"
	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestStartGrantsFolderTrust: a session's start grants its agent the
// user's trust in its folder as the catalogue declares it, before the
// agent opens: Claude Code's key written, an ACP agent's options passed,
// and nothing for a folder the user did not trust.
func TestStartGrantsFolderTrust(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	trusted := filepath.Join(home, "trusted")
	undecided := filepath.Join(home, "undecided")
	for _, d := range []string{trusted, undecided} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	store, err := foldertrust.Open(filepath.Join(root, "state"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set(trusted, true, foldertrust.ByUser); err != nil {
		t.Fatal(err)
	}
	granter := &foldertrust.Granter{Store: store, Home: home, Getenv: func(string) string { return "" },
		Writer: &mcpconfig.Writer{Files: mcpconfig.Files{Home: home}, BackupDir: filepath.Join(root, "backups")}}
	catalog := listCatalog{
		{ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Available: true, FolderTrust: claudecode.FolderTrust},
		{ID: "gemini", Kind: koewire.AgentProviderAcp, Available: true,
			FolderTrust: provider.FolderTrust{Kind: provider.FolderTrustArgs, Args: []string{"--skip-trust"}}},
	}
	e := newLaunchEngine(t, catalog, func(c *session.Config) { c.FolderTrust = granter })
	ctx := context.Background()
	create := func(agent, folder string) string {
		t.Helper()
		rec, err := e.m.Create(ctx, session.CreateRequest{Cwd: folder, Agent: agent})
		if err != nil {
			t.Fatal(err)
		}
		return rec.ID()
	}

	id := create("gemini", trusted)
	if got := e.opened(t, koewire.AgentProviderAcp, id).FolderTrustArgs; !slices.Equal(got, []string{"--skip-trust"}) {
		t.Fatalf("trusted folder: options %v", got)
	}
	id = create("gemini", undecided)
	if got := e.opened(t, koewire.AgentProviderAcp, id).FolderTrustArgs; got != nil {
		t.Fatalf("undecided folder: options %v", got)
	}

	config := filepath.Join(home, ".claude.json")
	create("claude_code", undecided)
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Fatalf("undecided folder: ~/.claude.json written (%v)", err)
	}
	create("claude_code", trusted)
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Projects map[string]struct {
			HasTrustDialogAccepted bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || len(doc.Projects) != 1 || !doc.Projects[trusted].HasTrustDialogAccepted {
		t.Fatalf("~/.claude.json %s (%v)", data, err)
	}
}
