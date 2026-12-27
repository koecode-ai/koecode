// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// Idle reports whether a session may take a prompt now: its state is idle
// (Classify), or its turn is over while its work in the background goes on
// (the agent takes prompts in the meantime), or it is blocked while its agent
// runs and rests, for a reason that is not a dialog of the agent (a failed
// turn, a message not delivered, a plan of its that needs something…): those
// blocks do not close its input. A permission, a question or a dialog of the
// agent waits for the user, and a turn works. Whatever the engine types into
// a session on its own (a delegation, a plan's notice, a first message, Koe's
// wake) waits for it.
func Idle(s koewire.Session) bool {
	c := classOf(s)
	switch {
	case c.State == koewire.SessionStateIdle, c.State == koewire.SessionStateWaitingForBackground:
		return true
	case c.Wait != WaitBlocked || s.Status != koewire.SessionStatusRunning || c.WaitingFor == nil:
		return false
	case s.Activity == koewire.SessionActivityWorking, s.Activity == koewire.SessionActivityCompacting,
		s.Activity == koewire.SessionActivityWaitingPermission:
		// A block the engine keeps outranks a turn that runs (Classify):
		// the turn still works.
		return false
	}
	return !isDialogBlock(c.WaitingFor)
}

// isDialogBlock reports whether w is a dialog of the agent, answered in its
// terminal: the only blocks that hold the session's input.
func isDialogBlock(w *koewire.SessionWait) bool {
	if w.Reason == nil {
		return false
	}
	r := *w.Reason
	return r == koewire.SessionBlockReasonStartupDialog || r == koewire.SessionBlockReasonAgentDialog
}

// InDialog reports whether session s waits for the user to answer a dialog
// of its agent in its terminal (the folder's trust, or another one): a
// block for a dialog (Classify).
func InDialog(s koewire.Session) bool {
	c := classOf(s)
	return c.Wait == WaitBlocked && c.WaitingFor != nil && isDialogBlock(c.WaitingFor)
}

// IsKoe reports whether a session is Koe, the orchestrator: by its flag or
// by its role.
func IsKoe(s koewire.Session) bool {
	return s.IsOrchestrator || s.Role != nil && *s.Role == koewire.SessionRoleOrchestrator
}

// Wait is what a session waits for the user for.
type Wait int

// The waits.
const (
	WaitNone Wait = iota
	// WaitQuestion is a question the agent asks (AskUserQuestion, an
	// agent's question, the engine's own).
	WaitQuestion
	// WaitPermission is an open request the engine can show and answer, or
	// a peer message the agent holds for the user's approval in its
	// terminal (the agent's own permission request, answered there).
	WaitPermission
	// WaitBlocked is a session that cannot go on without the user: a
	// dialog of the agent, a limit, a failure, an agent that ended, a
	// message not delivered… (SessionWait.reason says why, when it is
	// known for certain).
	WaitBlocked
)

// WaitOf is what a session waits for the user for, read from its
// classified state (Classify). detail is the question, or the
// permission's tool and message; "" for the other waits.
func WaitOf(s koewire.Session) (w Wait, detail string) {
	w = classOf(s).Wait
	pp := s.PendingPermission
	switch {
	case w == WaitQuestion && pp != nil && pp.Question != nil:
		if qs := pp.Question.Questions; len(qs) > 0 {
			detail = qs[0].Question
		}
	case w == WaitPermission && pp != nil:
		detail = strings.TrimSpace(pp.Tool + " " + pp.Message.Text)
	}
	return w, detail
}

// AttentionKind is why a session needs someone: what it waits for the user
// for, or that its turn ended and nobody read it.
type AttentionKind int

// The kinds of attention.
const (
	AttentionNone AttentionKind = iota
	AttentionPermission
	AttentionQuestion
	AttentionBlocked
	// AttentionTurnEnded: the agent ended its turn (finished or denied)
	// and waits for a reply (Session.awaiting_reply_since).
	AttentionTurnEnded
)

// Attention is the one reading of why a session needs someone (AttentionOf).
type Attention struct {
	Kind AttentionKind
	// Wait is what it waits for (Session.waiting_for), nil for
	// AttentionNone and AttentionTurnEnded.
	Wait *koewire.SessionWait
	// Since is when it began: waiting_since for a wait,
	// awaiting_reply_since for a turn that ended; zero when unknown.
	Since time.Time
}

// AttentionOf is why session s needs someone, the one reader of the
// classifier's answer for the engine's tools, alerts and Koe: a
// permission, a question or a block (Classify), or else a turn that ended
// and awaits a reply while the session neither works, nor waits for its
// work in the background (the agent goes on by itself when it ends), nor
// is stopped. A turn that left a block is a block: the block wins.
func AttentionOf(s koewire.Session) Attention {
	c := classOf(s)
	if c.State == koewire.SessionStateWaitingForUser {
		a := Attention{Kind: AttentionBlocked, Wait: c.WaitingFor, Since: unixMs(s.WaitingSince)}
		switch c.Wait {
		case WaitQuestion:
			a.Kind = AttentionQuestion
		case WaitPermission:
			a.Kind = AttentionPermission
		}
		return a
	}
	if s.AwaitingReplySince != nil && c.State != koewire.SessionStateStopped && c.State != koewire.SessionStateWorking &&
		c.State != koewire.SessionStateWaitingForBackground {
		return Attention{Kind: AttentionTurnEnded, Since: unixMs(s.AwaitingReplySince)}
	}
	return Attention{}
}

func unixMs(ms *int64) time.Time {
	if ms == nil {
		return time.Time{}
	}
	return time.UnixMilli(*ms)
}

// StateName is what a session is doing, in one word (Session.state):
// stopped, waiting_for_user (WaitOf), compacting, working, starting or
// idle.
func StateName(s koewire.Session) string {
	return string(classOf(s).State)
}

// WaitingFor is what a session waiting for the user waits for, with the
// source of that wait (Session.waiting_for); nil when it waits for nothing.
func WaitingFor(s koewire.Session) *koewire.SessionWait {
	return classOf(s).WaitingFor
}

// Block is a block of a session the classifier reads: why (Reason, ""
// when it is not known for certain), since when and until when the agent
// said it cannot be used (unix ms, 0 when not known), and where it was
// learned (Signal; when not said, the engine's for a block it keeps,
// protocol for the agent's retry). The engine keeps one per session in its
// Record (block.go); Ended says which exit rule it follows there.
type Block struct {
	Reason  koewire.SessionBlockReason `json:"reason,omitempty"`
	Since   int64                      `json:"since"`
	RetryAt int64                      `json:"retry_at,omitempty"`
	Signal  provider.WaitSignal        `json:"signal,omitempty"`
	// Ended: the agent is gone (it ended by itself, or never started), so
	// the block leaves when the session starts again, is closed or is
	// deleted (agent_exited's rule, also for the cause a failed start
	// gave). Otherwise it leaves when the agent takes a new prompt or the
	// user stops the session (a failed turn, a message not delivered, a
	// denial of the automatic mode). The classifier does not read it.
	Ended bool `json:"ended,omitempty"`
}

// Inputs is what the classifier reads of a session: its live state and
// what it waits for, each wait with where the provider learned of it.
type Inputs struct {
	// Status is the session's (projectLive).
	Status koewire.SessionStatus
	// Activity is the FSM's alone: idle, working, compacting or
	// waiting_permission, never a dialog's.
	Activity koewire.SessionActivity
	// Pending is the request shown, PendingSignal its source.
	Pending       *koewire.PendingPermission
	PendingSignal provider.WaitSignal
	// Dialog is the agent's own dialog in its terminal, DialogSignal its
	// source.
	Dialog       provider.Dialog
	DialogSignal provider.WaitSignal
	// Held: the agent holds a peer message for the user's approval in its
	// terminal (its own permission request); HeldSignal its source.
	Held       bool
	HeldSignal provider.WaitSignal
	// Elicitation: an MCP server asks the user for input in the agent's
	// terminal (a hook).
	Elicitation bool
	// Retry is the agent's own retry after a limit or a failure of its
	// service, while it lasts (live, never saved).
	Retry *Block
	// Saved is the block the engine keeps for the session until its exit
	// rule (a failed turn, the agent that ended, a message not delivered,
	// a denial of the automatic mode), across restarts.
	Saved *Block
	// Background: the agent's turn is over and it runs work in the
	// background that wakes it when it ends (Context.Background).
	Background bool
	// PlanIDs are the plans the session answers for that need something;
	// PlanSince when the oldest of their needs began (unix ms, 0: unknown),
	// the since of their block.
	PlanIDs   []string
	PlanSince int64
}

// Class is the classifier's answer: the session's state and, while it is
// waiting_for_user, what it waits for (Wait, and WaitingFor as KoeWire
// gives it).
type Class struct {
	State      koewire.SessionState
	Wait       Wait
	WaitingFor *koewire.SessionWait
}

// Classify is the one classifier of the engine: what a session is doing,
// from its live state and its waits. Precedence, first wins:
//
//  1. a dialog the agent shows at its start (the folder's trust, or any
//     dialog before the agent says it runs), whatever the status: blocked,
//     startup_dialog;
//  2. stopped: blocked by the block the engine keeps, or by its plans
//     (plan_needs_attention); else stopped;
//  3. a question;
//  4. a permission: an open request, or a peer message the agent holds;
//     the FSM's activity alone is no permission;
//  5. another dialog of the agent, or an MCP elicitation: blocked,
//     agent_dialog;
//  6. the agent's retry after a limit or a failure of its service;
//  7. the block the engine keeps, then the session's plans;
//  8. compacting, working (also a permission state with no request),
//     waiting_for_background (the turn is over and the agent's work in the
//     background goes on), starting, and idle last.
//
// A wait whose source is not said is read as protocol, a dialog's as
// terminal, a block the engine keeps or its plans' as engine. When an
// elicitation shows while the agent reports another dialog, both are the
// one dialog, from the firmer source. plan_ids rides on whatever wait wins.
func Classify(in Inputs) Class {
	wait := func(w Wait, kind koewire.SessionWaitKind, sig, fallback provider.WaitSignal) Class {
		if sig == provider.SignalNone {
			sig = fallback
		}
		sw := &koewire.SessionWait{Kind: kind, Signal: koewire.WaitSignal(sig)}
		if len(in.PlanIDs) > 0 {
			sw.PlanIDs = slices.Clone(in.PlanIDs)
		}
		return Class{State: koewire.SessionStateWaitingForUser, Wait: w, WaitingFor: sw}
	}
	blocked := func(reason koewire.SessionBlockReason, sig, fallback provider.WaitSignal) Class {
		c := wait(WaitBlocked, koewire.SessionWaitKindBlocked, sig, fallback)
		if reason != "" {
			c.WaitingFor.Reason = new(reason)
		}
		return c
	}
	kept := func(b *Block, fallback provider.WaitSignal) Class {
		c := blocked(b.Reason, b.Signal, fallback)
		if b.Since != 0 {
			c.WaitingFor.Since = new(b.Since)
		}
		if b.RetryAt != 0 {
			c.WaitingFor.RetryAt = new(b.RetryAt)
		}
		return c
	}
	plansBlock := func() Class {
		c := blocked(koewire.SessionBlockReasonPlanNeedsAttention, provider.SignalEngine, provider.SignalEngine)
		if in.PlanSince != 0 {
			c.WaitingFor.Since = new(in.PlanSince)
		}
		return c
	}
	pp := in.Pending
	dialogSig := in.DialogSignal
	if dialogSig == provider.SignalNone {
		dialogSig = provider.SignalTerminal
	}
	switch {
	case in.Dialog == provider.DialogFolderTrust,
		in.Dialog == provider.DialogOther && in.Status != koewire.SessionStatusRunning:
		return blocked(koewire.SessionBlockReasonStartupDialog, dialogSig, provider.SignalTerminal)
	case in.Status == koewire.SessionStatusStopped:
		switch {
		case in.Saved != nil:
			return kept(in.Saved, provider.SignalEngine)
		case len(in.PlanIDs) > 0:
			return plansBlock()
		}
		return Class{State: koewire.SessionStateStopped}
	case pp != nil && pp.Question != nil:
		return wait(WaitQuestion, koewire.SessionWaitKindQuestion, in.PendingSignal, provider.SignalProtocol)
	case pp != nil:
		return wait(WaitPermission, koewire.SessionWaitKindPermission, in.PendingSignal, provider.SignalProtocol)
	case in.Held:
		return wait(WaitPermission, koewire.SessionWaitKindPermission, in.HeldSignal, provider.SignalProtocol)
	case in.Dialog == provider.DialogOther:
		sig := dialogSig
		if in.Elicitation && provider.SignalHook.Firmer(sig) {
			sig = provider.SignalHook
		}
		return blocked(koewire.SessionBlockReasonAgentDialog, sig, provider.SignalTerminal)
	case in.Elicitation:
		return blocked(koewire.SessionBlockReasonAgentDialog, provider.SignalHook, provider.SignalHook)
	case in.Retry != nil:
		return kept(in.Retry, provider.SignalProtocol)
	case in.Saved != nil:
		return kept(in.Saved, provider.SignalEngine)
	case len(in.PlanIDs) > 0:
		return plansBlock()
	case in.Activity == koewire.SessionActivityCompacting:
		return Class{State: koewire.SessionStateCompacting}
	case in.Activity == koewire.SessionActivityWorking, in.Activity == koewire.SessionActivityWaitingPermission:
		// A permission state with no request the engine can show and
		// answer is no permission: the turn still runs.
		return Class{State: koewire.SessionStateWorking}
	case in.Background && in.Status == koewire.SessionStatusRunning:
		return Class{State: koewire.SessionStateWaitingForBackground}
	case in.Status == koewire.SessionStatusStarting:
		return Class{State: koewire.SessionStateStarting}
	}
	return Class{State: koewire.SessionStateIdle}
}

// Project writes into s the live fields the classifier decides: status,
// the activity (a dialog's or an elicitation's over the
// FSM's), pending_permission, holding_peer_message, state and
// waiting_for.
func (in Inputs) Project(s *koewire.Session) {
	s.Status = in.Status
	s.Activity = in.Activity
	switch {
	case in.Dialog == provider.DialogFolderTrust:
		s.Activity = koewire.SessionActivityWaitingFolderTrust
	case in.Dialog == provider.DialogOther:
		s.Activity = koewire.SessionActivityWaitingDialog
	case in.Elicitation && in.Activity != koewire.SessionActivityWaitingPermission:
		s.Activity = koewire.SessionActivityWaitingDialog
	}
	s.PendingPermission = in.Pending
	s.HoldingPeerMessage = in.Held
	c := Classify(in)
	s.State = new(c.State)
	s.WaitingFor = c.WaitingFor
}

// classOf is the class of s: its classified fields (Project), or, for a
// Session that has none (an older engine's), its fields read again by the
// classifier, every source unknown.
func classOf(s koewire.Session) Class {
	if s.State == nil {
		return Classify(inputsOf(s))
	}
	c := Class{State: *s.State, WaitingFor: s.WaitingFor}
	if c.State != koewire.SessionStateWaitingForUser {
		return c
	}
	// Any kind but a question or a permission (blocked, or one this
	// engine does not know) is a block.
	c.Wait = WaitBlocked
	if s.WaitingFor != nil {
		switch s.WaitingFor.Kind {
		case koewire.SessionWaitKindQuestion:
			c.Wait = WaitQuestion
		case koewire.SessionWaitKindPermission:
			c.Wait = WaitPermission
		}
	}
	return c
}

// inputsOf reads back the classifier's inputs from a Session without
// classified fields (an older engine's, which keeps no blocks).
func inputsOf(s koewire.Session) Inputs {
	in := Inputs{Status: s.Status, Activity: s.Activity, Pending: s.PendingPermission, Held: s.HoldingPeerMessage}
	switch s.Activity {
	case koewire.SessionActivityWaitingFolderTrust:
		in.Dialog, in.Activity = provider.DialogFolderTrust, koewire.SessionActivityIdle
	case koewire.SessionActivityWaitingDialog:
		in.Dialog, in.Activity = provider.DialogOther, koewire.SessionActivityIdle
	}
	return in
}
