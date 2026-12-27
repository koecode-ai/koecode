// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"reflect"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

func baseSession() koewire.Session {
	return koewire.Session{ID: "s", Rev: 4, Name: "uno", Kind: koewire.SessionKindAgent, Status: koewire.SessionStatusRunning,
		Activity: koewire.SessionActivityIdle, ActiveSubagentIDs: []string{}, CurrentTool: new("Read")}
}

func TestDiffSessionOneField(t *testing.T) {
	old, cur := baseSession(), baseSession()
	cur.Activity = koewire.SessionActivityWorking
	changes, unset, changed := diffSession(&old, &cur)
	if !changed || len(unset) != 0 {
		t.Fatalf("changed %v unset %v", changed, unset)
	}
	if !reflect.DeepEqual(changes, koewire.SessionChanges{Activity: changes.Activity}) || *changes.Activity != koewire.SessionActivityWorking {
		t.Fatalf("changes %+v, want only activity", changes)
	}
}

func TestDiffSessionEmptiedGoesToUnset(t *testing.T) {
	old, cur := baseSession(), baseSession()
	cur.CurrentTool = nil
	changes, unset, changed := diffSession(&old, &cur)
	if !changed || !slices.Equal(unset, []string{"current_tool"}) || !reflect.DeepEqual(changes, koewire.SessionChanges{}) {
		t.Fatalf("changed %v, changes %+v, unset %v", changed, changes, unset)
	}
}

func TestDiffSessionNoEffect(t *testing.T) {
	old, cur := baseSession(), baseSession()
	cur.CurrentTool = new("Read") // same value, another pointer
	cur.Rev = 9                   // rev and id are not compared
	if changes, unset, changed := diffSession(&old, &cur); changed {
		t.Fatalf("changed: %+v %v", changes, unset)
	}
}

// The FSM → Session table: one row per state, and an open dialog wins.
func TestProjectLiveTable(t *testing.T) {
	cases := []struct {
		st       State
		status   koewire.SessionStatus
		activity koewire.SessionActivity
	}{
		{StateDisconnected, koewire.SessionStatusStopped, koewire.SessionActivityIdle},
		{StateStarting, koewire.SessionStatusStarting, koewire.SessionActivityIdle},
		{StateReady, koewire.SessionStatusRunning, koewire.SessionActivityIdle},
		{StateProcessing, koewire.SessionStatusRunning, koewire.SessionActivityWorking},
		{StateAwaitingPermission, koewire.SessionStatusRunning, koewire.SessionActivityWaitingPermission},
		{StateCompacting, koewire.SessionStatusRunning, koewire.SessionActivityCompacting},
		{StateCancelling, koewire.SessionStatusRunning, koewire.SessionActivityWorking},
		{StateRestarting, koewire.SessionStatusRunning, koewire.SessionActivityIdle},
		{StateEnded, koewire.SessionStatusStopped, koewire.SessionActivityIdle},
	}
	for _, c := range cases {
		var s koewire.Session
		projectLive(&s, c.st, Context{}, liveExtras{}, "", keptBlocks{})
		if s.Status != c.status || s.Activity != c.activity || s.ActiveSubagentIDs == nil {
			t.Errorf("%s: %s/%s, want %s/%s", c.st, s.Status, s.Activity, c.status, c.activity)
		}
		inTurn := c.activity == koewire.SessionActivityWorking || c.activity == koewire.SessionActivityCompacting
		if (s.TurnOrigin != nil) != inTurn {
			t.Errorf("%s: turn_origin %v", c.st, s.TurnOrigin)
		}
	}
	// turn_origin comes from the turn record: a background turn that
	// compacts, or that is being cancelled, keeps its origin.
	bg := Context{Turn: Turn{Open: true, Origin: koewire.TurnOriginBackground}}
	for _, st := range []State{StateProcessing, StateCompacting, StateCancelling} {
		var s koewire.Session
		projectLive(&s, st, bg, liveExtras{}, "", keptBlocks{})
		if s.TurnOrigin == nil || *s.TurnOrigin != koewire.TurnOriginBackground {
			t.Errorf("%s: turn_origin %v, want background", st, s.TurnOrigin)
		}
	}
	// A compaction with no turn open is not a background turn's.
	closed := Context{Turn: Turn{Origin: koewire.TurnOriginBackground, End: TurnEndFinished}}
	var s0 koewire.Session
	projectLive(&s0, StateCompacting, closed, liveExtras{}, "", keptBlocks{})
	if s0.TurnOrigin == nil || *s0.TurnOrigin != koewire.TurnOriginUser {
		t.Errorf("compacting with no turn: turn_origin %v, want user", s0.TurnOrigin)
	}
	var s koewire.Session
	// pending_permission is the head of the queue, with its own options.
	ctx := Context{AgentSessionID: "a", CurrentTool: "Bash", Pending: []Pending{
		{RequestID: "r-t1", ToolUseID: "t1", ToolCallID: "t1", Tool: "Bash", Message: texts.PermissionMessage("¿Ejecutar?"), AllowAlways: true},
		{RequestID: "r-t2", ToolUseID: "t2", ToolCallID: "t2", Tool: "Edit", Message: texts.PermissionMessage("¿Editar?")},
	}, ActiveSubagentIDs: []string{"x"}}
	projectLive(&s, StateAwaitingPermission, ctx, liveExtras{HoldingPeerMessage: true}, "", keptBlocks{})
	pp := s.PendingPermission
	if pp == nil || pp.RequestID != "r-t1" || pp.Tool != "Bash" || *pp.ToolUseID != "t1" || pp.Message.Text != "¿Ejecutar?" || !pp.AllowAlways || *s.CurrentTool != "Bash" ||
		*s.AgentSessionID != "a" || !s.HoldingPeerMessage || !slices.Equal(s.ActiveSubagentIDs, []string{"x"}) {
		t.Fatalf("session %+v", s)
	}
	projectLive(&s, StateStarting, Context{}, liveExtras{Dialog: provider.DialogFolderTrust}, "", keptBlocks{})
	if s.Activity != koewire.SessionActivityWaitingFolderTrust || s.PendingPermission != nil {
		t.Fatalf("folder trust: %+v", s)
	}
	projectLive(&s, StateProcessing, Context{}, liveExtras{Dialog: provider.DialogOther}, "", keptBlocks{})
	if s.Activity != koewire.SessionActivityWaitingDialog {
		t.Fatalf("dialog: %s", s.Activity)
	}
}
