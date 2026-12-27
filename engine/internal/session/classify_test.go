// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"reflect"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// blockedWait is the waiting_for of a block: reason "" for none.
func blockedWait(reason koewire.SessionBlockReason, sig koewire.WaitSignal) *koewire.SessionWait {
	w := &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: sig}
	if reason != "" {
		w.Reason = new(reason)
	}
	return w
}

func TestClassifyReasonsPrecedenceAndSignals(t *testing.T) {
	const (
		running  = koewire.SessionStatusRunning
		starting = koewire.SessionStatusStarting
		stopped  = koewire.SessionStatusStopped
	)
	perm := &koewire.PendingPermission{Tool: "Bash"}
	question := &koewire.PendingPermission{Question: &koewire.Question{}}
	limit := &session.Block{Reason: koewire.SessionBlockReasonUsageLimit, Since: 10, RetryAt: 99, Signal: provider.SignalProtocol}
	exited := &session.Block{Reason: koewire.SessionBlockReasonAgentExited, Since: 20}
	plans := []string{"plan-a", "plan-b"}
	with := func(w *koewire.SessionWait, edit func(*koewire.SessionWait)) *koewire.SessionWait { edit(w); return w }
	waiting := koewire.SessionStateWaitingForUser

	for _, c := range []struct {
		name  string
		in    session.Inputs
		state koewire.SessionState
		wait  session.Wait
		want  *koewire.SessionWait
	}{
		// Each wait and each reason.
		{"permission", session.Inputs{Status: running, Activity: koewire.SessionActivityWaitingPermission, Pending: perm, PendingSignal: provider.SignalHook},
			waiting, session.WaitPermission, &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission, Signal: koewire.WaitSignalHook}},
		{"question", session.Inputs{Status: running, Pending: question},
			waiting, session.WaitQuestion, &koewire.SessionWait{Kind: koewire.SessionWaitKindQuestion, Signal: koewire.WaitSignalProtocol}},
		{"held peer message is a permission", session.Inputs{Status: running, Held: true, HeldSignal: provider.SignalProtocol},
			waiting, session.WaitPermission, &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission, Signal: koewire.WaitSignalProtocol}},
		{"startup dialog: folder trust before the start", session.Inputs{Status: starting, Dialog: provider.DialogFolderTrust},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonStartupDialog, koewire.WaitSignalTerminal)},
		{"startup dialog: folder trust stopped", session.Inputs{Status: stopped, Dialog: provider.DialogFolderTrust, DialogSignal: provider.SignalProtocol},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonStartupDialog, koewire.WaitSignalProtocol)},
		{"startup dialog: another dialog before the agent runs", session.Inputs{Status: starting, Dialog: provider.DialogOther},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonStartupDialog, koewire.WaitSignalTerminal)},
		{"agent dialog", session.Inputs{Status: running, Dialog: provider.DialogOther, DialogSignal: provider.SignalTerminal},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonAgentDialog, koewire.WaitSignalTerminal)},
		{"agent dialog: elicitation", session.Inputs{Status: running, Elicitation: true},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonAgentDialog, koewire.WaitSignalHook)},
		{"agent dialog: elicitation over a dialog read from the screen", session.Inputs{Status: running, Dialog: provider.DialogOther, Elicitation: true},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonAgentDialog, koewire.WaitSignalHook)},
		{"usage limit, retrying", session.Inputs{Status: running, Activity: koewire.SessionActivityWorking, Retry: limit},
			waiting, session.WaitBlocked, with(blockedWait(koewire.SessionBlockReasonUsageLimit, koewire.WaitSignalProtocol), func(w *koewire.SessionWait) {
				w.Since, w.RetryAt = new(int64(10)), new(int64(99))
			})},
		{"service, retrying, source unsaid", session.Inputs{Status: running, Activity: koewire.SessionActivityWorking, Retry: &session.Block{Reason: koewire.SessionBlockReasonService}},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonService, koewire.WaitSignalProtocol)},
		{"credentials, failed turn", session.Inputs{Status: running, Saved: &session.Block{Reason: koewire.SessionBlockReasonCredentials, Signal: provider.SignalHook}},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonCredentials, koewire.WaitSignalHook)},
		{"failed turn without a reason", session.Inputs{Status: running, Saved: &session.Block{Since: 7}},
			waiting, session.WaitBlocked, with(blockedWait("", koewire.WaitSignalEngine), func(w *koewire.SessionWait) { w.Since = new(int64(7)) })},
		{"message not delivered", session.Inputs{Status: running, Saved: &session.Block{Reason: koewire.SessionBlockReasonMessageNotDelivered}},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonMessageNotDelivered, koewire.WaitSignalEngine)},
		{"auto mode denied", session.Inputs{Status: running, Saved: &session.Block{Reason: koewire.SessionBlockReasonAutoModeDenied, Signal: provider.SignalHook}},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonAutoModeDenied, koewire.WaitSignalHook)},
		{"agent exited, stopped", session.Inputs{Status: stopped, Saved: exited},
			waiting, session.WaitBlocked, with(blockedWait(koewire.SessionBlockReasonAgentExited, koewire.WaitSignalEngine), func(w *koewire.SessionWait) { w.Since = new(int64(20)) })},
		{"plan needs attention", session.Inputs{Status: running, PlanIDs: plans},
			waiting, session.WaitBlocked, with(blockedWait(koewire.SessionBlockReasonPlanNeedsAttention, koewire.WaitSignalEngine), func(w *koewire.SessionWait) { w.PlanIDs = plans })},
		{"plan needs attention, stopped", session.Inputs{Status: stopped, PlanIDs: plans},
			waiting, session.WaitBlocked, with(blockedWait(koewire.SessionBlockReasonPlanNeedsAttention, koewire.WaitSignalEngine), func(w *koewire.SessionWait) { w.PlanIDs = plans })},

		// Precedence.
		{"startup dialog over a question", session.Inputs{Status: running, Dialog: provider.DialogFolderTrust, Pending: question, PlanIDs: plans},
			waiting, session.WaitBlocked, with(blockedWait(koewire.SessionBlockReasonStartupDialog, koewire.WaitSignalTerminal), func(w *koewire.SessionWait) { w.PlanIDs = plans })},
		{"stopped over its stale waits", session.Inputs{Status: stopped, Pending: perm, Held: true, Dialog: provider.DialogNone},
			koewire.SessionStateStopped, session.WaitNone, nil},
		{"agent exited over plans, which ride on it", session.Inputs{Status: stopped, Saved: exited, PlanIDs: plans},
			waiting, session.WaitBlocked, with(blockedWait(koewire.SessionBlockReasonAgentExited, koewire.WaitSignalEngine), func(w *koewire.SessionWait) {
				w.Since, w.PlanIDs = new(int64(20)), plans
			})},
		{"question over an agent dialog and a block", session.Inputs{Status: running, Pending: question, Dialog: provider.DialogOther, Saved: exited},
			waiting, session.WaitQuestion, &koewire.SessionWait{Kind: koewire.SessionWaitKindQuestion, Signal: koewire.WaitSignalProtocol}},
		{"plans ride on a question", session.Inputs{Status: running, Pending: question, PlanIDs: plans},
			waiting, session.WaitQuestion, &koewire.SessionWait{Kind: koewire.SessionWaitKindQuestion, Signal: koewire.WaitSignalProtocol, PlanIDs: plans}},
		{"permission over an agent dialog", session.Inputs{Status: running, Pending: perm, Elicitation: true},
			waiting, session.WaitPermission, &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission, Signal: koewire.WaitSignalProtocol}},
		{"held message over an agent dialog", session.Inputs{Status: running, Held: true, HeldSignal: provider.SignalTerminal, Dialog: provider.DialogOther},
			waiting, session.WaitPermission, &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission, Signal: koewire.WaitSignalTerminal}},
		{"agent dialog over a retry", session.Inputs{Status: running, Dialog: provider.DialogOther, Retry: limit},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonAgentDialog, koewire.WaitSignalTerminal)},
		{"retry over the kept block", session.Inputs{Status: running, Retry: &session.Block{Reason: koewire.SessionBlockReasonService}, Saved: &session.Block{Reason: koewire.SessionBlockReasonMessageNotDelivered}},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonService, koewire.WaitSignalProtocol)},
		{"kept block over plans", session.Inputs{Status: running, Saved: &session.Block{Reason: koewire.SessionBlockReasonMessageNotDelivered}, PlanIDs: plans},
			waiting, session.WaitBlocked, with(blockedWait(koewire.SessionBlockReasonMessageNotDelivered, koewire.WaitSignalEngine), func(w *koewire.SessionWait) { w.PlanIDs = plans })},
		{"kept block over a turn that works", session.Inputs{Status: running, Activity: koewire.SessionActivityWorking, Saved: &session.Block{Reason: koewire.SessionBlockReasonAutoModeDenied}},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonAutoModeDenied, koewire.WaitSignalEngine)},
		{"kept block over a start", session.Inputs{Status: starting, Saved: &session.Block{Reason: koewire.SessionBlockReasonUsageLimit}},
			waiting, session.WaitBlocked, blockedWait(koewire.SessionBlockReasonUsageLimit, koewire.WaitSignalEngine)},

		// The rest, and no permission by the activity alone.
		{"permission activity without a request works", session.Inputs{Status: running, Activity: koewire.SessionActivityWaitingPermission},
			koewire.SessionStateWorking, session.WaitNone, nil},
		{"compacting", session.Inputs{Status: running, Activity: koewire.SessionActivityCompacting}, koewire.SessionStateCompacting, session.WaitNone, nil},
		{"working", session.Inputs{Status: running, Activity: koewire.SessionActivityWorking}, koewire.SessionStateWorking, session.WaitNone, nil},
		{"starting", session.Inputs{Status: starting}, koewire.SessionStateStarting, session.WaitNone, nil},
		{"stopped", session.Inputs{Status: stopped}, koewire.SessionStateStopped, session.WaitNone, nil},
		{"idle", session.Inputs{Status: running}, koewire.SessionStateIdle, session.WaitNone, nil},
	} {
		got := session.Classify(c.in)
		if got.State != c.state || got.Wait != c.wait || !reflect.DeepEqual(got.WaitingFor, c.want) {
			t.Errorf("%s: Classify = %+v %+v, want %s %v %+v", c.name, got, got.WaitingFor, c.state, c.wait, c.want)
		}
		// What a reader gets back from the projected Session.
		var s koewire.Session
		c.in.Project(&s)
		if w, _ := session.WaitOf(s); w != c.wait || !reflect.DeepEqual(session.WaitingFor(s), c.want) {
			t.Errorf("%s: WaitOf = %v, WaitingFor = %+v", c.name, w, session.WaitingFor(s))
		}
	}
}

func projected(in session.Inputs, edit func(*koewire.Session)) koewire.Session {
	var s koewire.Session
	in.Project(&s)
	if edit != nil {
		edit(&s)
	}
	return s
}

func TestAttentionOf(t *testing.T) {
	since, replied := int64(1_000), int64(2_000)
	awaiting := func(s *koewire.Session) { s.AwaitingReplySince = &replied }
	waitingSince := func(s *koewire.Session) { s.WaitingSince = &since }
	failed := session.Inputs{Status: koewire.SessionStatusRunning, Saved: &session.Block{Reason: koewire.SessionBlockReasonUsageLimit}}
	for _, c := range []struct {
		name  string
		s     koewire.Session
		kind  session.AttentionKind
		since int64
	}{
		{"nothing", projected(session.Inputs{Status: koewire.SessionStatusRunning}, nil), session.AttentionNone, 0},
		{"permission", projected(session.Inputs{Status: koewire.SessionStatusRunning, Pending: &koewire.PendingPermission{Tool: "Bash"}}, waitingSince), session.AttentionPermission, since},
		{"question", projected(session.Inputs{Status: koewire.SessionStatusRunning, Pending: &koewire.PendingPermission{Question: &koewire.Question{}}}, waitingSince), session.AttentionQuestion, since},
		{"blocked", projected(failed, waitingSince), session.AttentionBlocked, since},
		{"turn ended", projected(session.Inputs{Status: koewire.SessionStatusRunning}, awaiting), session.AttentionTurnEnded, replied},
		{"a block wins over the turn that left it", projected(failed, func(s *koewire.Session) { awaiting(s); waitingSince(s) }), session.AttentionBlocked, since},
		{"a reply while the next turn works", projected(session.Inputs{Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityWorking}, awaiting), session.AttentionNone, 0},
		{"a reply of a stopped session", projected(session.Inputs{Status: koewire.SessionStatusStopped}, awaiting), session.AttentionNone, 0},
		{"agent exited", projected(session.Inputs{Status: koewire.SessionStatusStopped, Saved: &session.Block{Reason: koewire.SessionBlockReasonAgentExited}}, awaiting), session.AttentionBlocked, 0},
	} {
		a := session.AttentionOf(c.s)
		var wantSince time.Time
		if c.since != 0 {
			wantSince = time.UnixMilli(c.since)
		}
		if a.Kind != c.kind || !a.Since.Equal(wantSince) {
			t.Errorf("%s: AttentionOf = %+v, want kind %v since %v", c.name, a, c.kind, wantSince)
		}
		if (a.Wait != nil) != (c.kind != session.AttentionNone && c.kind != session.AttentionTurnEnded) {
			t.Errorf("%s: Wait = %+v", c.name, a.Wait)
		}
	}
}

func TestIdleWithBlocks(t *testing.T) {
	running := koewire.SessionStatusRunning
	block := func(r koewire.SessionBlockReason) *session.Block { return &session.Block{Reason: r} }
	for _, c := range []struct {
		name string
		in   session.Inputs
		want bool
	}{
		{"usage limit at rest", session.Inputs{Status: running, Saved: block(koewire.SessionBlockReasonUsageLimit)}, true},
		{"failure without a reason at rest", session.Inputs{Status: running, Saved: &session.Block{}}, true},
		{"message not delivered at rest", session.Inputs{Status: running, Saved: block(koewire.SessionBlockReasonMessageNotDelivered)}, true},
		{"plans at rest", session.Inputs{Status: running, PlanIDs: []string{"p"}}, true},
		{"plans while a turn works", session.Inputs{Status: running, Activity: koewire.SessionActivityWorking, PlanIDs: []string{"p"}}, false},
		{"a retry while the turn works", session.Inputs{Status: running, Activity: koewire.SessionActivityWorking, Retry: block(koewire.SessionBlockReasonService)}, false},
		{"agent dialog", session.Inputs{Status: running, Dialog: provider.DialogOther}, false},
		{"elicitation", session.Inputs{Status: running, Elicitation: true}, false},
		{"startup dialog", session.Inputs{Status: running, Dialog: provider.DialogFolderTrust}, false},
		{"agent exited, stopped", session.Inputs{Status: koewire.SessionStatusStopped, Saved: block(koewire.SessionBlockReasonAgentExited)}, false},
		{"kept block while starting", session.Inputs{Status: koewire.SessionStatusStarting, Saved: block(koewire.SessionBlockReasonUsageLimit)}, false},
	} {
		if got := session.Idle(projected(c.in, nil)); got != c.want {
			t.Errorf("%s: Idle = %v", c.name, got)
		}
	}
}
