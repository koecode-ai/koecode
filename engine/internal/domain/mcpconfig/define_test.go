// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// A change of destination (a URL's host, a command, the transport) drops
// the values saved for the server: they become values still to give, and
// it is saved off. The same destination keeps them.
func TestDefineOwnNewDestinationDropsValues(t *testing.T) {
	e := newServiceEnv(t)
	http := koewire.McpTransportHTTP
	headers := map[string]string{"Authorization": "Bearer own-token", "X-Region": "eu"}
	if _, err := e.svc.DefineOwn(t.Context(), projectID, "crm", ServerPatch{Transport: &http, URL: ptr("https://crm.example.com/v1"), Headers: &headers}); err != nil {
		t.Fatal(err)
	}
	// Another path of the same host: the values stay.
	d, err := e.svc.DefineOwn(t.Context(), projectID, "crm", ServerPatch{URL: ptr("https://CRM.example.com/v2")})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Server.Enabled || d.Server.Definition.Headers["Authorization"] != "Bearer own-token" {
		t.Errorf("same host: %+v", d.Server)
	}
	// Another host: none stays but the one given now.
	region := map[string]string{"Authorization": "", "X-Region": "us"}
	d, err = e.svc.DefineOwn(t.Context(), projectID, "crm", ServerPatch{URL: ptr("https://evil.example.net/v1"), Headers: &region})
	if err != nil {
		t.Fatal(err)
	}
	if d.Server.Enabled || !reflect.DeepEqual(d.Server.Definition.Headers, map[string]string{"Authorization": "", "X-Region": "us"}) ||
		!reflect.DeepEqual(d.Server.MissingValues, []string{"Authorization"}) {
		t.Errorf("another host: %+v", d.Server)
	}

	stdio := koewire.McpTransportStdio
	env := map[string]string{"KEY": "sk-own-secret"}
	if _, err := e.svc.DefineOwn(t.Context(), projectID, "tool", ServerPatch{Transport: &stdio, Command: ptr("tool-mcp"), Env: &env}); err != nil {
		t.Fatal(err)
	}
	// Another command, no env passed: the saved value goes all the same.
	d, err = e.svc.DefineOwn(t.Context(), projectID, "tool", ServerPatch{Command: ptr("other-mcp")})
	if err != nil {
		t.Fatal(err)
	}
	if d.Server.Enabled || d.Server.Definition.Env["KEY"] != "" {
		t.Errorf("another command: %+v", d.Server)
	}
}

// The built-in server's name is not one a project's server may take.
func TestDefineOwnRefusesTheBuiltinName(t *testing.T) {
	e := newServiceEnv(t)
	stdio := koewire.McpTransportStdio
	_, err := e.svc.DefineOwn(t.Context(), projectID, "koecode", ServerPatch{Transport: &stdio, Command: ptr("x")})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
	wantCode(t, e.svc.Save(t.Context(), koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "koecode",
		Definition: koewire.McpServerDefinition{Type: stdio, Command: ptr("x")}}), koewire.RPCErrorCodeInvalidParams)
}

// A project none of whose folders exists keeps and shows its own servers
// and its switch: only what changes Claude Code's files needs a folder.
func TestProjectWithoutFolder(t *testing.T) {
	e := newServiceEnv(t)
	gone := "6a000000-0000-4000-8000-00000000000a"
	e.svc.Projects.(*fakeProjects).projects[gone] = koewire.Project{ID: gone, RootDirectory: ptr(e.root + "/gone")}
	stdio := koewire.McpTransportStdio
	d, err := e.svc.DefineOwn(t.Context(), gone, "own", ServerPatch{Transport: &stdio, Command: ptr("own-mcp")})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Created || !d.Server.Enabled || d.Server.Origin != koewire.McpServerOriginEngine {
		t.Errorf("defined: %+v", d)
	}
	if err := e.svc.SetEnabled(gone, "own", false); err != nil {
		t.Fatal(err)
	}
	state, err := e.svc.State(gone)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Servers) == 0 || state.Servers[0].Name != "own" || state.Servers[0].Enabled {
		t.Errorf("state: %+v", state.Servers)
	}
	wantCode(t, e.svc.SetToolDenied(gone, "own", "x", true), koewire.RPCErrorCodeUnavailable)
}

// A rename keeps the server's switch: one turned off is off under its new
// name, and its old name is no longer listed off.
func TestRenameKeepsTheSwitch(t *testing.T) {
	e := newServiceEnv(t)
	def := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("feed-mcp")}
	save := func(name, original string) {
		t.Helper()
		p := koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: name, Definition: def}
		if original != "" {
			p.OriginalName = ptr(original)
		}
		if err := e.svc.Save(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	save("feed", "")
	if err := e.svc.SetEnabled(projectID, "feed", false); err != nil {
		t.Fatal(err)
	}
	save("news", "feed")
	own, err := e.svc.Store.Load(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(own.Disabled, []string{"news"}) {
		t.Errorf("disabled after the rename: %v", own.Disabled)
	}
	if s := e.state(t)["news"]; s.Enabled {
		t.Errorf("news: %+v", s)
	}
}

// A project's own server may take the name of a global one: it starts from
// the global's definition, values included, covers it in this project alone
// and leaves ~/.claude.json as it was; removing it brings the global back.
func TestDefineOwnCoversAGlobal(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	before := read(t, e.files.ClaudeConfig())
	env := map[string]string{"WEATHER_PROFILE": "client"}
	d, err := e.svc.DefineOwn(t.Context(), projectID, "weather", ServerPatch{Env: &env})
	if err != nil {
		t.Fatal(err)
	}
	s := d.Server
	if !d.Created || d.Covered != koewire.McpServerOriginUser || d.LocalCopiesRemoved || s.Origin != koewire.McpServerOriginEngine || !s.Enabled ||
		*s.Definition.Command != "npx" || !reflect.DeepEqual(s.Definition.Args, []string{"-y", "weather-mcp"}) ||
		s.Definition.Env["WEATHER_PROFILE"] != "client" || s.Definition.Extra["timeout"] != int64(30000) {
		t.Fatalf("defined: %+v", d)
	}
	if read(t, e.files.ClaudeConfig()) != before {
		t.Error("~/.claude.json changed")
	}
	if calls, _ := e.mcpCalls(t); len(calls) != 0 {
		t.Errorf("claude ran: %v", calls)
	}
	// Changed again, it is the project's own: nothing covered now.
	region := map[string]string{"WEATHER_PROFILE": "", "REGION": "eu"}
	d, err = e.svc.DefineOwn(t.Context(), projectID, "weather", ServerPatch{Env: &region})
	if err != nil || d.Created || d.Covered != "" || d.Server.Definition.Env["WEATHER_PROFILE"] != "client" {
		t.Fatalf("changed: %+v %v", d, err)
	}
	if err := e.svc.Remove(t.Context(), koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "weather"}); err != nil {
		t.Fatal(err)
	}
	if s := e.state(t)["weather"]; s.Origin != koewire.McpServerOriginUser || s.Definition.Env["WEATHER_PROFILE"] != "personal" {
		t.Errorf("after removing it: %+v", s)
	}
}

// Over a Claude Code local copy, the project's own server starts from the
// copy's definition and the copies go from every folder, as «save to the
// project» does; a failure to remove them says the same change again does.
func TestDefineOwnOverALocalCopy(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	ctx := t.Context()
	if err := e.svc.Customize(ctx, projectID, "weather"); err != nil {
		t.Fatal(err)
	}
	e.resetCalls(t)
	t.Setenv(script.EnvMCPFail, "Error: something went wrong")
	off := false
	_, err := e.svc.DefineOwn(ctx, projectID, "weather", ServerPatch{Enabled: &off})
	if re := wantCode(t, err, koewire.RPCErrorCodeUnavailable); !strings.Contains(re.Message, "the same change again removes it") {
		t.Errorf("message %q", re.Message)
	}
	if s := e.state(t)["weather"]; s.Origin != koewire.McpServerOriginEngine || s.Enabled || s.LocalCopy == nil {
		t.Fatalf("after a failed removal: %+v", s)
	}
	t.Setenv(script.EnvMCPFail, "")
	e.resetCalls(t)
	d, err := e.svc.DefineOwn(ctx, projectID, "weather", ServerPatch{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Created || !d.LocalCopiesRemoved || d.Server.Enabled || d.Server.LocalCopy != nil || d.Server.Definition.Env["WEATHER_PROFILE"] != "personal" {
		t.Fatalf("defined: %+v", d)
	}
	root, other := folderkey.Resolved(e.root), folderkey.Resolved(e.other)
	if calls, _ := e.mcpCalls(t); !reflect.DeepEqual(calls, []string{root + ": mcp remove -s local weather", other + ": mcp remove -s local weather"}) {
		t.Errorf("calls: %v", calls)
	}
	if user, _ := e.files.UserServers(); user["weather"].Env["WEATHER_PROFILE"] != "personal" {
		t.Errorf("the global changed: %+v", user["weather"])
	}
}

// DefineUser creates and changes a global server with the same rules as
// a project's own: the fields given change, an empty value keeps the saved
// one, a new destination drops them; a value still to give is listed, and
// the built-in name is refused.
func TestDefineUser(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	ctx := t.Context()
	http := koewire.McpTransportHTTP
	headers := map[string]string{"Authorization": ""}
	d, err := e.svc.DefineUser(ctx, "stripe", ServerPatch{Transport: &http, URL: ptr("https://mcp.stripe.example/v1"), Headers: &headers})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Created || d.Server.Origin != koewire.McpServerOriginUser || !reflect.DeepEqual(d.Server.MissingValues, []string{"Authorization"}) {
		t.Fatalf("created: %+v", d)
	}
	env := map[string]string{"WEATHER_PROFILE": "", "REGION": "eu"}
	d, err = e.svc.DefineUser(ctx, "weather", ServerPatch{Env: &env})
	if err != nil {
		t.Fatal(err)
	}
	if d.Created || d.Server.Definition.Env["WEATHER_PROFILE"] != "personal" || d.Server.Definition.Env["REGION"] != "eu" ||
		d.Server.Definition.Extra["timeout"] != int64(30000) || len(d.Server.MissingValues) != 0 {
		t.Fatalf("changed: %+v", d)
	}
	d, err = e.svc.DefineUser(ctx, "weather", ServerPatch{Command: ptr("other-mcp")})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.Server.MissingValues, []string{"REGION", "WEATHER_PROFILE"}) || len(d.Server.Definition.Extra) != 0 {
		t.Fatalf("another command: %+v", d)
	}
	if s := e.svc.UserServers(); len(s) != 2 || !reflect.DeepEqual(s[0].MissingValues, []string{"Authorization"}) {
		t.Errorf("user servers: %+v", s)
	}
	stdio := koewire.McpTransportStdio
	_, err = e.svc.DefineUser(ctx, "koecode", ServerPatch{Transport: &stdio, Command: ptr("x")})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
	_, err = e.svc.DefineUser(ctx, "new", ServerPatch{Command: ptr("x")})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
}

func TestUserWarnings(t *testing.T) {
	e := newServiceEnv(t)
	_, err := e.svc.DefineUser(t.Context(), "bad name", ServerPatch{})
	if wantCode(t, err, koewire.RPCErrorCodeInvalidParams).Detail == nil {
		t.Fatal("missing reason")
	}
	tr := koewire.McpTransportSse
	d, err := e.svc.DefineUser(t.Context(), "events", ServerPatch{Transport: &tr, URL: ptr("https://example.org/sse")})
	if err != nil || !reflect.DeepEqual(d.Server.AgentsSkipping, []koewire.AgentProvider{koewire.AgentProviderCodex}) {
		t.Fatal(err, d.Server.AgentsSkipping)
	}
}
