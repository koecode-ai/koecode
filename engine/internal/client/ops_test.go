// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// A session.upsert older than the snapshot is a superseded state: when
// session.create's result already shows the session started, its first
// upsert (stopped, rev 1) may still be queued, and a turn took it as the
// session ending.
func TestApplySessionEventKeepsTheHighestRev(t *testing.T) {
	s := koewire.Session{ID: "s1", Rev: 3, Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle}
	stale := koewire.Frame{Msg: &koewire.SessionUpsert{Session: koewire.Session{ID: "S1", Rev: 1, Status: koewire.SessionStatusStopped}}}
	if ApplySessionEvent(&s, stale) || s.Status != koewire.SessionStatusRunning || s.Rev != 3 {
		t.Fatalf("a stale upsert was applied: %+v", s)
	}
	newer := koewire.Frame{Msg: &koewire.SessionUpsert{Session: koewire.Session{ID: "s1", Rev: 4, Status: koewire.SessionStatusStopped}}}
	if !ApplySessionEvent(&s, newer) || s.Status != koewire.SessionStatusStopped || s.Rev != 4 {
		t.Fatalf("a newer upsert was not applied: %+v", s)
	}
}

// Ready and the dialog stop read the engine's state and waiting_for; a
// session of an older engine, without them, by its activity.
func TestReadyReadsState(t *testing.T) {
	st := func(v koewire.SessionState) *koewire.SessionState { return &v }
	cases := []struct {
		name          string
		s             koewire.Session
		ready, dialog bool
	}{
		{"idle", koewire.Session{Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle, State: st(koewire.SessionStateIdle)}, true, false},
		// The activity says idle, the state knows of a held message.
		{"waiting, activity idle", koewire.Session{Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle, State: st(koewire.SessionStateWaitingForUser),
			WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission, Signal: koewire.WaitSignalProtocol}}, false, false},
		{"dialog", koewire.Session{Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityWaitingDialog, State: st(koewire.SessionStateWaitingForUser),
			WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalTerminal, Reason: new(koewire.SessionBlockReasonAgentDialog)}}, false, true},
		{"folder trust, starting", koewire.Session{Status: koewire.SessionStatusStarting, Activity: koewire.SessionActivityWaitingFolderTrust, State: st(koewire.SessionStateWaitingForUser),
			WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalProtocol, Reason: new(koewire.SessionBlockReasonStartupDialog)}}, false, true},
		{"question", koewire.Session{Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityWaitingPermission, State: st(koewire.SessionStateWaitingForUser),
			WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindQuestion, Signal: koewire.WaitSignalHook}}, false, false},
		{"older engine, idle", koewire.Session{Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle}, true, false},
		{"older engine, folder trust", koewire.Session{Status: koewire.SessionStatusStarting, Activity: koewire.SessionActivityWaitingFolderTrust}, false, true},
		{"older engine, working", koewire.Session{Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityWorking}, false, false},
	}
	for _, c := range cases {
		if got := Ready(&c.s); got != c.ready {
			t.Errorf("%s: Ready = %v", c.name, got)
		}
		if got := WaitsForDialog(&c.s); got != c.dialog {
			t.Errorf("%s: WaitsForDialog = %v", c.name, got)
		}
	}
}
