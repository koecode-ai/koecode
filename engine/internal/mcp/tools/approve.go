// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
)

// Approvals tells whether a session's call of a KoeCode tool may run,
// asking the user first when the tool always asks (session.Manager).
type Approvals interface {
	ApproveCall(ctx context.Context, sessionID, tool string, args map[string]any) (bool, error)
}

// approve is the one place where the tools the caller's role is always
// asked about (provider.AlwaysAskedTools) wait for the user's yes, whatever
// the agent did before calling. It returns why the call does not run, ""
// when it does. A plan agent has no session and none of these tools.
func (t *Tools) approve(c Call, tool string, args Args) string {
	if c.Session == "" || !provider.IsAlwaysAsked(provider.KoeCodeToolPrefix+tool, c.Role == catalog.RoleOrchestrator) {
		return ""
	}
	if t.deps.Approvals == nil {
		return tool + " failed: " + session.ErrAskUnavailable.Error()
	}
	ok, err := t.deps.Approvals.ApproveCall(c.Ctx, c.Session, tool, args)
	switch {
	case err != nil:
		return tool + " failed: " + errorText(err)
	case !ok:
		return tool + " did not run: the user did not allow it (they refused it or cancelled the turn). Do not try again unless they ask for it."
	}
	return ""
}
