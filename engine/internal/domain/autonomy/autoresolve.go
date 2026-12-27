// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import "koecode.ai/engine/internal/session"

// PlanFate is what auto-resolve needs to know about a plan: going on, or
// which of its four ends it reached.
type PlanFate int

const (
	// PlanGoing: the plan exists and has not ended.
	PlanGoing PlanFate = iota
	// PlanMerged: the plan was integrated.
	PlanMerged
	// PlanAborted: the plan was aborted.
	PlanAborted
	// PlanArchived: the plan was archived.
	PlanArchived
	// PlanGone: the plan was deleted (also what a lookup that does not find
	// it means).
	PlanGone
)

// Ended reports whether the plan reached one of its ends.
func (f PlanFate) Ended() bool { return f != PlanGoing }

// Reason is why an item tied to the plan closes, in English.
func (f PlanFate) Reason() string {
	switch f {
	case PlanMerged:
		return "the plan was integrated"
	case PlanAborted:
		return "the plan was aborted"
	case PlanArchived:
		return "the plan was archived"
	case PlanGone:
		return "the plan was deleted"
	}
	return ""
}

// ResolveFacts are the lookups auto-resolve judges with. Session gives a
// session's open requests and its block; its ok is false for a session
// that no longer exists. Plan's ok is false for a deleted plan.
type ResolveFacts struct {
	Session func(id string) (session.OpenRequests, bool)
	Plan    func(id string) (PlanFate, bool)
}

// AutoResolver decides which open items lost their cause
// (DecisionService.autoResolve): the session's request or block they are
// tied to is no longer open, their session was deleted,
// or their plan ended. An item is bound to the request's id or the block's
// key when posted (DecisionCause.RequestID, Block), and closes when
// that id or key is no longer open: it keeps no memory of its own, so a
// restart changes nothing.
type AutoResolver struct{}

// Resolution is an item to close and why, in English (the item's
// closed_reason).
type Resolution struct {
	ID     string
	Reason string
}

// Binding binds an open item saved without a request (by an older engine,
// or imported) to the request it waits for.
type Binding struct {
	ID      string
	Request string
}

// BindRequest is the request an item with cause waits for when it is
// posted: the id of the session's oldest open request of its kind, or ""
// when none is open (or the session does not exist).
func BindRequest(cause DecisionCause, facts ResolveFacts) string {
	if facts.Session == nil || !cause.waitsForRequest() {
		return ""
	}
	open, ok := facts.Session(cause.SessionID)
	if !ok {
		return ""
	}
	if ids := openOfKind(open, cause.Request); len(ids) > 0 {
		return ids[0]
	}
	return ""
}

// BindCause is cause bound to what it waits for as it is posted: an item
// about a session's request, to the session's oldest open request of its
// kind ("" when none is open); an item about a session and none of its
// requests, to the session's block when it is blocked. A block
// given already is kept.
func BindCause(cause DecisionCause, facts ResolveFacts) DecisionCause {
	if cause.waitsForRequest() {
		cause.RequestID = new(BindRequest(cause, facts))
	} else if cause.SessionID != "" && cause.Block == "" && facts.Session != nil {
		if open, ok := facts.Session(cause.SessionID); ok {
			cause.Block = open.Block
		}
	}
	return cause
}

// Check returns the items of open to resolve, and the items without a
// binding to bind (their first check).
func (AutoResolver) Check(open []Decision, facts ResolveFacts) ([]Resolution, []Binding) {
	var out []Resolution
	var binds []Binding
	for _, it := range open {
		if !it.IsOpen() || it.Cause.IsZero() {
			continue
		}
		reason, bind := resolution(it.Cause, facts)
		switch {
		case reason != "":
			out = append(out, Resolution{ID: it.ID, Reason: reason})
		case bind != "":
			binds = append(binds, Binding{ID: it.ID, Request: bind})
		}
	}
	return out, binds
}

// resolution is why an item with cause c closes now ("" if it stays open),
// or the request to bind it to.
func resolution(c DecisionCause, facts ResolveFacts) (reason, bind string) {
	if c.PlanID != "" {
		fate := PlanGone
		if facts.Plan != nil {
			if f, ok := facts.Plan(c.PlanID); ok {
				fate = f
			}
		}
		if fate.Ended() {
			return fate.Reason(), ""
		}
	}
	if c.SessionID == "" {
		return "", ""
	}
	var open session.OpenRequests
	ok := false
	if facts.Session != nil {
		open, ok = facts.Session(c.SessionID)
	}
	if !ok {
		return "the session no longer exists", ""
	}
	if c.Block != "" && open.Block != c.Block {
		return "the session is no longer blocked", ""
	}
	if !c.waitsForRequest() {
		return "", ""
	}
	if !open.Running {
		return "the session stopped", ""
	}
	switch {
	case c.RequestID == nil:
		// Saved without a binding: bound now to the oldest open request
		// of its kind, or answered when none is open.
		if ids := openOfKind(open, c.Request); len(ids) > 0 {
			return "", ids[0]
		}
	case *c.RequestID != "" && open.Has(*c.RequestID):
		return "", ""
	}
	if c.Request == RequestPermission {
		return "the permission was answered", ""
	}
	return "the question was answered", ""
}

// openOfKind are the session's open request ids of kind, oldest first.
func openOfKind(open session.OpenRequests, kind RequestKind) []string {
	if kind == RequestPermission {
		return open.Permissions
	}
	return open.Questions
}
