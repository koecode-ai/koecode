// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/wire/koewire"
)

// sessionUpdate is the session/update raw, decoded as the session decodes
// it.
func sessionUpdate(t *testing.T, raw string) protocol.SessionUpdate {
	t.Helper()
	var u protocol.SessionUpdate
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return u
}

// toolUpdate is the tool_call_update raw, decoded.
func toolUpdate(t *testing.T, raw string) protocol.ToolCallUpdate {
	t.Helper()
	var u protocol.ToolCallUpdate
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return u
}

// jsonString is s as a JSON string.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// numberedLines are the lines from..to (inclusive), each "line N\n".
func numberedLines(from, to int) string {
	var b strings.Builder
	for i := from; i <= to; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

// hunkCounts are the + and - lines of d's hunks.
func hunkCounts(d *koewire.Diff) (adds, dels int64) {
	for _, h := range d.Hunks {
		for _, l := range h.Lines {
			switch {
			case strings.HasPrefix(l, "+"):
				adds++
			case strings.HasPrefix(l, "-"):
				dels++
			}
		}
	}
	return adds, dels
}

// diffContent is a diff content block of path, from old (nil: a new file)
// to new.
func diffContent(path string, old *string, new string) string {
	d := `{"type":"diff","path":` + jsonString(path) + `,"newText":` + jsonString(new)
	if old != nil {
		d += `,"oldText":` + jsonString(*old)
	}
	return d + "}"
}

// TestToolKind: ACP's kinds pass as they are, a kind the engine does not
// know is other, and none is none.
func TestToolKind(t *testing.T) {
	for _, k := range []string{"read", "edit", "delete", "move", "search", "execute", "think", "fetch", "switch_mode", "other"} {
		kind := protocol.ToolKind(k)
		if got := toolKind(&kind); string(got) != k {
			t.Errorf("%s: %q", k, got)
		}
	}
	unknown := protocol.ToolKind("teleport")
	if got := toolKind(&unknown); got != koewire.ChatToolKindOther {
		t.Errorf("unknown kind: %q", got)
	}
	if got := toolKind(nil); got != "" {
		t.Errorf("no kind: %q", got)
	}
	if v := toolFields("/w", toolUpdate(t, `{"toolCallId":"t1","kind":"execute"}`)); v.kind != koewire.ChatToolKindExecute || v.locations != nil {
		t.Errorf("fields %+v", v)
	}
}

// TestToolPaths: a file outside the session's folder, absolute
// (/etc/passwd), relative (../../x) or with a .. that leaves it once
// cleaned, is published absolute and clean, in the locations, the diff and
// the changed files; a file inside it is relative to it. No relative path
// published starts with .. or has a .. part.
func TestToolPaths(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "proj")
	etc := "/etc/passwd"
	if runtime.GOOS == "windows" {
		etc = `C:\Windows\System32\drivers\etc\hosts`
	}
	parent := filepath.Dir(cwd)
	old := "a\n"
	for _, c := range []struct {
		path, want string
	}{
		{etc, filepath.Clean(etc)},
		{"../../x", filepath.Join(filepath.Dir(parent), "x")},
		{"sub/../../out/y", filepath.Join(parent, "out", "y")},
		{filepath.Join(cwd, "a", "..", "..", "z"), filepath.Join(parent, "z")},
		{filepath.Join(cwd, "src", "main.go"), "src/main.go"},
		{"src/./b.go", "src/b.go"},
	} {
		t.Run(c.path, func(t *testing.T) {
			u := toolUpdate(t, `{"toolCallId":"t1","kind":"edit","locations":[{"path":`+jsonString(c.path)+`,"line":3}],
				"content":[`+diffContent(c.path, &old, "b\n")+`]}`)
			v := toolFields(cwd, u)
			if len(v.locations) != 1 || v.locations[0].Path != c.want || v.locations[0].Line == nil || *v.locations[0].Line != 3 {
				t.Errorf("locations %+v, want %s", v.locations, c.want)
			}
			if v.diff == nil || v.diff.FilePath != c.want {
				t.Errorf("diff %+v, want %s", v.diff, c.want)
			}
			if len(v.files) != 1 || v.files[0].Path != c.want {
				t.Errorf("files %+v, want %s", v.files, c.want)
			}
			for _, p := range []string{v.locations[0].Path, v.diff.FilePath, v.files[0].Path} {
				if filepath.IsAbs(p) {
					continue
				}
				if strings.HasPrefix(p, "..") || strings.Contains("/"+p+"/", "/../") {
					t.Errorf("relative path with ..: %q", p)
				}
			}
		})
	}
	// The permission decision goes by the paths as the agent gave them
	// (decide_test.go).
	var tl agentkit.Tool[tool]
	learn(&tl, toolUpdate(t, `{"toolCallId":"t1","locations":[{"path":"../../x"}]}`))
	if len(tl.Data.paths) != 1 || tl.Data.paths[0] != "../../x" {
		t.Errorf("decision paths %v", tl.Data.paths)
	}
}

// TestToolDiffs: each diff block gives a diff of hunks with three lines
// of context, and its file counts the + and - lines of its hunks: an edit
// of one hunk, one of two hunks apart, a new file (all +), and a call of
// several blocks (the first is its diff, every one counts).
func TestToolDiffs(t *testing.T) {
	base := numberedLines(1, 30)
	oneHunk := strings.Replace(base, "line 10\n", "line ten\n", 1)
	twoHunks := strings.Replace(strings.Replace(base, "line 3\n", "line three\n", 1), "line 25\n", "line 25\nline 25b\n", 1)
	for _, c := range []struct {
		name       string
		old        *string
		new        string
		hunks      int
		adds, dels int64
		newFile    bool
		status     string
	}{
		{"one hunk", &base, oneHunk, 1, 1, 1, false, "modified"},
		{"two hunks", &base, twoHunks, 2, 2, 1, false, "modified"},
		{"new file", nil, numberedLines(1, 4), 1, 4, 0, true, "added"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := toolFields("/w", toolUpdate(t, `{"toolCallId":"t1","content":[`+diffContent("/w/f.txt", c.old, c.new)+`]}`))
			d := v.diff
			if d == nil || d.FilePath != "f.txt" || len(d.Hunks) != c.hunks || d.IsNewFile != c.newFile || d.Truncated != nil {
				t.Fatalf("diff %+v", d)
			}
			adds, dels := hunkCounts(d)
			if adds != c.adds || dels != c.dels {
				t.Errorf("hunks +%d -%d, want +%d -%d", adds, dels, c.adds, c.dels)
			}
			if len(v.files) != 1 || v.files[0] != (koewire.FileChange{Path: "f.txt", Status: c.status, Additions: adds, Deletions: dels}) {
				t.Errorf("files %+v", v.files)
			}
			if c.newFile {
				for _, l := range d.Hunks[0].Lines {
					if !strings.HasPrefix(l, "+") {
						t.Errorf("new file line %q", l)
					}
				}
				if h := d.Hunks[0]; h.OldStart != 0 || h.OldLines != 0 || h.NewStart != 1 || h.NewLines != 4 {
					t.Errorf("new file hunk %+v", h)
				}
			}
			if c.name == "one hunk" {
				// Three lines of context on each side, as git.
				if h := d.Hunks[0]; h.OldStart != 7 || h.OldLines != 7 || h.NewStart != 7 || h.NewLines != 7 {
					t.Errorf("hunk %+v", h)
				}
			}
		})
	}

	// Several blocks: the first is the diff; the blocks of one file count
	// together, each file once.
	a1, b1 := "x\n", "y\n"
	v := toolFields("/w", toolUpdate(t, `{"toolCallId":"t1","content":[`+
		diffContent("/w/a.txt", &a1, "x\nx2\n")+","+diffContent("/w/b.txt", &b1, "z\n")+","+diffContent("/w/a.txt", &a1, "x\nx3\nx4\n")+`]}`))
	if v.diff == nil || v.diff.FilePath != "a.txt" {
		t.Fatalf("diff %+v", v.diff)
	}
	want := []koewire.FileChange{{Path: "a.txt", Status: "modified", Additions: 3}, {Path: "b.txt", Status: "modified", Additions: 1, Deletions: 1}}
	if fmt.Sprint(v.files) != fmt.Sprint(want) {
		t.Errorf("files %+v, want %+v", v.files, want)
	}
	// A later update with the diffs again replaces the counts of their
	// files, never adds to them.
	files := mergeFiles(v.files, []koewire.FileChange{{Path: "b.txt", Status: "modified", Additions: 2, Deletions: 1}, {Path: "c.txt", Status: "added", Additions: 1}})
	want = []koewire.FileChange{want[0], {Path: "b.txt", Status: "modified", Additions: 2, Deletions: 1}, {Path: "c.txt", Status: "added", Additions: 1}}
	if fmt.Sprint(files) != fmt.Sprint(want) {
		t.Errorf("merged %+v, want %+v", files, want)
	}
}

// TestToolHugeDiff: an agent's diff of 5 MiB a side is computed in
// bounded time, its item published under 256 KiB with the diff marked
// truncated, and its counts those of the hunks shown.
func TestToolHugeDiff(t *testing.T) {
	var ob, nb strings.Builder
	for i := 0; ob.Len() < 5<<20; i++ {
		fmt.Fprintf(&ob, "old line %d of the file\n", i)
		fmt.Fprintf(&nb, "new line %d of the file\n", i)
	}
	old := ob.String()
	start := time.Now()
	v := toolFields("/w", toolUpdate(t, `{"toolCallId":"t1","kind":"edit","content":[`+diffContent("/w/big.txt", &old, nb.String())+`]}`))
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %v", d)
	}
	if v.diff == nil || v.diff.Truncated == nil || !*v.diff.Truncated {
		t.Fatalf("diff not truncated: %+v", v.diff)
	}
	kind := koewire.ChatToolKindEdit
	item := koewire.ChatItem{ID: "t1", SessionID: "s1", Rev: 1, Ts: 1, Kind: koewire.ChatItemKindTool,
		Tool: &koewire.ChatTool{ToolUseID: "t1", Name: "Edit big.txt", State: koewire.ChatToolStateSucceeded, Kind: &kind, Diff: v.diff}}
	b, err := koewire.Encode(koewire.Frame{Msg: &koewire.ChatUpsert{Item: item}})
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 256<<10 {
		t.Errorf("item of %d bytes", len(b))
	}
	adds, dels := hunkCounts(v.diff)
	if len(v.files) != 1 || v.files[0].Additions != adds || v.files[0].Deletions != dels {
		t.Errorf("files %+v, hunks +%d -%d", v.files, adds, dels)
	}
}

// TestPlanEntries: a plan's entries pass in order, with their content,
// status and priority.
func TestPlanEntries(t *testing.T) {
	got := planEntries([]protocol.PlanEntry{
		{Content: "Read", Status: protocol.PlanEntryStatusCompleted, Priority: protocol.PlanEntryPriorityHigh},
		{Content: "Write", Status: protocol.PlanEntryStatusInProgress, Priority: protocol.PlanEntryPriorityLow},
		{Content: "Test", Status: protocol.PlanEntryStatusPending},
	})
	if len(got) != 3 || got[0].Content != "Read" || got[0].Status != koewire.ChatPlanEntryStatusCompleted || *got[0].Priority != koewire.ChatPlanEntryPriorityHigh ||
		got[1].Status != koewire.ChatPlanEntryStatusInProgress || *got[1].Priority != koewire.ChatPlanEntryPriorityLow ||
		got[2].Status != koewire.ChatPlanEntryStatusPending || got[2].Priority != nil {
		t.Errorf("entries %+v", got)
	}
}

// thoughtUpdates are a turn's updates with thoughts around its replies
// (none of them with a messageId) and a tool call.
var thoughtUpdates = []string{
	`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Let me "}}`,
	`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"look."}}`,
	`{"sessionUpdate":"usage_update","used":10,"size":100}`,
	`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":" Still."}}`,
	`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"one "}}`,
	`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Hmm."}}`,
	`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"two"}}`,
	`{"sessionUpdate":"tool_call","toolCallId":"c1","title":"Read","kind":"read","status":"completed"}`,
	`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":""}}`,
	`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"three"}}`,
}

// liveTurn plays updates as a live turn of conversation c1 opened by
// prompt "go": its events, and the numbering they leave.
func liveTurn(t *testing.T, updates []string) ([]provider.Event, numbering) {
	t.Helper()
	m := newMapper("/w")
	m.reset("c1")
	if _, _, ok := m.beginTurn(context.Background(), "go"); !ok {
		t.Fatal("no turn")
	}
	var evs []provider.Event
	for _, raw := range updates {
		evs = append(evs, m.update("c1", sessionUpdate(t, raw))...)
	}
	ids := m.ids
	evs = append(evs, m.endTurn(nil, provider.Event{Kind: provider.EvProcessingFinished})...)
	return evs, ids
}

// TestThoughtStretches: the parts of the agent's thinking that follow one
// another are one stretch, one id, its parts' text as they come; a usage
// update does not end it, a reply chunk, a tool call or the turn's end
// does, with a part that ends it. A thought cuts no reply: the replies
// keep the ids they have without thoughts.
func TestThoughtStretches(t *testing.T) {
	evs, _ := liveTurn(t, thoughtUpdates)
	key := promptKey("c1", "go", 1)
	type ev struct {
		kind provider.EventKind
		id   string
		text string
		done bool
	}
	var got []ev
	for _, e := range evs {
		if e.Kind == provider.EvThought || e.Kind == provider.EvResponse {
			got = append(got, ev{e.Kind, e.ID, e.Text, e.ThoughtDone})
		}
	}
	want := []ev{
		{provider.EvThought, key + "-t1", "Let me ", false},
		{provider.EvThought, key + "-t1", "look.", false},
		{provider.EvThought, key + "-t1", " Still.", false},
		{provider.EvThought, key + "-t1", "", true},
		{provider.EvThought, key + "-t2", "Hmm.", false},
		{provider.EvThought, key + "-t2", "", true},
		{provider.EvResponse, key + "-r1", "one two", false},
		{provider.EvThought, key + "-t3", "", false},
		{provider.EvThought, key + "-t3", "", true},
		{provider.EvResponse, key + "-r2", "three", false},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("events\n%v\nwant\n%v", got, want)
	}

	// The same turn without its thoughts: the same replies, by the same
	// ids.
	var plain []string
	for _, raw := range thoughtUpdates {
		if !strings.Contains(raw, "agent_thought_chunk") {
			plain = append(plain, raw)
		}
	}
	evs, _ = liveTurn(t, plain)
	if rep := of(evs, provider.EvResponse); len(rep) != 2 || rep[0].ID != key+"-r1" || rep[0].Text != "one two" || rep[1].ID != key+"-r2" {
		t.Errorf("replies without thoughts %+v", rep)
	}

	// The turn ends a stretch still open: the session closes it, and a late
	// update after the turn closes nothing more.
	m := newMapper("/w")
	m.reset("c1")
	m.beginTurn(context.Background(), "go")
	m.update("c1", sessionUpdate(t, thoughtUpdates[0]))
	m.endTurn(nil, provider.Event{Kind: provider.EvProcessingFinished})
	if late := m.update("c1", sessionUpdate(t, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"late"}}`)); len(of(late, provider.EvThought)) != 0 {
		t.Errorf("late update %+v", late)
	}
}

// TestThoughtReplay: session/load's replay of a turn with thoughts names
// its replies as the live turn did (the history's items), and numbers its
// stretches as the live turn did, so the numbering goes on alike.
func TestThoughtReplay(t *testing.T) {
	evs, live := liveTurn(t, thoughtUpdates)
	updates := append([]string{`{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"go"}}`}, thoughtUpdates...)

	r := newHistoryReader("c1", "/w", agentkit.NewHistory("s1", func(string) (string, bool) { return "", false }))
	for _, raw := range updates {
		r.walk.update(sessionUpdate(t, raw))
	}
	replayed := r.walk.ids
	items := r.items()
	var want []string
	for _, e := range of(evs, provider.EvResponse) {
		want = append(want, e.ID+"="+e.Text)
	}
	var got []string
	for _, it := range items {
		if it.Assistant != nil {
			got = append(got, it.ID+"="+it.Assistant.Text)
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("history replies %v, live %v", got, want)
	}
	// The live numbering, taken before the turn's end, and the replay's
	// agree on the replies and on the stretches.
	if replayed.key != live.key || replayed.n != live.n || replayed.cur != live.cur || replayed.thoughts != live.thoughts || replayed.thinking != live.thinking {
		t.Errorf("replay numbering %+v, live %+v", replayed, live)
	}

	// The mapper's own replay (session/load at open) leaves the numbering
	// where the live turn left it.
	m := newMapper("/w")
	m.startReplay("c1")
	for _, raw := range updates {
		m.update("c1", sessionUpdate(t, raw))
	}
	m.endReplay()
	if m.ids.key != live.key || m.ids.n != live.n || m.ids.thoughts != live.thoughts {
		t.Errorf("reopened numbering %+v, live %+v", m.ids, live)
	}
}
