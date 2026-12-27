// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// The secrets of secretConfig, which must reach neither a device nor the
// log.
var secrets = []string{"s3cr3t-env", "s3cr3t-header", "s3cr3t-extra", "s3cr3t-local", "s3cr3t-own"}

// secretConfig is a ~/.claude.json with a user server whose env, headers
// and extra keys hold secrets, and a local server in the project's root,
// where the user's web is turned off.
func secretConfig(root string) string {
	return `{
  "mcpServers": {
    "weather": {
      "type": "stdio",
      "command": "koecode-no-such-server",
      "env": {"WEATHER_TOKEN": "s3cr3t-env"},
      "oauth": {"clientSecret": "s3cr3t-extra"}
    },
    "web": {
      "type": "http",
      "url": "https://example.com/mcp",
      "headers": {"Authorization": "Bearer s3cr3t-header"}
    }
  },
  "projects": {
    ` + quoted(folderkey.Resolved(root)) + `: {
      "mcpServers": {
        "db": {"type": "stdio", "command": "db-mcp", "env": {"DB_PASSWORD": "s3cr3t-local"}}
      },
      "disabledMcpServers": ["web"]
    }
  }
}
`
}

// syncBuffer is a log sink the handlers' goroutines may write to.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// registered is a serviceEnv whose handlers are in a registry by Register,
// both logging at debug level into log.
type registered struct {
	*serviceEnv
	reg *rpc.Registry
	log *syncBuffer
}

func newRegistered(t *testing.T) *registered {
	t.Helper()
	e := &registered{serviceEnv: newServiceEnv(t), log: &syncBuffer{}}
	writeFile(t, e.files.ClaudeConfig(), secretConfig(e.root))
	logger := slog.New(slog.NewTextHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.reg = rpc.NewRegistry(logger)
	var err error
	// The registered Service replaces serviceEnv's.
	if e.svc, err = Register(e.reg, Deps{
		Home:     e.home,
		Dir:      filepath.Join(e.data, DirName),
		Projects: e.svc.Projects,
		Claude:   script.Build(t),
		Shell:    "/bin/sh",
		Log:      logger,
	}); err != nil {
		t.Fatal(err)
	}
	return e
}

// call dispatches r as a client of role, and is
// its answer.
func (e *registered) call(t *testing.T, role rpc.Role, r *koewire.RPC) *koewire.RPCResult {
	t.Helper()
	return rpctest.Dispatch(t, e.reg, rpctest.Principal(role), r)
}

func (e *registered) reads() []*koewire.RPC {
	return []*koewire.RPC{
		koewire.RPCMcpConfigGet.NewCall("get", &koewire.McpConfigGetParams{ProjectID: projectID}),
		koewire.RPCMcpConfigUserServers.NewCall("user", &koewire.McpConfigUserServersParams{}),
		koewire.RPCMcpConfigListTools.NewCall("tools", &koewire.McpConfigListToolsParams{ProjectID: ptr(projectID), Name: "db"}),
	}
}

func (e *registered) writes() []*koewire.RPC {
	def := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("npx"), Env: map[string]string{"TOKEN": "s3cr3t-env"}}
	own := koewire.McpServerDefinition{Type: koewire.McpTransportHTTP, URL: ptr("https://own.example.com/mcp"), Headers: map[string]string{"Authorization": "Bearer s3cr3t-own"}}
	return []*koewire.RPC{
		koewire.RPCMcpConfigSave.NewCall("save-own", &koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "own", Definition: own}),
		koewire.RPCMcpConfigSetEnabled.NewCall("disable", &koewire.McpConfigSetEnabledParams{ProjectID: projectID, Name: "weather", Enabled: false}),
		// Out of the root's disabledMcpServers: a write of ~/.claude.json.
		koewire.RPCMcpConfigSetEnabled.NewCall("enable", &koewire.McpConfigSetEnabledParams{ProjectID: projectID, Name: "web", Enabled: true}),
		koewire.RPCMcpConfigCustomize.NewCall("customize", &koewire.McpConfigCustomizeParams{ProjectID: projectID, Name: "web"}),
		koewire.RPCMcpConfigSave.NewCall("save", &koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginUser, Name: "new", Definition: def}),
		koewire.RPCMcpConfigRevert.NewCall("revert", &koewire.McpConfigRevertParams{ProjectID: projectID, Name: "web"}),
		koewire.RPCMcpConfigRemove.NewCall("remove", &koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginUser, Name: "new"}),
		koewire.RPCMcpConfigSetToolDenied.NewCall("deny", &koewire.McpConfigSetToolDeniedParams{ProjectID: projectID, Server: "weather", Tool: "delete", Denied: true}),
		// The root's local db becomes the project's own: the CLI removes its copy.
		koewire.RPCMcpConfigSaveToProject.NewCall("save-to-project", &koewire.McpConfigSaveToProjectParams{ProjectID: projectID, Name: "db"}),
		koewire.RPCMcpConfigRemove.NewCall("remove-own", &koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "own"}),
	}
}

// A device reads, with env and headers masked and no
// extra keys, and only user writes and the project switch are allowed (TestDeviceSwitch);
// the session role reaches no method; the Mac and the CLI read the values and
// write.
func TestRoles(t *testing.T) {
	e := newRegistered(t)
	before := read(t, e.files.ClaudeConfig())

	for _, role := range []rpc.Role{rpc.RoleDevice, rpc.RoleCLI, rpc.RoleMacApp} {
		for _, r := range e.reads() {
			if res := e.call(t, role, r); res.Error != nil {
				t.Errorf("%s %s: error %s %q", role, r.Method, res.Error.Code, res.Error.Message)
			}
		}
	}

	for _, r := range e.writes() {
		if r.Method == koewire.MethodMcpConfigSetEnabled || r.ID == "save" || r.ID == "remove" {
			continue
		}
		res := e.call(t, rpc.RoleDevice, r)
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Errorf("device %s = %+v; want unauthorized", r.Method, res)
		}
	}
	for _, r := range append(e.reads(), e.writes()...) {
		res := e.call(t, rpc.RoleSession, r)
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Errorf("session %s = %+v; want unauthorized", r.Method, res)
		}
	}
	if after := read(t, e.files.ClaudeConfig()); after != before {
		t.Errorf("refused writes changed ~/.claude.json:\n%s", after)
	}
	if got := e.svc.Store.Projects(); len(got) != 0 {
		t.Errorf("refused writes wrote the project's store: %v", got)
	}
	if calls, _ := e.mcpCalls(t); len(calls) != 0 {
		t.Errorf("refused writes ran the CLI: %v", calls)
	}

	// The device's view: keys kept, values masked, extra absent, the
	// project's own servers too.
	own := koewire.McpServerDefinition{Type: koewire.McpTransportHTTP, URL: ptr("https://own.example.com/mcp"), Headers: map[string]string{"Authorization": "Bearer s3cr3t-own"}, Extra: map[string]any{"oauth": "s3cr3t-own"}}
	if err := e.svc.Save(t.Context(), koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "own", Definition: own}); err != nil {
		t.Fatal(err)
	}
	get := koewire.RPCMcpConfigGet.NewCall("get", &koewire.McpConfigGetParams{ProjectID: projectID})
	device := rpctest.Decode[koewire.McpConfigGetResult](t, e.call(t, rpc.RoleDevice, get))
	servers := byName(t, device)
	if v := servers["weather"].Definition.Env["WEATHER_TOKEN"]; v != MaskedValue {
		t.Errorf("device weather env = %q; want masked", v)
	}
	if v := servers["web"].Definition.Headers["Authorization"]; v != MaskedValue {
		t.Errorf("device web header = %q; want masked", v)
	}
	if v := servers["db"].Definition.Env["DB_PASSWORD"]; v != MaskedValue {
		t.Errorf("device db env = %q; want masked", v)
	}
	if s := servers["own"]; s.Origin != koewire.McpServerOriginEngine || s.Definition.Headers["Authorization"] != MaskedValue || s.Definition.Extra != nil {
		t.Errorf("device own = %+v; want the project's, masked", s)
	}
	if extra := servers["weather"].Definition.Extra; extra != nil {
		t.Errorf("device weather extra = %v; want absent", extra)
	}
	userCall := koewire.RPCMcpConfigUserServers.NewCall("user", &koewire.McpConfigUserServersParams{})
	user := rpctest.Decode[koewire.McpConfigUserServersResult](t, e.call(t, rpc.RoleDevice, userCall))
	for _, s := range user.Servers {
		for k, v := range s.Definition.Env {
			if v != MaskedValue {
				t.Errorf("device user %s env %s = %q; want masked", s.Name, k, v)
			}
		}
		for k, v := range s.Definition.Headers {
			if v != MaskedValue {
				t.Errorf("device user %s header %s = %q; want masked", s.Name, k, v)
			}
		}
	}
	for _, r := range []*koewire.RPC{get, userCall} {
		raw, _ := json.Marshal(e.call(t, rpc.RoleDevice, r).Result)
		for _, s := range secrets {
			if strings.Contains(string(raw), s) {
				t.Errorf("device %s holds %s: %s", r.Method, s, raw)
			}
		}
	}

	// The Mac and the CLI get the values, and may write.
	for _, role := range []rpc.Role{rpc.RoleMacApp, rpc.RoleCLI} {
		got := byName(t, rpctest.Decode[koewire.McpConfigGetResult](t, e.call(t, role, get)))
		if v := got["weather"].Definition.Env["WEATHER_TOKEN"]; v != "s3cr3t-env" {
			t.Errorf("%s weather env = %q; want the value", role, v)
		}
		if v := got["weather"].Definition.Extra["oauth"]; v == nil {
			t.Errorf("%s weather extra lost oauth", role)
		}
		deny := koewire.RPCMcpConfigSetToolDenied.NewCall("deny", &koewire.McpConfigSetToolDeniedParams{ProjectID: projectID, Server: "weather", Tool: "delete", Denied: role == rpc.RoleMacApp})
		rpctest.Decode[koewire.McpConfigSetToolDeniedResult](t, e.call(t, role, deny))
	}
	if denied := e.files.Snapshot([]string{e.root}).Folders[0].Denied(RuleTool("weather", "delete")); denied {
		t.Error("the CLI's allow did not follow the Mac's deny")
	}
}

// A device turns a server on and off for a project, the only write open to
// it: the switch goes to the project's own list, as the Mac's does, and
// here ~/.claude.json is left as it was (turning on a server off in a
// folder's disabledMcpServers, or a repository server not approved or
// rejected, writes Claude Code's files as for the Mac); its answer and the
// read after it keep every value masked.
func TestDeviceSwitch(t *testing.T) {
	e := newRegistered(t)
	before := read(t, e.files.ClaudeConfig())
	get := koewire.RPCMcpConfigGet.NewCall("get", &koewire.McpConfigGetParams{ProjectID: projectID})
	set := func(name string, enabled bool) {
		t.Helper()
		r := koewire.RPCMcpConfigSetEnabled.NewCall("switch", &koewire.McpConfigSetEnabledParams{ProjectID: projectID, Name: name, Enabled: enabled})
		res := e.call(t, rpc.RoleDevice, r)
		if res.Error != nil {
			t.Fatalf("device set_enabled %s %v: error %s %q", name, enabled, res.Error.Code, res.Error.Message)
		}
		raw, _ := json.Marshal(res.Result)
		for _, s := range secrets {
			if strings.Contains(string(raw), s) {
				t.Errorf("device set_enabled answer holds %s: %s", s, raw)
			}
		}
	}

	set("weather", false)
	if own, err := e.svc.Store.Load(projectID); err != nil || !own.isDisabled("weather") {
		t.Errorf("store after the device's switch = %+v, %v; want weather off", own, err)
	}
	if after := read(t, e.files.ClaudeConfig()); after != before {
		t.Errorf("the device's switch changed ~/.claude.json:\n%s", after)
	}
	device := rpctest.Decode[koewire.McpConfigGetResult](t, e.call(t, rpc.RoleDevice, get))
	weather := byName(t, device)["weather"]
	if weather.Enabled {
		t.Errorf("device weather = %+v after turning it off; want off", weather)
	}
	if v := weather.Definition.Env["WEATHER_TOKEN"]; v != MaskedValue {
		t.Errorf("device weather env = %q after the switch; want masked", v)
	}

	set("weather", true)
	if own, err := e.svc.Store.Load(projectID); err != nil || own.isDisabled("weather") {
		t.Errorf("store after the device's switch = %+v, %v; want weather on", own, err)
	}
	if got := byName(t, rpctest.Decode[koewire.McpConfigGetResult](t, e.call(t, rpc.RoleDevice, get)))["weather"]; !got.Enabled {
		t.Errorf("device weather = %+v after turning it on; want on", got)
	}

	// A server the project has not got is not_found, as for the Mac.
	missing := koewire.RPCMcpConfigSetEnabled.NewCall("missing", &koewire.McpConfigSetEnabledParams{ProjectID: projectID, Name: "nope", Enabled: false})
	if res := e.call(t, rpc.RoleDevice, missing); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Errorf("device set_enabled of a server that does not exist = %+v; want not_found", res)
	}
}

// No value of a definition reaches the log, through every method,
// the failures included (a failing CLI, a server that cannot start, a
// write the file changed under, which the Writer logs and retries).
func TestSecretsNeverLogged(t *testing.T) {
	e := newRegistered(t)
	// Every write of a file is undone once by "another process", so each
	// write is logged and retried.
	e.svc.Writer.afterWrite = func(path string) {
		if path == e.files.ClaudeConfig() {
			writeFile(t, path, secretConfig(e.root))
		}
	}
	for _, role := range []rpc.Role{rpc.RoleDevice, rpc.RoleMacApp} {
		for _, r := range append(e.reads(), e.writes()...) {
			e.call(t, role, r)
		}
	}
	t.Setenv(script.EnvMCPFail, "Error: s3cr3t-env is not valid")
	for _, r := range e.writes() {
		e.call(t, rpc.RoleCLI, r)
	}
	refresh := koewire.RPCMcpConfigListTools.NewCall("tools", &koewire.McpConfigListToolsParams{Name: "weather", Refresh: ptr(true)})
	if res := rpctest.Decode[koewire.McpConfigListToolsResult](t, e.call(t, rpc.RoleCLI, refresh)); res.Status != koewire.McpToolsStatusFailed {
		t.Errorf("listing a server that cannot start = %s; want failed", res.Status)
	}

	log := e.log.String()
	if !strings.Contains(log, "retrying") {
		t.Errorf("the log lacks the Writer's retry, the test proves nothing:\n%s", log)
	}
	for _, s := range secrets {
		if strings.Contains(log, s) {
			t.Errorf("the log holds %s:\n%s", s, log)
		}
	}
}

// Masked leaves the servers it is given as they were.
func TestMaskedCopies(t *testing.T) {
	in := []koewire.McpServer{{Name: "a", Definition: koewire.McpServerDefinition{
		Type:    koewire.McpTransportHTTP,
		Headers: map[string]string{"Authorization": "Bearer x"},
		Extra:   map[string]any{"oauth": "y"},
	}}}
	out := Masked(in)
	if out[0].Definition.Headers["Authorization"] != MaskedValue || out[0].Definition.Extra != nil {
		t.Errorf("masked = %+v", out[0].Definition)
	}
	if in[0].Definition.Headers["Authorization"] != "Bearer x" || in[0].Definition.Extra == nil {
		t.Errorf("Masked changed its input: %+v", in[0].Definition)
	}
	if Masked(nil) != nil {
		t.Error("Masked(nil) is not nil")
	}
}

func TestDeviceEditUser(t *testing.T) {
	e := newRegistered(t)
	get := koewire.RPCMcpConfigUserServers.NewCall("list", &koewire.McpConfigUserServersParams{})
	list := rpctest.Decode[koewire.McpConfigUserServersResult](t, e.call(t, rpc.RoleDevice, get))
	if len(list.Servers) != 2 {
		t.Fatal("missing drafts")
	}
	for _, srv := range list.Servers {
		d := srv.Definition
		save := func(name, original string) {
			t.Helper()
			r := koewire.RPCMcpConfigSave.NewCall("edit", &koewire.McpConfigSaveParams{Name: name, OriginalName: &original, Scope: "user", Definition: d})
			if res := e.call(t, rpc.RoleDevice, r); res.Error != nil {
				t.Fatal(res.Error)
			}
		}
		name := "new-" + srv.Name
		save(name, srv.Name)
		user, _ := e.files.UserServers()
		if srv.Name == "weather" {
			if user[name].Env["WEATHER_TOKEN"] != secrets[0] || user[name].Extra["oauth"] == nil {
				t.Fatal("lost env or oauth")
			}
		} else {
			d.Headers["Authorization"] = ""
			d.Headers["Other"] = "new"
			save(name, name)
			user, _ = e.files.UserServers()
			if user[name].Headers["Authorization"] != "Bearer "+secrets[1] || user[name].Headers["Other"] != "new" {
				t.Fatal("lost header")
			}
			d.URL = ptr("https://another.example/mcp")
			save(name, name)
			user, _ = e.files.UserServers()
			if user[name].Headers["Authorization"] != "" {
				t.Fatal("forwarded secret")
			}
		}
		if res := e.call(t, rpc.RoleDevice, koewire.RPCMcpConfigRemove.NewCall("remove", &koewire.McpConfigRemoveParams{Name: name, Scope: "user"})); res.Error != nil {
			t.Fatal(res.Error)
		}
	}
}

func TestUserSwitch(t *testing.T) {
	e := newRegistered(t)
	s := e.svc
	r := koewire.RPCMcpConfigSetUserEnabled.NewCall("off", &koewire.McpConfigSetUserEnabledParams{Name: "weather", Enabled: false})
	if res := rpctest.Dispatch(t, e.reg, rpctest.Principal(rpc.RoleDevice), r); res.Error != nil {
		t.Fatal(res.Error)
	}
	if list := s.UserServers(); len(list) != 2 || list[0].Enabled {
		t.Fatal("user switch not persisted")
	}
	if row := e.state(t)["weather"]; row.Enabled || row.DisabledByUser == nil || row.Disabled {
		t.Fatal("wrong project state")
	}
	found := false
	for _, srv := range s.ForSession(projectID, e.root) {
		found = found || srv.Name == "weather"
		if srv.Name == "weather" && (srv.Enabled || !srv.Disabled) {
			t.Fatal("not denied at launch")
		}
	}
	if !found {
		t.Fatal("missing denial for Claude Code")
	}
	if _, err := s.DefineUser(t.Context(), "renamed", ServerPatch{OriginalName: "weather"}); err != nil {
		t.Fatal(err)
	}
	off, _ := s.Store.userDisabled()
	if len(off) != 1 || off[0] != "renamed" {
		t.Fatal(off)
	}
	if err := s.Remove(t.Context(), koewire.McpConfigRemoveParams{Name: "renamed", Scope: "user"}); err != nil {
		t.Fatal(err)
	}
	if off, _ := s.Store.userDisabled(); len(off) > 0 {
		t.Fatal(off)
	}
}
