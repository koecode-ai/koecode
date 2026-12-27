// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// threadFixture is a running stub session whose engine clock the test
// moves.
type threadFixture struct {
	*chatFixture
	clock *clock
}

func newThreadFixture(t *testing.T) *threadFixture {
	t.Helper()
	c := &clock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	f := &threadFixture{chatFixture: newChatFixture(t, func(cfg *session.Config) { cfg.Now = c.now }), clock: c}
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	return f
}

// advance moves the engine's clock d ahead.
func (f *threadFixture) advance(d time.Duration) { f.clock.set(f.clock.now().Add(d)) }

// cwd is the session's folder.
func (f *threadFixture) cwd(t *testing.T) string {
	t.Helper()
	s, ok := f.m.Session(f.id)
	if !ok || s.FullPath == "" {
		t.Fatalf("no folder: %+v", s)
	}
	return s.FullPath
}

// wait waits until the chat's item id satisfies ok, and returns it.
func (f *threadFixture) wait(t *testing.T, what, id string, ok func(koewire.ChatItem) bool) koewire.ChatItem {
	t.Helper()
	var it koewire.ChatItem
	testutil.Eventually(t, what, 10*time.Second, func() bool {
		var n int
		it, n = findItem(f.page(t, "", "", 1000).Items, id)
		return n == 1 && ok(it)
	})
	return it
}

// kindOf is the items of kind k in the chat, oldest first.
func (f *threadFixture) kindOf(t *testing.T, k koewire.ChatItemKind) []koewire.ChatItem {
	t.Helper()
	var out []koewire.ChatItem
	for _, it := range f.page(t, "", "", 1000).Items {
		if it.Kind == k {
			out = append(out, it)
		}
	}
	return out
}

// idle waits until the session's turn has ended.
func (f *threadFixture) idle(t *testing.T) {
	t.Helper()
	testutil.Eventually(t, "the turn ends", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return s.Activity == koewire.SessionActivityIdle
	})
}

func toolRunning(it koewire.ChatItem) bool {
	return it.Tool != nil && it.Tool.State == koewire.ChatToolStateRunning
}

func toolFinished(it koewire.ChatItem) bool {
	return it.Tool != nil && it.Tool.State != koewire.ChatToolStateRunning
}

// A command's item has its kind and its locations from the start, and once
// finished the tail of its output, its exit code and the engine's time
// between its start and its end.
func TestThreadCommandOutputAndDuration(t *testing.T) {
	f := newThreadFixture(t)
	cwd := f.cwd(t)
	// The folder by its real path, as an agent that goes by real paths
	// names it (a temporary folder is under a symbolic link on macOS).
	real, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	locs := []koewire.ToolLocation{
		{Path: filepath.Join(cwd, "sub", "a.go"), Line: new(int64(3))},
		{Path: "b.go", Line: new(int64(0))},
		{Path: "/etc/passwd"},
		{Path: "../../x"},
		{Path: ""},
		{Path: filepath.Join(real, "c.go")},
	}
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "c1", ToolKind: koewire.ChatToolKindExecute, Locations: locs})
	it := f.wait(t, "the command runs", "c1", toolRunning)
	if it.Tool.Kind == nil || *it.Tool.Kind != koewire.ChatToolKindExecute || it.Tool.Output != nil || it.Tool.DurationMs != nil {
		t.Fatalf("running command %+v", it.Tool)
	}
	got := it.Tool.Locations
	if len(got) != 5 || got[4].Path != "c.go" || got[0].Path != "sub/a.go" || got[0].Line == nil || *got[0].Line != 3 ||
		got[1].Path != "b.go" || got[1].Line != nil || got[2].Path != "/etc/passwd" || !filepath.IsAbs(got[3].Path) {
		t.Fatalf("locations %+v", got)
	}
	for _, l := range got {
		if strings.HasPrefix(l.Path, "..") || strings.Contains(l.Path, "/../") {
			t.Fatalf("a location escapes with ..: %q", l.Path)
		}
	}

	f.advance(1500 * time.Millisecond)
	out := &provider.CommandOutput{Text: "one\ntw\x1b[31mo\r\n", ExitCode: new(int64(2))}
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Bash", ToolUseID: "c1", CommandOutput: out})
	it = f.wait(t, "the command ends", "c1", toolFinished)
	o := it.Tool.Output
	if it.Tool.State != koewire.ChatToolStateFailed || o == nil || o.Text != "one\ntwo" || o.Truncated || o.ExitCode == nil || *o.ExitCode != 2 || o.Signal != nil {
		t.Fatalf("finished command %+v, output %+v", it.Tool, o)
	}
	if it.Tool.DurationMs == nil || *it.Tool.DurationMs != 1500 {
		t.Fatalf("duration %v, want 1500", it.Tool.DurationMs)
	}
	if len(it.Tool.Locations) != 5 || *it.Tool.Kind != koewire.ChatToolKindExecute {
		t.Fatalf("the end lost what the start gave: %+v", it.Tool)
	}
}

// A command with no output still shows one, empty; the agent's own
// duration wins over the engine's, and its signal is kept, as is its mark
// of an output cut before it reached the engine, however short its tail.
func TestThreadCommandWithoutOutput(t *testing.T) {
	f := newThreadFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "sh", ToolUseID: "c1", ToolKind: koewire.ChatToolKindExecute})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "sh", ToolUseID: "c2"})
	f.wait(t, "the second command runs", "c2", toolRunning)
	f.advance(time.Second)
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "sh", ToolUseID: "c1", Success: true})
	// The kind may come only with the end.
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "sh", ToolUseID: "c2", Success: true, ToolKind: koewire.ChatToolKindExecute,
		Duration: new(42 * time.Millisecond), CommandOutput: &provider.CommandOutput{Text: "x", Signal: "SIGTERM", Truncated: true}})
	c1 := f.wait(t, "the first command ends", "c1", toolFinished)
	if o := c1.Tool.Output; o == nil || o.Text != "" || o.Truncated || o.ExitCode != nil {
		t.Fatalf("command without output: %+v", o)
	}
	if d := c1.Tool.DurationMs; d == nil || *d != 1000 {
		t.Fatalf("duration %v, want 1000", d)
	}
	c2 := f.wait(t, "the second command ends", "c2", toolFinished)
	if o := c2.Tool.Output; o == nil || o.Text != "x" || !o.Truncated || o.Signal == nil || *o.Signal != "SIGTERM" || o.ExitCode != nil {
		t.Fatalf("output %+v", o)
	}
	if d := c2.Tool.DurationMs; d == nil || *d != 42 {
		t.Fatalf("duration %v, want the agent's 42", d)
	}
}

// A call that is no command shows no output, even when the provider gives
// one; a call the session never saw start lasts 0, and so does a denied
// one denied at once.
func TestThreadNoOutputOutsideCommands(t *testing.T) {
	f := newThreadFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "r1", Success: true, ToolKind: koewire.ChatToolKindRead,
		CommandOutput: &provider.CommandOutput{Text: "the file"}})
	f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "d1", ToolKind: koewire.ChatToolKindExecute})
	r1 := f.wait(t, "the read ends", "r1", toolFinished)
	if r1.Tool.Output != nil || r1.Tool.DurationMs == nil || *r1.Tool.DurationMs != 0 {
		t.Fatalf("read %+v", r1.Tool)
	}
	d1 := f.wait(t, "the denial shows", "d1", toolFinished)
	if d1.Tool.State != koewire.ChatToolStateDenied || d1.Tool.Output != nil || d1.Tool.DurationMs == nil || *d1.Tool.DurationMs != 0 {
		t.Fatalf("denied %+v", d1.Tool)
	}
}

// A diff the agent sends before its permission request shows at once, on
// the running call, and stays when the end brings none.
func TestThreadDiffBeforePermission(t *testing.T) {
	f := newThreadFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "edit", ToolUseID: "e1", ToolKind: koewire.ChatToolKindEdit})
	f.wait(t, "the edit runs", "e1", toolRunning)
	diff := &koewire.Diff{FilePath: "a.go", Hunks: []koewire.DiffHunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1, Lines: []string{"-a", "+b"}}}}
	f.emit(provider.Event{Kind: provider.EvToolUpdated, ToolUseID: "e1", Diff: diff, Locations: []koewire.ToolLocation{{Path: "a.go"}}})
	it := f.wait(t, "the diff shows", "e1", func(it koewire.ChatItem) bool { return it.Tool != nil && it.Tool.Diff != nil })
	if !toolRunning(it) || it.Tool.Diff.FilePath != "a.go" || *it.Tool.Kind != koewire.ChatToolKindEdit || len(it.Tool.Locations) != 1 {
		t.Fatalf("updated edit %+v", it.Tool)
	}
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "edit", ToolUseID: "p1", ToolCallID: "e1", Permission: koewire.Text{Text: "Edit a.go?"}})
	testutil.Eventually(t, "the session waits", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return s.Activity == koewire.SessionActivityWaitingPermission
	})
	if it, _ := findItem(f.page(t, "", "", 0).Items, "e1"); it.Tool.Diff == nil || !toolRunning(it) {
		t.Fatalf("while waiting %+v", it.Tool)
	}
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "p1", Resolution: provider.PermissionGranted})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "edit", ToolUseID: "e1", Success: true})
	it = f.wait(t, "the edit ends", "e1", toolFinished)
	if it.Tool.Diff == nil || len(it.Tool.Diff.Hunks) != 1 || it.Tool.Output != nil {
		t.Fatalf("finished edit %+v", it.Tool)
	}
	// An update of a call the chat did not show makes it, running.
	f.emit(provider.Event{Kind: provider.EvToolUpdated, Tool: "edit", ToolUseID: "e2", ToolKind: koewire.ChatToolKindEdit})
	f.wait(t, "the updated call shows", "e2", toolRunning)
}

// One plan item per turn: the updates of a turn publish the same id with a
// higher rev and the entries replaced; a later turn's plan is another
// item; a subagent's plan shows nowhere.
func TestThreadPlanPerTurn(t *testing.T) {
	f := newThreadFixture(t)
	entry := func(c string, s koewire.ChatPlanEntryStatus) koewire.ChatPlanEntry {
		return koewire.ChatPlanEntry{Content: c, Status: s}
	}
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvPlan, Plan: []koewire.ChatPlanEntry{entry("a", koewire.ChatPlanEntryStatusInProgress), entry("b", koewire.ChatPlanEntryStatusPending)}})
	f.emit(provider.Event{Kind: provider.EvPlan, SubagentID: "sa", Plan: []koewire.ChatPlanEntry{entry("sub", koewire.ChatPlanEntryStatusPending)}})
	var first koewire.ChatItem
	testutil.Eventually(t, "the plan shows", 10*time.Second, func() bool {
		plans := f.kindOf(t, koewire.ChatItemKindPlan)
		if len(plans) == 1 {
			first = plans[0]
		}
		return len(plans) == 1
	})
	f.emit(provider.Event{Kind: provider.EvPlan, Plan: []koewire.ChatPlanEntry{entry("a", koewire.ChatPlanEntryStatusCompleted)}})
	second := f.wait(t, "the plan changes", first.ID, func(it koewire.ChatItem) bool {
		return it.Plan != nil && len(it.Plan.Entries) == 1
	})
	if second.Rev <= first.Rev || second.Plan.Entries[0].Status != koewire.ChatPlanEntryStatusCompleted || second.Ts != first.Ts {
		t.Fatalf("update %+v after %+v", second, first)
	}
	if n := len(f.kindOf(t, koewire.ChatItemKindPlan)); n != 1 {
		t.Fatalf("%d plan items in one turn", n)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	f.idle(t)

	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvPlan, Plan: []koewire.ChatPlanEntry{entry("c", koewire.ChatPlanEntryStatusPending)}})
	var plans []koewire.ChatItem
	testutil.Eventually(t, "the second turn's plan shows", 10*time.Second, func() bool {
		plans = f.kindOf(t, koewire.ChatItemKindPlan)
		return len(plans) == 2
	})
	if plans[0].ID != first.ID || plans[1].ID == first.ID || plans[1].Plan.Entries[0].Content != "c" {
		t.Fatalf("plans %+v", plans)
	}
	for _, p := range plans {
		for _, e := range p.Plan.Entries {
			if e.Content == "sub" {
				t.Fatal("a subagent's plan shows")
			}
		}
	}
}

// A plan is bounded: its first entries, each cut.
func TestThreadPlanBounds(t *testing.T) {
	f := newThreadFixture(t)
	entries := make([]koewire.ChatPlanEntry, 500)
	for i := range entries {
		entries[i] = koewire.ChatPlanEntry{Content: strings.Repeat("é", 10_000), Status: koewire.ChatPlanEntryStatusPending}
	}
	f.emit(provider.Event{Kind: provider.EvPlan, ID: "plan-x", Plan: entries})
	it := f.wait(t, "the plan shows", "plan-x", func(it koewire.ChatItem) bool { return it.Plan != nil })
	if n := len(it.Plan.Entries); n != 100 {
		t.Fatalf("%d entries kept", n)
	}
	for _, e := range it.Plan.Entries {
		if len(e.Content) > 2<<10 || !strings.HasPrefix(strings.Repeat("é", 10_000), e.Content) {
			t.Fatalf("entry of %d bytes", len(e.Content))
		}
	}
}

// The parts of a stretch of thinking make one item, shown when it opens;
// the next event of the main thread closes it with the engine's time; a
// subagent's thinking neither shows nor closes it.
func TestThreadThoughtParts(t *testing.T) {
	f := newThreadFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvSubagentStarted, SubagentID: "sa", Source: "Explore"})
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th1", Text: "Let me "})
	open := f.wait(t, "the thought opens", "th1", func(it koewire.ChatItem) bool { return it.Thought != nil })
	if open.Kind != koewire.ChatItemKindThought || open.Thought.Text != "Let me " || open.Thought.DurationMs != nil {
		t.Fatalf("open thought %+v", open.Thought)
	}
	f.advance(6 * time.Second)
	f.emit(provider.Event{Kind: provider.EvThought, Text: "think."})
	f.emit(provider.Event{Kind: provider.EvThought, SubagentID: "sa", Text: "sub"})
	f.emit(provider.Event{Kind: provider.EvToolStarted, SubagentID: "sa", Tool: "Read", ToolUseID: "s1"})
	f.emit(provider.Event{Kind: provider.EvUsage, Usage: &provider.TokenUsage{Unknown: provider.CountsAll}})
	f.wait(t, "the subagent card counts its tool", "sa", func(it koewire.ChatItem) bool {
		return it.Subagent != nil && it.Subagent.ToolCount == 1
	})
	if _, n := findItem(f.page(t, "", "", 0).Items, "s1"); n != 0 {
		t.Fatal("the subagent's tool appeared as a separate row")
	}
	if it, _ := findItem(f.page(t, "", "", 0).Items, "th1"); it.Thought.DurationMs != nil {
		t.Fatalf("closed by a subagent or a report: %+v", it.Thought)
	}
	f.emit(provider.Event{Kind: provider.EvResponse, ID: "r1", Text: "Done."})
	closed := f.wait(t, "the thought closes", "th1", func(it koewire.ChatItem) bool { return it.Thought.DurationMs != nil })
	if closed.Thought.Text != "Let me think." || *closed.Thought.DurationMs != 6000 || closed.Rev <= open.Rev {
		t.Fatalf("closed thought %+v", closed.Thought)
	}
	r1 := f.wait(t, "the reply shows", "r1", func(it koewire.ChatItem) bool { return it.Assistant != nil })
	if r1.Rev <= closed.Rev {
		t.Fatalf("the reply (rev %d) went before the thought's close (rev %d)", r1.Rev, closed.Rev)
	}
	if n := len(f.kindOf(t, koewire.ChatItemKindThought)); n != 1 {
		t.Fatalf("%d thought items", n)
	}
	// The next thinking is another stretch.
	f.emit(provider.Event{Kind: provider.EvThought, Text: ""})
	testutil.Eventually(t, "a second stretch opens", 10*time.Second, func() bool {
		return len(f.kindOf(t, koewire.ChatItemKindThought)) == 2
	})
	if th := f.kindOf(t, koewire.ChatItemKindThought)[1]; th.Thought.Text != "" || th.Thought.DurationMs != nil {
		t.Fatalf("hidden thought %+v", th.Thought)
	}
}

// The end of the turn closes the open stretch: the agent's own end, and
// one the engine decides (a cancel the agent had no turn for); so does the
// session's end.
func TestThreadThoughtClosedByTurnEnd(t *testing.T) {
	f := newThreadFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th1", Text: "a"})
	f.wait(t, "the thought opens", "th1", func(it koewire.ChatItem) bool { return it.Thought != nil })
	f.advance(2 * time.Second)
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	if it := f.wait(t, "the end closes it", "th1", func(it koewire.ChatItem) bool { return it.Thought.DurationMs != nil }); *it.Thought.DurationMs != 2000 {
		t.Fatalf("closed thought %+v", it.Thought)
	}
	f.idle(t)

	// A turn the engine ends itself: the agent ran none.
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th2", Text: "b"})
	f.wait(t, "the second thought opens", "th2", func(it koewire.ChatItem) bool { return it.Thought != nil })
	s := f.p.session(f.id)
	s.mu.Lock()
	s.cancelErr = provider.ErrNoTurn
	s.mu.Unlock()
	f.advance(3 * time.Second)
	if err := f.m.Cancel(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	if it, _ := findItem(f.page(t, "", "", 0).Items, "th2"); it.Thought.DurationMs == nil || *it.Thought.DurationMs != 3000 {
		t.Fatalf("the cancel did not close the thought with its turn: %+v", it.Thought)
	}

	// The session's end.
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th3", Text: "c"})
	f.wait(t, "the third thought opens", "th3", func(it koewire.ChatItem) bool { return it.Thought != nil })
	if err := f.m.Close(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "the end of the session closes it", "th3", func(it koewire.ChatItem) bool { return it.Thought.DurationMs != nil })
}

// A permission request closes the stretch; the provider's own close that
// comes after it is late and changes nothing: the item keeps its text and
// its first duration, and no other thought shows.
func TestThreadThoughtLateClose(t *testing.T) {
	f := newThreadFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th1", Text: "Let me "})
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th1", Text: "check."})
	f.wait(t, "the thought opens", "th1", func(it koewire.ChatItem) bool { return it.Thought != nil })
	f.advance(2 * time.Second)
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "edit", ToolUseID: "p1", ToolCallID: "e1", Permission: koewire.Text{Text: "Edit a.go?"}})
	closed := f.wait(t, "the request closes it", "th1", func(it koewire.ChatItem) bool { return it.Thought.DurationMs != nil })
	if closed.Thought.Text != "Let me check." || *closed.Thought.DurationMs != 2000 {
		t.Fatalf("closed thought %+v", closed.Thought)
	}
	f.advance(5 * time.Second)
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th1", ThoughtDone: true})
	f.emit(provider.Event{Kind: provider.EvResponse, ID: "r1", Text: "Done."})
	f.wait(t, "the reply shows", "r1", func(it koewire.ChatItem) bool { return it.Assistant != nil })
	it, _ := findItem(f.page(t, "", "", 0).Items, "th1")
	if it.Rev != closed.Rev || it.Thought.Text != "Let me check." || *it.Thought.DurationMs != 2000 {
		t.Fatalf("the late close changed the thought: rev %d (was %d), %+v", it.Rev, closed.Rev, it.Thought)
	}
	if n := len(f.kindOf(t, koewire.ChatItemKindThought)); n != 1 {
		t.Fatalf("%d thought items", n)
	}
}

// A provider that learns of a stretch once it is over sends it whole, with
// the agent's duration; it closes an open stretch it continues.
func TestThreadThoughtClosedWhole(t *testing.T) {
	f := newThreadFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th1", Text: "whole", ThoughtDone: true, Duration: new(4200 * time.Millisecond)})
	it := f.wait(t, "the whole thought shows", "th1", func(it koewire.ChatItem) bool { return it.Thought != nil })
	if it.Thought.Text != "whole" || it.Thought.DurationMs == nil || *it.Thought.DurationMs != 4200 {
		t.Fatalf("whole thought %+v", it.Thought)
	}
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th2", Text: "a"})
	f.wait(t, "the next stretch opens", "th2", func(it koewire.ChatItem) bool { return it.Thought != nil })
	f.advance(time.Second)
	f.emit(provider.Event{Kind: provider.EvThought, Text: "b", ThoughtDone: true})
	it = f.wait(t, "the stretch closes", "th2", func(it koewire.ChatItem) bool { return it.Thought.DurationMs != nil })
	if it.Thought.Text != "ab" || *it.Thought.DurationMs != 1000 {
		t.Fatalf("closed thought %+v", it.Thought)
	}
	// A long stretch keeps its start, within the bound.
	f.emit(provider.Event{Kind: provider.EvThought, ID: "th3", Text: strings.Repeat("é", 100_000), ThoughtDone: true})
	it = f.wait(t, "the long thought shows", "th3", func(it koewire.ChatItem) bool { return it.Thought != nil })
	if n := len(it.Thought.Text); n > 64<<10 || n < 60<<10 || !strings.HasPrefix(strings.Repeat("é", 100_000), it.Thought.Text) {
		t.Fatalf("long thought of %d bytes", n)
	}
}
