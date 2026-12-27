// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/launchrec"
	"koecode.ai/engine/internal/wire/koewire"
)

// The three ways the engine starts the Claude CLI through the user's
// shell keep giving the CLI the same argv and environment (launchrec).

// awkward are words a shell line must keep whole.
const awkward = "it's \"quoted\" $HOME `date` \\ -x\nsecond line"

func TestLaunchGoldenInteractive(t *testing.T) {
	r := launchrec.New(t)
	launchrec.FixedEnv(t, "CLAUDECODE=1", "CLAUDE_PID=42", "KEPT=yes")
	cwd := t.TempDir()
	cmd := BuildCommand(CommandConfig{
		Cwd:            cwd,
		NewSessionID:   "0b6c7a3e-1111-4222-8333-944445555666",
		Name:           "  Sesión " + awkward + "  ",
		MCPConfig:      `{"mcpServers":{"koecode":{"command":"k","args":["mcp"]}}}`,
		SystemPrompt:   awkward,
		PluginDirs:     []string{"/plugins/a b", "/plugins/it's"},
		PermissionMode: "autoMode",
		SettingsPath:   "/state/settings one.json",
		InitialPrompt:  "-starts with a dash " + awkward,
		Executable:     r.Exe,
		Shell:          r.Shell,
		Env:            []string{"EXTRA=1", "KEPT=overridden"},
	})
	spec := cmd.Spec("agent")
	r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
	r.Check(t, "claude-interactive", r.Result(t, true), map[string]string{cwd: "$CWD"})
}

func TestLaunchGoldenInteractiveResume(t *testing.T) {
	r := launchrec.New(t)
	launchrec.FixedEnv(t)
	cmd := BuildCommand(CommandConfig{
		Cwd:             "/",
		ResumeSessionID: "0b6c7a3e-1111-4222-8333-944445555666",
		NewSessionID:    "ignored-when-resuming",
		PermissionMode:  koewire.PermissionMode("weird mode;"),
		Executable:      r.Exe,
		Shell:           r.Shell,
	})
	spec := cmd.Spec("agent")
	r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
	r.Check(t, "claude-interactive-resume", r.Result(t, true), nil)
}

func TestLaunchGoldenPrint(t *testing.T) {
	r := launchrec.New(t)
	launchrec.FixedEnv(t, "CLAUDE_CODE_ENTRYPOINT=cli")
	dir := t.TempDir()
	runner := NewPrintRunner(PrintOptions{Executable: r.Exe, Shell: r.Shell, Env: []string{"RUNNER=1"}})
	spec, err := runner.PrintCommand(provider.PrintJob{
		ID:           "job-1",
		Dir:          dir,
		Prompt:       "build " + awkward,
		SystemPrompt: "system " + awkward,
		MCP:          &provider.MCPServer{Command: "/bin/koecode", Args: []string{"mcp"}, Env: map[string]string{"KOECODE_SESSION_ROLE": "worker"}},
		AllowedTools: []string{"Bash", "Edit"},
		AddDirs:      []string{"/add/one", "/add/it's"},
		PluginDirs:   []string{"/plugins/p"},
		Timeout:      90 * time.Minute,
		Model:        "opus",
		Name:         "Builder " + awkward,
		Env:          []string{"TMPDIR=/jobs/tmp one", "BAD-NAME=skipped", "QUOTE=it's"},
		PathPrepend:  []string{"/build/bin", "/it's/bin"},
	})
	if err != nil {
		t.Fatal(err)
	}
	r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
	r.Check(t, "claude-print", r.Result(t, true), map[string]string{dir: "$DIR"})
}

func TestLaunchGoldenModels(t *testing.T) {
	r := launchrec.New(t)
	launchrec.FixedEnv(t, "CLAUDE_CODE_SESSION_ID=parent")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// The recording executable answers nothing: the query fails, after
	// the launch was recorded.
	if _, err := QueryModels(ctx, r.Exe, r.Shell, []string{"MODELS=1"}); err == nil {
		t.Fatal("the recording executable answered a model list")
	}
	r.Check(t, "claude-models", r.Result(t, true), nil)
}
