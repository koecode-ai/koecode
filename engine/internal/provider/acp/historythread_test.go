// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestHistoryThread: a recorded turn with a thought, a plan updated twice,
// an edit and a command, played live and then replayed by session/load,
// gives the history the live chat showed: the replies by the ids they had
// before the work thread was shown, each tool call as one item by its
// toolCallId with its title, kind, locations, diff, final state and (the
// command) its output, the thought by its id with its text, and the plan
// by its id with its last entries. The same call has the same kind live
// and in the history.
func TestHistoryThread(t *testing.T) {
	old := numberedLines(1, 20)
	edited := strings.Replace(old, "line 8\n", "line eight\n", 1)
	cmdOut := "ok  \tpkg\t0.1s\n\x1b[32mPASS\x1b[0m\n"
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{Thought: "Let me "},
		{Thought: "look."},
		{Plan: json.RawMessage(`[{"content":"Edit main.go","status":"in_progress","priority":"high"},{"content":"Run the tests","status":"pending"}]`)},
		{Text: "Editing."},
		{ToolCall: &script.ToolCall{ID: "edit-1", Title: "Edit main.go", Kind: "edit", Status: "in_progress", Paths: []string{"{{cwd}}/main.go"},
			Diff: &script.Diff{Path: "{{cwd}}/main.go", OldText: &old, NewText: edited}}},
		{ToolUpdate: &script.ToolCall{ID: "edit-1", Status: "completed"}},
		{ToolCall: &script.ToolCall{ID: "run-1", Title: "go test ./...", Kind: "execute", Status: "in_progress"}},
		{ToolUpdate: &script.ToolCall{ID: "run-1", Status: "completed", Text: cmdOut}},
		{Plan: json.RawMessage(`[{"content":"Edit main.go","status":"completed","priority":"high"},{"content":"Run the tests","status":"completed"}]`)},
		{Text: "Done."},
	}}}})
	s := r.mustOpen(provider.SessionConfig{})
	conv := until(t, s, provider.EvStarted)[0].AgentSessionID
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "work", MessageID: "m0"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	items, err := s.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// The ids as the history named them before the work thread: the
	// prompt's key, and a reply on each side of the tool calls.
	key := promptKey(conv, "work", 1)
	wantIDs := []string{"m0", key + "-t1", key + "-plan", key + "-r1", "edit-1", "run-1", key + "-r2"}
	var gotIDs []string
	for _, it := range items {
		gotIDs = append(gotIDs, it.ID)
	}
	if fmt.Sprint(gotIDs) != fmt.Sprint(wantIDs) {
		t.Fatalf("history ids %v, want %v", gotIDs, wantIDs)
	}
	byID := map[string]koewire.ChatItem{}
	for _, it := range items {
		byID[it.ID] = it
	}

	// Replies: the live ids and texts.
	for _, ev := range of(evs, provider.EvResponse) {
		it := byID[ev.ID]
		if it.Kind != koewire.ChatItemKindAssistant || it.Assistant == nil || it.Assistant.Text != ev.Text {
			t.Errorf("reply %s: history %+v, live %q", ev.ID, it.Assistant, ev.Text)
		}
	}

	// Tool calls: what the live events left of each, as the session keeps
	// it (a field an event leaves out keeps the earlier one).
	for _, id := range []string{"edit-1", "run-1"} {
		var kind koewire.ChatToolKind
		var locs []koewire.ToolLocation
		var diff *koewire.Diff
		var fin provider.Event
		for _, ev := range byTool(evs, id) {
			if ev.ToolKind != "" {
				kind = ev.ToolKind
			}
			if ev.Locations != nil {
				locs = provider.ThreadLocations(ev.Locations, func(p string) string { return p })
			}
			if ev.Diff != nil {
				diff = ev.Diff
			}
			if ev.Kind == provider.EvToolFinished {
				fin = ev
			}
		}
		it := byID[id]
		tool := it.Tool
		if it.Kind != koewire.ChatItemKindTool || tool == nil {
			t.Fatalf("%s: item %+v", id, it)
		}
		if tool.ToolUseID != id || tool.Name != fin.Tool || tool.State != koewire.ChatToolStateSucceeded || !fin.Success {
			t.Errorf("%s: tool %q %q %v, live %q success %v", id, tool.ToolUseID, tool.Name, tool.State, fin.Tool, fin.Success)
		}
		if tool.Kind == nil || *tool.Kind != kind || kind == "" {
			t.Errorf("%s: history kind %v, live %q", id, tool.Kind, kind)
		}
		if !reflect.DeepEqual(tool.Locations, locs) {
			t.Errorf("%s: history locations %+v, live %+v", id, tool.Locations, locs)
		}
		if !reflect.DeepEqual(tool.Diff, diff) {
			t.Errorf("%s: history diff %+v, live %+v", id, tool.Diff, diff)
		}
		if tool.DurationMs != nil {
			t.Errorf("%s: a replay tells no times, duration %d", id, *tool.DurationMs)
		}
	}
	if edit := byID["edit-1"].Tool; *edit.Kind != koewire.ChatToolKindEdit || edit.Diff == nil || edit.Diff.FilePath != "main.go" ||
		len(edit.Diff.Hunks) != 1 || len(edit.Locations) != 1 || edit.Locations[0].Path != "main.go" || edit.Output != nil {
		t.Errorf("edit %+v", edit)
	}
	run := byID["run-1"].Tool
	fin := of(byTool(evs, "run-1"), provider.EvToolFinished)
	if *run.Kind != koewire.ChatToolKindExecute || len(fin) != 1 || fin[0].CommandOutput == nil {
		t.Fatalf("command: history %+v, live %+v", run, fin)
	}
	want := provider.OutputTail(fin[0].CommandOutput.Text)
	if run.Output == nil || !reflect.DeepEqual(*run.Output, want) || run.Output.Text != "ok  \tpkg\t0.1s\nPASS" {
		t.Errorf("command output %+v, want %+v", run.Output, want)
	}

	// The thought: its live id, its parts joined.
	var thought strings.Builder
	for _, ev := range of(evs, provider.EvThought) {
		if ev.ID != key+"-t1" {
			t.Errorf("live thought id %s", ev.ID)
		}
		thought.WriteString(ev.Text)
	}
	if th := byID[key+"-t1"]; th.Kind != koewire.ChatItemKindThought || th.Thought == nil || th.Thought.Text != thought.String() || th.Thought.Text != "Let me look." {
		t.Errorf("thought %+v, live %q", th.Thought, thought.String())
	}

	// The plan: its live id, its last entries.
	plans := of(evs, provider.EvPlan)
	if len(plans) != 2 || plans[0].ID != key+"-plan" || plans[1].ID != plans[0].ID {
		t.Fatalf("live plans %+v", plans)
	}
	if pl := byID[key+"-plan"]; pl.Kind != koewire.ChatItemKindPlan || pl.Plan == nil || !reflect.DeepEqual(pl.Plan.Entries, plans[1].Plan) {
		t.Errorf("plan %+v, live %+v", pl.Plan, plans[1].Plan)
	}
}

// replayHistory walks updates, raw session/update payloads of conversation c1,
// through a history reader for the folder /w: its items.
func replayHistory(t *testing.T, updates ...string) []koewire.ChatItem {
	t.Helper()
	r := newHistoryReader("c1", "/w", agentkit.NewHistory("s1", func(string) (string, bool) { return "", false }))
	for _, raw := range updates {
		r.walk.update(sessionUpdate(t, raw))
	}
	return r.items()
}

// TestHistoryToolUpdates: a replayed call's item follows its updates as
// live: an update without kind, locations or diff keeps them, a later diff
// replaces the earlier one, a path outside the folder is absolute, a
// failed call is failed and one never finished stays running; an update
// after the call finished is late; a command shows its output only when
// its content gives text (a terminal does not outlive its session), and
// another kind never does.
func TestHistoryToolUpdates(t *testing.T) {
	items := replayHistory(t,
		`{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"go"}}`,
		`{"sessionUpdate":"tool_call","toolCallId":"e1","title":"Edit","kind":"edit","status":"pending","locations":[{"path":"/w/a.go","line":3},{"path":"/etc/passwd"},{"path":"../../x","line":0}],"rawInput":{"file":"a.go"},
			"content":[{"type":"diff","path":"/w/a.go","oldText":"a\n","newText":"b\n"}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"e1","title":"Edit a.go","content":[{"type":"diff","path":"/w/a.go","oldText":"a\n","newText":"c\n"}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"e1","status":"failed"}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"e1","title":"late","kind":"read","status":"completed"}`,
		`{"sessionUpdate":"tool_call","toolCallId":"x1","title":"ls","kind":"execute","status":"in_progress","content":[{"type":"terminal","terminalId":"term-1"}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed"}`,
		`{"sessionUpdate":"tool_call","toolCallId":"r1","title":"Read","kind":"read","status":"in_progress"}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"r1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"file text"}}]}`,
		`{"sessionUpdate":"tool_call","toolCallId":"o1","title":"Running","status":"in_progress"}`,
	)
	tools := map[string]*koewire.ChatTool{}
	for _, it := range items {
		if it.Tool != nil {
			tools[it.ID] = it.Tool
		}
	}
	if len(tools) != 4 {
		t.Fatalf("items %+v", items)
	}
	e := tools["e1"]
	wantLocs := []koewire.ToolLocation{{Path: "a.go", Line: new(int64(3))}, {Path: "/etc/passwd"}, {Path: "/x"}}
	if e.Name != "Edit a.go" || *e.Kind != koewire.ChatToolKindEdit || e.State != koewire.ChatToolStateFailed || !reflect.DeepEqual(e.Locations, wantLocs) ||
		e.Input["file"] != "a.go" || e.Diff == nil || e.Diff.FilePath != "a.go" || e.Output != nil {
		t.Errorf("edit %+v, locations %+v", e, e.Locations)
	}
	if lines := e.Diff.Hunks[0].Lines; len(lines) != 2 || lines[1] != "+c" {
		t.Errorf("edit's diff is not the later one: %+v", e.Diff.Hunks)
	}
	for _, l := range e.Locations {
		if strings.HasPrefix(l.Path, "..") || strings.Contains(l.Path, "/../") {
			t.Errorf("location %q leaves the folder relatively", l.Path)
		}
	}
	if x := tools["x1"]; *x.Kind != koewire.ChatToolKindExecute || x.State != koewire.ChatToolStateSucceeded || x.Output != nil {
		t.Errorf("terminal command %+v", x)
	}
	if rd := tools["r1"]; *rd.Kind != koewire.ChatToolKindRead || rd.Output != nil {
		t.Errorf("read %+v", rd)
	}
	if o := tools["o1"]; o.Kind != nil || o.State != koewire.ChatToolStateRunning {
		t.Errorf("open call %+v", o)
	}
}

// TestHistoryThreadBounds: what a replay builds is bounded as the live
// chat's: a thought within provider.MaxThoughtBytes, a plan within
// provider.MaxPlanEntries, an output within provider.OutputTailBytes.
func TestHistoryThreadBounds(t *testing.T) {
	part := strings.Repeat("é", 20<<10)
	var entries []string
	for i := range 300 {
		entries = append(entries, fmt.Sprintf(`{"content":"step %d","status":"pending"}`, i))
	}
	thought := `{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":` + jsonString(part) + `}}`
	items := replayHistory(t,
		`{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"go"}}`,
		thought, thought, thought, thought,
		`{"sessionUpdate":"plan","entries":[`+strings.Join(entries, ",")+`]}`,
		`{"sessionUpdate":"tool_call","toolCallId":"x1","title":"yes","kind":"execute","status":"completed","content":[{"type":"content","content":{"type":"text","text":`+jsonString(strings.Repeat("y\n", 1<<20))+`}}]}`,
	)
	if len(items) != 4 {
		t.Fatalf("items %d", len(items))
	}
	if th := items[1].Thought; th == nil || len(th.Text) > provider.MaxThoughtBytes || len(th.Text) < provider.MaxThoughtBytes-4 || !strings.HasPrefix(part, th.Text[:100]) {
		t.Errorf("thought of %d bytes", len(th.Text))
	}
	if pl := items[2].Plan; pl == nil || len(pl.Entries) != provider.MaxPlanEntries {
		t.Errorf("plan %+v", pl)
	}
	if out := items[3].Tool.Output; out == nil || !out.Truncated || len(out.Text) > provider.OutputTailBytes {
		t.Errorf("output %+v", out)
	}
}
