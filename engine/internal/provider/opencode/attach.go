// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"strings"

	"github.com/tailscale/hujson"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
)

// The agent terminal of an OpenCode session is OpenCode's terminal client
// joined to the session's server (`opencode --server <url>`), started by the engine while somebody watches it
// (provider.TerminalOnDemand) and stopped when the last viewer leaves. It
// is only a viewer: the session lives on its server and is driven through
// the API whether the TUI runs or not. What the user types in it reaches
// the server as any prompt and comes back on the event stream, where the
// engine's provenance of the keystrokes names the device it came from.
// What runs it (once more if it falls, then the error) is
// agentkit.Attach's.

// attach is the agent terminal for the OpenCode session agentID (the
// current one; empty joins the server alone): `opencode --server <url>
// --session <id> <cwd>` (agentkit.Attach) with the server's environment
// (agentkit.Server.Env: the login shell's as the server got it, with the
// server's password, never in its arguments, which the client reads from
// the same variable), without the injected config, which is the server's
// alone.
func (s *session) attach(agentID string) agentkit.Attach {
	argv := []string{s.srv.exe, "--server", s.srv.client.Base}
	if agentID != "" {
		argv = append(argv, "--session", agentID)
	}
	return agentkit.Attach{
		Agent: Name,
		Argv:  append(argv, s.Cfg.Cwd),
		Dir:   s.Cfg.Cwd,
		Env:   attachEnv(s.srv.Env),
	}
}

// launch is the session's Launch: the TUI on demand, attached to the
// current OpenCode session. A session without a server process (tests of
// the control alone) has no command, and the engine answers that its
// terminal is not available.
func (s *session) launch() provider.Launch {
	if s.srv.exe != "" && s.srv.client != nil && s.srv.client.Base != "" {
		return s.attach(s.AgentSessionID()).Launch()
	}
	return provider.Launch{Terminal: provider.TerminalOnDemand}
}

const envCLIConfig = "OPENCODE_CLI_CONFIG_CONTENT"

// OpenCode restores tabs from other sessions in the same folder. Override
// only the viewer's tab mode, leaving the server and standalone CLI alone.
func attachEnv(env []string) []string {
	var inherited string
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, envCLIConfig+"="); ok {
			inherited = v
		}
	}
	return append(withoutEnv(env, envConfigContent, envCLIConfig), envCLIConfig+"="+withoutTabs(inherited))
}

func withoutTabs(raw string) string {
	const off = `{"tabs":{"mode":"off"}}`
	if raw == "" {
		return off
	}
	// Leave malformed input for OpenCode to diagnose.
	b, err := hujson.Standardize([]byte(raw))
	var cfg map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &cfg) != nil || cfg == nil {
		return raw
	}
	var tabs map[string]json.RawMessage
	if json.Unmarshal(cfg["tabs"], &tabs) != nil || tabs == nil {
		tabs = make(map[string]json.RawMessage)
	}
	tabs["mode"] = json.RawMessage(`"off"`)
	// All raw values came from valid JSON.
	cfg["tabs"], _ = json.Marshal(tabs)
	out, _ := json.Marshal(cfg)
	return string(out)
}
