// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// endOf is evs as short labels: kind, and the id of a reply, tool or
// subagent.
func endOf(evs []provider.Event) []string {
	var out []string
	for _, ev := range evs {
		var l string
		switch ev.Kind {
		case provider.EvResponse:
			l = "response:" + ev.ID
		case provider.EvToolFinished:
			l = "tool_finished:" + ev.ToolUseID
			if ev.Success {
				l += ":ok"
			}
		case provider.EvSubagentStopped:
			l = "subagent_stopped:" + ev.SubagentID
		case provider.EvFilesModified:
			l = "files_modified"
		case provider.EvProcessingFinished:
			l = "processing_finished"
		default:
			l = "other"
		}
		out = append(out, l)
	}
	return out
}

// A turn ends in one sequence: the replies open, the provider's own
// closing events, the tools open failed in the order they started (with
// their approval), the subagents stopped, then the end once.
func TestTurnEndSequence(t *testing.T) {
	tr := NewTurn[int](8)
	if !tr.Open("t1") || tr.Open("") || tr.ID() != "t1" {
		t.Fatalf("open: id %q", tr.ID())
	}
	tr.Replies.Append("r1", "half an answer")
	tr.Subagents.Start("kid", "")
	tr.StartTool("b", "Bash", nil, "", provider.ApprovalAuto, 1)
	tr.StartTool("a", "Read", nil, "kid", "", 2)
	tr.StartTool("c", "Edit", nil, "", "", 3)
	// A tool that ends before the turn gets no second end.
	if x := tr.FinishTool("c"); x == nil || x.Data != 3 {
		t.Fatalf("finished %+v", x)
	}
	if !tr.HasTools() {
		t.Fatal("missing open tools")
	}
	closing := func() []provider.Event { return []provider.Event{{Kind: provider.EvFilesModified}} }
	evs := tr.End(closing, provider.Event{Kind: provider.EvProcessingFinished, Reason: "end_turn"})
	want := []string{"response:r1", "files_modified", "tool_finished:b", "tool_finished:a", "subagent_stopped:kid", "processing_finished"}
	if got := endOf(evs); !slices.Equal(got, want) {
		t.Fatalf("end %q, want %q", got, want)
	}
	if evs[2].Approval != provider.ApprovalAuto || evs[3].SubagentID != "kid" || evs[5].Reason != "end_turn" {
		t.Fatalf("fields lost: %+v", evs)
	}
	if tr.IsOpen() || tr.ID() != "" || tr.HasTools() {
		t.Fatal("the turn is still open")
	}
	// A second end (an agent that tells it twice) reports nothing and
	// computes no closing events.
	called := false
	if evs := tr.End(func() []provider.Event { called = true; return nil }, provider.Event{Kind: provider.EvProcessingFinished}); evs != nil || called {
		t.Fatalf("a second end: %q (closing called %v)", endOf(evs), called)
	}
	// A late end of a tool already closed is known as finished; its
	// start again starts nothing.
	if !tr.Finished("b") || tr.FinishTool("b") != nil {
		t.Fatal("a closed tool is not finished")
	}
	if _, ok := tr.StartTool("b", "Bash", nil, "", "", 0); ok {
		t.Fatal("a finished tool started again")
	}
}

// A subagent's own turn that ends fails its tools only.
func TestTurnFailToolsOfASubagent(t *testing.T) {
	tr := NewTurn[struct{}](8)
	tr.Open("")
	tr.StartTool("x", "Bash", nil, "kid", "", struct{}{})
	tr.StartTool("y", "Bash", nil, "", "", struct{}{})
	tr.StartTool("z", "Read", nil, "kid", "", struct{}{})
	if got, want := endOf(tr.FailTools("kid")), []string{"tool_finished:x", "tool_finished:z"}; !slices.Equal(got, want) {
		t.Fatalf("failed %q, want %q", got, want)
	}
	if tools := tr.Tools(); len(tools) != 1 || tools[0].ID != "y" {
		t.Fatalf("open %+v", tools)
	}
}

// The memory of finished tools is bounded, and Reset forgets the turn.
func TestTurnBoundedAndReset(t *testing.T) {
	tr := NewTurn[struct{}](4)
	tr.Open("t")
	for _, id := range []string{"1", "2", "3", "4", "5", "6"} {
		tr.StartTool(id, "Bash", nil, "", "", struct{}{})
		tr.FinishTool(id)
	}
	if tr.finished.Len() != 4 || tr.HasTools() {
		t.Fatalf("finished %d", tr.finished.Len())
	}
	tr.Subagents.Start("kid", "")
	tr.Replies.Append("r", "x")
	tr.Reset()
	if tr.IsOpen() || tr.HasTools() || tr.Replies.IsOpen("r") || tr.Subagents.Known("kid") {
		t.Fatal("Reset kept the turn")
	}
	if evs := tr.End(nil, provider.Event{Kind: provider.EvProcessingFinished}); evs != nil {
		t.Fatalf("an end with no turn: %q", endOf(evs))
	}
}
