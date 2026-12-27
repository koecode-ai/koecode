// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"fmt"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// HookEvents are the hooks a session gets, Claude Code's event table. One a
// CLI newer than MinVersion added names that version (Since), and goes only
// to such a CLI (tuihooks.HooksFor); every CLI the provider runs knows the
// others.
var HookEvents = []tuihooks.HookSpec{
	{Name: "SessionStart"}, {Name: "SessionEnd"}, {Name: "Stop"}, {Name: "StopFailure"},
	{Name: "Notification"}, {Name: "PreToolUse"}, {Name: "PostToolUse"},
	{Name: "PostToolUseFailure"}, {Name: "PermissionRequest"}, {Name: "PermissionDenied"},
	{Name: "UserPromptSubmit"}, {Name: "PreCompact"}, {Name: "PostCompact"},
	{Name: "SubagentStart"}, {Name: "SubagentStop"}, {Name: "PostToolBatch"},
	{Name: "Interrupt"}, {Name: "Elicitation"}, {Name: "ElicitationResult"},
}

// hookInstall is how Claude Code's hooks reach it: the --settings file of
// the session, under claude-settings in the engine's state directory, with a
// hook timeout of 5 s. The CLI refuses HTTP hooks for SessionStart and
// SessionEnd, so they POST from a command hook, `koecode hook`; Notification
// gets the ".*" matcher.
var hookInstall = tuihooks.HookInstall{
	Option:      "--settings",
	Dir:         "claude-settings",
	Timeout:     5,
	CommandOnly: []string{"SessionStart", "SessionEnd"},
	Matchers:    map[string]string{"Notification": ".*"},
}

// SettingsJSON is the --settings file for a session whose hooks POST to url,
// for a CLI of version (tuihooks.HooksFor): its hooks (hookInstall), and the KoeCode tools allowed
// without asking (permissions.allow: provider.KoeCodeNoAskTools for the
// session's role, Koe when orchestrator). Each role is always asked
// about provider.AlwaysAskedTools (permissions.ask): a session that is not
// Koe about provider.KoeCodeAskTools, Koe about provider.KoeAskTools, in
// its auto mode too; Koe's other tools with effect it is not allowed
// (provider.KoeCodeEffectTools) get no rule and go to its auto mode's
// classifier, which an explicit rule would skip. With noAttribution (the engine's co-authorship
// off), it carries the Mac's attribution key: no commit or PR trailer and
// no session link. Its statusLine sends the status line's data to url and
// runs userStatus, the user's own (UserStatusLine; nil for none). The MCP
// servers named in denied (deniedMCPServers: turned off for the session's
// project or folder) go in deniedMcpServers, so Claude Code does not load
// them from its own files.
func SettingsJSON(url string, version agentkit.Version, noAttribution, orchestrator bool, userStatus map[string]any, denied []string) ([]byte, error) {
	hooks, err := claudeProfile().HookSettings(url, version)
	if err != nil {
		return nil, err
	}
	status, err := tuihooks.StatusLineSetting(url+statusPathSuffix, userStatus)
	if err != nil {
		return nil, fmt.Errorf("claudecode: the status line: %w", err)
	}
	permissions := map[string]any{"allow": provider.KoeCodeNoAskTools(orchestrator)}
	if asked := provider.AlwaysAskedTools(orchestrator); len(asked) > 0 {
		permissions["ask"] = asked
	}
	settings := map[string]any{
		"hooks":       hooks,
		"permissions": permissions,
		"statusLine":  status,
	}
	if noAttribution {
		settings["attribution"] = map[string]any{"commit": "", "pr": "", "sessionUrl": false}
	}
	if len(denied) > 0 {
		list := make([]map[string]string, len(denied))
		for i, name := range denied {
			list[i] = map[string]string{"serverName": name}
		}
		settings["deniedMcpServers"] = list
	}
	return json.MarshalIndent(settings, "", "  ")
}

// SettingsPath is the settings file of a session under the state directory.
func SettingsPath(stateDir, sessionID string) string {
	return hookInstall.Path(stateDir, sessionID)
}
