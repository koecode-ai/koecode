// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/wire/koewire"
)

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(data))
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func stdio(command string, args ...string) map[string]any {
	a := []any{}
	for _, s := range args {
		a = append(a, s)
	}
	return map[string]any{"type": "stdio", "command": command, "args": a}
}

func byName(t *testing.T, res koewire.McpConfigGetResult) map[string]koewire.McpServer {
	t.Helper()
	m := map[string]koewire.McpServer{}
	for _, s := range res.Servers {
		m[s.Name] = s
	}
	return m
}

func approvalOf(s koewire.McpServer) string {
	if s.Approval == nil {
		return ""
	}
	return string(*s.Approval)
}

// Servers in the user and local scopes and in .mcp.json files
// of the root and of a parent folder; mcp_config.get resolves each one
// with local > approved project > user.
func TestEffectiveState(t *testing.T) {
	base := t.TempDir()
	home := mkdir(t, filepath.Join(base, "home"))
	parent := mkdir(t, filepath.Join(base, "work"))
	root := mkdir(t, filepath.Join(parent, "repo"))
	mkdir(t, filepath.Join(root, ".git"))
	app := mkdir(t, filepath.Join(root, "App"))
	other := mkdir(t, filepath.Join(base, "elsewhere"))
	// The key of the root is its real path (t.TempDir is under a symlink
	// on macOS) as Claude Code spells it, with forward slashes on Windows;
	// App shares it, being in the same git repository.
	key := strings.ReplaceAll(folderkey.Resolved(root), `\`, "/")

	writeJSON(t, filepath.Join(home, ".claude.json"), map[string]any{
		"numStartups": 42,
		"mcpServers": map[string]any{
			"weather": stdio("npx", "weather", "--profile", "me"),
			"aws":     map[string]any{"command": "aws-mcp", "env": map[string]any{"AWS_PROFILE": "secret"}},
			"stripe":  map[string]any{"url": "https://mcp.stripe.com", "headers": map[string]any{"Authorization": "Bearer x"}, "oauth": map[string]any{"clientId": "abc"}, "timeout": 30000},
			"shared":  stdio("user-shared"),
			"pending": stdio("user-pending"),
		},
		"projects": map[string]any{
			key: map[string]any{
				"mcpServers":         map[string]any{"weather": stdio("npx", "weather", "--profile", "client")},
				"disabledMcpServers": []any{"aws"},
			},
		},
	})
	// The parent's .mcp.json: "legacy" only there, "shared" also at the root
	// (the closest file wins).
	writeJSON(t, filepath.Join(parent, ".mcp.json"), map[string]any{"mcpServers": map[string]any{
		"legacy": map[string]any{"type": "sse", "url": "https://legacy.example/sse"},
		"shared": stdio("parent-shared"),
	}})
	writeJSON(t, filepath.Join(root, ".mcp.json"), map[string]any{"mcpServers": map[string]any{
		"shared":  stdio("root-shared"),
		"pending": stdio("root-pending"),
		"nope":    stdio("root-nope"),
	}})
	writeJSON(t, LocalSettings(root), map[string]any{
		"enabledMcpjsonServers":  []any{"shared"},
		"disabledMcpjsonServers": []any{"nope"},
		"permissions":            map[string]any{"deny": []any{"mcp__shared__drop_table", "Bash(rm:*)"}},
		"unknownKey":             true,
	})
	writeJSON(t, filepath.Join(root, ".claude", "settings.json"), map[string]any{
		"enabledMcpjsonServers": []any{"legacy"},
		"permissions":           map[string]any{"deny": []any{"mcp__weather__delete_device"}},
	})

	snap := Files{Home: home}.Snapshot([]string{root, app, other})
	if snap.ConfigErr != nil {
		t.Fatalf("ConfigErr = %v", snap.ConfigErr)
	}
	if snap.Folders[0].Key != key || snap.Folders[1].Key != key {
		t.Fatalf("keys = %q, %q; want both %q", snap.Folders[0].Key, snap.Folders[1].Key, key)
	}
	res := snap.State()
	if !reflect.DeepEqual(res.Folders, []string{root, app, other}) {
		t.Fatalf("folders = %v", res.Folders)
	}
	var names []string
	for _, s := range res.Servers {
		names = append(names, s.Name)
	}
	if want := []string{"aws", "legacy", "nope", "pending", "shared", "stripe", "weather"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	s := byName(t, res)

	type want struct {
		origin    koewire.McpServerOrigin
		transport koewire.McpTransport
		enabled   bool
		disabled  bool
		approval  string
		overrides bool
		command   string
	}
	cases := map[string]want{
		// A local server over the user one: a customization.
		"weather": {koewire.McpServerOriginLocal, koewire.McpTransportStdio, true, false, "", true, "npx"},
		// A user server without type and with a command: stdio; disabled in the entry.
		"aws": {koewire.McpServerOriginUser, koewire.McpTransportStdio, false, true, "", false, "aws-mcp"},
		// A user server without type and with a url: http.
		"stripe": {koewire.McpServerOriginUser, koewire.McpTransportHTTP, true, false, "", false, ""},
		// An approved project server over the user one; the root's file wins over the parent's.
		"shared": {koewire.McpServerOriginProject, koewire.McpTransportStdio, true, false, "approved", false, "root-shared"},
		// A pending project server leaves the user one in effect.
		"pending": {koewire.McpServerOriginUser, koewire.McpTransportStdio, true, false, "pending", false, "user-pending"},
		// Only in the parent's .mcp.json, approved in settings.json.
		"legacy": {koewire.McpServerOriginProject, koewire.McpTransportSse, true, false, "approved", false, ""},
		// Rejected: a project server that does not start.
		"nope": {koewire.McpServerOriginProject, koewire.McpTransportStdio, false, false, "rejected", false, "root-nope"},
	}
	for name, w := range cases {
		got := s[name]
		var command string
		if got.Definition.Command != nil {
			command = *got.Definition.Command
		}
		if got.Origin != w.origin || got.Definition.Type != w.transport || got.Enabled != w.enabled || got.Disabled != w.disabled ||
			approvalOf(got) != w.approval || got.Overrides != w.overrides || command != w.command {
			t.Errorf("%s = origin %s type %s enabled %v disabled %v approval %q overrides %v command %q; want %+v",
				name, got.Origin, got.Definition.Type, got.Enabled, got.Disabled, approvalOf(got), got.Overrides, command, w)
		}
	}
	if args := s["weather"].Definition.Args; !reflect.DeepEqual(args, []string{"weather", "--profile", "client"}) {
		t.Errorf("weather args = %v", args)
	}
	if f := s["shared"].ProjectFile; f == nil || *f != filepath.Join(folderkey.Resolved(root), ".mcp.json") {
		t.Errorf("shared project file = %v", f)
	}
	if f := s["legacy"].ProjectFile; f == nil || *f != filepath.Join(folderkey.Resolved(parent), ".mcp.json") {
		t.Errorf("legacy project file = %v", f)
	}
	if s["weather"].ProjectFile != nil || s["aws"].Approval != nil {
		t.Errorf("weather project file %v, aws approval %v: want none", s["weather"].ProjectFile, s["aws"].Approval)
	}
	// Denied tools, from settings.local.json and settings.json.
	if d := s["shared"].DeniedTools; !reflect.DeepEqual(d, []string{"drop_table"}) {
		t.Errorf("shared denied = %v", d)
	}
	if d := s["weather"].DeniedTools; !reflect.DeepEqual(d, []string{"delete_device"}) {
		t.Errorf("weather denied = %v", d)
	}
	// Unknown keys kept, numbers exact.
	stripe := s["stripe"].Definition
	if stripe.Extra["timeout"] != int64(30000) || stripe.Extra["oauth"] == nil || stripe.Headers["Authorization"] != "Bearer x" {
		t.Errorf("stripe = %+v", stripe)
	}
	if s["aws"].Definition.Env["AWS_PROFILE"] != "secret" || s["aws"].Definition.Extra != nil {
		t.Errorf("aws = %+v", s["aws"].Definition)
	}
	// App shares the root's entry, gets the same .mcp.json files and reads
	// the git root's settings: it resolves as the root. The other folder has
	// no local server, no project servers and nothing disabled.
	for name, w := range map[string][]string{
		"weather": {other},
		"aws":     {other},
		"stripe":  nil,
		"shared":  {other},
		"pending": nil,
		"legacy":  {other},
		"nope":    {other},
	} {
		if got := s[name].DifferingFolders; !reflect.DeepEqual(got, w) {
			t.Errorf("%s differing = %v, want %v", name, got, w)
		}
	}
}

// Edge case: ~/.claude.json absent or unreadable reads as empty.
func TestMissingOrUnreadableClaudeConfig(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, home string){
		"absent":     func(*testing.T, string) {},
		"not json":   func(t *testing.T, home string) { writeFile(t, filepath.Join(home, ".claude.json"), "{ not json") },
		"not object": func(t *testing.T, home string) { writeFile(t, filepath.Join(home, ".claude.json"), "[1, 2]") },
		"trailing": func(t *testing.T, home string) {
			writeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {}} {}`)
		},
		"directory": func(t *testing.T, home string) { mkdir(t, filepath.Join(home, ".claude.json")) },
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			root := t.TempDir()
			setup(t, home)
			files := Files{Home: home}
			snap := files.Snapshot([]string{root})
			if (snap.ConfigErr == nil) != (name == "absent") {
				t.Errorf("ConfigErr = %v", snap.ConfigErr)
			}
			res := snap.State()
			if len(res.Servers) != 0 || !reflect.DeepEqual(res.Folders, []string{root}) {
				t.Errorf("state = %+v, want empty", res)
			}
			user, err := files.UserServers()
			if len(user) != 0 || (err == nil) != (name == "absent") {
				t.Errorf("user servers = %v, %v", user, err)
			}
			if l := UserList(user); l == nil || len(l) != 0 {
				t.Errorf("user list = %#v, want empty", l)
			}
		})
	}
}

func TestUserList(t *testing.T) {
	home := t.TempDir()
	writeJSON(t, filepath.Join(home, ".claude.json"), map[string]any{"mcpServers": map[string]any{
		"zeta": stdio("z"), "Alpha": stdio("a"), "beta": map[string]any{"type": "http", "url": "https://b"},
	}})
	user, err := Files{Home: home}.UserServers()
	if err != nil {
		t.Fatal(err)
	}
	list := UserList(user)
	var names []string
	for _, s := range list {
		names = append(names, s.Name)
		if s.Origin != koewire.McpServerOriginUser || !s.Enabled || s.Disabled {
			t.Errorf("%s = %+v", s.Name, s)
		}
	}
	if !reflect.DeepEqual(names, []string{"Alpha", "beta", "zeta"}) {
		t.Errorf("names = %v", names)
	}
}

func TestParseDefinition(t *testing.T) {
	for name, c := range map[string]struct {
		raw  string
		want koewire.McpTransport
	}{
		"typed sse":       {`{"type": "sse", "url": "u"}`, koewire.McpTransportSse},
		"url only":        {`{"url": "u"}`, koewire.McpTransportHTTP},
		"url and command": {`{"url": "u", "command": "c"}`, koewire.McpTransportStdio},
		"command":         {`{"command": "c"}`, koewire.McpTransportStdio},
		"unknown type":    {`{"type": "ws", "url": "u"}`, koewire.McpTransportHTTP},
	} {
		v, err := decodeJSON([]byte(c.raw))
		if err != nil {
			t.Fatal(err)
		}
		if got := ParseDefinition(v.(map[string]any)).Type; got != c.want {
			t.Errorf("%s: type %s, want %s", name, got, c.want)
		}
	}
	v, _ := decodeJSON([]byte(`{"command": "c", "args": ["a", 1, "b"], "env": {"K": "v", "N": 2}, "timeout": 1.5, "big": 9007199254740993, "headersHelper": "h"}`))
	d := ParseDefinition(v.(map[string]any))
	if !reflect.DeepEqual(d.Args, []string{"a", "b"}) || !reflect.DeepEqual(d.Env, map[string]string{"K": "v"}) {
		t.Errorf("args %v env %v", d.Args, d.Env)
	}
	if !reflect.DeepEqual(d.Extra, map[string]any{"timeout": 1.5, "big": int64(9007199254740993), "headersHelper": "h"}) {
		t.Errorf("extra = %#v", d.Extra)
	}
}

func TestRuleNames(t *testing.T) {
	if got := RuleServer("my server.v2"); got != "mcp__my_server_v2" {
		t.Errorf("RuleServer = %q", got)
	}
	if got := RuleTool("weather-io", "list devices/ñ"); got != "mcp__weather-io__list_devices__" {
		t.Errorf("RuleTool = %q", got)
	}
	rules := map[string]bool{"mcp__a_b__x": true, "mcp__a_b__y": true, "mcp__a_bc__z": true, "mcp__a_b": true, "Bash(ls)": true}
	if got := toolsInRules("a b", rules); !reflect.DeepEqual(got, []string{"x", "y"}) {
		t.Errorf("tools = %v", got)
	}
}

// An approval in a parent folder (outside git) does not approve the server
// in a subfolder, which still gets the parent's .mcp.json.
func TestApprovalIsPerFolder(t *testing.T) {
	home := t.TempDir()
	parent := t.TempDir()
	child := mkdir(t, filepath.Join(parent, "child"))
	writeJSON(t, filepath.Join(parent, ".mcp.json"), map[string]any{"mcpServers": map[string]any{"p": stdio("p")}})
	writeJSON(t, LocalSettings(parent), map[string]any{"enabledMcpjsonServers": []any{"p"}})
	snap := Files{Home: home}.Snapshot([]string{parent, child})
	s := byName(t, snap.State())["p"]
	if approvalOf(s) != "approved" || !s.Enabled || !reflect.DeepEqual(s.DifferingFolders, []string{child}) {
		t.Errorf("p = %+v", s)
	}
	if a := snap.Folders[1].Approval("p"); a != koewire.McpApprovalPending {
		t.Errorf("child approval = %s", a)
	}
	if snap.Folders[1].Key == snap.Folders[0].Key {
		t.Errorf("parent and child share key %q outside git", snap.Folders[0].Key)
	}
}
