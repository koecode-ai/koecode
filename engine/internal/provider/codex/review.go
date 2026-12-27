// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"strconv"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
)

// The blocks of Codex's reviewer (approvalsReviewer auto_review, the
// engine's autoMode): an escalation it rejects reaches the session as no
// request, so the engine takes the rejection from the app-server's
// structured fields only, never from the text the model gets:
//   - item/autoApprovalReview/completed with review.status "denied": its
//     targetItemId is the tool item, its review.rationale the reason
//     (reviewCompleted);
//   - a commandExecution or fileChange item that ends "declined" with no
//     approval of it that reached the engine (toolCompleted, reached).
//
// Both signals of one call give one denial, whatever their order: the
// first finishes the item denied, a later reason updates it. The
// notification is [UNSTABLE] in Codex's schema: a field missing or of
// another shape gives a denial with no reason, or nothing, never an error.

// actionNetwork is the tool a digest line names for a network review,
// which has no tool item.
const actionNetwork = "network access"

// reviewDone is what the engine reads of item/autoApprovalReview/completed
// (protocol.ItemGuardianApprovalReviewCompletedNotification), loosely: the
// rationale and the action are decoded on their own, so one of another
// shape costs the reason (or the action's name), not the denial.
type reviewDone struct {
	ThreadID     string  `json:"threadId"`
	ReviewID     string  `json:"reviewId"`
	TargetItemID *string `json:"targetItemId"`
	Review       struct {
		Status    protocol.GuardianApprovalReviewStatus `json:"status"`
		Rationale json.RawMessage                       `json:"rationale"`
	} `json:"review"`
	Action json.RawMessage `json:"action"`
}

// rationale is the reviewer's reason, "" when it gave none (or not as
// text).
func (r reviewDone) rationale() string {
	var s string
	_ = json.Unmarshal(r.Review.Rationale, &s)
	return s
}

// reached records that an approval of tool item id reached the engine (a
// card, or the engine's own answer): its "declined" end is an answer, not
// a block.
func (m *mapper) reached(id string) {
	if id == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked.Set(id, true)
}

// declined tells whether a completed tool item ended "declined" with no
// approval of it that reached the engine: the reviewer refused it.
func (m *mapper) declined(id string, item protocol.ThreadItem) bool {
	if m.asked.Has(id) {
		return false
	}
	switch item.Type {
	case protocol.ThreadItemTypeCommandExecution:
		c, ok := item.AsCommandExecutionThreadItem()
		return ok && c.Status == protocol.CommandExecutionStatusDeclined
	case protocol.ThreadItemTypeFileChange:
		f, ok := item.AsFileChangeThreadItem()
		return ok && f.Status == protocol.PatchApplyStatusDeclined
	}
	return false
}

// reviewCompleted is the reviewer's decision on an action of the session's
// thread or of a subagent's: a denial is EvPermissionDenied of its target
// item, with the rationale; any other status is nothing.
func (m *mapper) reviewCompleted(params json.RawMessage) []mapped {
	var n reviewDone
	if json.Unmarshal(params, &n) != nil || n.Review.Status != protocol.GuardianApprovalReviewStatusDenied {
		return nil
	}
	sub, ok := m.owner(n.ThreadID)
	if !ok {
		return nil
	}
	reason := n.rationale()
	var action protocol.GuardianApprovalReviewAction
	_ = json.Unmarshal(n.Action, &action)
	if n.TargetItemID == nil || *n.TargetItemID == "" {
		return m.reviewWithoutItem(n, sub, reason, action)
	}
	id := *n.TargetItemID
	if prev, ok := m.calls.Get(id); ok {
		// The item is over: a decline already shown gets the reason, any
		// other end becomes the denial.
		if prev.Kind == provider.EvPermissionDenied && (reason == "" || reason == prev.Reason) {
			return nil
		}
		ev := denial(prev, reason)
		m.calls.Set(id, ev)
		return []mapped{{Event: ev}}
	}
	var out []mapped
	ev := provider.Event{Kind: provider.EvPermissionDenied, ToolUseID: id, SubagentID: sub}
	if tc := m.turn.FinishTool(id); tc != nil {
		ev.Tool, ev.Input, ev.Approval = tc.Name, tc.Input, tc.Approval
	} else {
		// Not started: the action names the call. Its item's later events
		// are late (Finished).
		ev.Tool, ev.Input = m.actionCall(action)
		// Its tool's name is its item's type (ToolCommand…): its kind.
		ev.ToolKind = toolKind(ev.Tool)
		out = append(out, mapped{Event: provider.Event{Kind: provider.EvToolStarted, Tool: ev.Tool, ToolUseID: id, Input: ev.Input, SubagentID: sub, ToolKind: ev.ToolKind}})
	}
	ev.Reason = reason
	m.calls.Set(id, ev)
	return append(out, mapped{Event: ev})
}

// reviewWithoutItem is a denial of an action with no tool item (a network
// review, as Codex documents): logged, and reported as a block of no call
// (EvPermissionDenied with ToolCallID and no ToolUseID), named by the
// action (for network access, its host and port).
func (m *mapper) reviewWithoutItem(n reviewDone, sub, reason string, action protocol.GuardianApprovalReviewAction) []mapped {
	tool, input := m.actionCall(action)
	if net, ok := action.AsNetworkAccessGuardianApprovalReviewAction(); ok {
		tool = actionNetwork
		input, _ = json.Marshal(map[string]string{"url": net.Host + ":" + strconv.FormatInt(net.Port, 10)})
	}
	call := "review/" + n.ReviewID
	if n.ReviewID == "" {
		call = "review/" + strconv.Itoa(m.calls.Len())
	}
	if m.log != nil {
		m.log.Info("codex: reviewer denied an action with no item", "review", n.ReviewID, "action", action.Type, "input", string(input))
	}
	return []mapped{{Event: provider.Event{Kind: provider.EvPermissionDenied, ToolCallID: call, Tool: tool, Input: input, Reason: reason, SubagentID: sub}}}
}

// denial is prev, a finished call's last event, as its denial with
// reason (kept when reason is "").
func denial(prev provider.Event, reason string) provider.Event {
	ev := provider.Event{Kind: provider.EvPermissionDenied, Tool: prev.Tool, ToolUseID: prev.ToolUseID, Input: prev.Input, SubagentID: prev.SubagentID, Approval: prev.Approval, Reason: prev.Reason}
	if reason != "" {
		ev.Reason = reason
	}
	return ev
}

// actionCall is the tool and input of a reviewed action whose item the
// session has not seen, in the shape toolOf gives its item.
func (m *mapper) actionCall(a protocol.GuardianApprovalReviewAction) (string, json.RawMessage) {
	if c, ok := a.AsCommandGuardianApprovalReviewAction(); ok {
		input, _ := json.Marshal(map[string]string{"command": c.Command, "cwd": string(c.Cwd)})
		return ToolCommand, input
	}
	if p, ok := a.AsApplyPatchGuardianApprovalReviewAction(); ok {
		type change struct {
			Path string `json:"path"`
		}
		changes := make([]change, 0, len(p.Files))
		for _, f := range p.Files {
			changes = append(changes, change{Path: m.rel(string(f))})
		}
		input, _ := json.Marshal(map[string]any{"changes": changes})
		return ToolFileChange, input
	}
	if c, ok := a.AsMcpToolCallGuardianApprovalReviewAction(); ok {
		return mcpTool(c.Server, c.ToolName), json.RawMessage("null")
	}
	if len(a.Raw) > 0 {
		return a.Type, a.Raw
	}
	return "", json.RawMessage("null")
}
