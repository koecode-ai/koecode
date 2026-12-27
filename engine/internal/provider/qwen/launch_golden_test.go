// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/testutil/launchrec"
	"koecode.ai/engine/internal/testutil/sessionmcp"
	"koecode.ai/engine/internal/wire/koewire"
)

// The engine starts Qwen Code's terminal interface through the user's
// shell, and the CLI keeps getting the same argv and environment
// (launchrec): a new conversation, a resumed one, one with a model, and
// Koe's, whose KoeCode tools allowed without a confirmation are its own.

// awkward are words a shell line must keep whole.
const awkward = "it's \"quoted\" $HOME `date` \\ -x\nsecond line"

// launchGolden launches in through a recording shell and checks the
// goldens of name, with the session's folder as $SESSION and its working
// folder as $CWD.
func launchGolden(t *testing.T, name string, in tuihooks.LaunchInput) string {
	t.Helper()
	r := launchrec.New(t)
	launchrec.FixedEnv(t, "KEPT=yes", defaultsVar+"=/inherited/defaults.json")
	folder := filepath.Join(t.TempDir(), "qwen-sessions", "S1")
	in.HookFile, in.InputFile, in.StreamFile = filepath.Join(folder, defaultsFile), filepath.Join(folder, inputFile), filepath.Join(folder, streamFile)
	in.Executable, in.Shell = r.Exe, r.Shell
	in.Config.SessionID = "S1"
	if in.Config.Cwd == "" {
		in.Config.Cwd = t.TempDir()
	}
	spec, err := launch(in)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Label != "S1" {
		t.Errorf("label %q", spec.Label)
	}
	r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
	r.Check(t, name, r.Result(t, true), map[string]string{folder: "$SESSION", in.Config.Cwd: "$CWD"})
	return folder
}

// koecodeMCP is the koecode server as the engine passes it.
var koecodeMCP = &provider.MCPServer{Command: "/opt/koe code/koecode", Args: []string{"mcp"}, Env: map[string]string{"KOECODE_SOCKET": "/state/engine.sock"}}

func TestLaunchGoldenNew(t *testing.T) {
	launchGolden(t, "qwen-new", tuihooks.LaunchInput{
		Config: provider.SessionConfig{
			SystemPrompt:  awkward,
			PromptBlocks:  []string{"block one", "", "block " + awkward},
			KoeCodeMCP:    koecodeMCP,
			InitialPrompt: "not an argument",
		},
		New: "0b6c7a3e-1111-4222-8333-944445555666",
		Env: []string{"EXTRA=1", "KEPT=overridden", defaultsVar + "=/configured/defaults.json"},
	})
}

func TestLaunchGoldenResume(t *testing.T) {
	launchGolden(t, "qwen-resume", tuihooks.LaunchInput{
		Config: provider.SessionConfig{
			Cwd:            "/",
			SystemPrompt:   "resumed",
			PermissionMode: koewire.PermissionModePlan,
		},
		Resume: "0b6c7a3e-1111-4222-8333-944445555666",
		New:    "ignored-when-resuming",
	})
}

func TestLaunchGoldenModel(t *testing.T) {
	launchGolden(t, "qwen-model", tuihooks.LaunchInput{
		Config: provider.SessionConfig{
			SystemPrompt:   "with a model",
			PermissionMode: koewire.PermissionModeAcceptEdits,
			Model:          "  qwen3-coder-plus ",
			KoeCodeMCP:     koecodeMCP,
		},
		New: "0b6c7a3e-1111-4222-8333-944445555666",
	})
}

func TestLaunchGoldenAllowedTools(t *testing.T) {
	launchGolden(t, "qwen-allowed-tools", tuihooks.LaunchInput{
		Config: provider.SessionConfig{
			SystemPrompt:   "Koe",
			PermissionMode: koewire.PermissionModeAutoMode,
			KoeCodeMCP:     koecodeMCP,
			Orchestrator:   true,
		},
		New: "0b6c7a3e-1111-4222-8333-944445555666",
	})
}

// The session's MCP servers that are on reach Qwen Code with koecode in
// the session's file (--mcp-config <dir>/mcp.json, 0600), in its schema:
// stdio with its env, httpUrl and url with their headers. No value goes in
// argv, and a server that is off is not there.
func TestLaunchGoldenMCPServers(t *testing.T) {
	const secret = "s3cr3t-value"
	folder := launchGolden(t, "qwen-mcp-servers", tuihooks.LaunchInput{
		Config: provider.SessionConfig{
			SystemPrompt: "servers",
			KoeCodeMCP:   koecodeMCP,
			MCPServers: []provider.SessionMCPServer{
				{Name: "local", Enabled: true, Transport: provider.MCPStdio, Command: "srv", Args: []string{"-v"}, Env: map[string]string{"TOKEN": secret}},
				{Name: "remote", Enabled: true, Transport: provider.MCPHTTP, URL: "https://x/mcp", Headers: map[string]string{"Authorization": "Bearer " + secret}},
				{Name: "events", Enabled: true, Transport: provider.MCPSSE, URL: "https://y/sse", Headers: map[string]string{"X-Key": secret}},
				{Name: "off", Transport: provider.MCPStdio, Command: "off-srv", Env: map[string]string{"TOKEN": secret}},
			},
		},
		New: "0b6c7a3e-1111-4222-8333-944445555666",
	})
	argv, err := os.ReadFile(filepath.Join("testdata", "golden", "qwen-mcp-servers.argv.golden"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(argv), secret) {
		t.Fatalf("a value in argv:\n%s", argv)
	}
	path := filepath.Join(folder, mcpConfigFile)
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("mcp config %v, %v: want 0600", fi, err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Golden(t, filepath.Join("testdata", "golden", "qwen-mcp-servers.json.golden"), string(got))
}

// The session's servers come as the engine resolves them: the folder's
// local copy in place of the user's server, the approved .mcp.json one,
// not the one the folder turned off; a plan agent gets none, and without
// koecode nor servers there is no file.
func TestMCPConfigResolvedServers(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "S1")
	cfg := provider.SessionConfig{MCPServers: sessionmcp.Resolved(t)}
	path, err := writeMCPConfig(folder, cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		MCPServers map[string]struct {
			Command string `json:"command"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	commands := map[string]string{}
	for name, s := range got.MCPServers {
		commands[name] = s.Command
	}
	sessionmcp.Check(t, commands)
}

// The session's MCP configuration lives as long as the session: it is in
// the session's folder while it runs and goes with it when it closes. A
// server Qwen Code cannot take is a status line in the chat, once.
func TestMCPConfigGoesWithTheSession(t *testing.T) {
	server := hooktest.StartServer(t)
	opts := Options{Server: func() (*tuihooks.HookServer, error) { return server, nil }, Typing: fastTyping(),
		Env: []string{defaultsVar + "=" + filepath.Join(t.TempDir(), "none.json")}}
	cfg := provider.SessionConfig{SessionID: "S", StateDir: t.TempDir(), Cwd: t.TempDir(), MCPServers: []provider.SessionMCPServer{
		{Name: "local", Enabled: true, Transport: provider.MCPStdio, Command: "srv"},
		{Name: "bad name", Enabled: true, Transport: provider.MCPStdio, Command: "srv"},
	}}
	s, err := New(opts).Open(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	evs := drainEvents(s)
	path := filepath.Join(hookInstall.Folder(cfg.StateDir, cfg.SessionID), mcpConfigFile)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no MCP configuration while the session runs: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the MCP configuration outlived the session: %v", err)
	}
	var lines []string
	for _, ev := range <-evs {
		if ev.Kind == provider.EvNotification && ev.Source == provider.StatusLineSource {
			lines = append(lines, ev.Error.Code+" "+fmt.Sprint(ev.Error.Args["server"]))
		}
	}
	if want := []string{"mcp_server_skipped bad name"}; !slices.Equal(lines, want) {
		t.Fatalf("status lines %q, want %q", lines, want)
	}
}
