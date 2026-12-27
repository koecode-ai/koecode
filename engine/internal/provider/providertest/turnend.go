// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
)

// TurnEndReply is the part of a reply the agent of CheckTurnEnd writes
// and leaves open when its turn ends.
const TurnEndReply = "Let me run the two commands."

// TurnEnd is how CheckTurnEnd drives a provider's sessions.
type TurnEnd struct {
	// Open is a session, ready for a prompt, whose agent plays this turn
	// on the next one:
	//
	//  1. it writes TurnEndReply, a reply it never completes;
	//  2. it starts a tool and finishes it;
	//  3. it starts two more tools, which it leaves open;
	//  4. when Subagents, it starts a subagent, which it leaves running;
	//  5. it ends its turn (normally, not cancelled);
	//  6. it reports the end of the first tool left open, late;
	//  7. it sends what the session reports as an event of kind After.
	Open func(t *testing.T) provider.Session
	// Subagents: the agent has subagents (step 4).
	Subagents bool
	// Closing are the kinds of the provider's own events of the end, in
	// order, between the replies and the tools (agentkit.Turn.End): the
	// files a turn modified.
	Closing []provider.EventKind
	// After is the kind of the event step 7 gives: once it comes, the late
	// end of step 6 was handled.
	After provider.EventKind
	// Late, when set, makes the agent play steps 6 and 7, once the turn's
	// end was read: an agent whose end of a turn is a call's answer (ACP's
	// session/prompt) and not a message in the stream would otherwise race
	// its later messages with the session's handling of that answer.
	Late func(t *testing.T, s provider.Session)
}

// CheckTurnEnd checks that a turn ends the same way for every provider
// (agentkit.Turn.End): the reply left open is handed with what came, the
// provider's own closing events follow, each tool left open is finished
// as failed in the order they started, the subagent keeps
// running, and the turn ends once; a tool that finished before the end
// gets no second end, and the agent's late end of a tool the end closed
// reports nothing.
func CheckTurnEnd(t *testing.T, r TurnEnd) {
	s := r.Open(t)
	l := NewEventLog(t, replyWait)
	l.Follow(s)
	if err := s.SendPrompt(testutil.Context(t, replyWait), provider.Prompt{Text: "Run the commands.", MessageID: "turn-end-prompt"}); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	var turn []provider.Event
	l.NextOf(func(ev provider.Event) bool {
		turn = append(turn, ev)
		return ev.Kind == provider.EvProcessingFinished
	})
	var started, finished, open []string
	for _, ev := range turn {
		switch ev.Kind {
		case provider.EvToolStarted:
			started = append(started, ev.ToolUseID)
		case provider.EvToolFinished:
			finished = append(finished, ev.ToolUseID)
		}
	}
	if len(started) != 3 || len(finished) != 3 {
		t.Fatalf("tools started %v, finished %v; want three of each", started, finished)
	}
	for _, id := range started {
		if id != finished[0] {
			open = append(open, id)
		}
	}
	// The end: from the reply handed to the turn's end.
	from := slices.IndexFunc(turn, func(ev provider.Event) bool { return ev.Kind == provider.EvResponse })
	if from < 0 {
		t.Fatalf("the open reply was never handed: %s", kindNames(turn))
	}
	end := turn[from:]
	want := []provider.EventKind{provider.EvResponse}
	want = append(want, r.Closing...)
	want = append(want, provider.EvToolFinished, provider.EvToolFinished)
	if r.Subagents && (!slices.Contains(kindsOf(turn), provider.EvSubagentStarted) || slices.Contains(kindsOf(turn), provider.EvSubagentStopped)) {
		t.Fatalf("child must outlive the parent turn: %s", kindNames(turn))
	}
	want = append(want, provider.EvProcessingFinished)
	if got := kindsOf(end); !slices.Equal(got, want) {
		t.Fatalf("the end %s, want %s", kindNames(end), names(want))
	}
	if strings.TrimSpace(end[0].Text) != TurnEndReply {
		t.Errorf("reply %q, want %q", end[0].Text, TurnEndReply)
	}
	var failed []string
	for _, ev := range end {
		if ev.Kind == provider.EvToolFinished {
			if ev.Success {
				t.Errorf("tool %s left open finished with success", ev.ToolUseID)
			}
			failed = append(failed, ev.ToolUseID)
		}
	}
	if !slices.Equal(failed, open) {
		t.Errorf("tools failed %v, want the open ones in the order they started, %v", failed, open)
	}
	// The late end of a tool already closed, and nothing else, comes
	// before the event that follows it.
	if r.Late != nil {
		r.Late(t, s)
	}
	l.NextOf(func(ev provider.Event) bool {
		switch ev.Kind {
		case provider.EvToolFinished, provider.EvToolStarted, provider.EvProcessingFinished, provider.EvResponse:
			t.Errorf("after the end: %s", kindNames([]provider.Event{ev}))
		}
		return ev.Kind == r.After
	})
}

func kindsOf(evs []provider.Event) []provider.EventKind {
	out := make([]provider.EventKind, len(evs))
	for i, ev := range evs {
		out[i] = ev.Kind
	}
	return out
}

// kindName is a readable name of the kinds CheckTurnEnd looks at.
func kindName(k provider.EventKind) string {
	switch k {
	case provider.EvResponse:
		return "response"
	case provider.EvToolStarted:
		return "tool_started"
	case provider.EvToolFinished:
		return "tool_finished"
	case provider.EvSubagentStarted:
		return "subagent_started"
	case provider.EvSubagentStopped:
		return "subagent_stopped"
	case provider.EvFilesModified:
		return "files_modified"
	case provider.EvProcessingStarted:
		return "processing_started"
	case provider.EvProcessingFinished:
		return "processing_finished"
	case provider.EvFailed:
		return "failed"
	case provider.EvEnded:
		return "ended"
	}
	return "kind " + strconv.Itoa(int(k))
}

func names(ks []provider.EventKind) string {
	var b strings.Builder
	for _, k := range ks {
		b.WriteString(" " + kindName(k))
	}
	return "[" + strings.TrimSpace(b.String()) + "]"
}

func kindNames(evs []provider.Event) string { return names(kindsOf(evs)) }
