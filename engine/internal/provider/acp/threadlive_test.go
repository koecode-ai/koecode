// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// byTool are the events of tool call id, in order.
func byTool(evs []provider.Event, id string) []provider.Event {
	var out []provider.Event
	for _, ev := range evs {
		if ev.ToolUseID == id || (ev.Kind == provider.EvPermissionRequested && ev.ToolCallID == id) {
			out = append(out, ev)
		}
	}
	return out
}

// TestLiveEditDiff: an edit's diff, its kind and its locations are in the
// call's item as soon as the agent sends them: in the tool_call, or in a
// tool_call_update, before the permission request; the files the call
// changed count the + and - lines of its hunks, once each though the
// completed update gives the diff again.
func TestLiveEditDiff(t *testing.T) {
	old := numberedLines(1, 20)
	edited := strings.Replace(old, "line 8\n", "line eight\n", 1)
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{ToolCall: &script.ToolCall{ID: "t1", Title: "Edit main.go", Kind: "edit", Paths: []string{"{{cwd}}/main.go"},
			Diff: &script.Diff{Path: "{{cwd}}/main.go", OldText: &old, NewText: edited}}},
		permissionStep(`{"toolCallId":"t1","title":"Edit main.go","kind":"edit"}`, false),
		{ToolUpdate: &script.ToolCall{ID: "t1", Status: "completed", Diff: &script.Diff{Path: "{{cwd}}/main.go", OldText: &old, NewText: edited}}},
		{ToolCall: &script.ToolCall{ID: "t2", Title: "Write new.txt", Kind: "edit", Status: "in_progress"}},
		{ToolUpdate: &script.ToolCall{ID: "t2", Diff: &script.Diff{Path: "{{cwd}}/new.txt", NewText: "a\nb\n"}}},
		permissionStep(`{"toolCallId":"t2"}`, false),
		{ToolUpdate: &script.ToolCall{ID: "t2", Status: "completed"}},
		{Text: "done"},
	}}}})
	s := r.mustOpen(provider.SessionConfig{})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "edit"}); err != nil {
		t.Fatal(err)
	}

	evs := until(t, s, provider.EvPermissionRequested)
	start := of(evs, provider.EvToolStarted)
	if len(start) != 1 || start[0].ToolKind != koewire.ChatToolKindEdit || start[0].Diff == nil || start[0].Diff.FilePath != "main.go" ||
		len(start[0].Diff.Hunks) != 1 || len(start[0].Locations) != 1 || start[0].Locations[0].Path != "main.go" {
		t.Fatalf("started %+v", start)
	}
	ask := evs[len(evs)-1]
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ask.ToolUseID, Granted: true}); err != nil {
		t.Fatal(err)
	}

	evs = until(t, s, provider.EvPermissionRequested)
	t2 := byTool(evs, "t2")
	if len(t2) != 3 || t2[0].Kind != provider.EvToolStarted || t2[0].Diff != nil ||
		t2[1].Kind != provider.EvToolUpdated || t2[1].Diff == nil || !t2[1].Diff.IsNewFile || t2[1].Diff.FilePath != "new.txt" ||
		t2[2].Kind != provider.EvPermissionRequested {
		t.Fatalf("t2 before its permission %+v", t2)
	}
	ask = evs[len(evs)-1]
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ask.ToolUseID, Granted: true}); err != nil {
		t.Fatal(err)
	}
	evs = append(evs, until(t, s, provider.EvProcessingFinished)...)

	t1 := byTool(evs, "t1")
	var fin, files []provider.Event
	for _, ev := range append(t1, byTool(evs, "t2")...) {
		switch ev.Kind {
		case provider.EvToolFinished:
			fin = append(fin, ev)
		case provider.EvFilesModified:
			files = append(files, ev)
		}
	}
	if len(fin) != 2 || fin[0].Diff == nil || fin[1].Diff != nil {
		t.Fatalf("finished %+v", fin)
	}
	adds, dels := hunkCounts(fin[0].Diff)
	if len(files) != 2 || len(files[0].Files) != 1 ||
		files[0].Files[0] != (koewire.FileChange{Path: "main.go", Status: "modified", Additions: adds, Deletions: dels}) || adds != 1 || dels != 1 {
		t.Errorf("main.go's files %+v (hunks +%d -%d)", files, adds, dels)
	}
	if len(files) == 2 && (len(files[1].Files) != 1 || files[1].Files[0] != (koewire.FileChange{Path: "new.txt", Status: "added", Additions: 2})) {
		t.Errorf("new.txt's files %+v", files[1].Files)
	}
}

// TestLiveCommandOutput: a command finished gives its output, from the
// engine terminal the call embeds (with its exit code, though the agent
// released the terminal before it reported the call over, and marked
// truncated when the terminal kept only its end), else from the text of
// its content; a call that is no command gives none.
func TestLiveCommandOutput(t *testing.T) {
	terminalCall := func(id string) script.Step {
		return script.Step{Update: json.RawMessage(`{"sessionUpdate":"tool_call","toolCallId":"` + id + `","title":"Run","kind":"execute","status":"in_progress",
			"content":[{"type":"terminal","terminalId":"{{terminal}}"}]}`)}
	}
	waitRelease := []script.Step{
		{Request: &script.Request{Method: "terminal/wait_for_exit", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/release", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
	}
	var steps []script.Step
	steps = append(steps, script.Step{Request: &script.Request{Method: "terminal/create", Params: programRequest(t, []string{"pwd"}, 0, "KC_X=hello")}},
		terminalCall("t1"))
	steps = append(steps, waitRelease...)
	steps = append(steps, script.Step{ToolUpdate: &script.ToolCall{ID: "t1", Status: "completed"}},
		script.Step{Request: &script.Request{Method: "terminal/create", Params: programRequest(t, []string{"printf", "%s", "0123456789"}, 4)}},
		terminalCall("t2"))
	steps = append(steps, waitRelease...)
	steps = append(steps, script.Step{ToolUpdate: &script.ToolCall{ID: "t2", Status: "failed"}},
		script.Step{ToolCall: &script.ToolCall{ID: "t3", Title: "Run ls", Kind: "execute", Status: "in_progress"}},
		script.Step{ToolUpdate: &script.ToolCall{ID: "t3", Status: "completed", Text: "a.go\nb.go"}},
		script.Step{ToolCall: &script.ToolCall{ID: "t4", Title: "Read", Kind: "read", Status: "in_progress"}},
		script.Step{ToolUpdate: &script.ToolCall{ID: "t4", Status: "completed", Text: "contents"}},
		script.Step{Text: "done"})
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: steps}}})
	s := r.mustOpen(provider.SessionConfig{})
	evs := prompt(t, s, "run")
	fin := map[string]provider.Event{}
	for _, ev := range of(evs, provider.EvToolFinished) {
		fin[ev.ToolUseID] = ev
	}
	if c := fin["t1"].CommandOutput; c == nil || !strings.HasPrefix(c.Text, "hello:") || c.ExitCode == nil || *c.ExitCode != 3 || c.Signal != "" || c.Truncated ||
		fin["t1"].ToolKind != koewire.ChatToolKindExecute {
		t.Errorf("t1 %+v", fin["t1"])
	}
	if c := fin["t2"].CommandOutput; c == nil || c.Text != "6789" || !c.Truncated || c.ExitCode == nil || *c.ExitCode != 0 || fin["t2"].Success {
		t.Errorf("t2 %+v", c)
	}
	if c := fin["t3"].CommandOutput; c == nil || c.Text != "a.go\nb.go" || c.ExitCode != nil || c.Signal != "" {
		t.Errorf("t3 %+v", c)
	}
	if ev, ok := fin["t4"]; !ok || ev.CommandOutput != nil || ev.ToolKind != koewire.ChatToolKindRead {
		t.Errorf("t4 %+v", ev)
	}
}

// TestLivePlan: a plan update is the turn's plan, whole, under one id for
// the turn; the next turn's plan has another.
func TestLivePlan(t *testing.T) {
	plan := func(statuses ...string) script.Step {
		var es []string
		for i, st := range statuses {
			es = append(es, `{"content":"step `+string(rune('a'+i))+`","status":"`+st+`","priority":"medium"}`)
		}
		return script.Step{Plan: json.RawMessage("[" + strings.Join(es, ",") + "]")}
	}
	turn := script.Turn{Steps: []script.Step{plan("in_progress", "pending"), {Text: "working"}, plan("completed", "in_progress", "pending"), {Text: "done"}}}
	r := newRig(t, script.Script{Turns: []script.Turn{turn, turn}})
	s := r.mustOpen(provider.SessionConfig{})
	first := of(prompt(t, s, "plan"), provider.EvPlan)
	if len(first) != 2 || first[0].ID == "" || first[1].ID != first[0].ID || len(first[0].Plan) != 2 || len(first[1].Plan) != 3 {
		t.Fatalf("plans %+v", first)
	}
	if e := first[1].Plan[0]; e.Content != "step a" || e.Status != koewire.ChatPlanEntryStatusCompleted || e.Priority == nil || *e.Priority != koewire.ChatPlanEntryPriorityMedium {
		t.Errorf("entry %+v", e)
	}
	second := of(prompt(t, s, "plan"), provider.EvPlan)
	if len(second) != 2 || second[0].ID == first[0].ID || second[1].ID != second[0].ID {
		t.Errorf("next turn's plans %+v, first %s", second, first[0].ID)
	}
}

// TestLiveThoughtBeforePermission: an agent that thinks, then asks before
// it announces the call: the request ends the stretch, as the session ends
// it, so the tool call that follows sends no part that would close it
// again; the next thinking is another stretch.
func TestLiveThoughtBeforePermission(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{Thought: "Let me "},
		{Thought: "check."},
		permissionStep(`{"toolCallId":"t1","title":"Edit main.go","kind":"edit"}`, false),
		{ToolCall: &script.ToolCall{ID: "t1", Title: "Edit main.go", Kind: "edit", Status: "completed"}},
		{Thought: "Next."},
		{Text: "done"},
	}}}})
	s := r.mustOpen(provider.SessionConfig{})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvPermissionRequested)
	ask := evs[len(evs)-1]
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ask.ToolUseID, Granted: true}); err != nil {
		t.Fatal(err)
	}
	evs = append(evs, until(t, s, provider.EvProcessingFinished)...)

	type part struct {
		id, text string
		done     bool
	}
	var got []part
	for _, ev := range of(evs, provider.EvThought) {
		got = append(got, part{ev.ID, ev.Text, ev.ThoughtDone})
	}
	// No part closes the first stretch after the request; the second ends
	// with the reply.
	if len(got) != 4 || got[0] != (part{got[0].id, "Let me ", false}) || got[1] != (part{got[0].id, "check.", false}) ||
		got[2] != (part{got[2].id, "Next.", false}) || got[3] != (part{got[2].id, "", true}) {
		t.Fatalf("thought parts %+v", got)
	}
	if !strings.HasSuffix(got[0].id, "-t1") || !strings.HasSuffix(got[2].id, "-t2") {
		t.Errorf("stretch ids %s, %s", got[0].id, got[2].id)
	}
}
