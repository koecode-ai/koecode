// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

const projectID = "11111111-1111-1111-1111-111111111111"

// serviceEnv is writeEnv with a project (root, a session in App and one in
// the other folder) and a Service that runs fakeclaude for `claude mcp`.
type serviceEnv struct {
	*writeEnv
	calls string
	svc   *Service
}

func newServiceEnv(t *testing.T) *serviceEnv {
	t.Helper()
	e := &serviceEnv{writeEnv: newWriteEnv(t)}
	e.calls = filepath.Join(t.TempDir(), "calls.jsonl")
	t.Setenv(script.EnvMCPCalls, e.calls)
	claude := ptr(koewire.AgentProviderClaudeCode)
	projects := &fakeProjects{
		projects: map[string]koewire.Project{projectID: {ID: projectID, RootDirectory: ptr(e.root)}},
		sessions: []koewire.Session{
			testSession("a", projectID, e.app, koewire.SessionKindAgent, claude),
			testSession("b", projectID, e.other, koewire.SessionKindAgent, claude),
		},
	}
	e.svc = &Service{
		Files:    e.files,
		Store:    Store{Dir: StoreDir(filepath.Join(e.data, DirName))},
		Projects: projects,
		Writer:   e.writer(),
		CLI:      &CLI{Executable: script.Build(t), Home: e.home},
	}
	return e
}

// mcpCalls are the `claude mcp` calls fakeclaude got, as "<dir>: args…"
// with the definition JSON left out, and the HOME of each.
func (e *serviceEnv) mcpCalls(t *testing.T) (calls []string, homes []string) {
	t.Helper()
	f, err := os.Open(e.calls)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var c script.MCPCall
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		args := c.Args
		if len(args) > 5 && args[1] == "add-json" {
			args = args[:5]
		}
		calls = append(calls, folderkey.Resolved(c.Dir)+": "+strings.Join(args, " "))
		homes = append(homes, c.Home)
	}
	return calls, homes
}

func (e *serviceEnv) resetCalls(t *testing.T) {
	t.Helper()
	if err := os.Remove(e.calls); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func (e *serviceEnv) state(t *testing.T) map[string]koewire.McpServer {
	t.Helper()
	res, err := e.svc.State(projectID)
	if err != nil {
		t.Fatal(err)
	}
	return byName(t, res)
}

func wantCode(t *testing.T, err error, code koewire.RPCErrorCode) *rpc.Error {
	t.Helper()
	var re *rpc.Error
	if !errors.As(err, &re) || re.Code != code {
		t.Fatalf("err = %v; want code %s", err, code)
	}
	return re
}

const weatherUser = `{
  "mcpServers": {
    "weather": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "weather-mcp"],
      "env": {"WEATHER_PROFILE": "personal"},
      "timeout": 30000
    }
  }
}
`

// A user server customized for the project gets a local copy
// with the same name (claude mcp add-json -s local, run in the folder of
// each ~/.claude.json entry), an edit is remove + add, and "back to the
// global" removes the copy.
func TestCustomizeEditAndRevert(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	ctx := context.Background()
	root, other := folderkey.Resolved(e.root), folderkey.Resolved(e.other)

	if err := e.svc.Customize(ctx, projectID, "weather"); err != nil {
		t.Fatal(err)
	}
	calls, homes := e.mcpCalls(t)
	want := []string{
		root + ": mcp add-json -s local weather",
		other + ": mcp add-json -s local weather",
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("customize calls:\n%v\nwant\n%v", calls, want)
	}
	for _, h := range homes {
		if h != e.home {
			t.Errorf("claude ran with HOME %s; want %s", h, e.home)
		}
	}
	s := e.state(t)["weather"]
	if s.Origin != koewire.McpServerOriginLocal || !s.Overrides || s.Definition.Env["WEATHER_PROFILE"] != "personal" {
		t.Fatalf("after customize: %+v", s)
	}
	if s.Definition.Extra["timeout"] != int64(30000) {
		t.Errorf("the copy lost the unknown key: extra %v", s.Definition.Extra)
	}
	snap := e.files.Snapshot(e.folders())
	for _, f := range snap.Folders {
		if _, ok := f.Local["weather"]; !ok {
			t.Errorf("%s has no local copy", f.Folder)
		}
	}
	backupsAfterCustomize := backups(t, BackupDir(filepath.Join(e.data, DirName)))
	if len(backupsAfterCustomize) != 1 {
		t.Errorf("backups = %v; want one before the first claude command", backupsAfterCustomize)
	}

	// Edit the copy: remove + add in each entry, unknown keys kept.
	e.resetCalls(t)
	edited := s.Definition
	edited.Env = map[string]string{"WEATHER_PROFILE": "client"}
	edited.Extra = nil
	if err := e.svc.Save(ctx, koewire.McpConfigSaveParams{ProjectID: ptr(projectID), Scope: koewire.McpServerOriginLocal, Name: "weather", Definition: edited}); err != nil {
		t.Fatal(err)
	}
	calls, _ = e.mcpCalls(t)
	want = []string{
		root + ": mcp remove -s local weather",
		root + ": mcp add-json -s local weather",
		other + ": mcp remove -s local weather",
		other + ": mcp add-json -s local weather",
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("save calls:\n%v\nwant\n%v", calls, want)
	}
	s = e.state(t)["weather"]
	if s.Origin != koewire.McpServerOriginLocal || s.Definition.Env["WEATHER_PROFILE"] != "client" || s.Definition.Extra["timeout"] != int64(30000) {
		t.Fatalf("after save: %+v", s)
	}
	if user, _ := e.files.UserServers(); user["weather"].Env["WEATHER_PROFILE"] != "personal" {
		t.Errorf("the user server changed: %+v", user["weather"])
	}
	if got := backups(t, BackupDir(filepath.Join(e.data, DirName))); !reflect.DeepEqual(got, backupsAfterCustomize) {
		t.Errorf("backups = %v; want only the first one", got)
	}

	// Back to the global server.
	e.resetCalls(t)
	if err := e.svc.Revert(ctx, projectID, "weather"); err != nil {
		t.Fatal(err)
	}
	calls, _ = e.mcpCalls(t)
	want = []string{root + ": mcp remove -s local weather", other + ": mcp remove -s local weather"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("revert calls:\n%v\nwant\n%v", calls, want)
	}
	s = e.state(t)["weather"]
	if s.Origin != koewire.McpServerOriginUser || s.Overrides || s.Definition.Env["WEATHER_PROFILE"] != "personal" {
		t.Fatalf("after revert: %+v", s)
	}
	err := e.svc.Revert(ctx, projectID, "weather")
	wantCode(t, err, koewire.RPCErrorCodeNotFound)
}

// Edge case: a claude that cannot be found or run, or that fails, is
// unavailable with an English text (the CLI's own when it ran), and the
// definition never shows in it.
func TestCLIMissingOrFailing(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	ctx := context.Background()
	secretDef := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("npx"), Env: map[string]string{"TOKEN": "s3cr3t-value"}}
	save := koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginUser, Name: "new", Definition: secretDef}

	for name, cli := range map[string]*CLI{
		"missing path":    {Executable: filepath.Join(t.TempDir(), "claude"), Home: e.home},
		"not in the PATH": {Executable: "koecode-no-such-claude", Home: e.home, Shell: "/bin/sh"},
	} {
		e.svc.CLI = cli
		err := e.svc.Save(ctx, save)
		re := wantCode(t, err, koewire.RPCErrorCodeUnavailable)
		if re.Detail == nil || !strings.Contains(re.Message, "claude command") || strings.Contains(re.Message, "s3cr3t") {
			t.Errorf("%s: message %q", name, re.Message)
		}
	}

	e.svc.CLI = &CLI{Executable: script.Build(t), Home: e.home}
	t.Setenv(script.EnvMCPFail, "Error: something went wrong")
	err := e.svc.Customize(ctx, projectID, "weather")
	re := wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	if re.Message != "claude mcp add-json failed: Error: something went wrong" {
		t.Errorf("message %q", re.Message)
	}
	err = e.svc.Save(ctx, save)
	re = wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	if strings.Contains(re.Message, "s3cr3t") {
		t.Errorf("message %q holds the definition", re.Message)
	}
	if user, _ := e.files.UserServers(); len(user) != 1 {
		t.Errorf("user servers = %v; want weather alone", user)
	}
}

// The CLI's own refusals come back with its text: a name the scope already
// has (here, a local server the editor does not know about).
func TestCLIRefusalKeepsText(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	cli := e.svc.CLI
	def := koewire.McpServerDefinition{Type: koewire.McpTransportHTTP, URL: ptr("https://example.com/mcp")}
	ctx := context.Background()
	if err := cli.Add(ctx, "web", def, koewire.McpServerOriginUser, e.home); err != nil {
		t.Fatal(err)
	}
	err := cli.Add(ctx, "web", def, koewire.McpServerOriginUser, e.home)
	re := wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	if re.Message != "claude mcp add-json failed: MCP server web already exists in user config" {
		t.Errorf("message %q", re.Message)
	}
	removed, err := cli.Remove(ctx, "nothing", koewire.McpServerOriginUser, e.home)
	if err != nil || removed {
		t.Errorf("remove of a missing name = %v, %v; want false, nil", removed, err)
	}
}

// Saving a project server writes the root's .mcp.json and approves it in
// every folder; saving a user server with original_name renames it.
func TestSaveProjectAndUserServers(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	writeFile(t, LocalSettings(e.root), `{"permissions": {"allow": ["Bash(ls)"]}, "custom": 1}`)
	ctx := context.Background()
	def := koewire.McpServerDefinition{Type: koewire.McpTransportHTTP, URL: ptr("https://example.com/mcp"), Headers: map[string]string{"Authorization": "Bearer ${TOKEN}"}}

	err := e.svc.Save(ctx, koewire.McpConfigSaveParams{ProjectID: ptr(projectID), Scope: koewire.McpServerOriginProject, Name: "docs", Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	calls, _ := e.mcpCalls(t)
	if want := []string{folderkey.Resolved(e.root) + ": mcp add-json -s project docs"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls %v; want %v", calls, want)
	}
	s := e.state(t)["docs"]
	if s.Origin != koewire.McpServerOriginProject || !s.Enabled || approvalOf(s) != "approved" || *s.Definition.URL != "https://example.com/mcp" {
		t.Fatalf("project server: %+v", s)
	}
	for _, f := range e.folders() {
		if !e.files.Snapshot([]string{f}).Folders[0].Approved["docs"] {
			t.Errorf("docs not approved in %s", f)
		}
	}
	if text := read(t, LocalSettings(e.root)); !strings.Contains(text, `"custom": 1`) || !strings.Contains(text, `"Bash(ls)"`) {
		t.Errorf("settings.local.json lost unknown keys:\n%s", text)
	}

	// Rename a user server; the name of another is taken.
	err = e.svc.Save(ctx, koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginUser, Name: "docs-user", Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	err = e.svc.Save(ctx, koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginUser, Name: "weather", OriginalName: ptr("docs-user"), Definition: def})
	wantCode(t, err, koewire.RPCErrorCodeConflict)
	err = e.svc.Save(ctx, koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginUser, Name: "docs2", OriginalName: ptr("docs-user"), Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	user, _ := e.files.UserServers()
	if _, ok := user["docs-user"]; ok {
		t.Error("the old name is still there")
	}
	if _, ok := user["docs2"]; !ok {
		t.Error("the new name is missing")
	}

	// Remove the user and the project server.
	if err := e.svc.Remove(ctx, koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginUser, Name: "docs2"}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Remove(ctx, koewire.McpConfigRemoveParams{ProjectID: ptr(projectID), Scope: koewire.McpServerOriginProject, Name: "docs"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.state(t)["docs"]; ok {
		t.Error("docs is still in effect")
	}
	if user, _ := e.files.UserServers(); len(user) != 1 {
		t.Errorf("user servers = %v; want weather alone", user)
	}
	err = e.svc.Remove(ctx, koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginUser, Name: "docs2"})
	wantCode(t, err, koewire.RPCErrorCodeNotFound)
}

func TestInvalidParams(t *testing.T) {
	e := newServiceEnv(t)
	ctx := context.Background()
	def := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("x")}
	for name, p := range map[string]koewire.McpConfigSaveParams{
		"empty name":            {Scope: koewire.McpServerOriginUser, Name: " ", Definition: def},
		"user with a project":   {Scope: koewire.McpServerOriginUser, ProjectID: ptr(projectID), Name: "a", Definition: def},
		"local without project": {Scope: koewire.McpServerOriginLocal, Name: "a", Definition: def},
		"unknown transport":     {Scope: koewire.McpServerOriginUser, Name: "a", Definition: koewire.McpServerDefinition{Type: "ws"}},
	} {
		if err := e.svc.Save(ctx, p); err == nil {
			t.Errorf("%s: no error", name)
		} else {
			wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
		}
	}
	err := e.svc.Remove(ctx, koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginProject, Name: "a"})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
	err = e.svc.SetEnabled("22222222-2222-2222-2222-222222222222", "a", true)
	wantCode(t, err, koewire.RPCErrorCodeNotFound)
	err = e.svc.SetEnabled(projectID, "no-such-server", true)
	wantCode(t, err, koewire.RPCErrorCodeNotFound)
	if calls, _ := e.mcpCalls(t); len(calls) != 0 {
		t.Errorf("claude ran: %v", calls)
	}
}

// Turning on a pending project server approves it in every folder and
// takes it out of disabledMcpServers; turning it off puts it back. Neither
// needs the CLI.
func TestSetEnabledApprovesPending(t *testing.T) {
	e := newServiceEnv(t)
	e.svc.CLI = &CLI{Executable: filepath.Join(t.TempDir(), "no-claude"), Home: e.home}
	writeFile(t, e.files.ClaudeConfig(), e.config(t, rootDisabledDocs, ""))
	writeJSON(t, filepath.Join(e.root, ".mcp.json"), map[string]any{"mcpServers": map[string]any{"docs": stdio("docs-mcp")}})

	if s := e.state(t)["docs"]; s.Enabled || approvalOf(s) != "pending" || !s.Disabled {
		t.Fatalf("before: %+v", s)
	}
	if err := e.svc.SetEnabled(projectID, "docs", true); err != nil {
		t.Fatal(err)
	}
	if s := e.state(t)["docs"]; !s.Enabled || approvalOf(s) != "approved" || s.Disabled {
		t.Fatalf("after on: %+v", s)
	}
	if got, want := read(t, e.files.ClaudeConfig()), e.config(t, rootNoneDisabled, ""); got != want {
		t.Errorf("~/.claude.json:\n%s\nwant\n%s", got, want)
	}
	for _, f := range e.folders() {
		if !e.files.Snapshot([]string{f}).Folders[0].Approved["docs"] {
			t.Errorf("docs not approved in %s", f)
		}
	}
	if err := e.svc.SetEnabled(projectID, "docs", false); err != nil {
		t.Fatal(err)
	}
	if s := e.state(t)["docs"]; s.Enabled || !s.Disabled {
		t.Fatalf("after off: %+v", s)
	}
}

const rootDisabledDocs = `,
      "disabledMcpServers": ["docs"]`

const rootNoneDisabled = `,
      "disabledMcpServers": []`

// Writes go one at a time: tools denied at once from many goroutines all
// end up in every folder's deny list.
func TestWritesInSeries(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	tools := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	var wg sync.WaitGroup
	errs := make(chan error, len(tools))
	for _, tool := range tools {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- e.svc.SetToolDenied(projectID, "weather", tool, true)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := e.state(t)["weather"].DeniedTools; !reflect.DeepEqual(got, tools) {
		t.Errorf("denied = %v; want %v", got, tools)
	}
	for _, f := range e.folders() {
		if n := len(e.files.Snapshot([]string{f}).Folders[0].LocalDeny); n != len(tools) {
			t.Errorf("%s: %d rules; want %d", f, n, len(tools))
		}
	}
	if err := e.svc.SetToolDenied(projectID, "weather", "a", false); err != nil {
		t.Fatal(err)
	}
	if got := e.state(t)["weather"].DeniedTools; !reflect.DeepEqual(got, tools[1:]) {
		t.Errorf("after allowing a: denied = %v", got)
	}
}

// Edge case: with an unreadable ~/.claude.json no claude command runs (it
// would overwrite the file).
func TestCLIWritesNeedReadableClaudeConfig(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), "{not json")
	def := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("x")}
	err := e.svc.Save(context.Background(), koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginUser, Name: "a", Definition: def})
	wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	if calls, _ := e.mcpCalls(t); len(calls) != 0 {
		t.Errorf("claude ran: %v", calls)
	}
	if got := read(t, e.files.ClaudeConfig()); got != "{not json" {
		t.Errorf("~/.claude.json changed: %q", got)
	}
}

func TestDefinitionJSON(t *testing.T) {
	for _, tc := range []struct {
		def  koewire.McpServerDefinition
		want string
	}{
		{koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("npx"), Env: map[string]string{"A": "<&>"}, Extra: map[string]any{"timeout": int64(5), "type": "ignored"}},
			`{"args":[],"command":"npx","env":{"A":"<&>"},"timeout":5,"type":"stdio"}`},
		{koewire.McpServerDefinition{Type: koewire.McpTransportHTTP, URL: ptr("https://x/mcp"), Command: ptr("ignored"), Headers: map[string]string{}},
			`{"type":"http","url":"https://x/mcp"}`},
		{koewire.McpServerDefinition{Type: koewire.McpTransportSse, Headers: map[string]string{"H": "v", "": "dropped"}},
			`{"headers":{"H":"v"},"type":"sse","url":""}`},
	} {
		got, err := DefinitionJSON(tc.def)
		if err != nil || string(got) != tc.want {
			t.Errorf("DefinitionJSON = %s, %v; want %s", got, err, tc.want)
		}
	}
}

// The project's own servers: saved, renamed and removed in its store,
// never in ~/.claude.json nor by the CLI, with conflict and not_found as
// the other scopes have them. The state shows them first, with the values
// still to give and the agents that skip them.
func TestEngineScope(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	before := read(t, e.files.ClaudeConfig())
	ctx := t.Context()
	save := func(name, original string, def koewire.McpServerDefinition) error {
		p := koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: name, Definition: def}
		if original != "" {
			p.OriginalName = ptr(original)
		}
		return e.svc.Save(ctx, p)
	}
	sse := koewire.McpServerDefinition{Type: koewire.McpTransportSse, URL: ptr("https://sse.example/mcp"), Headers: map[string]string{"Authorization": ""}, Extra: map[string]any{"timeout": int64(5)}}
	if err := save("events", "", sse); err != nil {
		t.Fatal(err)
	}
	weather := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("own-weather"), Env: map[string]string{"WEATHER_KEY": "", "REGION": "eu"}}
	if err := save("weather", "", weather); err != nil {
		t.Fatal(err)
	}
	state := e.state(t)
	if s := state["weather"]; s.Origin != koewire.McpServerOriginEngine || !s.Enabled || *s.Definition.Command != "own-weather" ||
		!reflect.DeepEqual(s.MissingValues, []string{"WEATHER_KEY"}) || s.AgentsSkipping != nil {
		t.Errorf("weather over the user's: %+v", s)
	}
	if s := state["events"]; !reflect.DeepEqual(s.AgentsSkipping, []koewire.AgentProvider{koewire.AgentProviderCodex}) ||
		!reflect.DeepEqual(s.MissingValues, []string{"Authorization"}) {
		t.Errorf("events: %+v", s)
	}

	// A rename onto a name the project has is a conflict; one to a free
	// name keeps the keys the editor does not edit.
	wantCode(t, save("weather", "events", sse), koewire.RPCErrorCodeConflict)
	renamed := sse
	renamed.Extra = nil
	if err := save("feed", "events", renamed); err != nil {
		t.Fatal(err)
	}
	own, err := e.svc.Store.Load(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := own.Servers["events"]; ok {
		t.Error("the old name stayed")
	}
	if own.Servers["feed"].Extra["timeout"] != int64(5) {
		t.Errorf("rename lost the extra keys: %+v", own.Servers["feed"])
	}

	wantCode(t, e.svc.Remove(ctx, koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "events"}), koewire.RPCErrorCodeNotFound)
	if err := e.svc.Remove(ctx, koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "weather"}); err != nil {
		t.Fatal(err)
	}
	if s := e.state(t)["weather"]; s.Origin != koewire.McpServerOriginUser {
		t.Errorf("removed: the user's weather should apply again: %+v", s)
	}
	wantCode(t, e.svc.Customize(ctx, projectID, "feed"), koewire.RPCErrorCodeInvalidParams)

	const unknown = "99999999-9999-9999-9999-999999999999"
	wantCode(t, e.svc.Save(ctx, koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(unknown), Name: "x", Definition: sse}), koewire.RPCErrorCodeNotFound)
	wantCode(t, e.svc.Remove(ctx, koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(unknown), Name: "x"}), koewire.RPCErrorCodeNotFound)
	wantCode(t, e.svc.Save(ctx, koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, Name: "x", Definition: sse}), koewire.RPCErrorCodeInvalidParams)

	if after := read(t, e.files.ClaudeConfig()); after != before {
		t.Errorf("~/.claude.json changed:\n%s", after)
	}
	if calls, _ := e.mcpCalls(t); len(calls) != 0 {
		t.Errorf("the CLI ran: %v", calls)
	}
}

// set_enabled keeps the project's switch in its store, whatever the
// server's scope: turning a global off leaves ~/.claude.json as it was;
// turning one on takes it out of each folder's disabledMcpServers too.
func TestSetEnabledInTheStore(t *testing.T) {
	e := newServiceEnv(t)
	e.svc.CLI = &CLI{Executable: filepath.Join(t.TempDir(), "no-claude"), Home: e.home}
	before := e.config(t, "", "")
	writeFile(t, e.files.ClaudeConfig(), before)

	if err := e.svc.SetEnabled(projectID, "tracker", false); err != nil {
		t.Fatal(err)
	}
	if s := e.state(t)["tracker"]; s.Enabled || !s.Disabled {
		t.Errorf("tracker off: %+v", s)
	}
	if after := read(t, e.files.ClaudeConfig()); after != before {
		t.Errorf("turning a global off changed ~/.claude.json:\n%s", after)
	}
	// Twice is once.
	if err := e.svc.SetEnabled(projectID, "tracker", false); err != nil {
		t.Fatal(err)
	}
	if own, _ := e.svc.Store.Load(projectID); !reflect.DeepEqual(own.Disabled, []string{"tracker"}) {
		t.Errorf("store: %+v", own)
	}
	if err := e.svc.SetEnabled(projectID, "tracker", true); err != nil {
		t.Fatal(err)
	}
	if s := e.state(t)["tracker"]; !s.Enabled || s.Disabled {
		t.Errorf("tracker on: %+v", s)
	}
	if _, err := os.Stat(filepath.Join(e.svc.Store.Dir, projectID+".json")); !os.IsNotExist(err) {
		t.Errorf("nothing left in the store, yet its file stays: %v", err)
	}
	if after := read(t, e.files.ClaudeConfig()); after != before {
		t.Errorf("turning a global on changed ~/.claude.json:\n%s", after)
	}

	// Off in the root folder's entry, as an earlier engine or /mcp left it.
	writeFile(t, e.files.ClaudeConfig(), e.config(t, rootDisabledTracker, ""))
	if err := e.svc.SetEnabled(projectID, "tracker", true); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, e.files.ClaudeConfig()), e.config(t, rootNoneDisabled, ""); got != want {
		t.Errorf("~/.claude.json:\n%s\nwant\n%s", got, want)
	}
	wantCode(t, e.svc.SetEnabled(projectID, "nope", false), koewire.RPCErrorCodeNotFound)
	wantCode(t, e.svc.SetEnabled("99999999-9999-9999-9999-999999999999", "tracker", false), koewire.RPCErrorCodeNotFound)
}

const rootDisabledTracker = `,
      "disabledMcpServers": ["tracker"]`

// Turning a server on in a project takes it out of disabledMcpServers of
// its folders' entries, which another project may share: that project
// gets the server turned off in its own switch first, so nothing changes
// for it. A project that shares no entry is left as it is.
func TestSetEnabledKeepsASharedFolderOff(t *testing.T) {
	e := newServiceEnv(t)
	e.svc.CLI = &CLI{Executable: filepath.Join(t.TempDir(), "no-claude"), Home: e.home}
	const shared, apart = "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333"
	projects := e.svc.Projects.(*fakeProjects)
	projects.projects[shared] = koewire.Project{ID: shared, RootDirectory: ptr(e.root)}
	projects.projects[apart] = koewire.Project{ID: apart, RootDirectory: ptr(t.TempDir())}
	writeFile(t, e.files.ClaudeConfig(), e.config(t, rootDisabledTracker, ""))

	if err := e.svc.SetEnabled(projectID, "tracker", true); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, e.files.ClaudeConfig()), e.config(t, rootNoneDisabled, ""); got != want {
		t.Errorf("~/.claude.json:\n%s\nwant\n%s", got, want)
	}
	if s := e.state(t)["tracker"]; !s.Enabled {
		t.Errorf("tracker in the project: %+v", s)
	}
	other, err := e.svc.State(shared)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range other.Servers {
		if s.Name == "tracker" && s.Enabled {
			t.Errorf("tracker turned on in the project that shares the folder: %+v", s)
		}
	}
	if own, _ := e.svc.Store.Load(apart); len(own.Disabled) != 0 {
		t.Errorf("a project that shares no folder changed: %+v", own)
	}
}

// A tool denied goes in the settings.local.json of the project's root and
// of its Claude Code sessions' folders: the folder of a session of another
// agent, which never reads it, gets no file.
func TestSetToolDeniedOnlyWhereClaudeCodeReads(t *testing.T) {
	e := newServiceEnv(t)
	opencode := t.TempDir()
	projects := e.svc.Projects.(*fakeProjects)
	projects.sessions = append(projects.sessions, testSession("c", projectID, opencode, koewire.SessionKindAgent, ptr(koewire.AgentProviderOpencode)))
	if err := e.svc.SetToolDenied(projectID, "weather", "delete", true); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{e.root, e.app, e.other} {
		if !strings.Contains(read(t, LocalSettings(folder)), "mcp__weather__delete") {
			t.Errorf("%s: no deny rule", folder)
		}
	}
	if _, err := os.Stat(LocalSettings(opencode)); !os.IsNotExist(err) {
		t.Errorf("the OpenCode session's folder got a settings.local.json: %v", err)
	}
}

// «Save to the project» is one call: the local server becomes the
// project's own with its definition and switch, then its local copies go.
// When removing them fails, the server is the project's own and the copy
// left under it is marked (local_copy) until a second call removes it.
func TestSaveToProject(t *testing.T) {
	e := newServiceEnv(t)
	writeFile(t, e.files.ClaudeConfig(), weatherUser)
	ctx := t.Context()
	root, other := folderkey.Resolved(e.root), folderkey.Resolved(e.other)
	aws := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("aws-mcp"), Env: map[string]string{"AWS_SECRET": "s3cr3t-value"}}
	if err := e.svc.Save(ctx, koewire.McpConfigSaveParams{ProjectID: ptr(projectID), Scope: koewire.McpServerOriginLocal, Name: "aws", Definition: aws}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetEnabled(projectID, "aws", false); err != nil {
		t.Fatal(err)
	}
	wantCode(t, e.svc.SaveToProject(ctx, projectID, "weather"), koewire.RPCErrorCodeInvalidParams)
	wantCode(t, e.svc.SaveToProject(ctx, projectID, "nothing"), koewire.RPCErrorCodeNotFound)

	// The second part fails: the server is the project's own, off as it
	// was, and the copy left in ~/.claude.json is marked.
	e.resetCalls(t)
	t.Setenv(script.EnvMCPFail, "Error: something went wrong")
	err := e.svc.SaveToProject(ctx, projectID, "aws")
	re := wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	if !strings.Contains(re.Message, "the project's own now") || !strings.Contains(re.Message, "something went wrong") || strings.Contains(re.Message, "s3cr3t") {
		t.Errorf("message %q", re.Message)
	}
	s := e.state(t)["aws"]
	if s.Origin != koewire.McpServerOriginEngine || s.Enabled || s.LocalCopy == nil || !*s.LocalCopy || s.Definition.Env["AWS_SECRET"] != "s3cr3t-value" {
		t.Fatalf("after a failed second part: %+v", s)
	}
	if !strings.Contains(read(t, e.files.ClaudeConfig()), "s3cr3t-value") {
		t.Fatal("the local copy should still be in ~/.claude.json")
	}

	// Again: only the copies go.
	e.resetCalls(t)
	t.Setenv(script.EnvMCPFail, "")
	if err := e.svc.SaveToProject(ctx, projectID, "aws"); err != nil {
		t.Fatal(err)
	}
	calls, _ := e.mcpCalls(t)
	want := []string{root + ": mcp remove -s local aws", other + ": mcp remove -s local aws"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls:\n%v\nwant\n%v", calls, want)
	}
	s = e.state(t)["aws"]
	if s.Origin != koewire.McpServerOriginEngine || s.Enabled || s.LocalCopy != nil {
		t.Fatalf("after the second call: %+v", s)
	}
	if strings.Contains(read(t, e.files.ClaudeConfig()), "s3cr3t-value") {
		t.Error("the value is still in ~/.claude.json")
	}
	wantCode(t, e.svc.SaveToProject(ctx, projectID, "aws"), koewire.RPCErrorCodeInvalidParams)

	// Removing the project's own leaves nothing behind.
	if err := e.svc.Remove(ctx, koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "aws"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.state(t)["aws"]; ok {
		t.Error("an old local copy came back")
	}
}

// In one call that works, both parts run.
func TestSaveToProjectInOneCall(t *testing.T) {
	e := newServiceEnv(t)
	ctx := t.Context()
	notes := koewire.McpServerDefinition{Type: koewire.McpTransportHTTP, URL: ptr("https://notes.example/mcp"), Headers: map[string]string{"Authorization": "Bearer x"}}
	if err := e.svc.Save(ctx, koewire.McpConfigSaveParams{ProjectID: ptr(projectID), Scope: koewire.McpServerOriginLocal, Name: "notes", Definition: notes}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SaveToProject(ctx, projectID, "notes"); err != nil {
		t.Fatal(err)
	}
	s := e.state(t)["notes"]
	if s.Origin != koewire.McpServerOriginEngine || !s.Enabled || s.LocalCopy != nil || s.Definition.Headers["Authorization"] != "Bearer x" {
		t.Fatalf("after save_to_project: %+v", s)
	}
	for _, f := range e.files.Snapshot(e.folders()).Folders {
		if _, ok := f.Local["notes"]; ok {
			t.Errorf("%s keeps a local copy", f.Folder)
		}
	}
}

// A server that lacks a value is never turned on, whoever asks (the Mac's
// switch, the iPad's, the desktop app's or Koe's tool): the rule is the
// service's. Turning it off still works, and once the value is given it
// turns on.
func TestSetEnabledRefusesAServerThatLacksAValue(t *testing.T) {
	e := newServiceEnv(t)
	e.svc.CLI = &CLI{Executable: filepath.Join(t.TempDir(), "no-claude"), Home: e.home}
	writeFile(t, e.files.ClaudeConfig(), `{"mcpServers": {"events": {"type": "sse", "url": "https://e/sse", "headers": {"Authorization": ""}}}}`)
	ctx := t.Context()
	payments := koewire.McpServerDefinition{Type: koewire.McpTransportHTTP, URL: ptr("https://pay.example/mcp"), Headers: map[string]string{"Authorization": ""}}
	if err := e.svc.Save(ctx, koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "payments", Definition: payments}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetEnabled(projectID, "payments", false); err != nil {
		t.Fatal(err)
	}
	re := wantCode(t, e.svc.SetEnabled(projectID, "payments", true), koewire.RPCErrorCodeInvalidParams)
	if !strings.Contains(re.Message, "no value yet for Authorization") {
		t.Errorf("message %q", re.Message)
	}
	if s := e.state(t)["payments"]; s.Enabled {
		t.Errorf("payments turned on: %+v", s)
	}
	if err := e.svc.SetEnabled(projectID, "events", false); err != nil {
		t.Fatal(err)
	}
	wantCode(t, e.svc.SetEnabled(projectID, "events", true), koewire.RPCErrorCodeInvalidParams)

	payments.Headers = map[string]string{"Authorization": "Bearer x"}
	if err := e.svc.Save(ctx, koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "payments", Definition: payments}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetEnabled(projectID, "payments", true); err != nil {
		t.Fatal(err)
	}
	if s := e.state(t)["payments"]; !s.Enabled {
		t.Errorf("payments with its value: %+v", s)
	}
}
