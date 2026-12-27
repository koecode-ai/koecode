// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/wire/koewire"
)

// Claude Code's one table: every tool of the CLI has its kind, and any
// other is other.
func TestToolKindTable(t *testing.T) {
	cases := map[string]koewire.ChatToolKind{
		"Read":                     koewire.ChatToolKindRead,
		"Edit":                     koewire.ChatToolKindEdit,
		"Write":                    koewire.ChatToolKindEdit,
		"MultiEdit":                koewire.ChatToolKindEdit,
		"NotebookEdit":             koewire.ChatToolKindEdit,
		"Grep":                     koewire.ChatToolKindSearch,
		"Glob":                     koewire.ChatToolKindSearch,
		"Bash":                     koewire.ChatToolKindExecute,
		"WebFetch":                 koewire.ChatToolKindFetch,
		"WebSearch":                koewire.ChatToolKindFetch,
		"TodoWrite":                koewire.ChatToolKindOther,
		"Agent":                    koewire.ChatToolKindOther,
		"Task":                     koewire.ChatToolKindOther,
		"SendMessage":              koewire.ChatToolKindOther,
		"mcp__koecode__list_tasks": koewire.ChatToolKindOther,
		"read":                     koewire.ChatToolKindOther,
		"":                         koewire.ChatToolKindOther,
	}
	for tool, want := range cases {
		if got := toolKind(tool); got != want {
			t.Errorf("toolKind(%q) = %q, want %q", tool, got, want)
		}
	}
}

// The locations come from the structured path fields of the file tools'
// input only.
func TestToolLocations(t *testing.T) {
	paths := func(locs []koewire.ToolLocation) []string {
		var out []string
		for _, l := range locs {
			out = append(out, l.Path)
		}
		return out
	}
	cases := []struct {
		tool, input string
		want        []string
	}{
		{"Read", `{"file_path":"/p/a.go","offset":10}`, []string{"/p/a.go"}},
		{"Edit", `{"file_path":"/p/a.go","old_string":"x","new_string":"y"}`, []string{"/p/a.go"}},
		{"Write", `{"file_path":"b.go","content":"x"}`, []string{"b.go"}},
		{"MultiEdit", `{"file_path":"/p/c.go","edits":[]}`, []string{"/p/c.go"}},
		{"NotebookEdit", `{"notebook_path":"/p/n.ipynb","new_source":"x"}`, []string{"/p/n.ipynb"}},
		{"Grep", `{"pattern":"x","path":"/p/src"}`, []string{"/p/src"}},
		{"Grep", `{"pattern":"x"}`, nil},
		{"Glob", `{"pattern":"**/*.go","path":"/p"}`, []string{"/p"}},
		// No file of their own: what Bash runs or a web tool reads is text.
		{"Bash", `{"command":"cat /p/a.go","path":"/p"}`, nil},
		{"WebFetch", `{"url":"https://example.com","path":"/p"}`, nil},
		{"mcp__x__read", `{"file_path":"/p/a.go"}`, nil},
		{"Read", `not json`, nil},
		{"Read", ``, nil},
		{"Read", `{"file_path":7}`, nil},
	}
	for _, c := range cases {
		if got := paths(toolLocations(c.tool, json.RawMessage(c.input))); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s: locations %q, want %q", c.tool, c.input, got, c.want)
		}
	}
}

// The same call gives the same kind and the same locations live (its
// hooks, placed as the session places them) and in the history (its
// transcript line), also for a file outside the session's folder.
func TestToolLiveAndHistoryAgree(t *testing.T) {
	cwd := providertest.AbsPath("work", "p")
	calls := []struct {
		tool  string
		input map[string]any
	}{
		{"Read", map[string]any{"file_path": filepath.Join(cwd, "a.go")}},
		{"Edit", map[string]any{"file_path": filepath.Join(cwd, "src", "b.go"), "old_string": "x", "new_string": "y"}},
		{"Write", map[string]any{"file_path": providertest.AbsPath("etc", "passwd"), "content": "x"}},
		{"MultiEdit", map[string]any{"file_path": "../../x", "edits": []any{}}},
		{"NotebookEdit", map[string]any{"notebook_path": filepath.Join(cwd, "n.ipynb"), "new_source": "x"}},
		{"Grep", map[string]any{"pattern": "x", "path": filepath.Join(cwd, "src")}},
		{"Glob", map[string]any{"pattern": "*.go"}},
		{"Bash", map[string]any{"command": "ls"}},
		{"WebFetch", map[string]any{"url": "https://example.com", "prompt": "x"}},
		{"WebSearch", map[string]any{"query": "x"}},
		{"mcp__koecode__list_tasks", map[string]any{}},
	}
	tr := newTranslator(cwd)
	place := func(p string) string { return provider.RelPath(cwd, p) }
	var b strings.Builder
	var live []provider.Event
	for i, c := range calls {
		id := "toolu_" + string(rune('a'+i))
		evs := tr.Translate(hookEv(t, "PreToolUse", "tool_name", c.tool, "tool_use_id", id, "tool_input", c.input))
		if len(evs) != 1 || evs[0].Kind != provider.EvToolStarted {
			t.Fatalf("%s: live events %s", c.tool, eventKinds(evs))
		}
		live = append(live, evs[0])
		line := assistantLine(map[string]any{"type": "tool_use", "id": id, "name": c.tool, "input": c.input})
		line["uuid"] = "a-" + id
		b.WriteString(jl(t, line) + "\n")
	}
	items := ParseHistory([]byte(b.String()), "s", cwd, 100, nil)
	if len(items) != len(calls) {
		t.Fatalf("history has %d items, want %d", len(items), len(calls))
	}
	for i, it := range items {
		ev, tool := live[i], it.Tool
		if tool == nil || tool.ToolUseID != ev.ToolUseID {
			t.Fatalf("item %d = %+v, want the call %s", i, it, ev.ToolUseID)
		}
		if tool.Kind == nil || *tool.Kind != ev.ToolKind || ev.ToolKind != toolKind(calls[i].tool) {
			t.Errorf("%s: history kind %v, live %q", calls[i].tool, tool.Kind, ev.ToolKind)
		}
		var want []koewire.ToolLocation
		if ev.Locations != nil {
			want = provider.ThreadLocations(ev.Locations, place)
		}
		if len(want) == 0 {
			want = nil
		}
		if !reflect.DeepEqual(tool.Locations, want) {
			t.Errorf("%s: history locations %+v, live %+v", calls[i].tool, tool.Locations, want)
		}
		for _, l := range tool.Locations {
			if strings.HasPrefix(l.Path, "..") || strings.Contains(filepath.ToSlash(l.Path), "/../") {
				t.Errorf("%s: location %q climbs out of the folder", calls[i].tool, l.Path)
			}
		}
	}
	if got := items[0].Tool.Locations; len(got) != 1 || got[0].Path != "a.go" {
		t.Errorf("Read inside the folder: %+v, want a.go", got)
	}
	if got := items[2].Tool.Locations; len(got) != 1 || got[0].Path != providertest.AbsPath("etc", "passwd") {
		t.Errorf("Write outside the folder: %+v, want it absolute", got)
	}
	if got := items[3].Tool.Locations; len(got) != 1 || !filepath.IsAbs(got[0].Path) {
		t.Errorf("MultiEdit of ../../x: %+v, want it absolute", got)
	}
}

// A tool's finish and its denial carry its kind and locations too, and an
// Edit's diff names its file relative to the folder.
func TestToolFinishCarriesTheThread(t *testing.T) {
	cwd := providertest.AbsPath("work", "p")
	tr := newTranslator(cwd)
	file := filepath.Join(cwd, "a.go")
	response := map[string]any{"structuredPatch": []any{map[string]any{"oldStart": 1, "oldLines": 1, "newStart": 1, "newLines": 1,
		"lines": []string{"-x", "+y"}}}}
	evs := tr.Translate(hookEv(t, "PostToolUse", "tool_name", "Edit", "tool_use_id", "T1",
		"tool_input", map[string]any{"file_path": file, "old_string": "x", "new_string": "y"}, "tool_response", response))
	if eventKinds(evs) != "toolEnd,files" {
		t.Fatalf("events %s", eventKinds(evs))
	}
	e := evs[0]
	if e.ToolKind != koewire.ChatToolKindEdit || len(e.Locations) != 1 || e.Locations[0].Path != file {
		t.Errorf("finish: kind %q, locations %+v", e.ToolKind, e.Locations)
	}
	if e.Diff == nil || e.Diff.FilePath != "a.go" {
		t.Errorf("diff = %+v, want a.go", e.Diff)
	}
	if f := evs[1].Files; len(f) != 1 || f[0].Path != "a.go" || f[0].Additions != 1 || f[0].Deletions != 1 {
		t.Errorf("files = %+v", f)
	}
	outside := providertest.AbsPath("etc", "hosts")
	evs = tr.Translate(hookEv(t, "PostToolUse", "tool_name", "Edit", "tool_use_id", "T2",
		"tool_input", map[string]any{"file_path": outside}, "tool_response", response))
	if d := evs[0].Diff; d == nil || d.FilePath != outside {
		t.Errorf("diff outside the folder = %+v, want %s", d, outside)
	}
	evs = tr.Translate(hookEv(t, "PermissionDenied", "tool_name", "Bash", "tool_use_id", "T3",
		"tool_input", map[string]any{"command": "rm -rf /"}, "reason", "no"))
	if len(evs) != 1 || evs[0].ToolKind != koewire.ChatToolKindExecute || evs[0].Locations != nil {
		t.Errorf("denial = %+v", evs)
	}
}

// A Bash call's output is its result's stdout and stderr, whole and with
// no exit status; any other tool, or a result without them, has none.
func TestCommandOutput(t *testing.T) {
	cases := []struct {
		tool, result string
		want         *string
	}{
		{"Bash", `{"stdout":"a\nb","stderr":"warn","interrupted":false}`, new("a\nb\nwarn")},
		{"Bash", `{"stdout":"a\n","stderr":"warn"}`, new("a\nwarn")},
		{"Bash", `{"stdout":"only","stderr":""}`, new("only")},
		{"Bash", `{"stdout":"","stderr":"err"}`, new("err")},
		{"Bash", `{"stdout":"","stderr":"","backgroundTaskId":"b1"}`, new("")},
		// A failed call's result is the CLI's error text: nothing is read
		// from it.
		{"Bash", `"Error: Exit code 1\nboom"`, nil},
		{"Bash", `{"interrupted":true}`, nil},
		{"Bash", ``, nil},
		{"Bash", `not json`, nil},
		{"Read", `{"stdout":"x"}`, nil},
		{"mcp__x__run", `{"stdout":"x"}`, nil},
	}
	for _, c := range cases {
		got := commandOutput(c.tool, json.RawMessage(c.result))
		switch {
		case c.want == nil && got != nil:
			t.Errorf("%s %s: output %+v, want none", c.tool, c.result, got)
		case c.want != nil && (got == nil || got.Text != *c.want || got.ExitCode != nil || got.Signal != ""):
			t.Errorf("%s %s: output %+v, want %q", c.tool, c.result, got, *c.want)
		}
	}
}

// The live chat and the history show a Bash call's output the same: its
// tail with no exit code. The hook's duration_ms is the call's duration.
func TestBashOutputLiveAndHistory(t *testing.T) {
	cwd := providertest.AbsPath("work", "p")
	var printed strings.Builder
	for i := range 100 {
		printed.WriteString("line " + strconv.Itoa(i) + "\n")
	}
	result := map[string]any{"stdout": printed.String() + "\x1b[31mred\x1b[0m", "stderr": "warning: x",
		"interrupted": false, "isImage": false, "noOutputExpected": false}
	input := map[string]any{"command": "make", "description": "Build"}

	evs := newTranslator(cwd).Translate(hookEv(t, "PostToolUse", "tool_name", "Bash", "tool_use_id", "toolu_run",
		"tool_input", input, "tool_response", result, "duration_ms", 1234))
	if len(evs) != 1 || evs[0].Kind != provider.EvToolFinished {
		t.Fatalf("live events %s", eventKinds(evs))
	}
	live := evs[0]
	if live.CommandOutput == nil || live.CommandOutput.ExitCode != nil || live.Duration == nil || *live.Duration != 1234*time.Millisecond {
		t.Fatalf("live output %+v, duration %v", live.CommandOutput, live.Duration)
	}
	shown := live.CommandOutput.Shown()
	if !shown.Truncated || shown.ExitCode != nil || !strings.HasSuffix(shown.Text, "red\nwarning: x") ||
		strings.Count(shown.Text, "\n") != provider.OutputTailLines-1 {
		t.Fatalf("live output shown = %+v", shown)
	}
	failed := newTranslator(cwd).Translate(hookEv(t, "PostToolUseFailure", "tool_name", "Bash", "tool_use_id", "toolu_bad",
		"tool_input", input, "error", "Exit code 2", "duration_ms", 7))
	if f := failed[0]; f.CommandOutput != nil || f.Duration == nil || *f.Duration != 7*time.Millisecond {
		t.Fatalf("failed call: output %+v, duration %v", f.CommandOutput, f.Duration)
	}

	use := func(id, name string, in map[string]any) map[string]any {
		return map[string]any{"type": "tool_use", "id": id, "name": name, "input": in}
	}
	res := func(id string, isError bool, content string) map[string]any {
		return map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": isError, "content": content}
	}
	lines := []map[string]any{
		assistantLine(use("toolu_run", "Bash", input)),
		userLine([]any{res("toolu_run", false, "the text the model saw")}, "toolUseResult", result),
		assistantLine(use("toolu_bad", "Bash", input)),
		userLine([]any{res("toolu_bad", true, "Exit code 2")}, "toolUseResult", "Error: Exit code 2"),
		assistantLine(use("toolu_read", "Read", map[string]any{"file_path": filepath.Join(cwd, "a.go")})),
		userLine([]any{res("toolu_read", false, "package a")}, "toolUseResult", map[string]any{"stdout": "x"}),
		assistantLine(use("toolu_no", "Bash", input)),
		userLine([]any{res("toolu_no", true, "The user doesn't want to proceed with this tool use.")}),
		assistantLine(use("toolu_open", "Bash", input)),
	}
	var b strings.Builder
	for i, l := range lines {
		l["uuid"] = "l" + strconv.Itoa(i)
		b.WriteString(jl(t, l) + "\n")
	}
	tools := map[string]*koewire.ChatTool{}
	for _, it := range ParseHistory([]byte(b.String()), "s", cwd, 100, nil) {
		if it.Tool != nil {
			tools[it.ID] = it.Tool
		}
	}
	if got := tools["toolu_run"]; got == nil || !reflect.DeepEqual(got.Output, shown) {
		t.Errorf("history output %+v, want the live one %+v", got, shown)
	}
	if got := tools["toolu_bad"]; got == nil || got.State != koewire.ChatToolStateFailed ||
		!reflect.DeepEqual(got.Output, (*provider.CommandOutput)(nil).Shown()) {
		t.Errorf("failed command: %+v, want an empty output", got)
	}
	for _, id := range []string{"toolu_read", "toolu_no", "toolu_open"} {
		if got := tools[id]; got == nil || got.Output != nil {
			t.Errorf("%s: %+v, want no output", id, got)
		}
	}
}

// todos is a TodoWrite input.
func todos(items ...[3]string) map[string]any {
	var list []any
	for _, it := range items {
		td := map[string]any{"content": it[0], "status": it[1], "activeForm": "Doing " + it[0]}
		if it[2] != "" {
			td["priority"] = it[2]
		}
		list = append(list, td)
	}
	return map[string]any{"todos": list}
}

// A TodoWrite reads as a plan: content, status and priority, never its
// activeForm; an unknown status is pending, a todo without content is
// left out, and an input that is no list of todos is no plan.
func TestTodoPlan(t *testing.T) {
	in, _ := json.Marshal(todos([3]string{"Read", "completed", "high"}, [3]string{"Edit", "in_progress", ""},
		[3]string{"Test", "blocked", "urgent"}, [3]string{" ", "pending", ""}))
	got, ok := todoPlan("TodoWrite", in)
	want := []koewire.ChatPlanEntry{
		{Content: "Read", Status: koewire.ChatPlanEntryStatusCompleted, Priority: new(koewire.ChatPlanEntryPriorityHigh)},
		{Content: "Edit", Status: koewire.ChatPlanEntryStatusInProgress},
		{Content: "Test", Status: koewire.ChatPlanEntryStatusPending},
	}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("plan = %+v %v, want %+v", got, ok, want)
	}
	if got, ok := todoPlan("TodoWrite", json.RawMessage(`{"todos":[]}`)); !ok || got == nil || len(got) != 0 {
		t.Errorf("an empty list: %+v %v, want an empty plan", got, ok)
	}
	for _, bad := range []string{``, `{}`, `{"todos":"x"}`, `not json`} {
		if got, ok := todoPlan("TodoWrite", json.RawMessage(bad)); !ok || got != nil {
			t.Errorf("%q: %+v %v, want the plan tool with no plan", bad, got, ok)
		}
	}
	if _, ok := todoPlan("Bash", in); ok {
		t.Error("Bash read as the plan tool")
	}
}

// Live, a TodoWrite is the plan under its call's id, a subagent's carries
// its id (the session drops it), and its end shows nothing: no tool.
func TestTodoWriteLiveIsThePlan(t *testing.T) {
	tr := newTranslator(providertest.AbsPath("work", "p"))
	first := todos([3]string{"Read", "in_progress", ""}, [3]string{"Edit", "pending", ""})
	evs := tr.Translate(hookEv(t, "PreToolUse", "tool_name", "TodoWrite", "tool_use_id", "toolu_plan1", "tool_input", first))
	if len(evs) != 1 || evs[0].Kind != provider.EvPlan || evs[0].ID != "toolu_plan1" || len(evs[0].Plan) != 2 ||
		evs[0].Plan[0].Status != koewire.ChatPlanEntryStatusInProgress {
		t.Fatalf("live plan = %+v", evs)
	}
	end := tr.Translate(hookEv(t, "PostToolUse", "tool_name", "TodoWrite", "tool_use_id", "toolu_plan1", "tool_input", first,
		"tool_response", map[string]any{"oldTodos": []any{}, "newTodos": first["todos"]}))
	if eventKinds(end) != "hook" {
		t.Errorf("the plan's end: %s, want a bare hook", eventKinds(end))
	}
	sub := tr.Translate(hookEv(t, "PreToolUse", "tool_name", "TodoWrite", "tool_use_id", "toolu_sub", "tool_input", first, "agent_id", "ag1"))
	if len(sub) != 1 || sub[0].Kind != provider.EvPlan || sub[0].SubagentID != "ag1" {
		t.Errorf("a subagent's plan = %+v", sub)
	}
	bad := tr.Translate(hookEv(t, "PreToolUse", "tool_name", "TodoWrite", "tool_use_id", "toolu_bad", "tool_input", map[string]any{}))
	if eventKinds(bad) != "hook" {
		t.Errorf("an unreadable plan: %s, want a bare hook", eventKinds(bad))
	}
}

// The history gives a turn's TodoWrites one plan item, under the id of the
// turn's first one (the id the live chat's first EvPlan of the turn gives
// it) with the last one's entries; another turn's is another item, and no
// TodoWrite is a tool item.
func TestTodoWriteHistoryIsThePlan(t *testing.T) {
	cwd := providertest.AbsPath("work", "p")
	tr := newTranslator(cwd)
	calls := []struct {
		id, turn string
		input    map[string]any
	}{
		{"toolu_a", "P1", todos([3]string{"Read", "in_progress", ""}, [3]string{"Edit", "pending", "low"})},
		{"toolu_b", "P1", todos([3]string{"Read", "completed", ""}, [3]string{"Edit", "in_progress", "low"})},
		{"toolu_c", "P2", todos([3]string{"Ship", "pending", "high"})},
	}
	var b strings.Builder
	line := func(m map[string]any, uuid, turn string) {
		m["uuid"] = uuid
		if turn != "" {
			m["promptId"] = turn
		}
		b.WriteString(jl(t, m) + "\n")
	}
	res := func(id string) []any {
		return []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": "Todos have been modified successfully."}}
	}
	// The plan each turn shows live: the first EvPlan's id, the last one's
	// entries.
	type shown struct {
		id      string
		entries []koewire.ChatPlanEntry
	}
	var live []shown
	turnOf := ""
	for i, c := range calls {
		if c.turn != turnOf {
			line(userLine("prompt "+c.turn), "u"+strconv.Itoa(i), c.turn)
			turnOf = c.turn
		}
		evs := tr.Translate(hookEv(t, "PreToolUse", "tool_name", "TodoWrite", "tool_use_id", c.id, "tool_input", c.input, "prompt_id", c.turn))
		if len(evs) != 1 || evs[0].Kind != provider.EvPlan {
			t.Fatalf("live %s: %s", c.id, eventKinds(evs))
		}
		if len(live) == 0 || (i > 0 && calls[i-1].turn != c.turn) {
			live = append(live, shown{id: evs[0].ID})
		}
		live[len(live)-1].entries = provider.ThreadPlan(evs[0].Plan)
		line(assistantLine(map[string]any{"type": "tool_use", "id": c.id, "name": "TodoWrite", "input": c.input}), "a"+strconv.Itoa(i), "")
		line(userLine(res(c.id)), "r"+strconv.Itoa(i), c.turn)
	}
	var plans []shown
	for _, it := range ParseHistory([]byte(b.String()), "s", cwd, 100, nil) {
		switch it.Kind {
		case koewire.ChatItemKindPlan:
			plans = append(plans, shown{id: it.ID, entries: it.Plan.Entries})
		case koewire.ChatItemKindTool:
			t.Errorf("TodoWrite as a tool item: %+v", it.Tool)
		}
	}
	if !reflect.DeepEqual(plans, live) {
		t.Fatalf("history plans %+v, live %+v", plans, live)
	}
	if len(plans) != 2 || plans[0].id != "toolu_a" || plans[0].entries[0].Status != koewire.ChatPlanEntryStatusCompleted ||
		plans[1].id != "toolu_c" {
		t.Fatalf("history plans = %+v", plans)
	}
}

// readTestdata reads a transcript of testdata as the live watcher reads
// it (a transcriptReader, in file order), and as the history does.
func readTestdata(t *testing.T, name string) (live []TranscriptEvent, history []koewire.ChatItem) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var r transcriptReader
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			live = append(live, r.parse([]byte(line), time.Time{})...)
		}
	}
	return live, ParseHistory(data, "s", "", 100, nil)
}

// The thinking blocks of a recorded transcript (the CLI keeps only their
// signature: no text) are thoughts, live and in the history, with the same
// ids and the time from the line before each to its own.
func TestThinkingFromTheTranscript(t *testing.T) {
	cases := []struct {
		file string
		want []struct {
			id string
			ms int64
		}
	}{
		// The prompt at 22:39:58.520, the thinking at 22:40:00.195.
		{"interrupt/reply/transcript.jsonl", []struct {
			id string
			ms int64
		}{{"5f9059cc", 1675}}},
		// The prompt at 01:53:52.412, a thinking at 01:53:53.609; the
		// tool's result at 01:53:54.204, a thinking at 01:53:55.139.
		{"background/command/transcript.jsonl", []struct {
			id string
			ms int64
		}{{"2a9da4d1", 1197}, {"7e7ff1ff", 935}}},
	}
	for _, c := range cases {
		live, history := readTestdata(t, c.file)
		var thoughts []TranscriptEvent
		for _, ev := range live {
			if ev.Kind == TranscriptThought {
				thoughts = append(thoughts, ev)
			}
		}
		var items []koewire.ChatItem
		for _, it := range history {
			if it.Kind == koewire.ChatItemKindThought {
				items = append(items, it)
			}
		}
		if len(thoughts) != len(c.want) || len(items) != len(c.want) {
			t.Fatalf("%s: %d thoughts live, %d in the history, want %d", c.file, len(thoughts), len(items), len(c.want))
		}
		for i, w := range c.want {
			ev, it := thoughts[i], items[i]
			if !strings.HasPrefix(ev.ID, w.id) || !strings.HasSuffix(ev.ID, "#thought0") || ev.Text != "" ||
				ev.Took == nil || ev.Took.Milliseconds() != w.ms {
				t.Errorf("%s: live thought %d = %+v (took %v), want %s… in %d ms", c.file, i, ev, ev.Took, w.id, w.ms)
			}
			if it.ID != ev.ID || it.Thought == nil || it.Thought.Text != "" || it.Thought.DurationMs == nil ||
				*it.Thought.DurationMs != w.ms {
				t.Errorf("%s: history thought %d = %+v, want the live one %s", c.file, i, it, ev.ID)
			}
		}
	}
}

// thinkingLine is an assistant line with one thinking block, stamped at.
func thinkingLine(t *testing.T, uuid, text string, at time.Time) string {
	l := assistantLine(map[string]any{"type": "thinking", "thinking": text, "signature": "sig"})
	l["uuid"], l["timestamp"] = uuid, at.UTC().Format(time.RFC3339Nano)
	return jl(t, l) + "\n"
}

// The watcher sees a thinking block during the turn, as soon as its line
// is written: before the call the agent makes next, which comes on a line
// of its own after it.
func TestWatcherSeesThinkingDuringTheTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	appendFile(t, path, "")
	c := &collector{}
	w := WatchTranscript(path, 5*time.Millisecond, c.sink)
	defer w.Stop()
	start := time.Now().Add(time.Second)
	prompt := userLine("hola")
	prompt["uuid"], prompt["timestamp"] = "p1", start.UTC().Format(time.RFC3339Nano)
	appendFile(t, path, jl(t, prompt)+"\n"+thinkingLine(t, "th1", "let me see", start.Add(2500*time.Millisecond)))
	deadline := time.Now().Add(5 * time.Second)
	for {
		var got *TranscriptEvent
		c.mu.Lock()
		for i := range c.evs {
			if c.evs[i].Kind == TranscriptThought {
				got = &c.evs[i]
			}
		}
		c.mu.Unlock()
		if got != nil {
			if got.Text != "let me see" || got.ID != ThoughtID("th1", 0) || got.Took == nil || *got.Took != 2500*time.Millisecond {
				t.Fatalf("thought = %+v (took %v)", got, got.Took)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the watcher did not report the thinking block")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The session reports a thinking block as a whole stretch of thought,
// with its duration, and a call of the main thread reads the transcript
// first: the thought the call followed comes before it.
func TestSessionThoughtBeforeItsCall(t *testing.T) {
	s := newReplyTestSession(t)
	path := filepath.Join(t.TempDir(), "t.jsonl")
	appendFile(t, path, "")
	s.wmu.Lock()
	s.watcher = WatchTranscript(path, time.Hour, s.onTranscript)
	s.wmu.Unlock()
	start := time.Now().Add(time.Second)
	prompt := userLine("hola")
	prompt["uuid"], prompt["timestamp"] = "p1", start.UTC().Format(time.RFC3339Nano)
	appendFile(t, path, jl(t, prompt)+"\n"+thinkingLine(t, "th1", "", start.Add(1200*time.Millisecond)))
	s.OnHook(hookEv(t, "PreToolUse", "tool_name", "Bash", "tool_use_id", "T1", "tool_input", map[string]any{"command": "ls"}))
	var got []provider.Event
	for _, ev := range emitted(t, s) {
		if ev.Kind == provider.EvThought || ev.Kind == provider.EvToolStarted {
			got = append(got, ev)
		}
	}
	if len(got) != 2 || got[0].Kind != provider.EvThought || got[1].Kind != provider.EvToolStarted {
		t.Fatalf("events = %+v, want the thought, then the call", got)
	}
	th := got[0]
	if !th.ThoughtDone || th.Text != "" || th.ID != ThoughtID("th1", 0) || th.Duration == nil || *th.Duration != 1200*time.Millisecond {
		t.Fatalf("thought = %+v (duration %v)", th, th.Duration)
	}
}
