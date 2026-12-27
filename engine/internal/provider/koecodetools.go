// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"slices"
	"strings"

	"koecode.ai/engine/internal/mcp/catalog"
)

// The engine's own MCP server (`koecode mcp`) as every provider registers
// it: its tools are mcp__koecode__<tool> in the engine's events. Which of
// them a session runs without asking is one rule, the same for every provider
// (Claude Code's settings, Codex's approvals, OpenCode's permission config).

// KoeCodeMCPName is the name every provider registers the engine's MCP
// server under (Claude Code's --mcp-config, Codex's mcp_servers,
// OpenCode's mcp).
const KoeCodeMCPName = "koecode"

// KoeCodeToolPrefix starts the engine's name of every KoeCode tool:
// mcp__koecode__<tool>, as Claude Code names MCP tools.
const KoeCodeToolPrefix = "mcp__" + KoeCodeMCPName + "__"

// catalogTools are the engine's names of the KoeCode tools whose
// permission in the catalogue (tools.json's `permission`, the one source
// of these lists) has keep, in the catalogue's order.
func catalogTools(keep func(catalog.Permission) bool) []string {
	var names []string
	for _, n := range catalog.NamesWhere(keep) {
		if n != catalog.AskUserTool {
			names = append(names, KoeCodeToolPrefix+n)
		}
	}
	return names
}

// KoeCodeAllowedTools are the KoeCode tools a session may call without asking
// the user, among them the engine's messages between sessions (send_message,
// list_recipients, withdraw_message), which ask as little as SendMessage.
// app_guide only reads, so it is in KoeCodeReadOnlyTools instead. The other
// tools still ask. delete_session is not here: every session that is not Koe
// gets KoeCodeAskTools, and Koe leaves that one, like every tool of
// KoeCodeEffectTools, to its auto mode.
var KoeCodeAllowedTools = catalogTools(func(p catalog.Permission) bool { return p.Allowed })

// KoeCodeReadOnlyTools are the KoeCode tools that only read: no session
// is asked about them, in any agent or permission mode (a role that does
// not see one cannot call it anyway).
var KoeCodeReadOnlyTools = catalogTools(func(p catalog.Permission) bool { return p.ReadOnly })

// KoeCodeNoAskTools are the KoeCode tools a session runs without asking,
// by role, computed once (noAskTools): for a session that is not Koe,
// KoeCodeAllowedTools then the KoeCodeReadOnlyTools it lacks; for Koe
// (orchestrator), those then OrchestratorAllowedTools, without
// KoeCodeEffectTools. The slice is the caller's.
func KoeCodeNoAskTools(orchestrator bool) []string {
	if orchestrator {
		return slices.Clone(koeNoAskTools)
	}
	return slices.Clone(sessionNoAskTools)
}

// The KoeCode tools each role runs without asking (KoeCodeNoAskTools).
var (
	sessionNoAskTools = noAskTools(false)
	koeNoAskTools     = noAskTools(true)
)

// noAskTools computes KoeCodeNoAskTools(orchestrator), in order and
// without repeats.
func noAskTools(orchestrator bool) []string {
	lists := [][]string{KoeCodeAllowedTools, KoeCodeReadOnlyTools}
	if orchestrator {
		lists = append(lists, OrchestratorAllowedTools)
	}
	var out []string
	for _, list := range lists {
		for _, t := range list {
			if slices.Contains(out, t) || orchestrator && slices.Contains(KoeCodeEffectTools, t) {
				continue
			}
			out = append(out, t)
		}
	}
	return out
}

// KoeCodeEffectTools are the KoeCode tools whose effect reaches beyond
// Koe's conversation: what Koe sends to a session or answers for the user,
// the user's answers it records and the inbox items it withdraws, the
// sessions and projects it creates, stops, clears or deletes, and the
// plans it starts or integrates. None runs without asking for Koe, in any
// Koe mode, so its agent's auto mode judges each call (an explicit allow
// rule wins over Claude Code's classifier) or, outside it, the user is
// asked as for any session. The other sessions' lists do not look at it.
var KoeCodeEffectTools = catalogTools(func(p catalog.Permission) bool { return p.Effect })

// KoeCodeAskTools are the KoeCode tools a session that is not Koe is always
// asked about, whatever the user's own settings allow.
var KoeCodeAskTools = catalogTools(func(p catalog.Permission) bool { return p.Ask })

// KoeAskTools are the KoeCode tools Koe is always asked about, in every
// mode, its auto mode and bypassPermissions too: the catalogue's koe_ask
// (the MCP server tools that write). They have an effect too, so no list
// allows them.
var KoeAskTools = catalogTools(func(p catalog.Permission) bool { return p.KoeAsk })

// AlwaysAskedTools are the KoeCode tools the role is asked about every
// time, whatever its mode or the user's own settings, and of which no
// «always» is kept: KoeCodeAskTools for a session that is not Koe,
// KoeAskTools for Koe (orchestrator). Each agent gets the rule in its own
// settings, and the engine holds a call no yes of the user's covers
// (session.Manager.ApproveCall), but in bypassPermissions. The slice is not
// the caller's.
func AlwaysAskedTools(orchestrator bool) []string {
	if orchestrator {
		return KoeAskTools
	}
	return KoeCodeAskTools
}

// KoeCodeToolOf is the engine's name (mcp__koecode__<tool>) of tool as a
// provider reports it in a permission request: mcp__koecode__<tool> as
// Claude Code, Codex and ACP name it, or OpenCode's koecode_<tool>; ""
// for a tool that is not a KoeCode tool.
func KoeCodeToolOf(tool string) string {
	if t, ok := strings.CutPrefix(tool, KoeCodeToolPrefix); ok && t != "" {
		return tool
	}
	if t, ok := strings.CutPrefix(tool, KoeCodeMCPName+"_"); ok && t != "" {
		return KoeCodeToolPrefix + t
	}
	return ""
}

// IsAlwaysAsked reports whether tool, as any provider reports it
// (KoeCodeToolOf), is one of AlwaysAskedTools(orchestrator): the one rule,
// applied by the session layer to every agent, that no «always» is offered
// nor kept for it.
func IsAlwaysAsked(tool string, orchestrator bool) bool {
	name := KoeCodeToolOf(tool)
	return name != "" && slices.Contains(AlwaysAskedTools(orchestrator), name)
}

// OrchestratorAllowedTools are the KoeCode tools Koe adds to those of every
// session. Koe calls them without asking but for KoeCodeEffectTools
// (KoeCodeNoAskTools).
var OrchestratorAllowedTools = catalogTools(func(p catalog.Permission) bool { return p.KoeAllowed })

// KoeCodeToolAllowed tells whether a session runs KoeCode tool
// (mcp__koecode__<tool>) without asking the user, by its name alone, in
// every agent: one of KoeCodeNoAskTools(orchestrator). Any other tool
// asks. Each agent gets the list in its own way (Claude Code's
// permissions.allow, OpenCode's permission by tool name); where it has
// none (Codex's elicitations, ACP's permission requests) the engine
// answers by this, for the koecode server's tools only.
//
// ask_user (catalog.AskUserTool) is allowed too: it is the question
// itself. It is kept out of the lists, which only the agents with their
// own questions (Claude Code, OpenCode) get and which never see it.
func KoeCodeToolAllowed(tool string, orchestrator bool) bool {
	if tool == KoeCodeToolPrefix+catalog.AskUserTool {
		return true
	}
	list := sessionNoAskTools
	if orchestrator {
		list = koeNoAskTools
	}
	return slices.Contains(list, tool)
}
