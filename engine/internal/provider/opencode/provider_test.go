// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/testutil"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/wire/koewire"
)

// rig is one engine-side setup for the provider (providertest.Rig: a
// process host, the state and project folders) and the fake server's
// request log.
type rig struct {
	*providertest.Rig
	log string
	env []string
	p   *Provider
	// host is the sessions' provider.Host; nil is AllowAll.
	host provider.Host
}

func newRig(t *testing.T, env ...string) *rig {
	t.Helper()
	r := &rig{Rig: providertest.NewRig(t)}
	r.env, r.log = script.Env(r.Base, "", env...)
	r.p = New(Options{Executable: script.Build(t), Shell: "/bin/sh", Env: r.env, StartTimeout: 10 * time.Second})
	return r
}

// open opens the engine session id with cfg's other fields.
func (r *rig) open(id string, cfg provider.SessionConfig) (*session, error) {
	r.T.Helper()
	ps, err := r.Open(r.p, r.host, id, cfg)
	if err != nil {
		return nil, err
	}
	return ps.(*session), nil
}

func TestProviderKindAndCapabilities(t *testing.T) {
	p := New(Options{})
	if p.Kind() != koewire.AgentProviderOpencode {
		t.Fatalf("kind %s", p.Kind())
	}
	got := p.Capabilities()
	want := []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging, koewire.ProviderCapabilityAskUserQuestion,
		koewire.ProviderCapabilityResume, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAgentTerminal}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("capabilities %v, want %v", got, want)
	}
}

// TestPermissionByMode: the permissions of bypassPermissions, for Koe and
// for any other session, which is still asked before the KoeCode tools of
// provider.KoeCodeAskTools, and Koe before provider.KoeAskTools (OpenCode
// runs an MCP tool with no rule); the
// other modes are in modes_test.go.
func TestPermissionByMode(t *testing.T) {
	if b, _ := json.Marshal(Permissions(koewire.PermissionModeBypassPermissions, false)); string(b) != `[{"action":"*","resource":"*","effect":"allow"},{"action":"koecode_delete_session","resource":"*","effect":"ask"}]` {
		t.Errorf("bypass: %s", b)
	}
	// Koe is still asked about its MCP server writes (provider.KoeAskTools).
	if b, _ := json.Marshal(Permissions(koewire.PermissionModeBypassPermissions, true)); string(b) != `[{"action":"*","resource":"*","effect":"allow"},`+
		`{"action":"koecode_define_mcp_server","resource":"*","effect":"ask"},{"action":"koecode_remove_mcp_server","resource":"*","effect":"ask"},`+
		`{"action":"koecode_set_mcp_server_enabled","resource":"*","effect":"ask"},{"action":"koecode_define_global_mcp_server","resource":"*","effect":"ask"},`+
		`{"action":"koecode_remove_global_mcp_server","resource":"*","effect":"ask"}]` {
		t.Errorf("Koe's bypass: %s", b)
	}
	b, _ := ServerConfig{PermissionMode: koewire.PermissionModeDefault}.JSON()
	if !strings.Contains(string(b), `{"action":"koecode_delete_session","resource":"*","effect":"ask"}`) {
		t.Errorf("config without the ask rule: %s", b)
	}
	// Koe is asked about the KoeCode tools with effect beyond its
	// conversation (provider.KoeCodeEffectTools), and allows the rest of
	// its list.
	koe := Permissions(koewire.PermissionModeDefault, true)
	for _, tool := range provider.KoeCodeEffectTools {
		if effect(koe, openCodeTool(tool)) != permAsk {
			t.Errorf("Koe's config does not ask %s: %v", tool, koe)
		}
	}
	if effect(koe, "koecode_post_decision") != permAllow {
		t.Errorf("Koe's config asks post_decision: %v", koe)
	}
}

func TestServerConfigJSON(t *testing.T) {
	b, err := ServerConfig{
		PermissionMode: koewire.PermissionModePlan,
		Instructions:   "/state/opencode/S/instructions.md",
		KoeCodeMCP:     &provider.MCPServer{Command: "/bin/koecode", Args: []string{"mcp"}, Env: map[string]string{"A": "1"}},
		Model:          "anthropic/claude-sonnet-4-5",
		EnvPlugin:      "/state/opencode/S/koecode-env",
	}.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	mcp := cfg["mcp"].(map[string]any)["servers"].(map[string]any)["koecode"].(map[string]any)
	if cfg["default_agent"] != "plan" || cfg["model"] != "anthropic/claude-sonnet-4-5" ||
		cfg["instructions"].([]any)[0] != "/state/opencode/S/instructions.md" ||
		cfg["update"] != "disable" || cfg["share"] != "disabled" ||
		jsonString(cfg["plugins"]) != `[{"package":"/state/opencode/S/koecode-env"}]` ||
		mcp["type"] != "local" || jsonString(mcp["command"]) != `["/bin/koecode","mcp"]` ||
		mcp["environment"].(map[string]any)["A"] != "1" {
		t.Fatalf("config %s", b)
	}
	b, _ = ServerConfig{PermissionMode: koewire.PermissionModeAcceptEdits}.JSON()
	if strings.Contains(string(b), "default_agent") || strings.Contains(string(b), `"mcp":`) || strings.Contains(string(b), "model") || strings.Contains(string(b), "plugins") {
		t.Fatalf("config without extras %s", b)
	}
}

// sameFile reports whether a and b name the same file.
func sameFile(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// posixModes: the system has POSIX file modes, which Windows has not (a
// file takes its folder's access list).
var posixModes = runtime.GOOS != "windows"

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// The server starts with the injected config and a
// password, the session is created and reported, nobody without the
// password drives it, and closing leaves no server, child nor port.
func TestOpenStartsServerAndCloseStopsIt(t *testing.T) {
	r := newRig(t)
	pidFile := filepath.Join(t.TempDir(), "mcp.pid")
	envFile := filepath.Join(t.TempDir(), "mcp.env")
	s, err := r.open("S1", provider.SessionConfig{
		Name: "Demo", PermissionMode: koewire.PermissionModeAcceptEdits, Model: "opencode/big-pickle",
		PromptBlocks: []string{"## Project: Demo"},
		KoeCodeMCP: &provider.MCPServer{Command: fakecli.Write(t, filepath.Join(t.TempDir(), "mcp"),
			fakecli.Spec{Env: envFile, Pid: pidFile, SleepMS: 300_000})},
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := providertest.NextEvent(t, s)
	if ev.Kind != provider.EvStarted || ev.Source != provider.SourceStartup || ev.AgentSessionID == "" || ev.AgentSessionID != s.AgentSessionID() || ev.Model != "opencode/big-pickle" {
		t.Fatalf("first event %+v, agent id %q", ev, s.AgentSessionID())
	}
	// The agent terminal is OpenCode's terminal client on demand, joined to
	// the server and this session, with the password in its environment and
	// never in its arguments. It is the engine's `attach-agent` (this test
	// binary), never a shell, running the CLI on the server, the session
	// and the folder.
	l := s.Launch()
	self, _ := selfcmd.Path()
	if l.Terminal != provider.TerminalOnDemand || l.Command.Path != self {
		t.Fatalf("launch %+v", l)
	}
	args := l.Command.Args
	want := []string{"attach-agent", "--agent", "OpenCode", "--", script.Build(t), "--server", s.srv.client.Base,
		"--session", s.AgentSessionID(), l.Command.Dir}
	if !slices.Equal(args, want) || l.Command.Dir == "" {
		t.Errorf("attach args %q dir %q", args, l.Command.Dir)
	}
	for _, a := range args {
		if strings.Contains(a, s.srv.client.Password) {
			t.Errorf("the password is in the attach arguments: %q", a)
		}
	}
	if !slices.Contains(l.Command.Env, `OPENCODE_CLI_CONFIG_CONTENT={"tabs":{"mode":"off"}}`) {
		t.Error("attach does not disable tabs")
	}
	if !slices.Contains(l.Command.Env, "OPENCODE_PASSWORD="+s.srv.client.Password) {
		t.Errorf("attach env without the password")
	}
	for _, kv := range l.Command.Env {
		if strings.HasPrefix(kv, "OPENCODE_CONFIG_CONTENT=") {
			t.Errorf("attach env with the server's config")
		}
	}

	// The server listens on loopback and refuses whoever lacks the
	// password.
	c := s.srv.client
	u, err := url.Parse(c.Base)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatalf("base %q", c.Base)
	}
	for _, auth := range [][2]string{{"", ""}, {basicUser, "wrong"}, {"koecode", c.Password}} {
		req, _ := http.NewRequest(http.MethodGet, c.Base+"/api/info", nil)
		if auth[0] != "" {
			req.SetBasicAuth(auth[0], auth[1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("auth %q: status %d, want 401", auth[0], resp.StatusCode)
		}
	}

	// The injected config, as the server read it.
	var cfg map[string]any
	if err := json.Unmarshal(script.ReadConfig(t, r.log), &cfg); err != nil {
		t.Fatal(err)
	}
	instr := InstructionsPath(r.State, "S1")
	var rules []rule
	_ = json.Unmarshal([]byte(jsonString(cfg["permissions"])), &rules)
	if effect(rules, "edit") != permAsk || effect(rules, "shell") != permAsk || cfg["model"] != "opencode/big-pickle" ||
		cfg["instructions"].([]any)[0] != instr || cfg["mcp"].(map[string]any)["servers"].(map[string]any)["koecode"] == nil {
		t.Fatalf("server config %v", cfg)
	}
	data, err := os.ReadFile(instr)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(instr); posixModes && fi.Mode().Perm() != 0o600 {
		t.Errorf("instructions mode %v", fi.Mode().Perm())
	}
	if !strings.Contains(string(data), "Always respond in the language the user writes or speaks to you in.") || !strings.HasSuffix(string(data), "\n\n## Project: Demo") {
		t.Errorf("instructions:\n%s", data)
	}
	// The plugin that keeps the credentials out of what OpenCode runs: a
	// folder the injected config names, next to the instructions.
	plugin := EnvPluginPath(r.State, "S1")
	if got, want := jsonString(cfg["plugins"]), jsonString([]any{map[string]string{"package": plugin}}); got != want {
		t.Errorf("config plugins %s, want %s", got, want)
	}
	data, err = os.ReadFile(filepath.Join(plugin, "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(plugin, "index.js")); posixModes && fi.Mode().Perm() != 0o600 {
		t.Errorf("plugin mode %v", fi.Mode().Perm())
	}
	for _, want := range []string{`ctx.shell.hook("create.before"`, `event.env.OPENCODE_PASSWORD = ""`, `event.env.OPENCODE_SERVER_PASSWORD = ""`, `event.env.OPENCODE_CONFIG_CONTENT = ""`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("plugin without %s:\n%s", want, data)
		}
	}

	// The session was created in the session's folder.
	var created bool
	for _, req := range script.ReadLog(t, r.log) {
		if req.Method == http.MethodPost && req.Path == "/api/session" {
			var body struct {
				Title    string
				Location struct{ Directory string }
			}
			_ = json.Unmarshal(req.Body, &body)
			created = body.Location.Directory == r.Cwd && body.Title == "Demo"
		}
	}
	if !created {
		t.Errorf("no POST /api/session for %s: %+v", r.Cwd, script.ReadLog(t, r.log))
	}

	// The password is in no file of the engine's.
	_ = filepath.WalkDir(r.State, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(path); strings.Contains(string(b), c.Password) {
				t.Errorf("password written to %s", path)
			}
		}
		return nil
	})

	mcpPid := testutil.ReadPid(t, pidFile, 5*time.Second)
	// The koecode MCP server, a child of the server, does not get its
	// password nor its config.
	mcpEnv, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range strings.Split(string(mcpEnv), "\n") {
		if k, v, _ := strings.Cut(kv, "="); slices.Contains(secretEnv, k) && v != "" {
			t.Errorf("the MCP server inherits %s", kv)
		}
	}
	if strings.Contains(string(mcpEnv), c.Password) {
		t.Error("the MCP server's environment has the server's password")
	}
	serverPid := s.srv.Proc.Pid()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	procs.WaitExited(t, 5*time.Second, serverPid, mcpPid)
	if conn, err := net.DialTimeout("tcp", u.Host, time.Second); err == nil {
		conn.Close()
		t.Fatalf("%s still listening after Close", u.Host)
	}
	if _, ok := <-s.Events(); ok {
		t.Fatal("events not closed")
	}
}

// TestCloseEndsDetachedCommands: a command the server started
// detached (its own process group and session, as OpenCode's shell tool
// starts them) ends with the session, as the server's other children do.
func TestCloseEndsDetachedCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no process groups nor sessions: a command OpenCode starts stays in the session's job")
	}
	pidFile := filepath.Join(t.TempDir(), "detached.pid")
	r := newRig(t, script.EnvDetached+"="+pidFile)
	s, err := r.open("S1", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	pid := testutil.ReadPid(t, pidFile, 5*time.Second)
	if info, _ := platform.ProcessInfo(pid); info.SID != pid {
		t.Fatalf("the command is not detached: sid %d", info.SID)
	}
	if err := r.Procs.CloseOwner(context.Background(), host.SessionOwner("S1")); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	procs.WaitExited(t, 5*time.Second, pid)
}

// Provider side: a new server of the same data resumes the saved
// OpenCode session; one the server does not have is replaced by a new one,
// with a status line that says so.
func TestOpenResumesSavedSession(t *testing.T) {
	r := newRig(t)
	s, err := r.open("S1", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	first := providertest.NextEvent(t, s).AgentSessionID
	_ = s.Close()

	s, err = r.open("S2", provider.SessionConfig{AgentSessionID: first})
	if err != nil {
		t.Fatal(err)
	}
	if ev := providertest.NextEvent(t, s); ev.Source != provider.SourceResume || ev.AgentSessionID != first || s.AgentSessionID() != first {
		t.Fatalf("resume event %+v", ev)
	}
	_ = s.Close()

	// Not found (404): a new session, and a status line that says so.
	s, err = r.open("S3", provider.SessionConfig{AgentSessionID: "ses_gone"})
	if err != nil {
		t.Fatal(err)
	}
	if id := providertest.CheckConversationUnknown(t, s, Name, "ses_gone"); s.AgentSessionID() != id {
		t.Fatalf("the session follows %s, want %s", s.AgentSessionID(), id)
	}
}

// Any other answer to GET /api/session/:id than its 404 fails the open with
// that error, and creates no session in its place.
func TestOpenSavedSessionRefused(t *testing.T) {
	r := newRig(t, script.EnvMode+"="+script.ModeSessionError)
	_, err := r.open("S1", provider.SessionConfig{AgentSessionID: "ses_saved"})
	var se *StartError
	if !errors.As(err, &se) || se.Message.Code != "agent_start_failed" || !isStatus(err, http.StatusInternalServerError) {
		t.Fatalf("err %v", err)
	}
	if created(t, r.log) {
		t.Fatal("a new session was created in its place")
	}
}

// A session opened only to read the history of a saved session the
// server does not have creates none and reports nothing.
func TestHistoryOnlyUnknownSession(t *testing.T) {
	r := newRig(t)
	s, err := r.open("S1", provider.SessionConfig{AgentSessionID: "ses_gone", HistoryOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if items, err := s.History(t.Context()); err != nil || len(items) != 0 {
		t.Fatalf("history %v, %v", items, err)
	}
	_ = s.Close()
	if created(t, r.log) {
		t.Fatal("a session was created")
	}
	for ev := range s.Events() {
		if ev.Kind == provider.EvStarted || ev.Kind == provider.EvNotification {
			t.Fatalf("reported %+v", ev)
		}
	}
}

// created tells whether the fake server got a POST /api/session (a new
// conversation).
func created(t *testing.T, log string) bool {
	t.Helper()
	for _, req := range script.ReadLog(t, log) {
		if req.Method == http.MethodPost && req.Path == "/api/session" {
			return true
		}
	}
	return false
}

// A server that does not start fails the open with a Text error
// carrying its output, and leaves nothing running.
func TestOpenFailures(t *testing.T) {
	t.Run("exits", func(t *testing.T) {
		r := newRig(t, script.EnvMode+"="+script.ModeFail)
		_, err := r.open("S1", provider.SessionConfig{})
		var se *StartError
		if !errors.As(err, &se) || se.Message.Code != "agent_start_failed" || !strings.Contains(se.Message.Text, "The OpenCode server did not start") || !strings.Contains(se.Output, "no such table: session") {
			t.Fatalf("err %v", err)
		}
		for _, g := range r.Procs.Processes() {
			if g.Owner != nil && *g.Owner == host.SessionOwner("S1") {
				t.Fatalf("a process of the session still runs: %+v", g)
			}
		}
	})
	t.Run("silent", func(t *testing.T) {
		r := newRig(t, script.EnvMode+"="+script.ModeSilent)
		r.p.Opts.StartTimeout = time.Second
		_, err := r.open("S1", provider.SessionConfig{})
		var se *StartError
		if !errors.As(err, &se) || se.Message.Code != "agent_start_timeout" || !strings.Contains(se.Message.Text, "did not answer within 1s") {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("too old", func(t *testing.T) {
		r := newRig(t, script.EnvVersion+"=1.19.5")
		if r.p.Available(context.Background()) {
			t.Fatal("OpenCode 1 is available")
		}
		info := r.p.Describe(context.Background())
		if info.Available || info.Unavailable != provider.AgentTooOld || info.UnavailableText.Code != "agent_version_too_old" {
			t.Fatalf("described %+v", info)
		}
		_, err := r.open("S1", provider.SessionConfig{})
		var se *StartError
		var verr *agentkit.VersionError
		if !errors.As(err, &se) || !errors.As(err, &verr) || verr.Found != "1.19.5" || se.Message.Code != "agent_version_too_old" ||
			!strings.Contains(se.Message.Text, installCommand) || !strings.Contains(se.Message.Text, MinVersion) {
			t.Fatalf("err %v", err)
		}
		if created(t, r.log) {
			t.Fatal("a server ran")
		}
	})
	t.Run("no binary", func(t *testing.T) {
		r := newRig(t)
		r.p = New(Options{Executable: filepath.Join(t.TempDir(), "opencode"), Shell: "/bin/sh"})
		if r.p.Available(context.Background()) {
			t.Fatal("available without a binary")
		}
		_, err := r.open("S1", provider.SessionConfig{})
		var se *StartError
		if !errors.As(err, &se) || !errors.Is(err, ErrNotFound) || se.Message.Code != "agent_not_found" || !strings.Contains(se.Message.Text, "command was not found") {
			t.Fatalf("err %v", err)
		}
	})
}

// The executable is found in the login shell's PATH. On Windows the
// user's PATH comes from the registry, which a test cannot set, and is
// looked in first, as a terminal opened now would: an OpenCode installed
// on the machine is found there, and the test's PATH is only the engine's,
// looked in after it.
func TestExecutableLookup(t *testing.T) {
	bin := script.Build(t)
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	p := New(Options{Shell: "/bin/sh"})
	got, err := p.Executable(context.Background())
	if err != nil || runtime.GOOS != "windows" && got != bin {
		t.Fatalf("executable %q, %v; want %q", got, err, bin)
	}
	if New(Options{Executable: "no-such-opencode-cli", Shell: "/bin/sh"}).Available(context.Background()) {
		t.Fatal("a missing name is available")
	}
	// A miss is not kept: installed later, it is found.
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	late := New(Options{Executable: "late-opencode-cli", Shell: "/bin/sh"})
	if late.Available(context.Background()) {
		t.Fatal("found before it is installed")
	}
	installed := fakecli.Write(t, filepath.Join(dir, "late-opencode-cli"), fakecli.Spec{Stdout: "opencode v" + MinVersion + "\n"})
	// The same file: on Windows the name may carry PATHEXT's .EXE.
	got, err = late.Executable(context.Background())
	if err != nil || !sameFile(got, installed) {
		t.Fatalf("installed later: %q, %v; want %q", got, err, installed)
	}
}

func TestAttachCLIConfig(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`{"theme":"dark"}`, `{"tabs":{"mode":"off"},"theme":"dark"}`},
		{`{/* preferences */"tabs":{"scope":"global","mode":"on"},"other":[9007199254740993],}`, `{"other":[9007199254740993],"tabs":{"mode":"off","scope":"global"}}`},
		{`{bad`, `{bad`},
	} {
		const key = "OPENCODE_CLI_CONFIG_CONTENT="
		env := []string{key + tc.input, "KEEP=yes"}
		got := attachEnv(env)
		if !slices.Equal(got, []string{"KEEP=yes", key + tc.want}) || env[0] != key+tc.input {
			t.Errorf("config %q: attach %q, server %q", tc.input, got, env)
		}
	}
}

func TestSameFolderConversations(t *testing.T) {
	r := newRig(t)
	open := func(id, saved string) *session {
		t.Helper()
		s, err := r.open(id, provider.SessionConfig{AgentSessionID: saved})
		if err != nil {
			t.Fatal(err)
		}
		ev := providertest.NextEvent(t, s)
		if ev.Kind != provider.EvStarted || ev.AgentSessionID == "" || ev.AgentSessionID != s.AgentSessionID() {
			t.Fatalf("start: %+v", ev)
		}
		return s
	}
	a := open("A", "")
	first := a.AgentSessionID()
	b := open("B", "")
	second := b.AgentSessionID()
	if first == second || a.srv.client.Base == b.srv.client.Base {
		t.Fatal("shared conversation or server")
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a = open("A", first)
	for s, id := range map[*session]string{a: first, b: second} {
		cmd := s.Launch().Command
		want := []string{"--server", s.srv.client.Base, "--session", id, r.Cwd}
		if len(cmd.Args) < len(want) || !slices.Equal(cmd.Args[len(cmd.Args)-len(want):], want) {
			t.Fatalf("attach %q, want suffix %q", cmd.Args, want)
		}
	}
	// Selecting an existing root in the terminal takes effect on its first user message.
	a.handle([]byte(`{"type":"session.inbox.enqueued","data":{"sessionID":"` + second + `","inboxID":"msg_other","item":{"type":"user","payload":{"text":"hello"}}}}`))
	if ev := providertest.NextEvent(t, a); ev.Kind != provider.EvEnded || ev.AgentSessionID != first {
		t.Fatalf("ended: %+v", ev)
	}
	if ev := providertest.NextEvent(t, a); ev.Kind != provider.EvStarted || ev.Source != provider.SourceResume || !ev.FromTerminal || ev.AgentSessionID != second {
		t.Fatalf("follow: %+v", ev)
	}
}
