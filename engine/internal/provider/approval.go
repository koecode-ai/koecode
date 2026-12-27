// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"slices"

	"koecode.ai/engine/internal/wire/koewire"
)

// PermissionModeAuto is the Auto permission mode: an agent's own
// automatic mode (Claude Code's auto, Codex's Auto with «Approve for me»,
// an ACP agent's auto), offered only by the agents that have one.
const PermissionModeAuto = koewire.PermissionModeAutoMode

// Approval is how the engine approved a request on its own, without a
// card: KoeWire's ChatTool.approval.
type Approval = koewire.ToolApproval

const (
	// ApprovalAuto: a KoeCode tool that never asks
	// (KoeCodeToolAllowed).
	ApprovalAuto = koewire.ToolApprovalAuto
	// ApprovalAlways: by an «always» the person answered earlier in the
	// session.
	ApprovalAlways = koewire.ToolApprovalAlways
)

// IsAuto tells whether mode is Auto (autoMode). No mode is the agent's
// default, never Auto.
func IsAuto(mode koewire.PermissionMode) bool {
	return mode == PermissionModeAuto
}

// NewSessionMode is the mode a new session of an agent that applies modes
// takes when the user saved no default for it: its Auto when it has one,
// else bypassPermissions (nothing asked), else default. Koe keeps its own.
func NewSessionMode(modes []koewire.PermissionMode) koewire.PermissionMode {
	switch {
	case slices.Contains(modes, PermissionModeAuto):
		return PermissionModeAuto
	case slices.Contains(modes, koewire.PermissionModeBypassPermissions):
		return koewire.PermissionModeBypassPermissions
	}
	return koewire.PermissionModeDefault
}

// AutoKind is how an agent's Auto mode decides what runs without asking:
// KoeWire's CatalogAgent.auto_kind.
type AutoKind = koewire.AgentAutoKind

const (
	// AutoClassifier: a model judges each action the rules do not settle.
	AutoClassifier = koewire.AgentAutoKindClassifier
	// AutoSandbox: actions run in a sandbox without asking; leaving it is
	// judged or asked.
	AutoSandbox = koewire.AgentAutoKindSandbox
	// AutoRules: the agent's own fixed allow and ask rules.
	AutoRules = koewire.AgentAutoKindRules
)
