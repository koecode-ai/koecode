// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"reflect"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Each scenario sends a sequence of events from StateDisconnected and checks
// every step.

type step struct {
	ev       Input
	accepted bool
	want     State
	check    func(t *testing.T, c Context)
}

func ok(ev Input, want State) step { return step{ev: ev, accepted: true, want: want} }

func okCheck(ev Input, want State, check func(t *testing.T, c Context)) step {
	return step{ev: ev, accepted: true, want: want, check: check}
}

func ignored(ev Input, stays State) step { return step{ev: ev, accepted: false, want: stays} }

// toReady is the setUp most app tests share.
var toReady = []step{
	ok(StartSession(), StateStarting),
	ok(SessionConnected("agent-123", ""), StateReady),
}

// prompt is the engine typing a user prompt.
func prompt() Input { return UserPromptSubmitted("", "C1", "hola") }

func seq(parts ...[]step) []step { return slices.Concat(parts...) }

// run sends the steps to a fresh machine, checking each.
func run(t *testing.T, steps []step) {
	t.Helper()
	m := NewMachine()
	for i, s := range steps {
		_, accepted := m.Send(s.ev)
		if accepted != s.accepted {
			t.Fatalf("step %d %v: accepted %v, want %v", i, s.ev, accepted, s.accepted)
		}
		if got := m.State(); got != s.want {
			t.Fatalf("step %d %v: state %s, want %s", i, s.ev, got, s.want)
		}
		if s.check != nil {
			_, c := m.Snapshot()
			s.check(t, c)
		}
	}
}

func TestMachineRequests(t *testing.T) {
	cases := []struct {
		name  string
		steps []step
	}{
		{"tool tracking", seq(toReady, []step{
			ok(prompt(), StateProcessing),
			okCheck(ToolStarted("Read"), StateProcessing, toolIs("Read")),
			okCheck(ToolFinished("Read", ""), StateProcessing, toolIs("")),
		})},
		{"permission flow", seq(toReady, []step{
			ok(prompt(), StateProcessing),
			okCheck(PermissionRequested("Bash", "tu1", permText("Run command?")), StateAwaitingPermission, func(t *testing.T, c Context) {
				if p, _ := c.Head(); p.Tool != "Bash" || p.ToolUseID != "tu1" || p.Message.Text != "Run command?" {
					t.Errorf("pending %+v", c)
				}
			}),
			okCheck(PermissionResponded("tu1", true, false), StateProcessing, noPermission),
		})},
		// A refusal closes the request; the agent ends its turn (the CLI's
		// rejected tool), not the refusal.
		{"permission denied", seq(toReady, []step{
			ok(prompt(), StateProcessing),
			ok(PermissionRequested("Bash", "tu1", permText("Run?")), StateAwaitingPermission),
			okCheck(PermissionResponded("tu1", false, false), StateProcessing, noPermission),
			okCheck(TurnInterrupted(), StateReady, turnEnded(TurnEndInterrupted)),
		})},
		{"permission cancelled", seq(toReady, []step{
			ok(prompt(), StateProcessing),
			ok(PermissionRequested("Bash", "tu1", permText("Run?")), StateAwaitingPermission),
			okCheck(UserCancelled(), StateCancelling, noPermission),
			ok(TurnInterrupted(), StateReady),
		})},
		{"convenience methods", []step{
			ok(StartSession(), StateStarting),
			ok(SessionConnected("agent-456", ""), StateReady),
			ok(prompt(), StateProcessing),
			ok(PermissionRequested("Bash", "tu1", permText("")), StateAwaitingPermission),
			ok(PermissionResponded("tu1", true, false), StateProcessing),
			ok(UserCancelled(), StateCancelling),
			ok(SessionEnded(), StateEnded),
		}},
		{"ignored events", []step{
			ignored(ProcessingStarted(), StateDisconnected),
			ignored(prompt(), StateDisconnected),
			ignored(PermissionRequested("Bash", "tu1", permText("")), StateDisconnected),
			ok(StartSession(), StateStarting),
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { run(t, c.steps) })
	}
}

func toolIs(name string) func(t *testing.T, c Context) {
	return func(t *testing.T, c Context) {
		t.Helper()
		if c.CurrentTool != name {
			t.Errorf("current tool %q, want %q", c.CurrentTool, name)
		}
	}
}

func noPermission(t *testing.T, c Context) {
	t.Helper()
	if len(c.Pending) != 0 {
		t.Errorf("permission not cleared: %+v", c)
	}
}

func TestStateQueries(t *testing.T) {
	active := map[State]bool{StateReady: true, StateProcessing: true, StateAwaitingPermission: true, StateCompacting: true, StateCancelling: true}
	busy := map[State]bool{StateProcessing: true, StateCompacting: true, StateCancelling: true}
	for _, s := range AllStates {
		if s.IsActive() != active[s] {
			t.Errorf("%s.IsActive() = %v", s, s.IsActive())
		}
		if s.IsBusy() != busy[s] {
			t.Errorf("%s.IsBusy() = %v", s, s.IsBusy())
		}
	}
}

// openTurnCtx is a context with a user turn open that the agent confirmed.
var openTurnCtx = Context{AgentSessionID: "a", Turn: Turn{Open: true, Origin: koewire.TurnOriginUser, Confirmed: true}}

// TestBusyStatesHandleEveryTurnInput enumerates every busy state × {cancel,
// permission request, end of turn, turn interrupted, subagent start,
// subagent stop}: none is refused. A gap here is how a cancel or a
// permission was lost during a compaction.
func TestBusyStatesHandleEveryTurnInput(t *testing.T) {
	inputs := []Input{
		UserCancelled(),
		PermissionRequested("Bash", "tu1", permText("Run?")),
		ProcessingFinished(),
		TurnInterrupted(),
		SubagentStarted("s1"),
		SubagentStopped("s1"),
	}
	perm := withPending(openTurnCtx, pend("Edit", "tu0", ""))
	for _, s := range BusyStates {
		ctx := openTurnCtx
		if s == StateAwaitingPermission {
			ctx = perm
		}
		for _, in := range inputs {
			if _, ok := Transition(s, in, ctx); !ok {
				t.Errorf("%s + %v: refused", s, in)
			}
		}
	}
}

// TestTransitionTable checks every row of the table, state and context.
func TestTransitionTable(t *testing.T) {
	turn := openTurnCtx.Turn
	ended := func(end TurnEnd) Turn { t := turn; t.Open, t.End = false, end; return t }
	perm := Context{AgentSessionID: "a", CurrentTool: "Edit", Pending: []Pending{pend("Bash", "tu1", "m")}, Turn: turn}
	perm2 := withPending(perm, pend("Bash", "tu1", "m"), pend("Write", "tu2", "n"))
	subPerm := Context{AgentSessionID: "a", Pending: []Pending{subPend("sub1", "Bash", "tu7")}}
	question := &koewire.Question{Questions: []koewire.QuestionItem{{Question: "a?"}, {Question: "b?"}}, Answers: []int64{}}
	answered := &koewire.Question{Questions: question.Questions, Answers: []int64{1}, CurrentIndex: 1}
	asked := withPending(perm, pend("Bash", "tu1", "m"), Pending{ToolUseID: "tq", Tool: "AskUserQuestion", Question: question})
	busy := Context{AgentSessionID: "a", CurrentTool: "Read", ActiveSubagentIDs: []string{"s1"}, Turn: turn}
	cleared := Context{AgentSessionID: "a"}
	open := Context{AgentSessionID: "a", Turn: turn}
	userTurn := func(confirmed, output bool) Turn {
		return Turn{Open: true, Origin: koewire.TurnOriginUser, Confirmed: confirmed, Output: output}
	}
	typed := Context{AgentSessionID: "a", Turn: Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola"}}

	rows := []struct {
		name string
		from State
		ctx  Context
		ev   Input
		to   State
		want Context
	}{
		{"disconnected+start", StateDisconnected, Context{}, StartSession(), StateStarting, Context{}},
		{"starting+connected", StateStarting, Context{}, SessionConnected("x", ""), StateReady, Context{AgentSessionID: "x"}},
		{"starting+failed", StateStarting, Context{}, SessionFailed("boom"), StateDisconnected, Context{}},
		{"starting+ended", StateStarting, Context{AgentSessionID: "a", CurrentTool: "Read"}, SessionEnded(), StateDisconnected, Context{}},

		{"ready+prompt", StateReady, cleared, prompt(), StateProcessing, typed},
		{"ready+background prompt", StateReady, cleared, UserPromptSubmitted(koewire.TurnOriginBackground, "", "[KoeCode] digest"), StateProcessing,
			Context{AgentSessionID: "a", Turn: Turn{Open: true, Origin: koewire.TurnOriginBackground, Mixed: true, PromptText: "[KoeCode] digest"}}},
		{"ready+procStart", StateReady, cleared, ProcessingStarted(), StateProcessing, Context{AgentSessionID: "a", Turn: userTurn(true, false)}},
		{"ready+tool", StateReady, cleared, ToolStarted("Grep"), StateProcessing, Context{AgentSessionID: "a", CurrentTool: "Grep", Turn: userTurn(true, true)}},
		{"ready+permReq", StateReady, cleared, PermissionRequested("ExitPlanMode", "t9", permText("plan")), StateAwaitingPermission,
			Context{AgentSessionID: "a", Pending: []Pending{pend("ExitPlanMode", "t9", "plan")}, Turn: userTurn(true, true)}},
		{"ready+subagent permReq opens no turn", StateReady, cleared, SubagentPermissionRequested("sub1", "Bash", "tu7", permText("")), StateAwaitingPermission, subPerm},
		{"ready+compactStart", StateReady, cleared, CompactingStarted(), StateCompacting, cleared},
		{"ready+ended keeps the last turn", StateReady, Context{AgentSessionID: "a", Turn: ended(TurnEndFinished)}, SessionEnded(), StateEnded, Context{Turn: ended(TurnEndFinished)}},

		{"processing+procStart confirms", StateProcessing, typed, ProcessingStarted(), StateProcessing,
			Context{AgentSessionID: "a", Turn: Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", Confirmed: true}}},
		{"processing+procEnd", StateProcessing, busy, ProcessingFinished(), StateReady, withTurn(withoutTool(busy), ended(TurnEndFinished))},
		{"processing+permReq", StateProcessing, open, PermissionRequested("Bash", "tu1", permText("m")), StateAwaitingPermission,
			Context{AgentSessionID: "a", Pending: []Pending{pend("Bash", "tu1", "m")}, Turn: userTurn(true, true)}},
		{"processing+subagent permReq", StateProcessing, open, SubagentPermissionRequested("sub1", "Bash", "tu7", permText("")), StateAwaitingPermission,
			Context{AgentSessionID: "a", Pending: []Pending{subPend("sub1", "Bash", "tu7")}, Turn: turn}},
		{"processing+compact", StateProcessing, busy, CompactingStarted(), StateCompacting, busy},
		{"processing+tool", StateProcessing, busy, ToolStarted("Write"), StateProcessing, withOutput(withTool("Write")(busy.clone()))},
		{"processing+toolEnd", StateProcessing, busy, ToolFinished("Read", "x"), StateProcessing, withoutTool(busy)},
		{"processing+response", StateProcessing, busy, ResponseReceived("t"), StateProcessing, withOutput(busy)},
		{"processing+cancel", StateProcessing, busy, UserCancelled(), StateCancelling, cancelled(withoutTool(busy))},
		{"processing+interrupted", StateProcessing, busy, TurnInterrupted(), StateReady, withTurn(withoutTool(busy), ended(TurnEndInterrupted))},
		{"processing+prompt not sent", StateProcessing, typed, PromptNotSent("C1", "hola"), StateReady, withTurn(typed, func() Turn { t := typed.Turn; t.Open, t.End = false, TurnEndNotSent; return t }())},
		{"processing+part of a prompt not sent stays in the box", StateProcessing, typed, Input{Kind: EvPromptNotSent, PromptID: "C1", Left: true}, StateReady, left(unconfirmed(TurnEndNotSent))},
		{"processing+prompt unacknowledged", StateProcessing, typed, PromptUnacknowledged("C1"), StateReady, left(unconfirmed(TurnEndUnacknowledged))},
		{"compacting+prompt unacknowledged, the compaction goes on", StateCompacting, typed, PromptUnacknowledged("C1"), StateCompacting, left(unconfirmed(TurnEndUnacknowledged))},
		{"cancelling+prompt unacknowledged", StateCancelling, cancelled(typed), PromptUnacknowledged("C1"), StateReady,
			left(func() Turn { t := unconfirmed(TurnEndInterrupted); t.Cancelled = true; return t }())},
		{"ready+the prompt typed after keeps what is in the box", StateReady, left(unconfirmed(TurnEndUnacknowledged)), UserPromptSubmitted(koewire.TurnOriginUser, "C2", "otra"), StateProcessing,
			left(Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C2", PromptText: "otra"})},
		{"ready+unacknowledged prompt taken late opens its turn again", StateReady, left(Turn{Origin: koewire.TurnOriginBackground, Mixed: true, Provenance: provenance.Koe("l"), PromptID: "C1", PromptText: "hola", End: TurnEndUnacknowledged}),
			AgentStarted("C1", "hola"), StateProcessing,
			withTurn(cleared, Turn{Open: true, Origin: koewire.TurnOriginBackground, Mixed: true, Provenance: provenance.Koe("l"), PromptID: "C1", PromptText: "hola", Confirmed: true})},
		{"processing+no turn in agent", StateProcessing, busy, NoTurnInAgent(), StateReady, withTurn(withoutTool(busy), ended(TurnEndNotSent))},
		{"processing+ended", StateProcessing, busy, SessionEnded(), StateEnded, Context{Turn: ended(TurnEndSessionEnded)}},

		// The queue: every request is kept, in order; only its own close
		// takes it out.
		{"awaiting+permReq parallel is queued", StateAwaitingPermission, perm, PermissionRequested("Write", "tu2", permText("n")), StateAwaitingPermission, withOutput(perm2)},
		{"awaiting+granted", StateAwaitingPermission, perm, PermissionResponded("tu1", true, false), StateProcessing, Context{AgentSessionID: "a", CurrentTool: "Edit", Turn: turn}},
		{"awaiting+always", StateAwaitingPermission, perm, PermissionResponded("tu1", true, true), StateProcessing, Context{AgentSessionID: "a", CurrentTool: "Edit", Turn: turn}},
		{"awaiting+denied, the agent ends its turn", StateAwaitingPermission, perm, PermissionResponded("tu1", false, false), StateProcessing, Context{AgentSessionID: "a", CurrentTool: "Edit", Turn: turn}},
		{"awaiting+granted shows the next", StateAwaitingPermission, perm2, PermissionResponded("tu1", true, false), StateAwaitingPermission, withPending(perm, pend("Write", "tu2", "n"))},
		{"awaiting+answer of the newer keeps the head", StateAwaitingPermission, perm2, PermissionResponded("tu2", false, false), StateAwaitingPermission, perm},
		{"awaiting+resolved", StateAwaitingPermission, perm, PermissionResolved("tu1", koewire.ChatPermissionOutcomeAllowed), StateProcessing, Context{AgentSessionID: "a", CurrentTool: "Edit", Turn: turn}},
		{"awaiting+resolved of the newer", StateAwaitingPermission, perm2, PermissionResolved("tu2", koewire.ChatPermissionOutcomeDenied), StateAwaitingPermission, perm},
		{"awaiting+resolved after the turn ended", StateAwaitingPermission, withTurn(perm, ended(TurnEndFinished)), PermissionResolved("tu1", koewire.ChatPermissionOutcomeDenied), StateReady,
			Context{AgentSessionID: "a", CurrentTool: "Edit", Turn: ended(TurnEndFinished)}},
		{"awaiting+subagent granted, no turn", StateAwaitingPermission, subPerm, PermissionResponded("tu7", true, false), StateReady, cleared},
		{"awaiting+subagent denied, no turn", StateAwaitingPermission, subPerm, PermissionResponded("tu7", false, false), StateReady, cleared},
		{"awaiting+subagent denied, turn open", StateAwaitingPermission, withTurn(subPerm, turn), PermissionResponded("tu7", false, false), StateProcessing, open},
		{"awaiting+question answered", StateAwaitingPermission, asked, QuestionAnswered("tq", answered), StateAwaitingPermission,
			withPending(perm, pend("Bash", "tu1", "m"), Pending{ToolUseID: "tq", Tool: "AskUserQuestion", Question: answered})},
		{"awaiting+cancel closes them all", StateAwaitingPermission, perm2, UserCancelled(), StateCancelling, cancelled(open)},
		// A cancel interrupts the main thread: a background subagent's
		// request stays open, as the provider keeps it, and is still
		// answered by its id.
		{"awaiting+cancel keeps a subagent's request", StateAwaitingPermission, withPending(perm, pend("Bash", "tu1", "m"), subPend("sub1", "Bash", "tu7")), UserCancelled(), StateAwaitingPermission,
			cancelled(withPending(open, subPend("sub1", "Bash", "tu7")))},
		{"awaiting+cancel, subagent's only", StateAwaitingPermission, subPerm, UserCancelled(), StateAwaitingPermission, subPerm},
		// The agent's activity is never an answer.
		{"awaiting+procStart", StateAwaitingPermission, perm, ProcessingStarted(), StateAwaitingPermission, perm},
		{"awaiting+parallel tool", StateAwaitingPermission, perm, ToolStarted("Read"), StateAwaitingPermission, withOutput(withTool("Read")(perm.clone()))},
		{"awaiting+toolEnd same id", StateAwaitingPermission, perm, ToolFinished("Bash", "tu1"), StateAwaitingPermission, withoutTool(perm)},
		{"awaiting+toolEnd other id", StateAwaitingPermission, perm, ToolFinished("Bash", "tu2"), StateAwaitingPermission, withoutTool(perm)},
		{"awaiting+toolEnd no id", StateAwaitingPermission, perm, ToolFinished("Bash", ""), StateAwaitingPermission, withoutTool(perm)},
		{"awaiting+response", StateAwaitingPermission, perm, ResponseReceived("t"), StateAwaitingPermission, withOutput(perm)},
		{"awaiting+compactStart", StateAwaitingPermission, perm, CompactingStarted(), StateAwaitingPermission, perm},
		{"awaiting+compactEnd", StateAwaitingPermission, perm, CompactingFinished(), StateAwaitingPermission, perm},
		// The turn's end is recorded; the requests stay until they close.
		{"awaiting+procEnd", StateAwaitingPermission, perm, ProcessingFinished(), StateAwaitingPermission, withTurn(withoutTool(perm), ended(TurnEndFinished))},
		{"awaiting+procEnd keeps a subagent's permission", StateAwaitingPermission, withTurn(subPerm, turn), ProcessingFinished(), StateAwaitingPermission, withTurn(subPerm, ended(TurnEndFinished))},
		{"awaiting+interrupted", StateAwaitingPermission, perm, TurnInterrupted(), StateAwaitingPermission, withTurn(withoutTool(perm), ended(TurnEndInterrupted))},
		{"awaiting+a terminal prompt after the turn", StateAwaitingPermission, withTurn(subPerm, ended(TurnEndFinished)), ProcessingStarted(), StateAwaitingPermission,
			withTurn(subPerm, Turn{Open: true, Origin: koewire.TurnOriginUser, Confirmed: true})},
		{"awaiting+ended", StateAwaitingPermission, perm2, SessionEnded(), StateEnded, Context{Turn: ended(TurnEndSessionEnded)}},

		{"compacting+compactEnd in a turn", StateCompacting, busy, CompactingFinished(), StateProcessing, busy},
		{"compacting+compactEnd with no turn", StateCompacting, cleared, CompactingFinished(), StateReady, cleared},
		{"compacting+procEnd", StateCompacting, busy, ProcessingFinished(), StateReady, withTurn(withoutTool(busy), ended(TurnEndFinished))},
		{"compacting+permReq", StateCompacting, busy, PermissionRequested("Bash", "tu3", permText("m")), StateAwaitingPermission,
			Context{AgentSessionID: "a", CurrentTool: "Read", ActiveSubagentIDs: []string{"s1"},
				Pending: []Pending{pend("Bash", "tu3", "m")}, Turn: userTurn(true, true)}},
		{"compacting+subagent permReq with no turn", StateCompacting, cleared, SubagentPermissionRequested("sub1", "Bash", "tu7", permText("")), StateAwaitingPermission, subPerm},
		{"compacting+cancel", StateCompacting, busy, UserCancelled(), StateCancelling, cancelled(withoutTool(busy))},
		{"compacting+tool", StateCompacting, busy, ToolStarted("Bash"), StateProcessing, withOutput(withTool("Bash")(busy.clone()))},
		{"compacting+toolEnd", StateCompacting, busy, ToolFinished("Read", ""), StateProcessing, withoutTool(busy)},
		{"compacting+response", StateCompacting, busy, ResponseReceived("t"), StateProcessing, withOutput(busy)},
		{"compacting+interrupted", StateCompacting, busy, TurnInterrupted(), StateReady, withTurn(withoutTool(busy), ended(TurnEndInterrupted))},
		{"compacting+ended", StateCompacting, busy, SessionEnded(), StateEnded, Context{Turn: ended(TurnEndSessionEnded)}},

		{"cancelling+cancel again", StateCancelling, open, UserCancelled(), StateCancelling, cancelled(open)},
		{"cancelling+permReq", StateCancelling, open, PermissionRequested("Bash", "tu4", permText("m")), StateAwaitingPermission,
			Context{AgentSessionID: "a", Pending: []Pending{pend("Bash", "tu4", "m")}, Turn: userTurn(true, true)}},
		{"cancelling+procEnd", StateCancelling, open, ProcessingFinished(), StateReady, withTurn(cleared, ended(TurnEndFinished))},
		{"cancelling+interrupted", StateCancelling, open, TurnInterrupted(), StateReady, withTurn(cleared, ended(TurnEndInterrupted))},
		{"cancelling+dropped", StateCancelling, open, TurnDropped(), StateReady, withTurn(cleared, ended(TurnEndDropped))},
		{"cancelling+no turn in agent", StateCancelling, open, NoTurnInAgent(), StateReady, withTurn(cleared, ended(TurnEndNotSent))},
		{"cancelling+procStart", StateCancelling, open, ProcessingStarted(), StateCancelling, open},
		{"cancelling+tool", StateCancelling, open, ToolStarted("Bash"), StateCancelling, withOutput(withTool("Bash")(open.clone()))},
		{"cancelling+toolEnd", StateCancelling, busy, ToolFinished("Read", ""), StateCancelling, withoutTool(busy)},
		{"cancelling+response", StateCancelling, open, ResponseReceived("t"), StateCancelling, withOutput(open)},
		{"cancelling+ended", StateCancelling, open, SessionEnded(), StateEnded, Context{Turn: ended(TurnEndSessionEnded)}},

		{"ended+start", StateEnded, Context{Turn: ended(TurnEndSessionEnded)}, StartSession(), StateStarting, Context{Turn: ended(TurnEndSessionEnded)}},
		{"ended+connected", StateEnded, Context{}, SessionConnected("new", ""), StateReady, Context{AgentSessionID: "new"}},

		{"subagent start", StateProcessing, busy, SubagentStarted("s2"), StateProcessing, withSubagents(busy, "s1", "s2")},
		{"subagent start twice", StateProcessing, busy, SubagentStarted("s1"), StateProcessing, busy},
		{"subagent stop", StateAwaitingPermission, withPending(busy, pend("Bash", "tu1", "m")), SubagentStopped("s1"), StateAwaitingPermission, withSubagents(withPending(busy, pend("Bash", "tu1", "m")))},
		{"subagent stop while cancelling", StateCancelling, busy, SubagentStopped("s1"), StateCancelling, withSubagents(busy)},
		{"peer message marks the turn mixed", StateProcessing, open, PeerMessage(), StateProcessing, withTurn(open, Turn{Open: true, Origin: koewire.TurnOriginUser, Confirmed: true, Mixed: true})},
		{"peer message opens no turn", StateReady, cleared, PeerMessage(), StateReady, cleared},

		// What opened the turn, and whether it is mixed.
		{"ready+typed prompt says who wrote it", StateReady, cleared, PromptTyped("", "C1", "hola", phone), StateProcessing,
			withTurn(cleared, Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", Provenance: phone})},
		{"processing+its acceptance keeps it, not mixed", StateProcessing, withTurn(cleared, Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", Provenance: phone}),
			PromptAccepted("C1", "hola", phone), StateProcessing,
			withTurn(cleared, Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", Provenance: phone, Confirmed: true})},
		{"ready+background start opens a background turn", StateReady, cleared, BackgroundTurnStarted(provenance.Digest()), StateProcessing,
			Context{AgentSessionID: "a", Turn: Turn{Open: true, Origin: koewire.TurnOriginBackground, Mixed: true, Provenance: provenance.Digest(), Confirmed: true}}},
		{"processing+background start keeps the user turn, mixed", StateProcessing, withTurn(open, phoneTurn), BackgroundTurnStarted(provenance.Digest()), StateProcessing,
			withTurn(open, func() Turn { t := phoneTurn; t.Mixed = true; return t }())},
		{"processing+background start of the engine's background prompt", StateProcessing, withTurn(cleared, Turn{Open: true, Origin: koewire.TurnOriginBackground, PromptText: "[KoeCode] digest"}),
			BackgroundTurnStarted(provenance.Digest()), StateProcessing,
			withTurn(cleared, Turn{Open: true, Origin: koewire.TurnOriginBackground, PromptText: "[KoeCode] digest", Mixed: true, Provenance: provenance.Digest(), Confirmed: true})},
		{"cancelling+background start keeps the turn", StateCancelling, withTurn(open, phoneTurn), BackgroundTurnStarted(provenance.Origin{}), StateCancelling,
			withTurn(open, func() Turn { t := phoneTurn; t.Mixed = true; return t }())},
		{"processing+prompt accepted names the turn", StateProcessing, typed, PromptAccepted("C1", "hola", phone), StateProcessing,
			withTurn(typed, Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", Confirmed: true, Provenance: phone})},
		{"processing+prompt accepted of a terminal prompt", StateProcessing, open, PromptAccepted("T1", "y los tests", phone), StateProcessing,
			withTurn(open, Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "T1", PromptText: "y los tests", Confirmed: true, Provenance: phone})},
		{"processing+prompt of another origin mixes the turn", StateProcessing, withTurn(open, phoneTurn), PromptAccepted("K1", "[KoeCode] nota", provenance.Koe("l")), StateProcessing,
			withTurn(open, func() Turn { t := phoneTurn; t.Mixed, t.Other = true, true; return t }())},
		{"awaiting+prompt accepted keeps the permission", StateAwaitingPermission, perm, PromptAccepted("C2", "y", phone), StateAwaitingPermission,
			withTurn(perm, func() Turn { t := turn; t.PromptID, t.PromptText, t.Provenance = "C2", "y", phone; return t }())},

		// The hook of a prompt whose turn was cancelled, late: it is that
		// turn's own and opens nothing.
		{"cancelling+late hook confirms the turn", StateCancelling, typed, AgentStarted("C1", "hola"), StateCancelling,
			withTurn(typed, Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", Confirmed: true})},
		{"cancelling+late prompt report", StateCancelling, typed, PromptAccepted("C1", "hola", phone), StateCancelling,
			withTurn(typed, Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", Confirmed: true, Provenance: phone})},
		{"ready+late hook of a dropped prompt", StateReady, withTurn(cleared, unconfirmed(TurnEndNotSent)), AgentStarted("C1", "hola"), StateReady,
			withTurn(cleared, confirmed(unconfirmed(TurnEndNotSent)))},
		{"ready+late hook by text of a turn with no id", StateReady, withTurn(cleared, noID(unconfirmed(TurnEndInterrupted))), AgentStarted("", " hola\r\n"), StateReady,
			withTurn(cleared, confirmed(noID(unconfirmed(TurnEndInterrupted))))},
		{"ready+the same text with no id opens its turn", StateReady, withTurn(cleared, unconfirmed(TurnEndNotSent)), AgentStarted("", "hola"), StateProcessing,
			Context{AgentSessionID: "a", Turn: Turn{Open: true, Origin: koewire.TurnOriginUser, PromptText: "hola", Confirmed: true}}},
		{"ready+late hook after a drop", StateReady, withTurn(cleared, unconfirmed(TurnEndDropped)), AgentStarted("C1", ""), StateReady,
			withTurn(cleared, confirmed(unconfirmed(TurnEndDropped)))},
		{"ready+the late hook's prompt report", StateReady, withTurn(cleared, confirmed(unconfirmed(TurnEndNotSent))), PromptAccepted("C1", "hola", phone), StateReady,
			withTurn(cleared, confirmed(unconfirmed(TurnEndNotSent)))},
		{"ready+another prompt's hook opens its turn", StateReady, withTurn(cleared, unconfirmed(TurnEndNotSent)), AgentStarted("C2", "otra"), StateProcessing,
			Context{AgentSessionID: "a", Turn: Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C2", PromptText: "otra", Confirmed: true}}},
		{"ready+the same prompt again after a finished turn", StateReady, withTurn(cleared, unconfirmed(TurnEndFinished)), AgentStarted("C1", "hola"), StateProcessing,
			Context{AgentSessionID: "a", Turn: Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", Confirmed: true}}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			before := r.ctx.clone()
			res, ok := Transition(r.from, r.ev, r.ctx)
			if !ok {
				t.Fatalf("%s + %v ignored", r.from, r.ev)
			}
			if res.State != r.to {
				t.Errorf("state %s, want %s", res.State, r.to)
			}
			if !equalContext(res.Context, r.want) {
				t.Errorf("context\n got %+v\nwant %+v", res.Context, r.want)
			}
			if !equalContext(r.ctx, before) {
				t.Error("Transition modified its input context")
			}
		})
	}
}

// phone is a device's provenance; phoneTurn a user turn its prompt opened.
var (
	phone     = provenance.Device("iphone-1", "iPhone")
	phoneTurn = Turn{Open: true, Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", Confirmed: true, Provenance: phone}
)

// left is an idle session's context whose input box may hold a prompt of the
// engine's, with its turn t.
func left(t Turn) Context { return Context{AgentSessionID: "a", Turn: t, LeftInBox: true} }

// unconfirmed is the closed turn of prompt C1 «hola», ended by end before
// the agent confirmed it.
func unconfirmed(end TurnEnd) Turn {
	return Turn{Origin: koewire.TurnOriginUser, PromptID: "C1", PromptText: "hola", End: end}
}

func confirmed(t Turn) Turn { t.Confirmed = true; return t }

func noID(t Turn) Turn { t.PromptID = ""; return t }

// TestRefusedInputs lists inputs the table refuses on purpose: the session
// layer logs them and nothing changes.
func TestRefusedInputs(t *testing.T) {
	closed := Context{AgentSessionID: "a", Turn: Turn{Origin: koewire.TurnOriginUser, End: TurnEndFinished}}
	rows := []struct {
		name string
		from State
		ctx  Context
		ev   Input
	}{
		// The reply is part of its turn (it comes with the Stop): a reply
		// after the turn ended has no state to change.
		{"ready+response", StateReady, closed, ResponseReceived("t")},
		{"ready+second Stop", StateReady, closed, ProcessingFinished()},
		{"ready+interruption of no open turn", StateReady, closed, TurnInterrupted()},
		{"ready+late PostCompact", StateReady, closed, CompactingFinished()},
		{"ready+cancel", StateReady, closed, UserCancelled()},
		{"ready+prompt not sent twice", StateReady, closed, PromptNotSent("C1", "hola")},
		{"processing+prompt not sent of another prompt", StateProcessing, Context{Turn: Turn{Open: true, PromptID: "C1", PromptText: "hola"}}, PromptNotSent("C2", "adiós")},
		{"processing+prompt unacknowledged, the agent works", StateProcessing, Context{Turn: Turn{Open: true, PromptID: "C1", PromptText: "hola", Confirmed: true}}, PromptUnacknowledged("C1")},
		{"processing+another prompt unacknowledged", StateProcessing, Context{Turn: Turn{Open: true, PromptID: "C2", PromptText: "adiós"}}, PromptUnacknowledged("C1")},
		{"ready+prompt unacknowledged after its turn", StateReady, closed, PromptUnacknowledged("C1")},
		{"processing+prompt not sent, taken by the agent", StateProcessing, Context{Turn: Turn{Open: true, PromptID: "C1", PromptText: "hola", Confirmed: true}}, PromptNotSent("C1", "hola")},
		{"processing+prompt typed while a turn runs", StateProcessing, openTurnCtx, prompt()},
		{"ended+ended", StateEnded, Context{}, SessionEnded()},
		// The agent's report of a prompt never opens a turn (its start does).
		{"ready+prompt accepted with no turn", StateReady, closed, PromptAccepted("C1", "hola", phone)},
		{"ready+prompt accepted of another prompt", StateReady, Context{Turn: unconfirmed(TurnEndNotSent)}, PromptAccepted("C2", "otra", phone)},
		{"ended+prompt accepted", StateEnded, Context{}, PromptAccepted("C1", "hola", phone)},
		// The queue: a request is closed only by its own close.
		{"awaiting+request reported twice", StateAwaitingPermission, withPending(openTurnCtx, pend("Bash", "tu1", "")), PermissionRequested("Bash", "tu1", permText(""))},
		{"awaiting+answer of a request not open", StateAwaitingPermission, withPending(openTurnCtx, pend("Bash", "tu1", "")), PermissionResponded("tu2", true, false)},
		{"awaiting+resolution of a request not open", StateAwaitingPermission, withPending(openTurnCtx, pend("Bash", "tu1", "")), PermissionResolved("tu2", koewire.ChatPermissionOutcomeAllowed)},
		{"awaiting+resolution of an engine question", StateAwaitingPermission, withPending(openTurnCtx, Pending{ToolUseID: "koecode-ask-1", Kind: PendingEngineQuestion, Tool: "AskUserQuestion"}), PermissionResolved("koecode-ask-1", koewire.ChatPermissionOutcomeAllowed)},
		{"processing+answer with nothing open", StateProcessing, openTurnCtx, PermissionResponded("tu1", true, false)},
		{"ready+resolution with nothing open", StateReady, closed, PermissionResolved("tu1", koewire.ChatPermissionOutcomeAllowed)},
		{"awaiting+second Stop after the turn ended", StateAwaitingPermission, withPending(closed, pend("Bash", "tu1", "")), ProcessingFinished()},
		{"ended+permission request", StateEnded, Context{}, PermissionRequested("Bash", "tu1", permText(""))},
	}
	for _, r := range rows {
		if _, ok := Transition(r.from, r.ev, r.ctx); ok {
			t.Errorf("%s: %s + %v handled", r.name, r.from, r.ev)
		}
	}
}

func TestEffects(t *testing.T) {
	cases := []struct {
		name string
		from State
		ctx  Context
		ev   Input
		want []Effect
	}{
		{"turn finished", StateProcessing, openTurnCtx, ProcessingFinished(), []Effect{EffectTurnFinished}},
		{"finished while compacting", StateCompacting, openTurnCtx, ProcessingFinished(), []Effect{EffectTurnFinished}},
		{"compaction with no turn ends", StateCompacting, Context{}, ProcessingFinished(), nil},
		{"finished while awaiting permission", StateAwaitingPermission, withPending(openTurnCtx, pend("Bash", "tu1", "")), ProcessingFinished(), []Effect{EffectTurnFinished}},
		{"finished while a subagent asks", StateAwaitingPermission, withPending(openTurnCtx, subPend("s", "Bash", "tu1")), ProcessingFinished(), []Effect{EffectTurnFinished}},
		{"finished before the interrupt took effect", StateCancelling, openTurnCtx, ProcessingFinished(), []Effect{EffectTurnFinished}},
		{"cancel is not a finished turn", StateProcessing, openTurnCtx, UserCancelled(), nil},
		{"interrupted is not a finished turn", StateCancelling, openTurnCtx, TurnInterrupted(), nil},
		{"dropped is not a finished turn", StateCancelling, openTurnCtx, TurnDropped(), nil},
		{"not sent is not a finished turn", StateProcessing, openTurnCtx, NoTurnInAgent(), nil},
		{"denied is not a finished turn", StateAwaitingPermission, withPending(openTurnCtx, pend("Bash", "tu1", "")), PermissionResponded("tu1", false, false), nil},
		{"permission asked", StateProcessing, openTurnCtx, PermissionRequested("B", "tu1", permText("")), nil},
		{"ended clears awaiting reply", StateProcessing, openTurnCtx, SessionEnded(), []Effect{EffectClearAwaitingReply}},
		{"ended from ready", StateReady, Context{}, SessionEnded(), []Effect{EffectClearAwaitingReply}},
		{"nothing", StateReady, Context{}, prompt(), nil},
	}
	for _, c := range cases {
		res, ok := Transition(c.from, c.ev, c.ctx)
		if !ok {
			t.Fatalf("%s: ignored", c.name)
		}
		if !slices.Equal(res.Effects, c.want) {
			t.Errorf("%s: effects %v, want %v", c.name, res.Effects, c.want)
		}
	}
}

// A Claude Code Stop during a compaction ends the turn: a turn that compacts
// in the background may never get its PostCompact.
func TestStopEndsATurnThatCompactsWithNoPostCompact(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(ProcessingStarted(), StateProcessing),
		ok(CompactingStarted(), StateCompacting),
		ok(ToolStarted("ToolSearch"), StateProcessing),
		ok(ToolFinished("ToolSearch", "t1"), StateProcessing),
		ok(ResponseReceived("done"), StateProcessing),
		okCheck(ProcessingFinished(), StateReady, turnEnded(TurnEndFinished)),
		// The late PostCompact changes nothing.
		ignored(CompactingFinished(), StateReady),
	}))
}

// A cancel during a compaction cancels the turn.
func TestCancelDuringACompaction(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(CompactingStarted(), StateCompacting),
		ok(UserCancelled(), StateCancelling),
		okCheck(TurnInterrupted(), StateReady, turnEnded(TurnEndInterrupted)),
	}))
}

// A cancel of a /compact typed while idle has no turn, so no Stop to come:
// the compaction's end makes the session idle. With a turn open the cancel
// still waits for the turn's end.
func TestCancelOfACompactionWithNoTurnEndsWithTheCompaction(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(CompactingStarted(), StateCompacting),
		ok(UserCancelled(), StateCancelling),
		okCheck(CompactingFinished(), StateReady, func(t *testing.T, c Context) {
			if c.Turn.Open {
				t.Error("the compaction's end opened a turn")
			}
		}),
	}))
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(CompactingStarted(), StateCompacting),
		ok(UserCancelled(), StateCancelling),
		ok(CompactingFinished(), StateCancelling),
		okCheck(TurnInterrupted(), StateReady, turnEnded(TurnEndInterrupted)),
	}))
}

// Claude Code's /clear and an in-process /resume end the conversation
// (SessionEnd) and start the next one in the same process (SessionStart).
// That is a restart, not an end: the turn closes as the conversation's, the
// session runs on, and only the process's own end stops it.
func TestInPlaceRestartIsNoStop(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		okCheck(SessionRestarting(), StateRestarting, turnEnded(TurnEndSessionEnded)),
		ignored(prompt(), StateRestarting),
		ignored(PermissionRequested("Bash", "tu1", permText("Run?")), StateRestarting),
		ignored(ClearNotSent(), StateRestarting),
		okCheck(SessionConnected("new", ""), StateReady, func(t *testing.T, c Context) {
			if c.AgentSessionID != "new" {
				t.Errorf("agent id %q, want the new conversation's", c.AgentSessionID)
			}
		}),
	}))
	run(t, seq(toReady, []step{
		ok(SessionRestarting(), StateRestarting),
		ok(SessionEnded(), StateEnded),
	}))
	for _, st := range []State{StateRestarting, StateReady, StateProcessing, StateCancelling} {
		var s koewire.Session
		projectLive(&s, st, Context{}, liveExtras{}, "", keptBlocks{})
		if s.Status != koewire.SessionStatusRunning {
			t.Errorf("%s reads %s, want running", st, s.Status)
		}
	}
	if res, _ := Transition(StateReady, SessionRestarting(), Context{}); !slices.Contains(res.Effects, EffectClearAwaitingReply) {
		t.Errorf("restart effects %v, want the awaiting reply cleared", res.Effects)
	}
}

// Sending /clear while idle holds the session restarting until the new
// conversation starts, so a clear's handoff does not go into a CLI still
// clearing; a /clear that never reached the agent gives the session back,
// unless the agent ended its conversation meanwhile.
func TestClearHoldsUntilTheNewConversation(t *testing.T) {
	run(t, seq(toReady, []step{
		okCheck(ClearSent(), StateRestarting, func(t *testing.T, c Context) {
			if !c.ClearTyped {
				t.Error("not marked as the engine's clear")
			}
		}),
		ignored(prompt(), StateRestarting),
		ok(SessionRestarting(), StateRestarting),
		ignored(ClearNotSent(), StateRestarting),
		okCheck(SessionConnected("new", ""), StateReady, func(t *testing.T, c Context) {
			if c.AgentSessionID != "new" || c.ClearTyped {
				t.Errorf("context %+v", c)
			}
		}),
	}))
	run(t, seq(toReady, []step{
		ok(ClearSent(), StateRestarting),
		okCheck(ClearNotSent(), StateReady, func(t *testing.T, c Context) {
			if c.AgentSessionID != "agent-123" || c.ClearTyped {
				t.Errorf("context %+v", c)
			}
		}),
	}))
}

// The CLI runs a /clear sent while the agent works after the turn. The clear
// is recorded, and the end after which the CLI runs it (the turn's Stop, a
// compaction or the last request closing with no turn open) restarts the
// session in place until the new conversation starts.
func TestMidTurnClearRestartsAtTheTurnsEnd(t *testing.T) {
	cleared := func(t *testing.T, c Context) {
		if c.ClearQueued || !c.ClearTyped {
			t.Errorf("context %+v, want the clear typed and no longer queued", c)
		}
	}
	queued := func(t *testing.T, c Context) {
		if !c.ClearQueued || c.ClearTyped {
			t.Errorf("context %+v, want the clear queued", c)
		}
	}
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		okCheck(ClearSent(), StateProcessing, queued),
		okCheck(ProcessingFinished(), StateRestarting, cleared),
		ignored(prompt(), StateRestarting),
		ok(SessionRestarting(), StateRestarting),
		okCheck(SessionConnected("new", ""), StateReady, func(t *testing.T, c Context) {
			if c.AgentSessionID != "new" || c.ClearTyped || c.ClearQueued {
				t.Errorf("context %+v", c)
			}
		}),
	}))
	if res, _ := Transition(StateProcessing, ProcessingFinished(), Context{Turn: Turn{Open: true, Confirmed: true}, ClearQueued: true}); !slices.Contains(res.Effects, EffectTurnFinished) {
		t.Errorf("effects %v, want the turn finished", res.Effects)
	}
	// While a request is open the session awaits it; the last one closing
	// after the turn ended restarts it.
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(PermissionRequested("Bash", "tu1", permText("Run?")), StateAwaitingPermission),
		okCheck(ClearSent(), StateAwaitingPermission, queued),
		okCheck(ProcessingFinished(), StateAwaitingPermission, queued),
		okCheck(PermissionResolved("tu1", koewire.ChatPermissionOutcomeClosed), StateRestarting, cleared),
	}))
	// A /compact typed while idle: the CLI runs the /clear after it.
	run(t, seq(toReady, []step{
		ok(CompactingStarted(), StateCompacting),
		okCheck(ClearSent(), StateCompacting, queued),
		okCheck(CompactingFinished(), StateRestarting, cleared),
	}))
	// A cancel sent before the turn's end: a turn that still finishes
	// restarts the session too.
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		okCheck(ClearSent(), StateProcessing, queued),
		ok(UserCancelled(), StateCancelling),
		okCheck(ProcessingFinished(), StateRestarting, cleared),
	}))
	// An interrupted turn drops the record: the session is idle, and a
	// /clear the CLI still runs restarts it with its own end.
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		okCheck(ClearSent(), StateProcessing, queued),
		ok(UserCancelled(), StateCancelling),
		okCheck(TurnInterrupted(), StateReady, func(t *testing.T, c Context) {
			if c.ClearQueued || c.ClearTyped {
				t.Errorf("context %+v, want no clear recorded", c)
			}
		}),
	}))
	// The /clear never reached the agent: nothing waits for it.
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		okCheck(ClearSent(), StateProcessing, queued),
		okCheck(ClearNotSent(), StateProcessing, func(t *testing.T, c Context) {
			if c.ClearQueued {
				t.Errorf("context %+v, want no clear queued", c)
			}
		}),
		ok(ProcessingFinished(), StateReady),
	}))
	// The CLI ran the /clear before the turn's end: its own end restarts the
	// session and the record goes with the old conversation.
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		okCheck(ClearSent(), StateProcessing, queued),
		okCheck(SessionRestarting(), StateRestarting, func(t *testing.T, c Context) {
			if c.ClearQueued {
				t.Errorf("context %+v, want no clear queued", c)
			}
		}),
		ok(SessionConnected("new", ""), StateReady),
	}))
}

// A permission asked during a compaction shows.
func TestPermissionDuringACompaction(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(CompactingStarted(), StateCompacting),
		okCheck(PermissionRequested("Bash", "tu1", permText("Run?")), StateAwaitingPermission, func(t *testing.T, c Context) {
			if p, _ := c.Head(); p.ToolUseID != "tu1" {
				t.Errorf("pending %+v", c)
			}
		}),
		ok(PermissionResponded("tu1", true, false), StateProcessing),
		ok(ProcessingFinished(), StateReady),
	}))
}

// A mid-turn SessionStart «compact» is the end of the compaction, not of the
// turn: the turn stays open, and a cancel interrupts it.
func TestCancelAfterAMidTurnCompactSessionStart(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(ProcessingStarted(), StateProcessing),
		ok(CompactingStarted(), StateCompacting),
		// SessionStart «compact»: its start is no new connection, and its
		// compaction's end goes back to the turn.
		ignored(SessionConnected("agent-123", ""), StateCompacting),
		okCheck(CompactingFinished(), StateProcessing, func(t *testing.T, c Context) {
			if !c.Turn.Open {
				t.Error("the compaction's end closed the turn")
			}
		}),
		ok(UserCancelled(), StateCancelling),
	}))
}

// The cancelling state ends only on the agent's signals, never on its own:
// a cancel sent twice keeps one turn, and tools of the turn still running
// belong to it.
func TestCancellingWaitsForTheAgent(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(ProcessingStarted(), StateProcessing),
		ok(UserCancelled(), StateCancelling),
		ok(UserCancelled(), StateCancelling),
		ok(ToolStarted("Bash"), StateCancelling),
		ok(ToolFinished("Bash", "t1"), StateCancelling),
		ignored(prompt(), StateCancelling),
		okCheck(TurnInterrupted(), StateReady, func(t *testing.T, c Context) {
			if c.Turn.Origin != koewire.TurnOriginUser || c.Turn.PromptID != "C1" || c.Turn.End != TurnEndInterrupted {
				t.Errorf("turn %+v", c.Turn)
			}
		}),
	}))
}

// App-era cases kept as Claude Code protocol, each driven from the hooks
// that cause it.
func TestReadyProtocolCases(t *testing.T) {
	t.Run("a prompt typed in the terminal", func(t *testing.T) {
		// UserPromptSubmit with no prompt of the engine's behind it.
		run(t, seq(toReady, []step{
			okCheck(ProcessingStarted(), StateProcessing, func(t *testing.T, c Context) {
				if !c.Turn.Open || !c.Turn.Confirmed || c.Turn.Origin != koewire.TurnOriginUser {
					t.Errorf("turn %+v", c.Turn)
				}
			}),
			ok(ProcessingFinished(), StateReady),
		}))
	})
	t.Run("continue with clear", func(t *testing.T) {
		// SessionEnd, SessionStart clear in the same process, then a
		// main-thread tool and ExitPlanMode's permission with no
		// UserPromptSubmit.
		run(t, seq(toReady, []step{
			ok(SessionEnded(), StateEnded),
			ok(SessionConnected("agent-new", ""), StateReady),
			okCheck(ToolStarted("Read"), StateProcessing, func(t *testing.T, c Context) {
				if !c.Turn.Open {
					t.Error("the tool opened no turn")
				}
			}),
			ok(ProcessingFinished(), StateReady),
			okCheck(PermissionRequested("ExitPlanMode", "t9", permText("plan")), StateAwaitingPermission, func(t *testing.T, c Context) {
				if !c.Turn.Open {
					t.Error("the permission opened no turn")
				}
			}),
			ok(PermissionResponded("t9", true, false), StateProcessing),
			ok(ProcessingFinished(), StateReady),
		}))
	})
}

// A background subagent's permission after the main Stop shows, and once
// answered the session is idle again, never processing.
func TestSubagentPermissionAfterTheTurn(t *testing.T) {
	for _, granted := range []bool{true, false} {
		run(t, seq(toReady, []step{
			ok(prompt(), StateProcessing),
			ok(ProcessingFinished(), StateReady),
			ok(SubagentPermissionRequested("sub1", "Bash", "tu7", permText("Run?")), StateAwaitingPermission),
			okCheck(PermissionResponded("tu7", granted, false), StateReady, noPermission),
		}))
	}
	// Within the main turn, the answer goes back to it, and its Stop ends it.
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(SubagentPermissionRequested("sub1", "Bash", "tu7", permText("Run?")), StateAwaitingPermission),
		ok(PermissionResponded("tu7", true, false), StateProcessing),
		okCheck(ProcessingFinished(), StateReady, turnEnded(TurnEndFinished)),
	}))
}

func turnEnded(end TurnEnd) func(t *testing.T, c Context) {
	return func(t *testing.T, c Context) {
		t.Helper()
		if c.Turn.Open || c.Turn.End != end {
			t.Errorf("turn %+v, want ended %s", c.Turn, end)
		}
	}
}

func withoutTool(c Context) Context { c = c.clone(); c.CurrentTool = ""; return c }

// cancelled is c with its open turn cancelled by the user.
func cancelled(c Context) Context { c = c.clone(); c.Turn.Cancelled = true; return c }

func withTurn(c Context, t Turn) Context { c = c.clone(); c.Turn = t; return c }

func withOutput(c Context) Context {
	c = c.clone()
	c.Turn.Confirmed, c.Turn.Output = true, true
	return c
}

func withSubagents(c Context, ids ...string) Context {
	c = c.clone()
	c.ActiveSubagentIDs = ids
	return c
}

// equalContext compares two contexts; the turn's MessageIDs and Denied,
// which only the turn-ended signal reads, have their own test
// (TestTurnRecordTakesMessageIDs).
func equalContext(a, b Context) bool {
	a.Turn.MessageIDs, b.Turn.MessageIDs = nil, nil
	a.Turn.Denied, b.Turn.Denied = false, false
	return a.AgentSessionID == b.AgentSessionID && a.CurrentTool == b.CurrentTool && a.LeftInBox == b.LeftInBox &&
		slices.EqualFunc(a.Pending, b.Pending, func(x, y Pending) bool {
			return x.ToolUseID == y.ToolUseID && x.Kind == y.Kind && x.Tool == y.Tool &&
				x.Message.Code == y.Message.Code && x.Message.Text == y.Message.Text &&
				x.AllowAlways == y.AllowAlways && x.SubagentID == y.SubagentID && reflect.DeepEqual(x.Question, y.Question)
		}) &&
		reflect.DeepEqual(a.Turn, b.Turn) &&
		slices.Equal(a.ActiveSubagentIDs, b.ActiveSubagentIDs)
}

// pend is the main thread's request id for tool, with message msg.
func pend(tool, id, msg string) Pending {
	return Pending{ToolUseID: id, Tool: tool, Message: permText(msg)}
}

// subPend is subagent sub's request id for tool.
func subPend(sub, tool, id string) Pending {
	return Pending{ToolUseID: id, Tool: tool, SubagentID: sub}
}

// withPending is c with the queue ps.
func withPending(c Context, ps ...Pending) Context {
	c = c.clone()
	c.Pending = ps
	return c
}

// permText is a permission prompt's message as the providers make it.
func permText(s string) koewire.Text {
	if s == "" {
		return koewire.Text{}
	}
	return texts.PermissionMessage(s)
}

// TestAwaitingIffQueue checks the queue's invariant over every state and
// input: after any transition the table takes, the session awaits a
// permission exactly while a request is open, and a session that is not
// active holds none.
func TestAwaitingIffQueue(t *testing.T) {
	turn := openTurnCtx.Turn
	closedTurn := Turn{Origin: koewire.TurnOriginUser, Confirmed: true, End: TurnEndFinished}
	one := []Pending{pend("Bash", "tu1", "m")}
	two := []Pending{pend("Bash", "tu1", "m"), {ToolUseID: "koecode-ask-1", Kind: PendingEngineQuestion, Tool: "AskUserQuestion", Question: &koewire.Question{}}}
	inputs := []Input{
		StartSession(), SessionConnected("x", ""), SessionFailed("e"), SessionEnded(), prompt(), UserCancelled(),
		PermissionResponded("tu1", true, false), PermissionResponded("tu1", false, false), PermissionResponded("koecode-ask-1", false, false),
		PermissionResolved("tu1", koewire.ChatPermissionOutcomeAllowed), PermissionResolved("koecode-ask-1", koewire.ChatPermissionOutcomeDenied), QuestionAnswered("koecode-ask-1", &koewire.Question{}),
		ProcessingStarted(), ProcessingFinished(), PermissionRequested("Bash", "tu1", permText("")), PermissionRequested("Edit", "tu2", permText("")),
		SubagentPermissionRequested("s", "Bash", "tu3", permText("")), CompactingStarted(), CompactingFinished(), ResponseReceived("t"),
		ToolStarted("Read"), ToolFinished("Bash", "tu1"), ToolFinished("Bash", ""), SubagentStarted("s"), SubagentStopped("s"),
		TurnInterrupted(), TurnDropped(), PromptNotSent("C1", "hola"), PromptUnacknowledged("C1"), NoTurnInAgent(), PeerMessage(), PromptAccepted("C1", "hola", phone),
	}
	for _, st := range AllStates {
		ctxs := []Context{{AgentSessionID: "a", Turn: turn}, {AgentSessionID: "a", Turn: closedTurn}}
		if st == StateAwaitingPermission {
			ctxs = []Context{withPending(ctxs[0], one...), withPending(ctxs[1], one...), withPending(ctxs[0], two...), withPending(ctxs[1], two...)}
		}
		for _, ctx := range ctxs {
			for _, in := range inputs {
				res, ok := Transition(st, in, ctx)
				if !ok {
					continue
				}
				awaiting := res.State == StateAwaitingPermission
				if open := len(res.Context.Pending) > 0; awaiting != open || (!res.State.IsActive() && open) {
					t.Errorf("%s (%d open, turn open %v) + %v: %s with %d open", st, len(ctx.Pending), ctx.Turn.Open, in, res.State, len(res.Context.Pending))
				}
				if len(res.Context.Pending) == 0 && awaiting {
					t.Errorf("%s + %v: awaiting with nothing open", st, in)
				}
			}
		}
	}
}

// None of the agent's activity while a permission is open (its start, its
// text, a tool's end) closes it: only its own resolution does.
func TestActivityNeverClosesARequest(t *testing.T) {
	stillOpen := func(t *testing.T, c Context) {
		t.Helper()
		if p, ok := c.Head(); !ok || p.ToolUseID != "tu1" || len(c.Pending) != 1 {
			t.Errorf("pending %+v, want tu1 still open", c.Pending)
		}
	}
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		okCheck(PermissionRequested("Bash", "tu1", permText("Run?")), StateAwaitingPermission, stillOpen),
		okCheck(ProcessingStarted(), StateAwaitingPermission, stillOpen),
		okCheck(ResponseReceived("text"), StateAwaitingPermission, stillOpen),
		okCheck(ToolStarted("Read"), StateAwaitingPermission, stillOpen),
		okCheck(ToolFinished("Bash", ""), StateAwaitingPermission, stillOpen),
		okCheck(ToolFinished("Bash", "tu9"), StateAwaitingPermission, stillOpen),
		okCheck(PermissionResolved("tu1", koewire.ChatPermissionOutcomeAllowed), StateProcessing, noPermission),
	}))
}

// Three requests are all kept and closed in any order, each by its own id,
// and the oldest open one is the one shown.
func TestQueueKeepsEveryRequest(t *testing.T) {
	head := func(id string, n int) func(t *testing.T, c Context) {
		return func(t *testing.T, c Context) {
			t.Helper()
			if p, ok := c.Head(); !ok || p.ToolUseID != id || len(c.Pending) != n {
				t.Errorf("pending %+v, want head %s of %d", c.Pending, id, n)
			}
		}
	}
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		okCheck(PermissionRequested("Bash", "tu1", permText("a")), StateAwaitingPermission, head("tu1", 1)),
		okCheck(PermissionRequested("Edit", "tu2", permText("b")), StateAwaitingPermission, head("tu1", 2)),
		okCheck(PermissionRequested("Write", "tu3", permText("c")), StateAwaitingPermission, head("tu1", 3)),
		okCheck(PermissionResponded("tu2", true, false), StateAwaitingPermission, head("tu1", 2)),
		okCheck(PermissionResponded("tu1", false, false), StateAwaitingPermission, head("tu3", 1)),
		okCheck(PermissionResolved("tu3", koewire.ChatPermissionOutcomeAllowed), StateProcessing, noPermission),
	}))
}

// TestClosedOutcomes checks the outcome each close gives the requests it
// closes, which the chat items show.
func TestClosedOutcomes(t *testing.T) {
	two := withPending(openTurnCtx, pend("Bash", "tu1", ""), pend("Edit", "tu2", ""))
	cases := []struct {
		name string
		ev   Input
		want map[string]koewire.ChatPermissionOutcome
	}{
		{"allowed", PermissionResponded("tu2", true, false), map[string]koewire.ChatPermissionOutcome{"tu2": koewire.ChatPermissionOutcomeAllowed}},
		{"allowed always", PermissionResponded("tu1", true, true), map[string]koewire.ChatPermissionOutcome{"tu1": koewire.ChatPermissionOutcomeAllowedAlways}},
		{"denied", PermissionResponded("tu1", false, false), map[string]koewire.ChatPermissionOutcome{"tu1": koewire.ChatPermissionOutcomeDenied}},
		{"resolved granted", PermissionResolved("tu1", koewire.ChatPermissionOutcomeAllowed), map[string]koewire.ChatPermissionOutcome{"tu1": koewire.ChatPermissionOutcomeAllowed}},
		{"resolved denied", PermissionResolved("tu2", koewire.ChatPermissionOutcomeDenied), map[string]koewire.ChatPermissionOutcome{"tu2": koewire.ChatPermissionOutcomeDenied}},
		{"cancel", UserCancelled(), map[string]koewire.ChatPermissionOutcome{"tu1": koewire.ChatPermissionOutcomeDenied, "tu2": koewire.ChatPermissionOutcomeDenied}},
		{"session end", SessionEnded(), map[string]koewire.ChatPermissionOutcome{"tu1": koewire.ChatPermissionOutcomeDenied, "tu2": koewire.ChatPermissionOutcomeDenied}},
		{"activity", ResponseReceived("t"), map[string]koewire.ChatPermissionOutcome{}},
	}
	for _, c := range cases {
		res, ok := Transition(StateAwaitingPermission, c.ev, two)
		if !ok {
			t.Fatalf("%s: refused", c.name)
		}
		got := map[string]koewire.ChatPermissionOutcome{}
		for _, cl := range res.Closed {
			got[cl.ToolUseID] = cl.Outcome
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: closed %v, want %v", c.name, got, c.want)
		}
	}
}

// The turn record keeps the prompts the agent took within it, by message
// id: a typed prompt counts once the agent names it (other work of the
// agent confirms the turn but takes no prompt), and a mixed turn takes the
// next one too. A request refused within the
// turn marks it denied; the signal reads both (turnEndedOf).
func TestTurnRecordTakesMessageIDs(t *testing.T) {
	run := func(st State, c Context, ins ...Input) (State, Context) {
		t.Helper()
		for _, in := range ins {
			res, ok := Transition(st, in, c)
			if !ok {
				t.Fatalf("%s refused in %s", in, st)
			}
			st, c = res.State, res.Context
		}
		return st, c
	}
	idle := Context{AgentSessionID: "a"}

	st, c := run(StateReady, idle, PromptTyped(koewire.TurnOriginBackground, "M1", "hola", provenance.Digest()))
	if c.Turn.Took("M1") || len(c.Turn.Taken()) != 0 {
		t.Fatalf("typed, not taken yet: %+v", c.Turn)
	}
	st, c = run(st, c, AgentStarted("M1", "hola"), PromptAccepted("U2", "y esto", provenance.Device("d", "iPhone")))
	if !slices.Equal(c.Turn.Taken(), []string{"M1", "U2"}) || !c.Turn.Mixed {
		t.Fatalf("mixed turn: %+v", c.Turn)
	}
	_, c = run(st, c, ProcessingFinished())
	if e := turnEndedOf("s", c.Turn); !slices.Equal(e.MessageIDs, []string{"M1", "U2"}) || e.Outcome != OutcomeFinished {
		t.Fatalf("signal %+v", e)
	}

	// Confirmed by a tool (a subagent's, the work before), with no id
	// named: the typed prompt is not taken.
	st, c = run(StateReady, idle, PromptTyped(koewire.TurnOriginBackground, "M3", "otra", provenance.Digest()), ToolStarted("Bash"))
	if !c.Turn.Confirmed || c.Turn.Took("M3") || len(c.Turn.Taken()) != 0 {
		t.Fatalf("confirmed turn: %+v", c.Turn)
	}
	st, c = run(st, c, PermissionRequested("Bash", "tu1", koewire.Text{}), PermissionResponded("tu1", false, false), ProcessingFinished())
	if st != StateReady || !c.Turn.Denied {
		t.Fatalf("denied: %s %+v", st, c.Turn)
	}
	if e := turnEndedOf("s", c.Turn); e.Outcome != OutcomeDenied {
		t.Fatalf("signal %+v", e)
	}
	// Claude Code aborts the turn after a denial, as an interrupt: still
	// denied.
	st, c = run(StateReady, idle, PromptTyped(koewire.TurnOriginUser, "M4", "borra", provenance.Digest()), ToolStarted("Bash"),
		PermissionRequested("Bash", "tu2", koewire.Text{}), PermissionResponded("tu2", false, false), TurnInterrupted())
	if e := turnEndedOf("s", c.Turn); st != StateReady || e.Outcome != OutcomeDenied {
		t.Fatalf("aborted after a denial: %s %+v", st, e)
	}
	// A turn the user cancels ends interrupted, also after a denial and
	// with the cancel's own denials.
	st, c = run(StateReady, idle, PromptTyped(koewire.TurnOriginUser, "M5", "otra", provenance.Digest()), ToolStarted("Bash"),
		PermissionRequested("Bash", "tu3", koewire.Text{}), PermissionResponded("tu3", false, false), ToolStarted("Bash"),
		PermissionRequested("Bash", "tu4", koewire.Text{}), UserCancelled(), TurnInterrupted())
	if e := turnEndedOf("s", c.Turn); st != StateReady || e.Outcome != OutcomeInterrupted {
		t.Fatalf("cancelled: %s %+v", st, e)
	}

	// The agent's own start of a turn the engine did not type names none.
	_, c = run(StateReady, idle, AgentStarted("", "typed in the terminal"), ProcessingFinished())
	if e := turnEndedOf("s", c.Turn); len(e.MessageIDs) != 0 || e.Origin != koewire.TurnOriginUser {
		t.Fatalf("signal %+v", e)
	}
}

// A new conversation of the agent (another id) while a turn the engine
// typed was never taken ends that turn as not sent: the agent will never
// end it, and the session stayed processing for ever. A turn the agent
// took goes on. Two starts are no new conversation, and leave the turn the
// engine typed open: a compaction's (its summary applied, maybe turns
// after it started, under the same id or a new one), and the same
// conversation's again (the CLI restarted its renderer in the same
// process), whose input box may hold the prompt.
func TestNewConversationEndsATurnTheAgentNeverTook(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ignored(SessionConnected("agent-123", provider.SourceCompact), StateProcessing),
		ignored(SessionConnected("agent-789", provider.SourceCompact), StateProcessing),
		ignored(SessionConnected("agent-123", provider.SourceResume), StateProcessing),
		okCheck(SessionConnected("agent-456", provider.SourceResume), StateReady, func(t *testing.T, c Context) {
			if c.Turn.Open || c.Turn.End != TurnEndNotSent || c.AgentSessionID != "agent-456" {
				t.Errorf("turn %+v, agent %q", c.Turn, c.AgentSessionID)
			}
		}),
		ok(prompt(), StateProcessing),
		okCheck(SessionConnected("agent-999", provider.SourceClear), StateReady, func(t *testing.T, c Context) {
			if c.Turn.Open || c.Turn.End != TurnEndNotSent {
				t.Errorf("turn %+v", c.Turn)
			}
		}),
		ok(prompt(), StateProcessing),
		ok(ProcessingStarted(), StateProcessing),
		ignored(SessionConnected("agent-1000", provider.SourceResume), StateProcessing),
	}))
}

func TestFirstConversationIDDuringSubmit(t *testing.T) {
	run(t, []step{
		ok(StartSession(), StateStarting),
		ok(SessionConnected("", ""), StateReady),
		ok(prompt(), StateProcessing),
		okCheck(SessionConnected("first", ""), StateProcessing, func(t *testing.T, c Context) {
			if c.AgentSessionID != "first" || !c.Turn.Open || c.Turn.PromptID != "C1" {
				t.Fatalf("lost initial turn: %+v", c.Turn)
			}
		}),
		ok(SessionConnected("second", provider.SourceClear), StateReady),
	})
}
