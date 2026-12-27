// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex_test

// The work thread of a Codex session as the engine publishes it: the fake
// server replays the text recording with tool, reasoning and plan
// notifications added to its turn, and the session, on a clock the test
// controls, publishes the chat items.

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/wire/koewire"
)

// steppedClock is the session's clock: each reading is step after the one
// before, so a span the engine measures is a whole number of steps, at
// least one.
type steppedClock struct {
	mu   sync.Mutex
	t    time.Time
	step time.Duration
}

func (c *steppedClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(c.step)
	return c.t
}

// threadRecording is the text recording with lines (server notifications
// of its first turn, {{thread}} and {{uuid:2}} its thread and turn) added
// right after the turn's user message, written to a file of the test's.
func threadRecording(t *testing.T, lines ...string) string {
	t.Helper()
	raw, err := recordings.File("text")
	if err != nil {
		t.Fatal(err)
	}
	mark := []byte(`"method":"item/completed","params":{"item":{"type":"userMessage"`)
	i := bytes.Index(raw, mark)
	if i < 0 {
		t.Fatal("the text recording has no user message")
	}
	i += bytes.IndexByte(raw[i:], '\n') + 1
	var b bytes.Buffer
	b.Write(raw[:i])
	for _, l := range lines {
		b.WriteString(`{"kind":"server","message":{"method":` + l + `}}` + "\n")
	}
	b.Write(raw[i:])
	path := filepath.Join(t.TempDir(), "thread.jsonl")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// notification is a recording's notification line (after its "method":)
// of method with params.
func notification(method, params string) string {
	return `"` + method + `","params":` + params
}

// threadTurn runs one turn of a Codex session over the fake server
// replaying lines, on the stepped clock, and returns every chat item the
// session published during it, in order, once the turn's answer came.
func threadTurn(t *testing.T, lines ...string) []koewire.ChatItem {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state, cwd := filepath.Join(base, "state"), filepath.Join(base, "proj")
	for _, d := range []string{state, cwd} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	opts, _ := fakeprovider.Options(t, threadRecording(t, lines...))
	clock := &steppedClock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), step: 100 * time.Millisecond}
	m, err := session.NewManager(session.Config{StateDir: state, Providers: []provider.Provider{codex.New(opts)},
		Grace: 2 * time.Second, Now: clock.now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	r := &termRig{m: m, cwd: cwd}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id := r.create(t, ctx)
	sub := m.Subscribe(session.SubscribeOptions{SessionID: id})
	defer sub.Close()
	r.prompt(t, ctx, id, "msg-1", "[text] Say hello.")
	var out []koewire.ChatItem
	for {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("the chat %+v: %v", out, err)
		}
		up, ok := ev.Frame.(*koewire.ChatUpsert)
		if !ok {
			continue
		}
		out = append(out, up.Item)
		if a := up.Item.Assistant; a != nil && strings.HasPrefix(a.Text, "Hello from the scripted model") {
			return out
		}
	}
}

// lastOf is the last version published of item id.
func lastOf(t *testing.T, items []koewire.ChatItem, id string) koewire.ChatItem {
	t.Helper()
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].ID == id {
			return items[i]
		}
	}
	t.Fatalf("no item %s in %+v", id, items)
	return koewire.ChatItem{}
}

// A Codex command shows the tail of its output, its exit code and the
// duration Codex measured; a call Codex gives no duration (a file change)
// is timed by the session's clock.
func TestThreadToolsInTheSession(t *testing.T) {
	cmd := `{"type":"commandExecution","id":"c1","command":"make","cwd":"{{dir}}","commandActions":[],"status":"inProgress"}`
	cmdDone := `{"type":"commandExecution","id":"c1","command":"make","cwd":"{{dir}}","commandActions":[],"status":"failed","exitCode":2,"durationMs":1234,"aggregatedOutput":"\u001b[31mbuild\r\nerror\n"}`
	edit := `{"type":"fileChange","id":"f1","status":"inProgress","changes":[{"path":"{{dir}}/a.go","kind":{"type":"add"},"diff":"x\n"}]}`
	editDone := strings.Replace(edit, "inProgress", "completed", 1)
	at := func(method, item string) string {
		return notification(method, `{"threadId":"{{thread}}","turnId":"{{uuid:2}}","startedAtMs":0,"completedAtMs":0,"item":`+item+`}`)
	}
	items := threadTurn(t, at("item/started", cmd), at("item/completed", cmdDone), at("item/started", edit), at("item/completed", editDone))

	c1 := lastOf(t, items, "c1").Tool
	if c1 == nil || c1.Kind == nil || *c1.Kind != koewire.ChatToolKindExecute || c1.State != koewire.ChatToolStateFailed {
		t.Fatalf("command %+v", c1)
	}
	if o := c1.Output; o == nil || o.Text != "build\nerror" || o.Truncated || o.ExitCode == nil || *o.ExitCode != 2 {
		t.Errorf("command output %+v", c1.Output)
	}
	if c1.DurationMs == nil || *c1.DurationMs != 1234 {
		t.Errorf("command duration %v, want Codex's 1234", c1.DurationMs)
	}
	f1 := lastOf(t, items, "f1").Tool
	if f1 == nil || f1.Kind == nil || *f1.Kind != koewire.ChatToolKindEdit || f1.Output != nil {
		t.Fatalf("file change %+v", f1)
	}
	if len(f1.Locations) != 1 || f1.Locations[0].Path != "a.go" {
		t.Errorf("file change locations %+v", f1.Locations)
	}
	if d := f1.DurationMs; d == nil || *d < 100 || *d%100 != 0 {
		t.Errorf("file change duration %v, want the session clock's, whole steps of 100 ms", d)
	}
}

// A Codex reasoning item is a thought of the session: the chat shows it
// thinking from the item's start, then its summary and the time Codex
// took.
func TestThreadThoughtInTheSession(t *testing.T) {
	at := func(method, ms, item string) string {
		return notification(method, `{"threadId":"{{thread}}","turnId":"{{uuid:2}}",`+ms+`,"item":`+item+`}`)
	}
	items := threadTurn(t,
		at("item/started", `"startedAtMs":1000`, `{"type":"reasoning","id":"rs_1","summary":[],"content":[]}`),
		at("item/completed", `"completedAtMs":3345`, `{"type":"reasoning","id":"rs_1","summary":["Look first."],"content":[]}`))
	var versions []koewire.ChatItem
	for _, it := range items {
		if it.ID == "rs_1" {
			versions = append(versions, it)
		}
	}
	if len(versions) != 2 || versions[0].Kind != koewire.ChatItemKindThought || versions[0].Thought == nil || versions[0].Thought.Text != "" ||
		versions[0].Thought.DurationMs != nil {
		t.Fatalf("the thought while it thinks %+v", versions)
	}
	if th := versions[1].Thought; th == nil || th.Text != "Look first." || th.DurationMs == nil || *th.DurationMs != 2345 || versions[1].Rev <= versions[0].Rev {
		t.Fatalf("the thought done %+v (rev %d after %d)", th, versions[1].Rev, versions[0].Rev)
	}
}

// Codex's plan is one item of the turn: two updates publish the same id,
// the second with a higher rev and its steps replacing the first's.
func TestThreadPlanInTheSession(t *testing.T) {
	plan := func(steps string) string {
		return notification("turn/plan/updated", `{"threadId":"{{thread}}","turnId":"{{uuid:2}}","explanation":null,"plan":`+steps+`}`)
	}
	items := threadTurn(t,
		plan(`[{"step":"Read","status":"inProgress"},{"step":"Edit","status":"pending"}]`),
		plan(`[{"step":"Read","status":"completed"},{"step":"Edit","status":"inProgress"}]`))
	var plans []koewire.ChatItem
	for _, it := range items {
		if it.Kind == koewire.ChatItemKindPlan {
			plans = append(plans, it)
		}
	}
	if len(plans) != 2 || plans[0].ID != plans[1].ID || plans[1].Rev <= plans[0].Rev {
		t.Fatalf("plans %+v", plans)
	}
	if e := plans[1].Plan.Entries; len(e) != 2 || e[0].Status != koewire.ChatPlanEntryStatusCompleted || e[1].Status != koewire.ChatPlanEntryStatusInProgress {
		t.Fatalf("the plan after the update %+v", e)
	}
}
