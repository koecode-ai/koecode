// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/launchrec"
	"koecode.ai/engine/internal/testutil/sessionmcp"
)

// The CLI gets koecode inline and the session's file of the project's own
// servers as the two values of one --mcp-config, its path and never a
// value of it (launchrec).
func TestLaunchGoldenMCPServers(t *testing.T) {
	r := launchrec.New(t)
	launchrec.FixedEnv(t)
	cmd := BuildCommand(CommandConfig{
		Cwd:           "/",
		NewSessionID:  "0b6c7a3e-1111-4222-8333-944445555666",
		MCPConfig:     `{"mcpServers":{"koecode":{"command":"k","args":["mcp"]}}}`,
		MCPConfigFile: "/state/claude-settings/0b6c7a3e-1111-4222-8333-944445555666.mcp.json",
		SystemPrompt:  "servers",
		Executable:    r.Exe,
		Shell:         r.Shell,
	})
	spec := cmd.Spec("agent")
	r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
	r.Check(t, "claude-mcp-servers", r.Result(t, true), nil)
}

// A session gets, of the servers the engine resolves for its project and
// folder (sessionmcp.Resolved), only the project's own in its file (0600,
// beside its --settings file, never in the project), which goes when the
// session closes; what the project or the folder turned off is denied in
// its --settings; no value is in argv. A plan agent gets neither.
func TestOpenDeliversTheProjectsServers(t *testing.T) {
	p := New(Options{Home: t.TempDir(), Shell: "/bin/sh", Executable: runnableCLI(t)})
	defer p.Close()
	cwd, state := t.TempDir(), t.TempDir()
	const sessionID = "8d0c7a52-0f7e-4c39-9f0e-2a7d39b1c0de"
	servers := append(sessionmcp.Resolved(t),
		// One Claude Code cannot take is skipped (and said in the chat).
		provider.SessionMCPServer{Name: "bad name", Enabled: true, Transport: provider.MCPStdio, Command: "x"},
		// The engine's own name is never denied.
		provider.SessionMCPServer{Name: provider.KoeCodeMCPName, Disabled: true, ReadsItself: true, Transport: provider.MCPStdio, Command: "x"},
	)
	s, err := p.Open(context.Background(), provider.SessionConfig{
		SessionID: sessionID, Cwd: cwd, StateDir: state,
		KoeCodeMCP: testServer("/state/engine.sock"),
		MCPServers: servers,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	argv := launchArgv(t, s.Launch())
	path := MCPConfigPath(state, sessionID)
	i := slices.Index(argv, "--mcp-config")
	if i < 0 || i+2 >= len(argv) || argv[i+2] != path {
		t.Fatalf("argv lacks the file after koecode: %q", argv)
	}
	if line := strings.Join(argv, " "); strings.Contains(line, sessionmcp.OwnSecret) || strings.Contains(line, sessionmcp.RepoSecret) {
		t.Errorf("a value in argv: %q", argv)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("the file %v, %v: want 0600", fi, err)
		}
	}
	var file struct {
		MCPServers map[string]struct {
			Type    string            `json:"type"`
			Command string            `json:"command"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.MCPServers) != 1 {
		t.Errorf("the file has %v; want only the project's own", file.MCPServers)
	}
	if o := file.MCPServers[sessionmcp.Own]; o.Type != "stdio" || o.Command != sessionmcp.OwnCommand || o.Env["TOKEN"] != sessionmcp.OwnSecret {
		t.Errorf("own in the file: %+v", o)
	}

	var settings struct {
		Denied []struct {
			ServerName string `json:"serverName"`
		} `json:"deniedMcpServers"`
	}
	data, err = os.ReadFile(SettingsPath(state, sessionID))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	var denied []string
	for _, d := range settings.Denied {
		denied = append(denied, d.ServerName)
	}
	if want := []string{sessionmcp.Off, sessionmcp.ProjectOff}; !reflect.DeepEqual(denied, want) {
		t.Errorf("deniedMcpServers = %v; want %v", denied, want)
	}
	if entries, err := os.ReadDir(cwd); err != nil || len(entries) != 0 {
		t.Errorf("the project got files: %v %v", entries, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file outlived the session: %v", err)
	}
}

// The file has the shape ~/.claude.json gives a server, per transport.
func TestMCPConfigFileShape(t *testing.T) {
	const secret = "s3cr3t-value"
	cfg := provider.SessionConfig{SessionID: "S1", StateDir: t.TempDir(), MCPServers: []provider.SessionMCPServer{
		{Name: "local", Enabled: true, Transport: provider.MCPStdio, Command: "srv", Args: []string{"-v"}, Env: map[string]string{"TOKEN": secret}},
		{Name: "bare", Enabled: true, Transport: provider.MCPStdio, Command: "bare"},
		{Name: "remote", Enabled: true, Transport: provider.MCPHTTP, URL: "https://x/mcp", Headers: map[string]string{"Authorization": "Bearer " + secret}},
		{Name: "events", Enabled: true, Transport: provider.MCPSSE, URL: "https://y/sse"},
		{Name: "off", Disabled: true, Transport: provider.MCPStdio, Command: "off-srv"},
		{Name: "theirs", Enabled: true, ReadsItself: true, Transport: provider.MCPStdio, Command: "user-srv"},
	}}
	path, err := writeMCPConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Golden(t, filepath.Join("testdata", "golden", "claude-mcp-servers.json.golden"), string(got))
	// None left: the file of the launch before goes.
	cfg.MCPServers = cfg.MCPServers[4:]
	if path, err := writeMCPConfig(cfg); err != nil || path != "" {
		t.Fatalf("no server: %q, %v", path, err)
	}
	if _, err := os.Stat(MCPConfigPath(cfg.StateDir, cfg.SessionID)); !os.IsNotExist(err) {
		t.Errorf("the earlier file stayed: %v", err)
	}
}

// SweepMCPConfigs removes the project's servers' files of the sessions that
// do not run, and their writes' temporary files; a running session's file
// and the sessions' settings stay. RemoveMCPConfig takes one session's.
func TestSweepMCPConfigs(t *testing.T) {
	state := t.TempDir()
	dir := filepath.Dir(MCPConfigPath(state, "a"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"run.mcp.json", "old.mcp.json", ".old.mcp.json.tmp-x", ".run.mcp.json.tmp-y", "old.json", "run.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gone := SweepMCPConfigs(state, func(id string) bool { return id == "run" })
	slices.Sort(gone)
	if want := []string{".old.mcp.json.tmp-x", "old.mcp.json"}; !slices.Equal(gone, want) {
		t.Errorf("removed %v, want %v", gone, want)
	}
	if err := RemoveMCPConfig(state, "run"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if want := []string{".run.mcp.json.tmp-y", "old.json", "run.json"}; !slices.Equal(left, want) {
		t.Errorf("left %v, want %v", left, want)
	}
	if err := RemoveMCPConfig(state, "../x"); err == nil {
		t.Error("a session id with a path was taken")
	}
}
