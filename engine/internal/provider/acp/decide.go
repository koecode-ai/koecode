// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"slices"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// verdict is what the engine does with a permission request.
type verdict int

const (
	// verdictAsk shows the request to the user.
	verdictAsk verdict = iota
	// verdictAllow answers it allow_once.
	verdictAllow
	// verdictReject answers it reject_once.
	verdictReject
)

// permissionCase is what decides a permission request: the session's
// mode, the tool call's kind and paths, the KoeCode tool it is ("" for any
// other tool), whether the session is Koe and the options the request
// offers.
type permissionCase struct {
	mode         koewire.PermissionMode
	kind         protocol.ToolKind
	paths        []string
	koecodeTool  string
	orchestrator bool
	options      []protocol.PermissionOption
}

// decision is the engine's answer to a permission request: ask the user,
// or answer with option (allow_once or reject_once, never an *_always
// one: the agent may keep that in its own settings). approval is how an
// allow_once was decided.
type decision struct {
	verdict  verdict
	option   protocol.PermissionOptionId
	approval provider.Approval
}

// decide is the one place a session's permission request is decided: the engine answers on its own only a
// KoeCode tool the list allows by its name
// (provider.KoeCodeToolAllowed, the same list as Claude Code's settings),
// as ACP has no way to pre-allow an MCP tool: the read-only ones in every
// mode, the others but in plan mode. Everything else is a card, whatever
// the mode: the agent's own mode decides what it asks.
//
// An allow the request offers no option for is asked instead.
func decide(c permissionCase) decision {
	if c.koecodeTool == "" {
		return decision{verdict: verdictAsk}
	}
	allowed := slices.Contains(provider.KoeCodeReadOnlyTools, c.koecodeTool) ||
		c.mode != koewire.PermissionModePlan && provider.KoeCodeToolAllowed(c.koecodeTool, c.orchestrator)
	if !allowed {
		return decision{verdict: verdictAsk}
	}
	for _, o := range c.options {
		if o.Kind == protocol.PermissionOptionKindAllowOnce {
			return decision{verdict: verdictAllow, option: o.OptionID, approval: provider.ApprovalAuto}
		}
	}
	return decision{verdict: verdictAsk}
}

// planDecide is a plan agent's answer: its rule
// (provider.PlanPolicy.AllowCall), with whether the call changes files by
// its kind (edit, delete, move) and the KoeCode tool it is. The answer is
// allow_once or reject_once; option is "" when the request offers neither
// (the request is then cancelled).
func planDecide(p provider.PlanPolicy, c permissionCase) decision {
	write := c.kind == protocol.ToolKindEdit || c.kind == protocol.ToolKindDelete || c.kind == protocol.ToolKindMove
	want, kind := verdictAllow, protocol.PermissionOptionKindAllowOnce
	if !p.AllowCall(c.koecodeTool, write, c.paths) {
		want, kind = verdictReject, protocol.PermissionOptionKindRejectOnce
	}
	for _, o := range c.options {
		if o.Kind == kind {
			return decision{verdict: want, option: o.OptionID}
		}
	}
	return decision{verdict: want}
}

// koecodeTool is the KoeCode tool a tool call names without doubt: its title
// or its name is mcp__koecode__<tool>; "" for any other (asked as any tool:
// the safe side).
func koecodeTool(names ...string) string {
	for _, n := range names {
		n = strings.TrimSpace(n)
		if t, ok := strings.CutPrefix(n, provider.KoeCodeToolPrefix); ok && t != "" && !strings.ContainsAny(t, " \t\n") {
			return n
		}
	}
	return ""
}

// koecodeCall is koecodeTool of a tool call of kind: only an MCP tool's,
// which ACP reports with kind other or none. A tool of another kind (a
// command run, a file edited) is never taken for a KoeCode tool by its
// title, which the agent chooses.
func koecodeCall(kind protocol.ToolKind, title, name string) string {
	if kind != "" && kind != protocol.ToolKindOther {
		return ""
	}
	return koecodeTool(title, name)
}
