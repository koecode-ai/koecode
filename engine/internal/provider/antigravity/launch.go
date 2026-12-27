// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package antigravity adapts the interactive agy CLI to the engine's PTY.
package antigravity

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

var MinVersion = agentkit.NewVersion(1, 6, 0)

func Systems() []string { return []string{"darwin"} }

func hooks(url string) ([]byte, error) {
	cmd, err := selfcmd.ReplyHookCommand(url)
	if err != nil {
		return nil, err
	}
	handler := map[string]any{"type": "command", "command": cmd, "timeout": 10}
	events := map[string]any{}
	for _, event := range []string{"SessionStart", "PreInvocation", "PreToolUse", "PostToolUse", "Stop"} {
		var item any = handler
		if strings.HasSuffix(event, "ToolUse") {
			item = map[string]any{"hooks": []any{handler}}
		}
		events[event] = []any{item}
	}
	return json.Marshal(map[string]any{"koecode": events})
}

// userSettings are what a launch reads of the user's settings.json.
type userSettings struct {
	StatusLine     map[string]any
	ToolPermission string
}

func launch(in tuihooks.LaunchInput, url string, user userSettings) (term.Spec, error) {
	cfg := in.Config
	if in.HookFile == "" || !filepath.IsAbs(cfg.Cwd) || in.Resume != "" && !ids.IsUUID(in.Resume) {
		return term.Spec{}, errors.New("agy: invalid workspace or conversation")
	}
	cwd, err := filepath.EvalSymlinks(cfg.Cwd)
	if err != nil {
		return term.Spec{}, err
	}
	dir := filepath.Dir(in.HookFile)
	extra, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if err != nil {
		return term.Spec{}, err
	}
	// Never put project MCP credentials into a workspace visible to the model.
	if len(cfg.MCPServers) > 0 {
		return term.Spec{}, errors.New("agy: project MCP servers require ACP")
	}
	mcp, err := tuihooks.MCPConfigJSON(cfg.KoeCodeMCP)
	if err != nil {
		return term.Spec{}, err
	}
	if mcp != "" {
		if err = platform.WriteFileAtomic(filepath.Join(dir, "mcp_config.json"), []byte(mcp)); err != nil {
			return term.Spec{}, err
		}
	}
	status, err := tuihooks.StatusLineSetting(url+"/status", user.StatusLine)
	if err != nil {
		return term.Spec{}, err
	}
	own := map[string]any{"trustedWorkspaces": []string{cwd, extra}, "statusLine": status}
	if cfg.PermissionMode == koewire.PermissionModeDefault {
		// --mode has no value for the mode that asks, and without one the
		// CLI starts in the user's agentMode, else in auto where the account
		// has it: the session's settings name it. Commands follow
		// toolPermission in that mode, so it asks too, unless the user's is
		// stricter.
		own["agentMode"] = ""
		if user.ToolPermission != "strict" {
			own["toolPermission"] = "request-review"
		}
	}
	settings, err := json.Marshal(own)
	if err != nil {
		return term.Spec{}, err
	}
	path := filepath.Join(extra, "settings.json")
	if err = platform.WriteFileAtomic(path, settings); err != nil {
		return term.Spec{}, err
	}
	args := []string{in.Executable, "--no-server", "--add-dir", extra, "--settings", path}
	if in.Resume != "" {
		args = append(args, "--conversation", in.Resume)
	}
	switch cfg.PermissionMode {
	case "", koewire.PermissionModeDefault:
	case koewire.PermissionModePlan, koewire.PermissionModeAcceptEdits, provider.PermissionModeAuto:
		mode := string(cfg.PermissionMode)
		if cfg.PermissionMode == koewire.PermissionModeAcceptEdits {
			mode = "accept-edits"
		} else if cfg.PermissionMode == provider.PermissionModeAuto {
			mode = "auto"
		}
		args = append(args, "--mode", mode)
	default:
		return term.Spec{}, errors.New("agy: unsupported mode")
	}
	if cfg.Model != "" && cfg.Model != "default" {
		args = append(args, "--model", cfg.Model)
	}
	const osc = "AGY_CLI_OSC7501=on"
	spec := term.UserCommand(in.Shell, args, term.AfterProfile{Env: []string{osc}})
	spec.Dir, spec.Label = cfg.Cwd, cfg.SessionID
	spec.Env = append(append(os.Environ(), in.Env...), osc)
	return spec, nil
}
