// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// DefaultExecutable is the CLI run when no path is configured; the login
// shell finds it in the user's PATH.
const DefaultExecutable = "qwen"

// defaultsVar names Qwen Code's system defaults file, which carries the
// session's hooks (hookInstall).
const defaultsVar = "QWEN_CODE_SYSTEM_DEFAULTS_PATH"

// approvalModes are Qwen Code's approval modes (--approval-mode) for the
// engine's permission modes.
var approvalModes = map[koewire.PermissionMode]string{
	"":                                      "default",
	koewire.PermissionModeDefault:           "default",
	koewire.PermissionModeAcceptEdits:       "auto-edit",
	koewire.PermissionModePlan:              "plan",
	koewire.PermissionModeBypassPermissions: "yolo",
	koewire.PermissionModeAutoMode:          "auto",
}

// launch is Qwen Code's terminal interface for a session, labelled with
// the session's id, through the user's login shell in the session's
// folder:
//
//	qwen --json-file <dir>/events.jsonl --input-file <dir>/input.jsonl
//	     --session-id <id> | --resume <id> --approval-mode <mode> [--model <m>]
//	     --append-system-prompt <the engine's prompt>
//	     [--mcp-config <dir>/mcp.json]
//	     --exclude-tools ask_user_question
//	     [--allowed-tools <the KoeCode tools that ask nothing> mcp__koecode__ask_user]
//
// with QWEN_CODE_SYSTEM_DEFAULTS_PATH=<dir>/system-defaults.json, set
// after the shell's profile so the profile cannot take it away. <dir> is
// the folder of the session's hook file (in.HookFile), where the session
// made the input file and the dual output's FIFO (in.InputFile,
// in.StreamFile), and where the launch writes the session's MCP
// configuration (writeMCPConfig: koecode and the session's servers, whose
// values never go in argv). The order is the recordings'. Its own question tool is always excluded: questions go
// through the engine's ask_user, which, like the KoeCode tools that ask
// nothing, runs without a confirmation. The session's first prompt is not
// an argument: it goes on the input file, as every prompt does.
func launch(in tuihooks.LaunchInput) (term.Spec, error) {
	cfg := in.Config
	if in.HookFile == "" {
		return term.Spec{}, errors.New("qwen: no system defaults file")
	}
	if in.InputFile == "" || in.StreamFile == "" {
		return term.Spec{}, errors.New("qwen: no input file or dual output")
	}
	mode, ok := approvalModes[cfg.PermissionMode]
	if !ok {
		return term.Spec{}, fmt.Errorf("qwen: no approval mode for the permission mode %q", cfg.PermissionMode)
	}
	mcpConfig, err := writeMCPConfig(filepath.Dir(in.HookFile), cfg)
	if err != nil {
		return term.Spec{}, err
	}
	executable := in.Executable
	if executable == "" {
		executable = DefaultExecutable
	}
	argv := []string{executable,
		"--json-file", in.StreamFile,
		"--input-file", in.InputFile}
	if in.Resume != "" {
		argv = append(argv, "--resume", in.Resume)
	} else {
		if in.New == "" {
			return term.Spec{}, errors.New("qwen: no conversation to start or resume")
		}
		argv = append(argv, "--session-id", in.New)
	}
	argv = append(argv, "--approval-mode", mode)
	if m := strings.TrimSpace(cfg.Model); m != "" && m != "default" {
		argv = append(argv, "--model", m)
	}
	if prompt := agenttext.Generic.Compose(cfg.SystemPrompt, cfg.DisableCommitAttribution, cfg.PromptBlocks); prompt != "" {
		argv = append(argv, "--append-system-prompt", prompt)
	}
	if mcpConfig != "" {
		argv = append(argv, "--mcp-config", mcpConfig)
	}
	argv = append(argv, "--exclude-tools", questionTool)
	if cfg.KoeCodeMCP != nil && cfg.KoeCodeMCP.Command != "" {
		// One option with every tool after it: an array option, the last.
		argv = append(append(argv, "--allowed-tools"), allowedTools(cfg.Orchestrator)...)
	}
	defaults := defaultsVar + "=" + in.HookFile
	spec := term.UserCommand(in.Shell, argv, term.AfterProfile{Env: []string{defaults}})
	spec.Dir = cfg.Cwd
	spec.Env = append(inheritedEnv(in.Env), defaults)
	spec.Label = cfg.SessionID
	return spec, nil
}

// allowedTools are the KoeCode tools a session runs without a
// confirmation: those that ask nothing for its role, and the engine's
// ask_user, which is itself a question to the person.
func allowedTools(orchestrator bool) []string {
	return append(provider.KoeCodeNoAskTools(orchestrator), provider.KoeCodeToolPrefix+catalog.AskUserTool)
}

// inheritedEnv is the engine's environment with env added (a later value
// wins for a repeated key), without a defaults file of its own: the
// session's is the only one the CLI gets.
func inheritedEnv(env []string) []string {
	base := os.Environ()
	out := make([]string, 0, len(base)+len(env))
	for _, kv := range append(base, env...) {
		if name, _, _ := strings.Cut(kv, "="); name != defaultsVar {
			out = append(out, kv)
		}
	}
	return out
}
