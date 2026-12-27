// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package antigravity

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"

	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/testutil/launchrec"
	"koecode.ai/engine/internal/testutil/testbin"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestMain(m *testing.M) { testbin.Main(m) }

func launchInput(t *testing.T, settings string) tuihooks.LaunchInput {
	t.Helper()
	r := launchrec.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if settings != "" {
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := provider.SessionConfig{SessionID: "test", Cwd: t.TempDir(), StateDir: t.TempDir(), GrantTerminalTrust: func(string) error { return nil }, KoeCodeMCP: &provider.MCPServer{Command: "engine"}}
	return tuihooks.LaunchInput{Config: cfg, Executable: r.Exe, Shell: r.Shell}
}

func TestAgyLaunch(t *testing.T) {
	for mode, arg := range map[koewire.PermissionMode]string{koewire.PermissionModeDefault: "", provider.PermissionModeAuto: "auto", koewire.PermissionModePlan: "plan", koewire.PermissionModeAcceptEdits: "accept-edits"} {
		t.Run(string(mode), func(t *testing.T) {
			in := launchInput(t, "")
			cfg := &in.Config
			cfg.PermissionMode = mode
			cfg.Model = "example"
			cfg.AgentSessionID = id
			s, err := Start(hooktest.StartServer(t), provider.AllowAll{}, in, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			spec := s.Launch().Command
			r := launchrec.Recorder{Dir: filepath.Dir(in.Shell), Exe: in.Executable, Shell: in.Shell}
			r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
			got := r.Result(t, true)
			dir, err := filepath.EvalSymlinks(s.Profile.Hooks.Folder(cfg.StateDir, cfg.SessionID))
			if err != nil {
				t.Fatal(err)
			}
			settings := filepath.Join(dir, "settings.json")
			want := []string{r.Exe, "--no-server", "--add-dir", dir, "--settings", settings, "--conversation", id}
			if arg != "" {
				want = append(want, "--mode", arg)
			}
			want = append(want, "--model", "example")
			if !slices.Equal(got.Argv, want) {
				t.Fatalf("got %q want %q", got.Argv, want)
			}
			for name, perm := range map[string]os.FileMode{"": 0700, ".agents": 0700, "settings.json": 0600, ".agents/hooks.json": 0600, ".agents/mcp_config.json": 0600} {
				info, err := os.Stat(filepath.Join(dir, name))
				if err != nil || info.Mode().Perm() != perm {
					t.Fatal(name, info, err)
				}
			}
			var st struct {
				TrustedWorkspaces []string
				StatusLine        struct{ Type, Command string }
			}
			b, err := os.ReadFile(settings)
			cwd, _ := filepath.EvalSymlinks(cfg.Cwd)
			if err != nil || json.Unmarshal(b, &st) != nil || !slices.Equal(st.TrustedWorkspaces, []string{cwd, dir}) || st.StatusLine.Type != "command" || !strings.Contains(st.StatusLine.Command, s.Route.URL()+"/status") {
				t.Fatal(st, err)
			}
		})
	}
}

// What each mode launches with, new and resumed: the arguments and the
// whole settings of the session. Only the mode that asks adds to them, over
// the user's own auto: --mode has no value for it. A stricter toolPermission
// of the user's stays.
func TestAgyLaunchOfEachMode(t *testing.T) {
	const auto, strict = `{"agentMode":"auto","toolPermission":"always-proceed"}`, `{"toolPermission":"strict"}`
	asks := map[string]any{"agentMode": "", "toolPermission": "request-review"}
	for _, c := range []struct {
		name, user string
		mode       koewire.PermissionMode
		flag       []string
		added      map[string]any
	}{
		{"ask", "", koewire.PermissionModeDefault, nil, asks},
		{"ask over auto", auto, koewire.PermissionModeDefault, nil, asks},
		{"ask with strict", strict, koewire.PermissionModeDefault, nil, map[string]any{"agentMode": ""}},
		{"no mode", auto, "", nil, nil},
		{"auto", auto, provider.PermissionModeAuto, []string{"--mode", "auto"}, nil},
		{"accept edits", auto, koewire.PermissionModeAcceptEdits, []string{"--mode", "accept-edits"}, nil},
		{"plan", auto, koewire.PermissionModePlan, []string{"--mode", "plan"}, nil},
	} {
		for _, resume := range []string{"", id} {
			t.Run(c.name+" "+resume, func(t *testing.T) {
				in := launchInput(t, c.user)
				in.Resume, in.Config.PermissionMode = resume, c.mode
				dir, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				cwd, err := filepath.EvalSymlinks(in.Config.Cwd)
				if err != nil {
					t.Fatal(err)
				}
				in.HookFile = filepath.Join(dir, ".agents", "hooks.json")
				if err := os.Mkdir(filepath.Dir(in.HookFile), 0700); err != nil {
					t.Fatal(err)
				}
				var user userSettings
				if c.user != "" && json.Unmarshal([]byte(c.user), &user) != nil {
					t.Fatal(c.user)
				}
				spec, err := launch(in, "http://127.0.0.1:1/x", user)
				if err != nil {
					t.Fatal(err)
				}
				r := launchrec.Recorder{Dir: filepath.Dir(in.Shell), Exe: in.Executable, Shell: in.Shell}
				r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
				settings := filepath.Join(dir, "settings.json")
				argv := []string{r.Exe, "--no-server", "--add-dir", dir, "--settings", settings}
				if resume != "" {
					argv = append(argv, "--conversation", resume)
				}
				if got := r.Result(t, true).Argv; !slices.Equal(got, append(argv, c.flag...)) {
					t.Errorf("argv %q, want %q", got, append(argv, c.flag...))
				}
				b, err := os.ReadFile(settings)
				var got map[string]any
				if err != nil || json.Unmarshal(b, &got) != nil {
					t.Fatal(string(b), err)
				}
				want := map[string]any{"trustedWorkspaces": []any{cwd, dir}, "statusLine": got["statusLine"]}
				maps.Copy(want, c.added)
				if got["statusLine"] == nil || !reflect.DeepEqual(got, want) {
					t.Errorf("settings %v, want %v", got, want)
				}
				if env := append(os.Environ(), "AGY_CLI_OSC7501=on"); !slices.Equal(spec.Env, env) {
					t.Errorf("env %q, want %q", spec.Env, env)
				}
			})
		}
	}
}

func TestAgyFallback(t *testing.T) {
	for _, name := range []string{"trust", "settings", "mcp", "resume", "mode"} {
		t.Run(name, func(t *testing.T) {
			data := ""
			if name == "settings" {
				data = "{"
			}
			in := launchInput(t, data)
			switch name {
			case "trust":
				in.Config.GrantTerminalTrust = func(string) error { return provider.ErrFolderUntrusted }
			case "mcp":
				in.Config.MCPServers = []provider.SessionMCPServer{{Name: "project"}}
			case "resume":
				in.Config.AgentSessionID = "../other"
			case "mode":
				in.Config.PermissionMode = koewire.PermissionModeBypassPermissions
			}
			s, err := Start(hooktest.StartServer(t), provider.AllowAll{}, in, time.Minute)
			if err == nil {
				s.Close()
				t.Fatal("expected ACP fallback")
			}
			if _, err = os.Stat(filepath.Join(in.Config.StateDir, "agy-sessions", "test")); !os.IsNotExist(err) {
				t.Fatal("left session files")
			}
		})
	}
}
