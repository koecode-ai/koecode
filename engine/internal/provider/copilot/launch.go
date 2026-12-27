// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

var MinVersion = agentkit.NewVersion(1, 0, 128)

func Systems() []string { return []string{"darwin", "linux", "windows"} }

func profile(cfg provider.SessionConfig) *tuihooks.Profile {
	p := &tuihooks.Profile{App: "copilot", AtRest: []string{"idle", "done"}, MinVersion: MinVersion, Systems: Systems(), Launch: launch,
		Hooks:    tuihooks.HookInstall{Dir: "copilot-sessions", File: "hooks/hooks.json", Timeout: 5},
		Requests: tuihooks.PairByCallID, Questions: tuihooks.QuestionsEngine,
		Answers: tuihooks.Answers{StartContext: agenttext.Generic.Compose(cfg.SystemPrompt, cfg.DisableCommitAttribution, cfg.PromptBlocks)}}
	p.Restarts = tuihooks.Restarts{FollowPrompt: func(h tuihooks.HookEvent) bool {
		return (h.HookEventName == "SessionStart" || h.HookEventName == "UserPromptSubmit") && h.AgentID == "" && ids.IsUUID(h.SessionID)
	}, Ends: []string{"user_exit"}}
	p.Keys = tuihooks.TerminalKeys{Cancel: "\x03", Permission: tuihooks.OnceOrEscape}
	p.Translation.Kind = toolKind
	p.Answers.ToolName = func(name string) string {
		if tool, ok := strings.CutPrefix(name, "koecode-"); ok {
			return provider.KoeCodeToolPrefix + tool
		}
		return name
	}
	for _, name := range strings.Fields("SessionStart SessionEnd UserPromptSubmit PreToolUse PostToolUse PostToolUseFailure Stop SubagentStart SubagentStop PreCompact") {
		p.Events = append(p.Events, tuihooks.HookSpec{Name: name})
	}
	return p
}

func pluginHooks(p *tuihooks.Profile, url string) ([]byte, error) {
	rules := map[string]any{}
	for _, event := range p.Events {
		target := url
		if event.Name == "SubagentStart" {
			target += "/SubagentStart"
		}
		rules[event.Name] = []any{map[string]any{"type": "http", "url": target, "timeoutSec": p.Hooks.Timeout}}
	}
	return json.Marshal(map[string]any{"version": 1, "hooks": rules})
}

func launch(in tuihooks.LaunchInput) (term.Spec, error) {
	cfg := in.Config
	if in.HookFile == "" || (in.New == "" && in.Resume == "") {
		return term.Spec{}, errors.New("copilot: missing plugin or conversation")
	}
	dir := filepath.Dir(filepath.Dir(in.HookFile))
	if err := platform.EnsureDir(dir); err != nil {
		return term.Spec{}, err
	}
	if err := platform.WriteFileAtomic(filepath.Join(dir, "plugin.json"), []byte(`{"name":"koecode","version":"1.0.0"}`)); err != nil {
		return term.Spec{}, err
	}
	exe := in.Executable
	if exe == "" {
		exe = "copilot"
	}
	args := []string{exe, "--no-auto-update", "--no-ask-user", "--plugin-dir", dir}
	if in.Resume != "" {
		args = append(args, "--resume", in.Resume)
	} else {
		args = append(args, "--session-id", in.New)
	}
	switch cfg.PermissionMode {
	case "", koewire.PermissionModeDefault:
		args = append(args, "--mode", "interactive")
	case koewire.PermissionModePlan:
		args = append(args, "--plan")
	case koewire.PermissionModeBypassPermissions:
		args = append(args, "--mode", "interactive", "--allow-all")
	default:
		return term.Spec{}, errors.New("copilot: unsupported permission mode")
	}
	if m := strings.TrimSpace(cfg.Model); m != "" && m != "default" {
		args = append(args, "--model", m)
	}
	servers := map[string]any{}
	use, _ := provider.UsableMCPServers(cfg.MCPServers, func(t string) bool { return provider.TakesMCPTransport(provider.MCPAgentACP, t) }, slog.Default())
	for _, s := range use {
		if s.Transport == provider.MCPStdio {
			servers[s.Name] = localServer(s.Command, s.Args, s.Env)
		} else {
			servers[s.Name] = map[string]any{"type": s.Transport, "url": s.URL, "headers": s.Headers, "tools": []string{"*"}}
		}
	}
	if m := cfg.KoeCodeMCP; m != nil && m.Command != "" {
		servers[provider.KoeCodeMCPName] = localServer(m.Command, m.Args, m.Env)
		for _, tool := range append(provider.KoeCodeNoAskTools(cfg.Orchestrator), provider.KoeCodeToolPrefix+catalog.AskUserTool) {
			args = append(args, "--allow-tool", "koecode("+strings.TrimPrefix(tool, provider.KoeCodeToolPrefix)+")")
		}
	}
	if len(servers) > 0 {
		path := filepath.Join(dir, "mcp.json")
		if err := provider.WriteMCPConfigFile(path, servers); err != nil {
			return term.Spec{}, err
		}
		args = append(args, "--additional-mcp-config", "@"+path)
	}
	env := []string{"COPILOT_HOOK_ALLOW_LOCALHOST=1"}
	if cfg.PermissionMode == koewire.PermissionModeDefault {
		// The user's own, or their profile's, would allow every tool in the
		// mode that asks.
		env = append(env, "COPILOT_ALLOW_ALL=false")
	}
	spec := term.UserCommand(in.Shell, args, term.AfterProfile{Env: env})
	spec.Dir, spec.Label = cfg.Cwd, cfg.SessionID
	for _, kv := range append(os.Environ(), in.Env...) {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.ContainsFunc(env, func(own string) bool { return strings.HasPrefix(own, name+"=") }) {
			spec.Env = append(spec.Env, kv)
		}
	}
	spec.Env = append(spec.Env, env...)
	return spec, nil
}

func localServer(cmd string, args []string, env map[string]string) map[string]any {
	if env == nil {
		env = map[string]string{}
	}
	return map[string]any{"command": cmd, "args": append([]string{}, args...), "env": env, "tools": []string{"*"}}
}
