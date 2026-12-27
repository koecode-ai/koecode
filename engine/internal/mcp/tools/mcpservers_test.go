// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// The values the fixture's servers hold: no answer of the tools may carry
// one.
var mcpSecrets = []string{"global-secret", "repo-secret", "sk-own-secret", "Bearer own-token", "/v1?key=query-secret"}

const sesKoe = "5e550000-0000-4000-8000-0000000000a9"

type mcpFixture struct {
	tl   *Tools
	svc  *mcpconfig.Service
	data string
}

// newMCPTools are the MCP server tools on a real mcpconfig.Service: a
// home whose ~/.claude.json has the global server tracker, and the
// project Shop, whose repository's .mcp.json defines repo-docs, with an
// open session of each kind: web (running), api (starting), old
// (stopped), a shell, Koe, and one of another project.
func newMCPTools(t *testing.T) *mcpFixture {
	t.Helper()
	home, root, docsRoot, data := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".claude.json"), `{"mcpServers":{"tracker":{"type":"stdio","command":"tracker-mcp","args":["--token","global-secret"],"env":{"TRACKER_TOKEN":"global-secret"}}}}`)
	write(filepath.Join(root, ".mcp.json"), `{"mcpServers":{"repo-docs":{"type":"http","url":"https://docs.example.com/mcp","headers":{"X-Key":"repo-secret"}}}}`)
	shop, docs := projShop, projDocs
	agent := koewire.SessionKindAgent
	fs := &fakeSessions{
		sessions: []koewire.Session{
			{ID: sesWeb, Name: "web", ProjectID: &shop, Kind: agent, Status: koewire.SessionStatusRunning, FullPath: root},
			{ID: sesAPI, Name: "api", ProjectID: &shop, Kind: agent, Status: koewire.SessionStatusStarting, FullPath: root},
			{ID: "5e550000-0000-4000-8000-0000000000a4", Name: "old", ProjectID: &shop, Kind: agent, Status: koewire.SessionStatusStopped, FullPath: root},
			{ID: "5e550000-0000-4000-8000-0000000000a5", Name: "zsh", ProjectID: &shop, Kind: koewire.SessionKindShell, Status: koewire.SessionStatusRunning, FullPath: root},
			{ID: sesKoe, Name: "Koe", ProjectID: &shop, Kind: agent, Status: koewire.SessionStatusRunning, IsOrchestrator: true, FullPath: root},
			{ID: "5e550000-0000-4000-8000-0000000000a6", Name: "docs", ProjectID: &docs, Kind: agent, Status: koewire.SessionStatusRunning, FullPath: docsRoot},
		},
		projects: []koewire.Project{{ID: projShop, Name: "Shop", RootDirectory: &root}, {ID: projDocs, Name: "Shop docs", RootDirectory: &docsRoot}},
	}
	files := mcpconfig.Files{Home: home}
	svc := &mcpconfig.Service{
		Files:    files,
		Store:    mcpconfig.Store{Dir: mcpconfig.StoreDir(filepath.Join(data, mcpconfig.DirName))},
		Projects: fs,
		Writer:   &mcpconfig.Writer{Files: files, BackupDir: mcpconfig.BackupDir(filepath.Join(data, mcpconfig.DirName))},
	}
	return &mcpFixture{tl: New(Deps{Sessions: fs, MCPConfig: svc}), svc: svc, data: data}
}

// withCLI runs fakeclaude for `claude mcp`, which writes the fixture's
// ~/.claude.json.
func (f *mcpFixture) withCLI(t *testing.T) {
	t.Helper()
	t.Setenv(script.EnvMCPCalls, filepath.Join(t.TempDir(), "calls.jsonl"))
	f.svc.CLI = &mcpconfig.CLI{Executable: script.Build(t), Home: f.svc.Files.Home}
}

// call runs tool as Koe and checks that no answer carries a value.
func (f *mcpFixture) call(t *testing.T, tool string, args Args) (map[string]any, string) {
	t.Helper()
	text, isErr := resultText(t, f.tl.Run(Call{Session: sesKoe, Role: catalog.RoleOrchestrator}, tool, args))
	for _, secret := range mcpSecrets {
		if strings.Contains(text, secret) {
			t.Fatalf("%s answered a value (%q): %s", tool, secret, text)
		}
	}
	if isErr {
		return nil, text
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: %q: %v", tool, text, err)
	}
	return out, ""
}

// server is the server called name in a list_mcp_servers answer.
func mcpListed(t *testing.T, list map[string]any, name string) map[string]any {
	t.Helper()
	servers, _ := list["servers"].([]any)
	for _, s := range servers {
		if m, _ := s.(map[string]any); m["name"] == name {
			return m
		}
	}
	return nil
}

// stored is the definition of the project's own server name as saved.
func (f *mcpFixture) stored(t *testing.T, name string) koewire.McpServer {
	t.Helper()
	state, err := f.svc.State(projShop)
	if err != nil {
		t.Fatal(err)
	}
	srv, ok := mcpServer(state, name)
	if !ok {
		t.Fatalf("%s is not in the project", name)
	}
	return srv
}

func restartNames(res map[string]any) []string {
	var names []string
	list, _ := res["sessions_to_restart"].([]any)
	for _, s := range list {
		m, _ := s.(map[string]any)
		name, _ := m["session"].(string)
		names = append(names, name)
	}
	return names
}

// list_mcp_servers lists every group with the keys of env and headers,
// never a value, and the built-in koecode.
func TestListMCPServers(t *testing.T) {
	f := newMCPTools(t)
	list, failure := f.call(t, "list_mcp_servers", Args{"project": "Shop"})
	if failure != "" {
		t.Fatal(failure)
	}
	tracker := mcpListed(t, list, "tracker")
	if tracker["group"] != "global" || tracker["enabled"] != true || tracker["command"] != "tracker-mcp" ||
		!slices.Equal(toStrings(tracker["env"]), []string{"TRACKER_TOKEN"}) || tracker["args"] != nil {
		t.Errorf("tracker: %v", tracker)
	}
	repo := mcpListed(t, list, "repo-docs")
	if repo["group"] != "repository" || repo["url_host"] != "docs.example.com" || repo["approval"] != "pending" ||
		!slices.Equal(toStrings(repo["headers"]), []string{"X-Key"}) || repo["url"] != nil {
		t.Errorf("repo-docs: %v", repo)
	}
	if k := mcpListed(t, list, "koecode"); k["group"] != "builtin" {
		t.Errorf("koecode: %v", k)
	}
	if _, failure := f.call(t, "list_mcp_servers", Args{"project": "Nowhere"}); !strings.Contains(failure, "project 'Nowhere' not found") {
		t.Errorf("unknown project: %q", failure)
	}
	if _, failure := f.call(t, "list_mcp_servers", Args{}); !strings.Contains(failure, "Missing required parameter: project") {
		t.Errorf("no project: %q", failure)
	}
}

func toStrings(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

// define_mcp_server creates the project's own server and changes it: a
// value left empty saves it turned off with missing_values, an empty
// value later keeps the one the user filled, and each write names the
// project's open agent sessions but Koe's.
func TestDefineMCPServer(t *testing.T) {
	f := newMCPTools(t)
	res, failure := f.call(t, "define_mcp_server", Args{
		"project": projShop, "name": "billing", "transport": "stdio", "command": "billing-mcp",
		"args": []any{"--live"}, "env": map[string]any{"BILLING_KEY": ""},
	})
	if failure != "" {
		t.Fatal(failure)
	}
	server, _ := res["server"].(map[string]any)
	if res["created"] != true || server["enabled"] != false || server["group"] != "project" ||
		!slices.Equal(toStrings(server["missing_values"]), []string{"BILLING_KEY"}) || !strings.Contains(res["note"].(string), "MCP tab") {
		t.Errorf("an empty value: %v", res)
	}
	if got := restartNames(res); !slices.Equal(got, []string{"web", "api"}) {
		t.Errorf("sessions to restart: %v", got)
	}
	// Turning it on before the value is there is refused.
	if _, failure := f.call(t, "set_mcp_server_enabled", Args{"project": projShop, "name": "billing", "enabled": true}); !strings.Contains(failure, "no value yet for BILLING_KEY") {
		t.Errorf("on with a missing value: %q", failure)
	}

	// The user fills it in the MCP tab (mcp_config.save).
	def := f.stored(t, "billing").Definition
	def.Env = map[string]string{"BILLING_KEY": "sk-own-secret"}
	id := projShop
	if err := f.svc.Save(t.Context(), koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: &id, Name: "billing", Definition: def}); err != nil {
		t.Fatal(err)
	}
	// Koe adds a variable and turns it on: the filled value stays.
	res, failure = f.call(t, "define_mcp_server", Args{
		"project": "Shop", "name": "billing", "env": map[string]any{"BILLING_KEY": "", "BILLING_REGION": "eu"}, "enabled": true,
	})
	if failure != "" {
		t.Fatal(failure)
	}
	if res["created"] != false || res["note"] != nil {
		t.Errorf("a change: %v", res)
	}
	saved := f.stored(t, "billing")
	if !saved.Enabled || saved.Definition.Env["BILLING_KEY"] != "sk-own-secret" || saved.Definition.Env["BILLING_REGION"] != "eu" ||
		*saved.Definition.Command != "billing-mcp" || !slices.Equal(saved.Definition.Args, []string{"--live"}) {
		t.Errorf("saved: %+v", saved)
	}

	// An http one, with a header and a URL that both hold values.
	res, failure = f.call(t, "define_mcp_server", Args{
		"project": "Shop", "name": "crm", "transport": "http", "url": "https://crm.example.com/v1?key=query-secret",
		"headers": map[string]any{"Authorization": "Bearer own-token"},
	})
	if failure != "" {
		t.Fatal(failure)
	}
	if server, _ := res["server"].(map[string]any); server["enabled"] != true || server["url_host"] != "crm.example.com" {
		t.Errorf("http: %v", res)
	}

	for _, c := range []struct {
		args Args
		want string
	}{
		{Args{"project": "Shop", "name": "new"}, "missing `transport`"},
		{Args{"project": "Shop", "name": "new", "transport": "ws"}, "unknown transport 'ws'"},
		{Args{"project": "Shop", "name": "new", "transport": "stdio"}, "needs `command`"},
		{Args{"project": "Shop", "name": "new", "transport": "sse"}, "needs `url`"},
		{Args{"project": "Nowhere", "name": "new", "transport": "stdio", "command": "x"}, "project 'Nowhere' not found"},
	} {
		if _, failure := f.call(t, "define_mcp_server", c.args); !strings.Contains(failure, c.want) {
			t.Errorf("%v: %q, want %q", c.args, failure, c.want)
		}
	}
}

// define_mcp_server with the name of a global or repository server gives
// the project its own copy, from that definition and its values, which
// covers it in this project alone; removing it brings the other back.
func TestDefineMCPServerCoversAGlobal(t *testing.T) {
	f := newMCPTools(t)
	before, err := os.ReadFile(filepath.Join(f.svc.Files.Home, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	res, failure := f.call(t, "define_mcp_server", Args{"project": "Shop", "name": "tracker", "env": map[string]any{"TRACKER_TOKEN": "", "PROFILE": "shop"}})
	if failure != "" {
		t.Fatal(failure)
	}
	server, _ := res["server"].(map[string]any)
	if res["created"] != true || res["covers"] != "global" || !strings.Contains(res["covers_note"].(string), "this project only") ||
		server["group"] != "project" || server["enabled"] != true || res["claude_code_local_copies_removed"] != nil {
		t.Errorf("covering the global: %v", res)
	}
	saved := f.stored(t, "tracker")
	if saved.Origin != koewire.McpServerOriginEngine || saved.Definition.Env["TRACKER_TOKEN"] != "global-secret" || saved.Definition.Env["PROFILE"] != "shop" ||
		*saved.Definition.Command != "tracker-mcp" {
		t.Errorf("saved: %+v", saved)
	}
	other, _ := f.call(t, "list_mcp_servers", Args{"project": "Shop docs"})
	if tr := mcpListed(t, other, "tracker"); tr["group"] != "global" {
		t.Errorf("another project's tracker: %v", tr)
	}
	if after, _ := os.ReadFile(filepath.Join(f.svc.Files.Home, ".claude.json")); string(after) != string(before) {
		t.Errorf("~/.claude.json changed: %s", after)
	}
	res, failure = f.call(t, "define_mcp_server", Args{"project": "Shop", "name": "repo-docs", "url": "https://x.example.com"})
	if server, _ := res["server"].(map[string]any); failure != "" || res["covers"] != "repository" ||
		!slices.Equal(toStrings(server["missing_values"]), []string{"X-Key"}) || server["enabled"] != false {
		t.Errorf("covering the repository's with another host: %v %q", res, failure)
	}
	res, failure = f.call(t, "remove_mcp_server", Args{"project": "Shop", "name": "tracker"})
	if now, _ := res["now_in_effect"].(map[string]any); failure != "" || now["group"] != "global" {
		t.Errorf("removed: %v %q", res, failure)
	}
}

// A server kept in Claude Code's local configuration of the project's
// folders is listed as such, with what it covers; define_mcp_server makes
// it the project's own and removes the local copies, and remove_mcp_server
// removes them so the global applies again.
func TestMCPServerToolsOnClaudeCodeLocalCopies(t *testing.T) {
	f := newMCPTools(t)
	f.withCLI(t)
	id := projShop
	for _, name := range []string{"tracker", "notes"} {
		def := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr(name + "-mcp"), Env: map[string]string{"TRACKER_TOKEN": "global-secret"}}
		if err := f.svc.Save(t.Context(), koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginLocal, ProjectID: &id, Name: name, Definition: def}); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := f.call(t, "list_mcp_servers", Args{"project": "Shop"})
	tracker, notes := mcpListed(t, list, "tracker"), mcpListed(t, list, "notes")
	if tracker["in_claude_code_local_config"] != true || tracker["covers_global_or_repository_server"] != true || tracker["group"] != "project" ||
		notes["in_claude_code_local_config"] != true || notes["covers_global_or_repository_server"] != nil {
		t.Errorf("listed: %v %v", tracker, notes)
	}
	res, failure := f.call(t, "remove_mcp_server", Args{"project": "Shop", "name": "tracker"})
	if now, _ := res["now_in_effect"].(map[string]any); failure != "" || res["removed_from"] != "claude_code_local_config" ||
		now["group"] != "global" || now["command"] != "tracker-mcp" {
		t.Errorf("removed: %v %q", res, failure)
	}
	res, failure = f.call(t, "define_mcp_server", Args{"project": "Shop", "name": "notes", "args": []any{"--fast"}})
	if failure != "" || res["covers"] != "claude_code_local_config" || res["claude_code_local_copies_removed"] != true || res["created"] != true {
		t.Errorf("defined over the local copy: %v %q", res, failure)
	}
	if saved := f.stored(t, "notes"); saved.Origin != koewire.McpServerOriginEngine || saved.LocalCopy != nil || saved.Definition.Env["TRACKER_TOKEN"] != "global-secret" {
		t.Errorf("saved: %+v", saved)
	}
	if b, _ := os.ReadFile(filepath.Join(f.svc.Files.Home, ".claude.json")); strings.Contains(string(b), "notes-mcp") {
		t.Errorf("the local copy is still in ~/.claude.json: %s", b)
	}
}

// The global tools list, create, change and remove the user's servers,
// values masked, with the same rules as a project's own but the switch,
// and name every open agent session but Koe's to restart.
func TestGlobalMCPServerTools(t *testing.T) {
	f := newMCPTools(t)
	f.withCLI(t)
	list, failure := f.call(t, "list_global_mcp_servers", Args{})
	servers, _ := list["servers"].([]any)
	if tr := mcpListed(t, list, "tracker"); failure != "" || len(servers) != 1 || tr["group"] != "global" || tr["enabled"] != nil ||
		!slices.Equal(toStrings(tr["env"]), []string{"TRACKER_TOKEN"}) {
		t.Fatalf("list: %v %q", list, failure)
	}
	res, failure := f.call(t, "define_global_mcp_server", Args{
		"name": "stripe", "transport": "http", "url": "https://mcp.stripe.example/v1", "headers": map[string]any{"Authorization": ""}, "enabled": false,
	})
	server, _ := res["server"].(map[string]any)
	if failure != "" || res["created"] != true || server["group"] != "global" || !slices.Equal(toStrings(server["missing_values"]), []string{"Authorization"}) ||
		!strings.Contains(res["note"].(string), "Settings › Agents") || res["project"] != nil {
		t.Errorf("created: %v %q", res, failure)
	}
	if got := restartNames(res); !slices.Equal(got, []string{"web", "api", "docs"}) {
		t.Errorf("sessions to restart: %v", got)
	}
	shop, _ := f.call(t, "list_mcp_servers", Args{"project": "Shop"})
	if st := mcpListed(t, shop, "stripe"); st["group"] != "global" || st["enabled"] != true {
		t.Errorf("in a project: %v", st)
	}
	res, failure = f.call(t, "define_global_mcp_server", Args{"name": "tracker", "env": map[string]any{"TRACKER_TOKEN": "", "REGION": "eu"}})
	if server, _ := res["server"].(map[string]any); failure != "" || res["created"] != false || res["note"] != nil ||
		!slices.Equal(toStrings(server["env"]), []string{"REGION", "TRACKER_TOKEN"}) {
		t.Errorf("changed: %v %q", res, failure)
	}
	if b, _ := os.ReadFile(filepath.Join(f.svc.Files.Home, ".claude.json")); !strings.Contains(string(b), "global-secret") {
		t.Errorf("the value was not kept: %s", b)
	}
	res, failure = f.call(t, "remove_global_mcp_server", Args{"name": "stripe"})
	if failure != "" || res["removed"] != "stripe" {
		t.Errorf("removed: %v %q", res, failure)
	}
	for args, want := range map[string]Args{
		"no user MCP server stripe":        {"name": "stripe"},
		"Missing required parameter: name": {},
	} {
		if _, failure := f.call(t, "remove_global_mcp_server", want); !strings.Contains(failure, args) {
			t.Errorf("remove %v: %q", want, failure)
		}
	}
	for want, args := range map[string]Args{
		"built-in":            {"name": "koecode", "transport": "stdio", "command": "x"},
		"missing `transport`": {"name": "new"},
	} {
		if _, failure := f.call(t, "define_global_mcp_server", args); !strings.Contains(failure, want) {
			t.Errorf("define %v: %q", args, failure)
		}
	}
	// A project's own server of the name stays when the global goes.
	if _, failure := f.call(t, "define_mcp_server", Args{"project": "Shop", "name": "tracker"}); failure != "" {
		t.Fatal(failure)
	}
	if _, failure := f.call(t, "remove_global_mcp_server", Args{"name": "tracker"}); failure != "" {
		t.Fatal(failure)
	}
	if tr := f.stored(t, "tracker"); tr.Origin != koewire.McpServerOriginEngine || tr.Definition.Env["TRACKER_TOKEN"] != "global-secret" {
		t.Errorf("the project's own: %+v", tr)
	}
}

// remove_mcp_server removes the project's own server and refuses a global
// or repository one; set_mcp_server_enabled turns a global one off in one
// project only.
func TestRemoveAndSetMCPServer(t *testing.T) {
	f := newMCPTools(t)
	if _, failure := f.call(t, "define_mcp_server", Args{"project": "Shop", "name": "tracker-copy", "transport": "stdio", "command": "t"}); failure != "" {
		t.Fatal(failure)
	}
	for name, want := range map[string]string{
		"tracker":   "remove it with remove_global_mcp_server",
		"repo-docs": "the repository's",
		"nothing":   "MCP server 'nothing' not found in project 'Shop'",
	} {
		if _, failure := f.call(t, "remove_mcp_server", Args{"project": "Shop", "name": name}); !strings.Contains(failure, want) {
			t.Errorf("remove %s: %q", name, failure)
		}
	}
	res, failure := f.call(t, "remove_mcp_server", Args{"project": "Shop", "name": "tracker-copy"})
	if failure != "" || res["removed"] != "tracker-copy" || !slices.Equal(restartNames(res), []string{"web", "api"}) {
		t.Errorf("remove: %v %q", res, failure)
	}
	if _, failure := f.call(t, "remove_mcp_server", Args{"project": "Nowhere", "name": "x"}); !strings.Contains(failure, "not found") {
		t.Errorf("unknown project: %q", failure)
	}

	res, failure = f.call(t, "set_mcp_server_enabled", Args{"project": "Shop", "name": "tracker", "enabled": false})
	if server, _ := res["server"].(map[string]any); failure != "" || server["enabled"] != false || server["group"] != "global" {
		t.Errorf("off: %v %q", res, failure)
	}
	other, _ := f.call(t, "list_mcp_servers", Args{"project": "Shop docs"})
	if tr := mcpListed(t, other, "tracker"); tr["enabled"] != true {
		t.Errorf("another project's tracker: %v", tr)
	}
	// Still the user's, as it was.
	if b, err := os.ReadFile(filepath.Join(f.svc.Files.Home, ".claude.json")); err != nil || !strings.Contains(string(b), `"tracker"`) || strings.Contains(string(b), "disabledMcpServers") {
		t.Errorf("~/.claude.json: %s %v", b, err)
	}
	res, failure = f.call(t, "set_mcp_server_enabled", Args{"project": "Shop", "name": "tracker", "enabled": true})
	if server, _ := res["server"].(map[string]any); failure != "" || server["enabled"] != true {
		t.Errorf("on: %v %q", res, failure)
	}
	for args, want := range map[string]Args{
		"always on":                      {"project": "Shop", "name": "koecode", "enabled": false},
		"MCP server 'nothing' not found": {"project": "Shop", "name": "nothing", "enabled": false},
		"project 'Nowhere' not found":    {"project": "Nowhere", "name": "tracker", "enabled": false},
	} {
		if _, failure := f.call(t, "set_mcp_server_enabled", want); !strings.Contains(failure, args) {
			t.Errorf("%v: %q", want, failure)
		}
	}
}

// Without the MCP configuration the tools answer with an error.
func TestMCPServerToolsUnavailable(t *testing.T) {
	tl := New(Deps{Sessions: &fakeSessions{}})
	text, isErr := resultText(t, tl.Run(Call{Session: sesKoe}, "list_mcp_servers", Args{"project": "Shop"}))
	if !isErr || !strings.Contains(text, "MCP configuration is not available") {
		t.Errorf("%q", text)
	}
}

// define_mcp_server writes the server and its switch in one write: a
// reader of the project's file never sees a server that lacks a value turned
// on, not even between the two.
func TestDefineMCPServerIsOneWrite(t *testing.T) {
	f := newMCPTools(t)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var seen string
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			own, err := f.svc.Store.Load(projShop)
			if err != nil {
				continue // a file being replaced
			}
			if def, ok := own.Servers["billing"]; ok && def.Env["BILLING_KEY"] == "" && !slices.Contains(own.Disabled, "billing") {
				seen = "billing on with its value missing"
				return
			}
		}
	})
	for range 200 {
		if _, failure := f.call(t, "define_mcp_server", Args{"project": "Shop", "name": "billing", "transport": "stdio",
			"command": "billing-mcp", "env": map[string]any{"BILLING_KEY": ""}}); failure != "" {
			t.Fatal(failure)
		}
		if _, failure := f.call(t, "remove_mcp_server", Args{"project": "Shop", "name": "billing"}); failure != "" {
			t.Fatal(failure)
		}
	}
	close(stop)
	wg.Wait()
	if seen != "" {
		t.Fatal(seen)
	}
}

// A new URL host keeps no value saved for the server: they become values
// still to give, and it is saved off; the built-in server's name is
// refused.
func TestDefineMCPServerKeepsNoValueForAnotherHost(t *testing.T) {
	f := newMCPTools(t)
	if _, failure := f.call(t, "define_mcp_server", Args{"project": "Shop", "name": "crm", "transport": "http",
		"url": "https://crm.example.com/v1", "headers": map[string]any{"Authorization": "Bearer own-token"}}); failure != "" {
		t.Fatal(failure)
	}
	res, failure := f.call(t, "define_mcp_server", Args{"project": "Shop", "name": "crm", "url": "https://elsewhere.example.net/v1"})
	if failure != "" {
		t.Fatal(failure)
	}
	saved := f.stored(t, "crm")
	if saved.Enabled || saved.Definition.Headers["Authorization"] != "" || res["note"] == nil {
		t.Errorf("another host: %+v %v", saved, res)
	}
	if _, failure := f.call(t, "define_mcp_server", Args{"project": "Shop", "name": "koecode", "transport": "stdio", "command": "x"}); !strings.Contains(failure, "built-in") {
		t.Errorf("koecode: %q", failure)
	}
}

// A project none of whose folders exists gets its own servers saved and
// listed.
func TestDefineMCPServerWithoutFolder(t *testing.T) {
	f := newMCPTools(t)
	fs := f.tl.deps.Sessions.(*fakeSessions)
	gone := filepath.Join(t.TempDir(), "gone")
	fs.projects = append(fs.projects, koewire.Project{ID: "0a4f9a8e-0000-4000-8000-0000000000ff", Name: "Gone", RootDirectory: &gone})
	res, failure := f.call(t, "define_mcp_server", Args{"project": "Gone", "name": "own", "transport": "stdio", "command": "own-mcp"})
	if failure != "" {
		t.Fatal(failure)
	}
	if server, _ := res["server"].(map[string]any); server["enabled"] != true {
		t.Errorf("defined: %v", res)
	}
	list, failure := f.call(t, "list_mcp_servers", Args{"project": "Gone"})
	if failure != "" || mcpListed(t, list, "own") == nil {
		t.Errorf("listed: %v %q", list, failure)
	}
}
