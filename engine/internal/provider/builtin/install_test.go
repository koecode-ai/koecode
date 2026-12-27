// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package builtin

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestCatalogAgentsHaveLoginCommands(t *testing.T) {
	for _, id := range catalogIDs(t) {
		if provider.LoginCommand(id) == "" {
			t.Errorf("%s has no interactive sign-in command", id)
		}
	}
	_, user := shippedAgents(t)
	if got := provider.LoginCommand(user.ID); got != "" {
		t.Errorf("user agent inherited %q", got)
	}
}

// TestCatalogAgentsHaveInstallPages: every agent the engine ships with
// gives the https page that tells how to install it, also while it is not
// installed (when a client shows it), so no app keeps a list of its own.
// An agent the user added has none.
func TestCatalogAgentsHaveInstallPages(t *testing.T) {
	infos, user := shippedAgents(t)
	for _, info := range infos {
		u, err := url.Parse(info.InstallURL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			t.Errorf("%s (%s): install page %q, want an https URL", info.Name, info.Kind, info.InstallURL)
		}
	}
	if user.InstallURL != "" {
		t.Errorf("an agent the user added has the install page %q", user.InstallURL)
	}
}

// TestCatalogAgentsDeclareFolderTrust: every agent the engine ships with
// declares how it is told the user trusts a folder, or that it needs
// nothing, or that its maker documents no way, with the maker's page; a
// grant says what the engine writes or passes. An agent the user added
// declares nothing, and the engine tells it nothing.
func TestCatalogAgentsDeclareFolderTrust(t *testing.T) {
	infos, user := shippedAgents(t)
	for _, info := range infos {
		ft := info.FolderTrust
		if u, err := url.Parse(ft.Doc); err != nil || u.Scheme != "https" || u.Host == "" {
			t.Errorf("%s: folder trust page %q, want an https URL", info.ID, ft.Doc)
		}
		switch ft.Kind {
		case provider.FolderTrustNotNeeded:
		case provider.FolderTrustUndocumented:
			if ft.Fragile == "" {
				t.Errorf("%s: no documented grant, and nothing says why", info.ID)
			}
		case provider.FolderTrustConfig:
			if ft.File.Name == "" || len(ft.Path) == 0 || (!ft.List && ft.Value == nil) {
				t.Errorf("%s: config grant without a file, a key or a value: %+v", info.ID, ft)
			}
		case provider.FolderTrustSession:
			if !ft.TerminalOnly || len(ft.Args) != 0 || ft.File.Name != "" {
				t.Errorf("%s: expected private session settings: %+v", info.ID, ft)
			}
		case provider.FolderTrustArgs:
			if len(ft.Args) == 0 {
				t.Errorf("%s: launch grant without options", info.ID)
			}
		default:
			t.Errorf("%s: folder trust %q, want one declared", info.ID, ft.Kind)
		}
	}
	if user.FolderTrust.Kind != provider.FolderTrustUnknown {
		t.Errorf("an agent the user added declares %q", user.FolderTrust.Kind)
	}
}

// shippedAgents are the catalogue's entries of the agents the engine ships
// with (native and included ACP), and one the user added.
func shippedAgents(t *testing.T) ([]provider.AgentInfo, provider.AgentInfo) {
	t.Helper()
	dir := t.TempDir()
	var infos []provider.AgentInfo
	for _, a := range Agents(Options{
		ClaudeCode: claudecode.Options{Executable: filepath.Join(dir, "claude")},
		OpenCode:   opencode.Options{Executable: filepath.Join(dir, "opencode")},
		Codex:      codex.Options{Executable: filepath.Join(dir, "codex")},
	}) {
		if a.Kind() != koewire.AgentProviderAcp {
			infos = append(infos, a.Describe(t.Context()))
		}
	}
	file := filepath.Join(t.TempDir(), "agents.json")
	if err := os.WriteFile(file, []byte(`{"agents":[{"id":"user-qwen-code","name":"Qwen Code","command":"qwen","args":["--acp"]}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	cat, err := acp.NewCatalog(acp.CatalogOptions{File: file})
	if err != nil {
		t.Fatal(err)
	}
	user, ok := cat.Lookup(t.Context(), "user-qwen-code")
	if !ok {
		t.Fatal("missing user agent")
	}
	for _, info := range cat.Snapshot() {
		if info.Origin == provider.AgentIncluded {
			infos = append(infos, info)
		}
	}
	if len(infos) < 4 {
		t.Fatalf("%d agents: the test no longer reads the engine's catalogue", len(infos))
	}
	return infos, user
}
