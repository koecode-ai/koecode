// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"encoding/json"
	"fmt"
	"koecode.ai/engine/internal/testutil/launchrec"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
)

type recording struct {
	Hooks   []json.RawMessage
	Logs    map[string][]json.RawMessage
	Reports []string
}

func fixture(t *testing.T, name string) recording {
	t.Helper()
	b, err := os.ReadFile("../../testutil/fakecopilot/recordings/" + name + ".json")
	var f recording
	if err != nil || json.Unmarshal(b, &f) != nil {
		t.Fatal(name, err)
	}
	return f
}

func TestCopilotPlugin(t *testing.T) {
	cfg := provider.SessionConfig{StateDir: t.TempDir(), SessionID: "test", PromptBlocks: []string{"memory"}, KoeCodeMCP: &provider.MCPServer{Command: "engine"}}
	p := profile(cfg)
	b, err := pluginHooks(p, "http://localhost/secret")
	if err != nil || !strings.Contains(p.Answers.StartContext, "memory") {
		t.Fatal(err)
	}
	for _, raw := range fixture(t, "subagent").Hooks {
		var h struct {
			Name  string `json:"hook_event_name"`
			Route string
		}
		json.Unmarshal(raw, &h)
		if !strings.Contains(string(b), `"`+h.Name+h.Route+`"`) {
			t.Fatal(string(raw))
		}
	}
	path, err := p.Hooks.Write(cfg.StateDir, cfg.SessionID, b)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "old"} {
		spec, err := launch(tuihooks.LaunchInput{Config: cfg, HookFile: path, New: "new", Resume: id})
		flag := "--session-id"
		if id != "" {
			flag = "--resume"
		}
		if err != nil || !strings.Contains(fmt.Sprint(spec.Args), flag) {
			t.Fatal(err)
		}
	}
	dir := p.Hooks.Folder(cfg.StateDir, cfg.SessionID)
	for file, mode := range map[string]os.FileMode{dir: 0700, path: 0600, filepath.Join(dir, "mcp.json"): 0600} {
		info, err := os.Stat(file)
		if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != mode {
			t.Fatal(file, info, err)
		}
	}
}

func TestCopilotLaunchGolden(t *testing.T) {
	r := launchrec.New(t)
	launchrec.FixedEnv(t, "COPILOT_HOOK_ALLOW_LOCALHOST=0")
	dir := filepath.Join(t.TempDir(), "plugin")
	cfg := provider.SessionConfig{SessionID: "S1", Cwd: t.TempDir(), Model: "example", InitialPrompt: "not an argument", KoeCodeMCP: &provider.MCPServer{Command: "engine"}}
	spec, err := launch(tuihooks.LaunchInput{Config: cfg, HookFile: filepath.Join(dir, "hooks", "hooks.json"), Executable: r.Exe, Shell: r.Shell, New: "0b6c7a3e-1111-4222-8333-944445555666"})
	if err != nil {
		t.Fatal(err)
	}
	r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
	r.Check(t, "copilot-new", r.Result(t, true), map[string]string{dir: "$SESSION", cfg.Cwd: "$CWD"})
}

// What each mode launches with, new and resumed, when the user's
// environment allows every tool: the arguments and the variables. Only the
// mode that asks turns COPILOT_ALLOW_ALL off, after the profile too.
func TestCopilotLaunchOfEachMode(t *testing.T) {
	r := launchrec.New(t)
	t.Setenv("COPILOT_ALLOW_ALL", "true")
	const localhost, export = "COPILOT_HOOK_ALLOW_LOCALHOST=1", "export COPILOT_ALLOW_ALL="
	for _, c := range []struct {
		mode  koewire.PermissionMode
		flags []string
		allow string
	}{
		{koewire.PermissionModeDefault, []string{"--mode", "interactive"}, "false"},
		{"", []string{"--mode", "interactive"}, "true"},
		{koewire.PermissionModePlan, []string{"--plan"}, "true"},
		{koewire.PermissionModeBypassPermissions, []string{"--mode", "interactive", "--allow-all"}, "true"},
	} {
		for _, resume := range []string{"", "old"} {
			dir := filepath.Join(t.TempDir(), "plugin")
			cfg := provider.SessionConfig{SessionID: "S1", Cwd: t.TempDir(), PermissionMode: c.mode}
			spec, err := launch(tuihooks.LaunchInput{Config: cfg, HookFile: filepath.Join(dir, "hooks", "hooks.json"), Executable: r.Exe, Shell: r.Shell, New: "new", Resume: resume})
			if err != nil {
				t.Fatal(err)
			}
			r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
			want := []string{r.Exe, "--no-ask-user", "--plugin-dir", dir}
			if resume != "" {
				want = append(want, "--resume", resume)
			} else {
				want = append(want, "--session-id", "new")
			}
			want = append(want, c.flags...)
			if got := r.Result(t, true).Argv; !slices.Equal(got, want) {
				t.Errorf("mode %q, resume %q: argv %q, want %q", c.mode, resume, got, want)
			}
			if got := strings.Contains(strings.Join(spec.Args, " "), export); runtime.GOOS != "windows" && got != (c.allow == "false") {
				t.Errorf("mode %q, resume %q: set after the profile %v", c.mode, resume, got)
			}
			env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
				return strings.HasPrefix(kv, "COPILOT_ALLOW_ALL=") || strings.HasPrefix(kv, "COPILOT_HOOK_ALLOW_LOCALHOST=")
			})
			env = append(env, "COPILOT_ALLOW_ALL="+c.allow, localhost)
			got := slices.Clone(spec.Env)
			slices.Sort(env)
			slices.Sort(got)
			if !slices.Equal(got, env) {
				t.Errorf("mode %q, resume %q: env %q, want %q", c.mode, resume, got, env)
			}
		}
	}
}

func TestCopilotPlatforms(t *testing.T) {
	if !slices.Equal(Systems(), []string{"darwin", "linux", "windows"}) || MinVersion != "1.0.128" {
		t.Fatal(Systems(), MinVersion)
	}
}
