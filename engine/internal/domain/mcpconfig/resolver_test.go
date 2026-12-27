// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// resolverFixture is a home whose ~/.claude.json has user servers and a
// local entry for repo (a git repository), repo's .mcp.json with servers
// approved, pending and rejected, and the folder's disable list.
func resolverFixture(t *testing.T) (r Resolver, repo string) {
	t.Helper()
	base := t.TempDir()
	home := mkdir(t, filepath.Join(base, "home"))
	repo = mkdir(t, filepath.Join(base, "repo"))
	mkdir(t, filepath.Join(repo, ".git"))
	writeJSON(t, filepath.Join(home, ".claude.json"), map[string]any{
		"mcpServers": map[string]any{
			"copied":   stdio("user-copied"),
			"approved": stdio("user-approved"),
			"pending":  stdio("user-pending"),
			"off":      stdio("user-off"),
			"global":   map[string]any{"command": "user-global", "env": map[string]any{"TOKEN": "${KOE_TEST_TOKEN}"}},
			"remote":   map[string]any{"type": "http", "url": "https://mcp.example/${KOE_TEST_PATH}", "headers": map[string]any{"Authorization": "Bearer ${KOE_TEST_TOKEN}"}},
		},
		"projects": map[string]any{
			strings.ReplaceAll(folderkey.RepoRoot(repo), `\`, "/"): map[string]any{
				"mcpServers":         map[string]any{"copied": stdio("local-copied", "--client")},
				"disabledMcpServers": []any{"off"},
			},
		},
	})
	writeJSON(t, filepath.Join(repo, ".mcp.json"), map[string]any{"mcpServers": map[string]any{
		"approved":     stdio("repo-approved"),
		"pending":      stdio("repo-pending"),
		"only-pending": stdio("repo-only-pending"),
		"rejected":     stdio("repo-rejected"),
	}})
	writeJSON(t, LocalSettings(repo), map[string]any{
		"enabledMcpjsonServers":  []any{"approved"},
		"disabledMcpjsonServers": []any{"rejected"},
	})
	env := []string{"KOE_TEST_TOKEN=tok-123456", "KOE_TEST_PATH=mcp"}
	return Resolver{Files: Files{Home: home}, Environ: func() []string { return env }}, repo
}

// ForSession is what Claude Code resolves in the folder: local over an
// approved .mcp.json server over the user's, a server disabled in the
// folder or a .mcp.json server not approved there listed off, ${VAR}
// expanded, every one read by Claude Code itself.
func TestResolverForSession(t *testing.T) {
	r, repo := resolverFixture(t)
	got := map[string]provider.SessionMCPServer{}
	var order []string
	for _, s := range r.ForSession("p1", repo) {
		got[s.Name] = s
		order = append(order, s.Name)
	}
	want := []string{"approved", "copied", "global", "off", "only-pending", "pending", "rejected", "remote"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("servers %v, want %v", order, want)
	}
	for _, c := range []struct {
		name    string
		origin  koewire.McpServerOrigin
		enabled bool
		command string
	}{
		{"copied", koewire.McpServerOriginLocal, true, "local-copied"},      // the local copy replaces the global
		{"approved", koewire.McpServerOriginProject, true, "repo-approved"}, // an approved .mcp.json server over the user's
		{"pending", koewire.McpServerOriginUser, true, "user-pending"},      // not approved: the user's stays
		{"only-pending", koewire.McpServerOriginProject, false, "repo-only-pending"},
		{"rejected", koewire.McpServerOriginProject, false, "repo-rejected"},
		{"off", koewire.McpServerOriginUser, false, "user-off"}, // disabledMcpServers of the folder
		{"global", koewire.McpServerOriginUser, true, "user-global"},
	} {
		s := got[c.name]
		if s.Origin != c.origin || s.Enabled != c.enabled || s.Command != c.command || !s.ReadsItself {
			t.Errorf("%s: %+v, want origin %s enabled %v command %s, read by Claude Code", c.name, s, c.origin, c.enabled, c.command)
		}
	}
	if a := got["copied"].Args; !reflect.DeepEqual(a, []string{"--client"}) {
		t.Errorf("copied args %v", a)
	}
	if v := got["global"].Env["TOKEN"]; v != "tok-123456" {
		t.Errorf("global env not expanded: %q", v)
	}
	if s := got["remote"]; s.Transport != provider.MCPHTTP || s.URL != "https://mcp.example/mcp" || s.Headers["Authorization"] != "Bearer tok-123456" {
		t.Errorf("remote %+v", s)
	}
}

// The list is the one mcp_config.get shows for the folder: the same
// servers, origins and on/off.
func TestResolverMatchesTheMCPTab(t *testing.T) {
	r, repo := resolverFixture(t)
	snap := r.Files.Snapshot([]string{repo})
	tab := snap.State().Servers
	list := r.ForSession("p1", repo)
	if len(tab) != len(list) {
		t.Fatalf("tab %d servers, session %d", len(tab), len(list))
	}
	for i, s := range tab {
		if l := list[i]; l.Name != s.Name || l.Origin != s.Origin || l.Enabled != s.Enabled {
			t.Errorf("tab %s %s %v, session %s %s %v", s.Name, s.Origin, s.Enabled, l.Name, l.Origin, l.Enabled)
		}
	}
}

// Two projects that share a folder get the same list: the servers are
// Claude Code's, kept per folder. Without a folder only the user's count,
// none of them disabled.
func TestResolverSharedFolderAndNoFolder(t *testing.T) {
	r, repo := resolverFixture(t)
	if a, b := r.ForSession("p1", repo), r.ForSession("p2", repo); !reflect.DeepEqual(a, b) {
		t.Fatalf("two projects in one folder differ:\n%+v\n%+v", a, b)
	}
	var names []string
	for _, s := range r.ForSession("p1", "") {
		names = append(names, s.Name)
		if s.Origin != koewire.McpServerOriginUser || !s.Enabled {
			t.Errorf("no folder: %+v", s)
		}
	}
	if want := []string{"approved", "copied", "global", "off", "pending", "remote"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("no folder: %v, want %v", names, want)
	}
}

// A home without ~/.claude.json, or with one that cannot be read, gives no
// servers but the folder's .mcp.json ones.
func TestResolverWithoutClaudeConfig(t *testing.T) {
	base := t.TempDir()
	home := mkdir(t, filepath.Join(base, "home"))
	repo := mkdir(t, filepath.Join(base, "repo"))
	writeJSON(t, filepath.Join(repo, ".mcp.json"), map[string]any{"mcpServers": map[string]any{"repo": stdio("r")}})
	writeJSON(t, LocalSettings(repo), map[string]any{"enableAllProjectMcpServers": true})
	r := Resolver{Files: Files{Home: home}, Environ: func() []string { return nil }}
	for _, broken := range []bool{false, true} {
		if broken {
			writeFile(t, filepath.Join(home, ".claude.json"), "[1, 2")
		}
		list := r.ForSession("p1", repo)
		if len(list) != 1 || list[0].Name != "repo" || !list[0].Enabled {
			t.Fatalf("broken %v: %+v", broken, list)
		}
	}
}

// The project's own servers come first and only to its sessions, and its
// switch turns off any server for it alone: two projects that share a
// folder share Claude Code's servers of it, but not their own nor what
// each turned off. A global turned off in one project reaches the other's
// sessions.
func TestResolverProjectStore(t *testing.T) {
	r, repo := resolverFixture(t)
	const mine, theirs = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	r.Store = Store{Dir: t.TempDir()}
	if err := r.Store.Save(mine, Own{
		Servers: map[string]koewire.McpServerDefinition{
			"stripe": {Type: koewire.McpTransportHTTP, URL: ptr("https://mcp.stripe.com"), Headers: map[string]string{"Authorization": "Bearer ${KOE_TEST_TOKEN}"}},
			"copied": {Type: koewire.McpTransportStdio, Command: ptr("own-copied")}, // over the local copy and the user's
		},
		Disabled: []string{"global", "approved"},
	}); err != nil {
		t.Fatal(err)
	}
	byName := func(list []provider.SessionMCPServer) map[string]provider.SessionMCPServer {
		m := map[string]provider.SessionMCPServer{}
		for _, s := range list {
			m[s.Name] = s
		}
		return m
	}
	a, b := byName(r.ForSession(mine, repo)), byName(r.ForSession(theirs, repo))

	if s := a["stripe"]; s.Origin != koewire.McpServerOriginEngine || !s.Enabled || s.ReadsItself || s.Headers["Authorization"] != "Bearer tok-123456" {
		t.Errorf("own stripe: %+v", s)
	}
	if s := a["copied"]; s.Origin != koewire.McpServerOriginEngine || s.Command != "own-copied" || s.ReadsItself {
		t.Errorf("own copied: %+v", s)
	}
	for _, name := range []string{"global", "approved"} {
		if s := a[name]; s.Enabled || !s.Disabled || !s.ReadsItself {
			t.Errorf("%s turned off in the project: %+v", name, s)
		}
		if s := b[name]; !s.Enabled || s.Disabled {
			t.Errorf("%s in the other project: %+v", name, s)
		}
	}
	if _, ok := b["stripe"]; ok {
		t.Error("the other project got stripe")
	}
	if s := b["copied"]; s.Origin != koewire.McpServerOriginLocal {
		t.Errorf("the other project's copied: %+v", s)
	}
	// A server off in the folder and one not approved: off, only the first
	// Disabled (Claude Code asks about the second itself).
	if s := a["off"]; s.Enabled || !s.Disabled {
		t.Errorf("off: %+v", s)
	}
	if s := a["only-pending"]; s.Enabled || s.Disabled {
		t.Errorf("only-pending: %+v", s)
	}
	// What the agents get: the global turned off in mine reaches theirs.
	use, _ := provider.UsableMCPServers(r.ForSession(mine, repo), func(string) bool { return true }, nil)
	got := map[string]bool{}
	for _, s := range use {
		got[s.Name] = true
	}
	if got["global"] || !got["stripe"] {
		t.Errorf("mine's agents get %v", got)
	}
	use, _ = provider.UsableMCPServers(r.ForSession(theirs, repo), func(string) bool { return true }, nil)
	got = map[string]bool{}
	for _, s := range use {
		got[s.Name] = true
	}
	if !got["global"] || got["stripe"] {
		t.Errorf("theirs' agents get %v", got)
	}

	// The MCP tab of the project shows the same.
	snap := r.Files.Snapshot([]string{repo})
	snap.Own, _ = r.Store.Load(mine)
	tab := snap.State().Servers
	list := r.ForSession(mine, repo)
	if len(tab) != len(list) {
		t.Fatalf("tab %d servers, session %d", len(tab), len(list))
	}
	for i, s := range tab {
		if l := list[i]; l.Name != s.Name || l.Origin != s.Origin || l.Enabled != s.Enabled || l.Disabled != s.Disabled {
			t.Errorf("tab %+v, session %+v", s, l)
		}
	}
	// Without a folder: the project's own and the user's.
	if s := byName(r.ForSession(mine, ""))["stripe"]; s.Origin != koewire.McpServerOriginEngine {
		t.Errorf("no folder: stripe %+v", s)
	}
}
