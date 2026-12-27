// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"slices"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

var _ provider.ModeSwitcher = (*session)(nil)

// SwitchModes implements provider.ModeSwitcher: every mode Codex offers,
// for the thread's next turns (turn/start overrides); none for a plan
// agent, whose policy is its rule's.
func (s *session) SwitchModes() []koewire.PermissionMode {
	if s.Cfg.PlanAgent != nil {
		return nil
	}
	return PermissionModes()
}

// SetPermissionMode implements provider.ModeSwitcher: the next turn/start
// carries mode's policy (approvalPolicy, approvalsReviewer and
// sandboxPolicy), which Codex keeps for the thread's later turns, and the
// approvals follow mode from now on. The thread is the same.
func (s *session) SetPermissionMode(_ context.Context, mode koewire.PermissionMode) error {
	if !slices.Contains(s.SwitchModes(), mode) {
		return provider.ErrModeUnavailable
	}
	approval, sandbox := Policy(mode)
	reviewer := protocol.ApprovalsReviewerUser
	if r := Reviewer(mode); r != nil {
		reviewer = *r
	}
	s.SetMode(mode)
	s.mu.Lock()
	s.policy = threadPolicy{approval: protocol.NewAskForApproval(approval), reviewer: reviewer, sandbox: sandboxPolicy(sandbox)}
	s.mu.Unlock()
	return nil
}

// cfgNow is the session's config with the mode in force.
func (s *session) cfgNow() provider.SessionConfig {
	cfg := s.Cfg
	cfg.PermissionMode = s.PermissionMode()
	return cfg
}

// threadPolicy is the policy the session's thread runs with: the one
// Codex reported when the thread started or resumed (what the user's
// config.toml adds included), or that of the mode set while open.
type threadPolicy struct {
	approval protocol.AskForApproval
	reviewer protocol.ApprovalsReviewer
	sandbox  protocol.SandboxPolicy
}

// turnPolicy fills the overrides of turn/start: the session's effort and
// the thread's whole policy, on every turn, so that the agent terminal
// (whose /permissions changes the thread's) cannot leave the thread on
// another policy than the one KoeCode shows past the engine's next turn; a
// plan agent's is always its rule's (PlanAgentPolicy).
func (s *session) turnPolicy(p *protocol.TurnStartParams) {
	if s.Cfg.Effort != "" {
		effort := protocol.ReasoningEffort(s.Cfg.Effort)
		p.Effort = &effort
	}
	s.mu.Lock()
	pol := s.policy
	s.mu.Unlock()
	p.ApprovalPolicy = pol.approval
	if pol.reviewer != "" {
		r := pol.reviewer
		p.ApprovalsReviewer = &r
	}
	p.SandboxPolicy = pol.sandbox
	if s.Cfg.PlanAgent != nil {
		approval, sandbox, _ := PlanAgentPolicy()
		p.ApprovalPolicy = protocol.NewAskForApproval(approval)
		p.SandboxPolicy = sandboxPolicy(sandbox)
	}
}

// sandboxPolicy is the turn's sandbox policy of a thread's sandbox mode.
func sandboxPolicy(m protocol.SandboxMode) protocol.SandboxPolicy {
	switch m {
	case protocol.SandboxModeReadOnly:
		return protocol.ReadOnlySandboxPolicy{}.SandboxPolicy()
	case protocol.SandboxModeDangerFullAccess:
		return protocol.DangerFullAccessSandboxPolicy{}.SandboxPolicy()
	}
	return protocol.WorkspaceWriteSandboxPolicy{}.SandboxPolicy()
}
