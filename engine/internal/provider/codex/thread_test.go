// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/wire/koewire"
)

// jsonStr is s as a JSON string.
func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// threadItem is a thread item read from its JSON.
func threadItem(t *testing.T, raw string) protocol.ThreadItem {
	t.Helper()
	var it protocol.ThreadItem
	if err := json.Unmarshal([]byte(raw), &it); err != nil {
		t.Fatal(err)
	}
	return it
}

// Codex's one table of kinds: a command executes, a file change edits, a
// web search fetches, any other tool item is other.
func TestToolKindTable(t *testing.T) {
	for typ, want := range map[string]koewire.ChatToolKind{
		protocol.ThreadItemTypeCommandExecution: koewire.ChatToolKindExecute,
		protocol.ThreadItemTypeFileChange:       koewire.ChatToolKindEdit,
		protocol.ThreadItemTypeWebSearch:        koewire.ChatToolKindFetch,
		protocol.ThreadItemTypeMcpToolCall:      koewire.ChatToolKindOther,
		protocol.ThreadItemTypeDynamicToolCall:  koewire.ChatToolKindOther,
		"somethingNew":                          koewire.ChatToolKindOther,
	} {
		if got := toolKind(typ); got != want {
			t.Errorf("toolKind(%s) = %s, want %s", typ, got, want)
		}
	}
	// The engine's names of Codex's own tools are their items' types, so
	// a call known only by its name (a reviewer's denial) gets its kind.
	for name, typ := range map[string]string{ToolCommand: protocol.ThreadItemTypeCommandExecution,
		ToolFileChange: protocol.ThreadItemTypeFileChange, ToolWebSearch: protocol.ThreadItemTypeWebSearch} {
		if name != typ {
			t.Errorf("tool %s is not its item's type %s", name, typ)
		}
	}
}

// The locations of a tool item come from its structured fields: a file
// change's paths (a move's new path too), a command's folder when it is
// not the session's own; nothing else names one.
func TestToolLocations(t *testing.T) {
	cwd := recDir
	rel := func(p string) string { return provider.RelPath(cwd, p) }
	in, other := filepath.Join(cwd, "a.go"), providertest.AbsPath("etc", "passwd")
	for _, c := range []struct {
		name, item string
		want       []string
	}{
		{"edit", `{"type":"fileChange","id":"f","status":"completed","changes":[` +
			`{"path":` + jsonStr(in) + `,"kind":{"type":"update","move_path":null},"diff":""},` +
			`{"path":"b.go","kind":{"type":"update","move_path":"c.go"},"diff":""},` +
			`{"path":` + jsonStr(other) + `,"kind":{"type":"add"},"diff":"x"}]}`,
			[]string{in, "b.go", "c.go", other}},
		{"command in the folder", `{"type":"commandExecution","id":"c","command":"ls","cwd":` + jsonStr(cwd) + `,"commandActions":[],"status":"completed"}`, nil},
		{"command elsewhere", `{"type":"commandExecution","id":"c","command":"ls","cwd":` + jsonStr(filepath.Dir(other)) + `,"commandActions":[],"status":"completed"}`,
			[]string{filepath.Dir(other)}},
		{"web search", `{"type":"webSearch","id":"w","query":"go"}`, nil},
		{"mcp", `{"type":"mcpToolCall","id":"m","server":"s","tool":"t","status":"completed","arguments":{"path":"x"}}`, nil},
	} {
		var got []string
		for _, l := range toolLocations(threadItem(t, c.item), rel) {
			got = append(got, l.Path)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: locations %q, want %q", c.name, got, c.want)
		}
	}
}

// liveAndHistory plays items (each a thread item's JSON, completed) live
// through a mapper, in a turn, and reads them as a history: the live
// events and the history's items.
func liveAndHistory(t *testing.T, items ...string) ([]provider.Event, []koewire.ChatItem) {
	t.Helper()
	m := newRecMapper()
	var evs []provider.Event
	h := func(method, params string) {
		for _, ev := range m.handle(method, json.RawMessage(params)) {
			evs = append(evs, ev.Event)
		}
	}
	h("turn/started", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`)
	var entries []protocol.ThreadItemEntry
	for i, it := range items {
		ms := int64(1000 * (i + 1))
		var started map[string]any
		_ = json.Unmarshal([]byte(it), &started)
		if _, ok := started["status"]; ok {
			started["status"] = "inProgress"
		}
		s, _ := json.Marshal(started)
		h("item/started", `{"threadId":"{{thread}}","turnId":"t1","startedAtMs":`+jsonNum(ms)+`,"item":`+string(s)+`}`)
		h("item/completed", `{"threadId":"{{thread}}","turnId":"t1","completedAtMs":`+jsonNum(ms+250)+`,"item":`+it+`}`)
		e := entry(t, ms, it)
		e.CompletedAtMs = new(ms + 250)
		entries = append(entries, e)
	}
	h("turn/completed", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"completed"}}`)
	return evs, historyItems(entries, "s1", m.rel, nil)
}

func jsonNum(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// toolItem is the history's tool item id.
func toolItem(t *testing.T, items []koewire.ChatItem, id string) *koewire.ChatTool {
	t.Helper()
	for _, it := range items {
		if it.ID == id && it.Tool != nil {
			return it.Tool
		}
	}
	t.Fatalf("no tool %s in the history %+v", id, items)
	return nil
}

// The same call gets the same kind and locations live (each of its
// events) and in the history, where a path outside the session's folder
// is absolute and never has a "..".
func TestToolLiveAndHistoryAgree(t *testing.T) {
	cwd := recDir
	outside := providertest.AbsPath("etc", "passwd")
	evs, items := liveAndHistory(t,
		`{"type":"commandExecution","id":"c1","command":"ls","cwd":`+jsonStr(cwd)+`,"commandActions":[],"status":"completed","exitCode":0}`,
		`{"type":"commandExecution","id":"c2","command":"ls","cwd":`+jsonStr(filepath.Dir(outside))+`,"commandActions":[],"status":"completed","exitCode":0}`,
		`{"type":"fileChange","id":"f1","status":"completed","changes":[`+
			`{"path":`+jsonStr(filepath.Join(cwd, "a.go"))+`,"kind":{"type":"update","move_path":null},"diff":""},`+
			`{"path":`+jsonStr(outside)+`,"kind":{"type":"update","move_path":null},"diff":""},`+
			`{"path":"../../x","kind":{"type":"add"},"diff":"x"}]}`,
		`{"type":"webSearch","id":"w1","query":"go"}`,
		`{"type":"mcpToolCall","id":"m1","server":"s","tool":"t","status":"completed","arguments":{}}`,
	)
	rel := func(p string) string { return provider.RelPath(cwd, p) }
	seen := map[string]int{}
	for _, ev := range evs {
		if ev.Kind != provider.EvToolStarted && ev.Kind != provider.EvToolFinished {
			continue
		}
		seen[ev.ToolUseID]++
		tool := toolItem(t, items, ev.ToolUseID)
		if tool.Kind == nil || *tool.Kind != ev.ToolKind {
			t.Errorf("%s: kind live %s, history %v", ev.ToolUseID, ev.ToolKind, tool.Kind)
		}
		var live []koewire.ToolLocation
		if len(ev.Locations) > 0 {
			live = provider.ThreadLocations(ev.Locations, rel)
		}
		if !reflect.DeepEqual(live, tool.Locations) {
			t.Errorf("%s: locations live %+v, history %+v", ev.ToolUseID, live, tool.Locations)
		}
	}
	if len(seen) != 5 {
		t.Fatalf("tools seen live %v", seen)
	}
	want := map[string]koewire.ChatToolKind{"c1": koewire.ChatToolKindExecute, "c2": koewire.ChatToolKindExecute, "f1": koewire.ChatToolKindEdit,
		"w1": koewire.ChatToolKindFetch, "m1": koewire.ChatToolKindOther}
	for id, k := range want {
		if got := toolItem(t, items, id); *got.Kind != k {
			t.Errorf("%s: kind %s, want %s", id, *got.Kind, k)
		}
	}
	f1 := toolItem(t, items, "f1").Locations
	var paths []string
	for _, l := range f1 {
		paths = append(paths, l.Path)
		if strings.HasPrefix(l.Path, "..") || strings.Contains(filepath.ToSlash(l.Path), "/../") {
			t.Errorf("a location with ..: %q", l.Path)
		}
	}
	if want := []string{"a.go", outside, filepath.Clean(filepath.Join(cwd, "../../x"))}; !reflect.DeepEqual(paths, want) {
		t.Errorf("file change locations %q, want %q", paths, want)
	}
	if l := toolItem(t, items, "c1").Locations; l != nil {
		t.Errorf("a command in the session's folder names it: %+v", l)
	}
}

// A finished command gives its aggregatedOutput whole and its exitCode,
// and every call the duration Codex measured when it gave one; a call
// without one leaves it to the session's clock, and no other item has an
// output.
func TestToolOutputAndDuration(t *testing.T) {
	evs, items := liveAndHistory(t,
		`{"type":"commandExecution","id":"c1","command":"make","cwd":`+jsonStr(recDir)+`,"commandActions":[],"status":"failed","exitCode":2,"durationMs":1500,"aggregatedOutput":"\u001b[31mbuild\r\nerror\n"}`,
		`{"type":"commandExecution","id":"c2","command":"true","cwd":`+jsonStr(recDir)+`,"commandActions":[],"status":"completed","exitCode":0,"aggregatedOutput":null}`,
		`{"type":"mcpToolCall","id":"m1","server":"s","tool":"t","status":"completed","arguments":{},"durationMs":30,"result":{"content":[]}}`,
		`{"type":"fileChange","id":"f1","status":"completed","changes":[{"path":"a.go","kind":{"type":"add"},"diff":"x\n"}]}`,
	)
	type want struct {
		out  *provider.CommandOutput
		dur  *int64
		hist *int64
	}
	wants := map[string]want{
		"c1": {&provider.CommandOutput{Text: "\x1b[31mbuild\r\nerror\n", ExitCode: new(int64(2))}, new(int64(1500)), new(int64(1500))},
		"c2": {&provider.CommandOutput{ExitCode: new(int64(0))}, nil, new(int64(250))},
		"m1": {nil, new(int64(30)), new(int64(30))},
		"f1": {nil, nil, new(int64(250))},
	}
	finished := ofKind(evs, provider.EvToolFinished)
	if len(finished) != len(wants) {
		t.Fatalf("finished %+v", finished)
	}
	for _, ev := range finished {
		w := wants[ev.ToolUseID]
		if !reflect.DeepEqual(ev.CommandOutput, w.out) {
			t.Errorf("%s: output %+v, want %+v", ev.ToolUseID, ev.CommandOutput, w.out)
		}
		var dur *int64
		if ev.Duration != nil {
			dur = new(ev.Duration.Milliseconds())
		}
		if !reflect.DeepEqual(dur, w.dur) {
			t.Errorf("%s: duration %v, want %v", ev.ToolUseID, dur, w.dur)
		}
		tool := toolItem(t, items, ev.ToolUseID)
		if !reflect.DeepEqual(tool.DurationMs, w.hist) {
			t.Errorf("%s: history duration %v, want %v", ev.ToolUseID, tool.DurationMs, w.hist)
		}
		// The history shows a command's output as the live chat does.
		var shown *koewire.ToolOutput
		if ev.ToolKind == koewire.ChatToolKindExecute {
			shown = ev.CommandOutput.Shown()
		}
		if !reflect.DeepEqual(tool.Output, shown) {
			t.Errorf("%s: history output %+v, live %+v", ev.ToolUseID, tool.Output, shown)
		}
	}
	if o := toolItem(t, items, "c1").Output; o == nil || o.Text != "build\nerror" || o.ExitCode == nil || *o.ExitCode != 2 {
		t.Errorf("the failed command's output %+v", o)
	}
}

// A command the user declined never ran: live it is a denial, with no
// output, and the history shows none; one still running has none either.
func TestToolOutputOfADeclinedCommand(t *testing.T) {
	evs, items := liveAndHistory(t,
		`{"type":"commandExecution","id":"c1","command":"rm -rf x","cwd":`+jsonStr(recDir)+`,"commandActions":[],"status":"declined"}`)
	if d := ofKind(evs, provider.EvPermissionDenied); len(d) != 1 || d[0].CommandOutput != nil || d[0].ToolKind != koewire.ChatToolKindExecute {
		t.Fatalf("denial %+v", d)
	}
	if o := toolItem(t, items, "c1").Output; o != nil {
		t.Errorf("a declined command's output %+v", o)
	}
	running := historyItems([]protocol.ThreadItemEntry{entry(t, 1,
		`{"type":"commandExecution","id":"c2","command":"sleep 9","cwd":"/p","status":"inProgress","commandActions":[],"aggregatedOutput":"half"}`)}, "s1", func(p string) string { return p }, nil)
	if tool := toolItem(t, running, "c2"); tool.Output != nil || tool.DurationMs != nil {
		t.Errorf("a running command %+v", tool)
	}
}

// A reasoning item of the session's thread is a stretch of thinking: its
// start opens it with no text, its completion closes it with its summary
// and the time Codex took; the history gives the same item. A subagent's
// reasoning, and a repeated start or end, give nothing.
func TestReasoningIsAThought(t *testing.T) {
	m := newRecMapper()
	var evs []provider.Event
	h := func(method, params string) {
		for _, ev := range m.handle(method, json.RawMessage(params)) {
			evs = append(evs, ev.Event)
		}
	}
	started := `{"type":"reasoning","id":"rs_1","summary":[],"content":[]}`
	done := `{"type":"reasoning","id":"rs_1","summary":["**Plan**\n\nRead the file.","Then edit it."],"content":["raw, never shown"]}`
	h("turn/started", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`)
	h("item/started", `{"threadId":"{{thread}}","turnId":"t1","startedAtMs":10000,"item":`+started+`}`)
	h("item/started", `{"threadId":"{{thread}}","turnId":"t1","startedAtMs":10001,"item":`+started+`}`)
	h("item/completed", `{"threadId":"{{thread}}","turnId":"t1","completedAtMs":16500,"item":`+done+`}`)
	h("item/completed", `{"threadId":"{{thread}}","turnId":"t1","completedAtMs":16600,"item":`+done+`}`)
	// Without its start, a reasoning item is one whole stretch, with no
	// duration of Codex's: the session times it.
	h("item/completed", `{"threadId":"{{thread}}","turnId":"t1","completedAtMs":17000,"item":{"type":"reasoning","id":"rs_2","summary":[]}}`)
	// Another thread's (a subagent's thinks for its parent).
	h("item/started", `{"threadId":"sub-thread","turnId":"t9","startedAtMs":1,"item":{"type":"reasoning","id":"rs_s","summary":[]}}`)
	h("item/completed", `{"threadId":"sub-thread","turnId":"t9","completedAtMs":2,"item":{"type":"reasoning","id":"rs_s","summary":["x"]}}`)
	th := ofKind(evs, provider.EvThought)
	if len(th) != 3 {
		t.Fatalf("thoughts %+v", th)
	}
	text := "**Plan**\n\nRead the file.\n\nThen edit it."
	if th[0].ID != "rs_1" || th[0].Text != "" || th[0].ThoughtDone || th[0].Duration != nil {
		t.Errorf("the start %+v", th[0])
	}
	if th[1].ID != "rs_1" || th[1].Text != text || !th[1].ThoughtDone || th[1].Duration == nil || *th[1].Duration != 6500*time.Millisecond {
		t.Errorf("the end %+v", th[1])
	}
	if th[2].ID != "rs_2" || th[2].Text != "" || !th[2].ThoughtDone || th[2].Duration != nil {
		t.Errorf("a reasoning without its start %+v", th[2])
	}

	e := entry(t, 10000, done)
	e.CompletedAtMs = new(int64(16500))
	items := historyItems([]protocol.ThreadItemEntry{e}, "s1", m.rel, nil)
	if len(items) != 1 || items[0].ID != "rs_1" || items[0].Kind != koewire.ChatItemKindThought || items[0].Thought == nil ||
		items[0].Thought.Text != text || items[0].Thought.DurationMs == nil || *items[0].Thought.DurationMs != 6500 {
		t.Errorf("the history's thought %+v", items)
	}
	long := entry(t, 1, `{"type":"reasoning","id":"rs_l","summary":[`+jsonStr(strings.Repeat("é", provider.MaxThoughtBytes))+`]}`)
	if items := historyItems([]protocol.ThreadItemEntry{long}, "s1", m.rel, nil); len(items[0].Thought.Text) > provider.MaxThoughtBytes || items[0].Thought.DurationMs != nil {
		t.Errorf("a long thought: %d bytes, duration %v", len(items[0].Thought.Text), items[0].Thought.DurationMs)
	}
}

// turn/plan/updated is the turn's plan, whole on every update: every
// update of a turn names one item, the next turn's another; a step's
// status reads as the chat's, an unknown one as pending. A subagent's plan
// and its reasoning give nothing.
func TestPlanUpdated(t *testing.T) {
	m := newRecMapper()
	var evs []provider.Event
	h := func(method, params string) {
		for _, ev := range m.handle(method, json.RawMessage(params)) {
			evs = append(evs, ev.Event)
		}
	}
	plan := func(thread, turn, steps string) {
		h("turn/plan/updated", `{"threadId":"`+thread+`","turnId":"`+turn+`","explanation":null,"plan":`+steps+`}`)
	}
	h("turn/started", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`)
	h("item/started", `{"threadId":"{{thread}}","turnId":"t1","startedAtMs":1,"item":{"type":"subAgentActivity","id":"sa1","kind":"started","agentThreadId":"kid","agentPath":"/root/helper"}}`)
	plan("{{thread}}", "t1", `[{"step":"Read","status":"inProgress"},{"step":"Edit","status":"pending"},{"step":" ","status":"pending"}]`)
	plan("kid", "k1", `[{"step":"Child's own","status":"pending"}]`)
	h("item/started", `{"threadId":"kid","turnId":"k1","startedAtMs":1,"item":{"type":"reasoning","id":"rs_k","summary":[]}}`)
	h("item/completed", `{"threadId":"kid","turnId":"k1","completedAtMs":2,"item":{"type":"reasoning","id":"rs_k","summary":["x"]}}`)
	plan("{{thread}}", "t1", `[{"step":"Read","status":"completed"},{"step":"Edit","status":"inProgress"},{"step":"Ship","status":"later"}]`)
	h("turn/completed", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"completed"}}`)
	h("turn/started", `{"threadId":"{{thread}}","turn":{"id":"t2","items":[],"status":"inProgress"}}`)
	plan("{{thread}}", "t2", `[{"step":"Again","status":"pending"}]`)

	if th := ofKind(evs, provider.EvThought); len(th) != 0 {
		t.Errorf("a subagent's thoughts %+v", th)
	}
	plans := ofKind(evs, provider.EvPlan)
	if len(plans) != 3 {
		t.Fatalf("plans %+v", plans)
	}
	if plans[0].ID == "" || plans[1].ID != plans[0].ID || plans[2].ID == plans[0].ID || plans[2].ID == "" {
		t.Errorf("plan ids %q %q %q: one per turn", plans[0].ID, plans[1].ID, plans[2].ID)
	}
	want := []koewire.ChatPlanEntry{
		{Content: "Read", Status: koewire.ChatPlanEntryStatusCompleted},
		{Content: "Edit", Status: koewire.ChatPlanEntryStatusInProgress},
		{Content: "Ship", Status: koewire.ChatPlanEntryStatusPending},
	}
	if !reflect.DeepEqual(plans[1].Plan, want) {
		t.Errorf("the second update %+v, want %+v", plans[1].Plan, want)
	}
	if first := plans[0].Plan; len(first) != 2 || first[0].Status != koewire.ChatPlanEntryStatusInProgress {
		t.Errorf("the first update %+v", first)
	}
	for _, p := range plans {
		if p.SubagentID != "" {
			t.Errorf("a plan of a subagent %+v", p)
		}
	}
}
