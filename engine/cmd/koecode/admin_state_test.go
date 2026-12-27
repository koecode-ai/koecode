// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// TestSessionStateText: the words come from the engine's classifier
// (state and waiting_for), not from activity; an older engine's session,
// without state, by its activity read again by the classifier.
func TestSessionStateText(t *testing.T) {
	st := func(v koewire.SessionState) *koewire.SessionState { return &v }
	tool := "Bash"
	running := koewire.SessionStatusRunning
	cases := []struct {
		name string
		s    koewire.Session
		want string
	}{
		{"idle state over a working activity", koewire.Session{Status: running, Activity: koewire.SessionActivityWorking, State: st(koewire.SessionStateIdle)}, "ready"},
		{"working with its tool", koewire.Session{Status: running, State: st(koewire.SessionStateWorking), CurrentTool: &tool}, "working (Bash)"},
		{"compacting", koewire.Session{Status: running, State: st(koewire.SessionStateCompacting)}, "compacting"},
		{"question", koewire.Session{Status: running, Activity: koewire.SessionActivityWorking, State: st(koewire.SessionStateWaitingForUser), WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindQuestion, Signal: koewire.WaitSignalHook}}, "waiting for an answer"},
		{"permission", koewire.Session{Status: running, State: st(koewire.SessionStateWaitingForUser), WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission, Signal: koewire.WaitSignalHook}}, "waiting for permission"},
		{"dialog over an idle activity", koewire.Session{Status: running, Activity: koewire.SessionActivityIdle, State: st(koewire.SessionStateWaitingForUser), WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalTerminal, Reason: new(koewire.SessionBlockReasonAgentDialog)}}, "waiting for a dialog"},
		{"held message", koewire.Session{Status: running, State: st(koewire.SessionStateWaitingForUser), WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission, Signal: koewire.WaitSignalProtocol}}, "waiting for permission"},
		{"usage limit", koewire.Session{Status: running, State: st(koewire.SessionStateWaitingForUser), WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalProtocol, Reason: new(koewire.SessionBlockReasonUsageLimit)}}, "blocked (usage limit)"},
		{"startup dialog", koewire.Session{Status: running, State: st(koewire.SessionStateWaitingForUser), WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalTerminal, Reason: new(koewire.SessionBlockReasonStartupDialog)}}, "waiting for a dialog"},
		{"agent exited", koewire.Session{Status: koewire.SessionStatusStopped, State: st(koewire.SessionStateWaitingForUser), WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalEngine, Reason: new(koewire.SessionBlockReasonAgentExited)}}, "blocked (agent exited)"},
		{"blocked with no reason", koewire.Session{Status: running, State: st(koewire.SessionStateWaitingForUser), WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalEngine}}, "blocked"},
		{"stopped", koewire.Session{Status: koewire.SessionStatusStopped, State: st(koewire.SessionStateStopped)}, "stopped"},
		{"older engine: a permission", koewire.Session{Status: running, Activity: koewire.SessionActivityWaitingPermission, PendingPermission: &koewire.PendingPermission{Tool: "Bash"}}, "waiting for permission"},
		{"older engine: a permission state with no request", koewire.Session{Status: running, Activity: koewire.SessionActivityWaitingPermission}, "working"},
		{"older engine: folder trust", koewire.Session{Status: koewire.SessionStatusStarting, Activity: koewire.SessionActivityWaitingFolderTrust}, "waiting for a dialog"},
		{"older engine: idle", koewire.Session{Status: running, Activity: koewire.SessionActivityIdle}, "ready"},
	}
	for _, c := range cases {
		if got := sessionStateText(c.s); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestAttachBusy: attach's «working»/«done» read the engine's state; a
// dialog over an idle activity is busy, idle over a working activity is not.
func TestAttachBusy(t *testing.T) {
	st := func(v koewire.SessionState) *koewire.SessionState { return &v }
	running := koewire.SessionStatusRunning
	if attachBusy(&koewire.Session{Status: running, Activity: koewire.SessionActivityWorking, State: st(koewire.SessionStateIdle)}) {
		t.Error("idle state counted as busy")
	}
	if !attachBusy(&koewire.Session{Status: running, Activity: koewire.SessionActivityIdle, State: st(koewire.SessionStateWaitingForUser)}) {
		t.Error("a wait counted as ready")
	}
	if !attachBusy(&koewire.Session{Status: running, Activity: koewire.SessionActivityWorking}) {
		t.Error("older engine: working activity counted as ready")
	}
	if attachBusy(&koewire.Session{Status: koewire.SessionStatusStopped, State: st(koewire.SessionStateStopped)}) {
		t.Error("stopped counted as busy")
	}
}
