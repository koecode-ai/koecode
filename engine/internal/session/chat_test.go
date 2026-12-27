// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// chatFixture is a running session of the stub provider.
type chatFixture struct {
	m  *session.Manager
	p  *stubProvider
	id string
}

func newChatFixture(t *testing.T, configure func(*session.Config)) *chatFixture {
	t.Helper()
	f := &chatFixture{p: newStubProvider()}
	f.m = newStubManager(t, f.p, configure)
	ctx := context.Background()
	rec, err := f.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	f.id = rec.ID()
	if err := f.m.Resume(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *chatFixture) emit(ev provider.Event) { f.p.session(f.id).emit(ev) }

// page is ChatHistory, failing the test on an error.
func (f *chatFixture) page(t *testing.T, before, after string, limit int) session.ChatPage {
	t.Helper()
	p, err := f.m.ChatHistory(context.Background(), f.id, before, after, limit)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// peers emits n peer messages named prefix0…, at t0 + i seconds, and
// waits until the chat has the last one.
func (f *chatFixture) peers(t *testing.T, prefix string, n int, t0 time.Time) {
	t.Helper()
	for i := range n {
		f.emit(provider.Event{Kind: provider.EvPeerMessage, ID: fmt.Sprint(prefix, i), Text: "hola", Time: t0.Add(time.Duration(i) * time.Second)})
	}
	last := fmt.Sprint(prefix, n-1)
	testutil.Eventually(t, "the chat has "+last, 10*time.Second, func() bool {
		return slices.ContainsFunc(f.page(t, "", "", 1000).Items, func(it koewire.ChatItem) bool { return it.ID == last })
	})
}

func itemIDs(items []koewire.ChatItem) string {
	var s []string
	for _, it := range items {
		s = append(s, it.ID)
	}
	return strings.Join(s, ",")
}

func findItem(items []koewire.ChatItem, id string) (koewire.ChatItem, int) {
	n := 0
	var found koewire.ChatItem
	for _, it := range items {
		if it.ID == id {
			found = it
			n++
		}
	}
	return found, n
}

// A tool goes from running to finished with the same id and a
// higher rev; after returns only what changed; a cursor of another run
// gives the newest page.
func TestChatToolRevisionAndAfter(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "t1", Input: []byte(`{"file_path":"a"}`)})
	var running koewire.ChatItem
	testutil.Eventually(t, "the tool runs", 10*time.Second, func() bool {
		running, _ = findItem(f.page(t, "", "", 0).Items, "t1")
		return running.Tool != nil
	})
	if running.Tool.State != koewire.ChatToolStateRunning || running.Kind != koewire.ChatItemKindTool || running.Rev == 0 {
		t.Fatalf("running item %+v", running)
	}
	first := f.page(t, "", "", 0)
	if first.HasMore || !strings.HasPrefix(first.Cursor, f.m.BootID()+".p0.") {
		t.Fatalf("newest page %+v", first)
	}

	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "t1", Success: true})
	var done koewire.ChatItem
	testutil.Eventually(t, "the tool ends", 10*time.Second, func() bool {
		done, _ = findItem(f.page(t, "", "", 0).Items, "t1")
		return done.Tool.State != koewire.ChatToolStateRunning
	})
	if done.Tool.State != koewire.ChatToolStateSucceeded || done.Rev <= running.Rev || done.Ts != running.Ts {
		t.Fatalf("finished %+v after %+v", done, running)
	}
	if _, n := findItem(f.page(t, "", "", 0).Items, "t1"); n != 1 {
		t.Fatalf("the tool is %d items", n)
	}

	// after: only the tool, which changed; then nothing.
	changed := f.page(t, "", first.Cursor, 0)
	if itemIDs(changed.Items) != "t1" || changed.HasMore || changed.Cursor != fmt.Sprint(f.m.BootID(), ".", done.Rev) {
		t.Fatalf("after %q: %+v", first.Cursor, changed)
	}
	if again := f.page(t, "", changed.Cursor, 0); len(again.Items) != 0 || again.Cursor != "" || again.HasMore {
		t.Fatalf("after %q again: %+v", changed.Cursor, again)
	}
	// after with a limit: the changes in order, page by page.
	f.peers(t, "p", 3, time.Now())
	one := f.page(t, "", changed.Cursor, 2)
	two := f.page(t, "", one.Cursor, 2)
	if itemIDs(one.Items) != "p0,p1" || !one.HasMore || itemIDs(two.Items) != "p2" || two.HasMore {
		t.Fatalf("after by 2: %+v then %+v", one, two)
	}

	// A cursor of another run, or one that cannot be read, is a first load.
	newest := f.page(t, "", "", 2)
	for _, c := range []string{"0b5f9a3e-1c2d-4e5f-8a9b-0c1d2e3f4a5b.1", "nonsense", f.m.BootID() + ".x"} {
		for _, p := range []session.ChatPage{f.page(t, "", c, 2), f.page(t, c, "", 2)} {
			if !p.Reset || itemIDs(p.Items) != itemIDs(newest.Items) || p.HasMore != newest.HasMore || !p.HasMore || p.Cursor != newest.Cursor {
				t.Fatalf("cursor %q: %+v, want %+v", c, p, newest)
			}
		}
	}
}

// A subagent card goes from running to finished; a stop of a subagent
// the chat never saw start (Claude Code's own compaction and forks send
// SubagentStop without SubagentStart) adds no card.
func TestChatSubagentStopWithoutStart(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "fork"})
	f.emit(provider.Event{Kind: provider.EvSubagentStarted, SubagentID: "sa", Source: "Explore"})
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "sa"})
	var card koewire.ChatItem
	testutil.Eventually(t, "the subagent ends", 10*time.Second, func() bool {
		card, _ = findItem(f.page(t, "", "", 0).Items, "sa")
		return card.Subagent != nil && !card.Subagent.Running
	})
	if card.Kind != koewire.ChatItemKindSubagent || card.Subagent.SubagentType != "Explore" {
		t.Fatalf("card %+v", card)
	}
	items := f.page(t, "", "", 0).Items
	if _, n := findItem(items, "fork"); n != 0 {
		t.Fatalf("a stop without a start made a card: %s", itemIDs(items))
	}
}

// Before goes back page by page, from the record into the
// provider's history, which the record overrides for the same id.
func TestChatBeforeIntoProviderHistory(t *testing.T) {
	f := newChatFixture(t, nil)
	t0 := time.Now().Add(-time.Hour)
	at := func(i int) int64 { return t0.Add(time.Duration(i) * time.Second).UnixMilli() }
	assistant := func(id string, i int) koewire.ChatItem {
		return koewire.ChatItem{ID: id, Ts: at(i), Kind: koewire.ChatItemKindAssistant, Assistant: &koewire.ChatAssistant{Text: id}}
	}
	f.p.mu.Lock()
	// h2 is also live (the record's copy wins); h9 is newer than the
	// first live items and goes among them.
	f.p.history = []koewire.ChatItem{assistant("h0", 0), assistant("h1", 1), assistant("q1", 2), assistant("h3", 3), assistant("h9", 12)}
	f.p.mu.Unlock()
	f.peers(t, "q", 4, t0.Add(10*time.Second)) // q0…q3 at 10…13 s; q1 is also in the history at 2 s

	all := f.page(t, "", "", 100)
	if got := itemIDs(all.Items); got != "h0,h1,h3,q0,q1,h9,q2,q3" {
		t.Fatalf("whole chat %s", got)
	}
	if q1, _ := findItem(all.Items, "q1"); q1.Peer == nil || q1.Rev == 0 {
		t.Fatalf("q1 is not the record's copy: %+v", q1)
	}
	if h0, _ := findItem(all.Items, "h0"); h0.SessionID != f.id || h0.Rev != 0 {
		t.Fatalf("history item %+v", h0)
	}

	var pages []string
	p := f.page(t, "", "", 3)
	pages = append(pages, itemIDs(p.Items))
	for p.HasMore {
		if !strings.HasPrefix(p.Cursor, f.m.BootID()+".p") {
			t.Fatalf("cursor %q", p.Cursor)
		}
		p = f.page(t, p.Cursor, "", 3)
		pages = append(pages, itemIDs(p.Items))
	}
	if got := strings.Join(pages, " | "); got != "h9,q2,q3 | h3,q0,q1 | h0,h1" {
		t.Fatalf("pages back: %s", got)
	}
	if p.Cursor != f.m.BootID()+".p0" {
		t.Fatalf("last cursor %q", p.Cursor)
	}
	if past := f.page(t, p.Cursor, "", 3); len(past.Items) != 0 || past.HasMore || past.Cursor != "" {
		t.Fatalf("before the first item: %+v", past)
	}
}

// The record keeps the newest ChatLimit items in order of ts and arrival;
// older ones are left to the provider's history.
func TestChatRecordOrderAndLimit(t *testing.T) {
	f := newChatFixture(t, func(c *session.Config) { c.ChatLimit = 4 })
	t0 := time.Now()
	f.peers(t, "a", 3, t0)
	// An item dated before the others goes before them; one of the same ts
	// goes after the ones that arrived first.
	f.emit(provider.Event{Kind: provider.EvPeerMessage, ID: "old", Text: "x", Time: t0.Add(-time.Second)})
	f.emit(provider.Event{Kind: provider.EvPeerMessage, ID: "same", Text: "x", Time: t0.Add(time.Second)})
	testutil.Eventually(t, "five items", 10*time.Second, func() bool {
		_, n := findItem(f.page(t, "", "", 100).Items, "same")
		return n == 1
	})
	items := f.page(t, "", "", 100).Items
	if got := itemIDs(items); got != "a0,a1,same,a2" {
		t.Fatalf("record %s (old dropped as the oldest)", got)
	}
	var revs []int64
	for _, it := range items {
		revs = append(revs, it.Rev)
	}
	if !slices.Equal(revs, []int64{1, 2, 5, 3}) {
		t.Fatalf("revs %v", revs)
	}
}

// The ids of the live chat are the ones the history read from
// the fake Claude's transcript gives.
func TestChatIDsLiveAndHistory(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{
		{Tool: &script.ToolCall{Name: "Read", Input: map[string]any{"file_path": "{{cwd}}/README.md"}, Response: map[string]any{"content": "léeme"}}},
		script.Say("Leído: {{prompt}}"),
		script.Stop(),
	}}}
	var prov provider.Provider
	h := newHarnessWith(t, sc, func(c *session.Config) { prov = c.Providers[0] })
	c := connect(t, h.m)
	id := open(t, h, c)
	sub := h.m.Subscribe(session.SubscribeOptions{SessionID: id})
	defer sub.Close()

	send(t, c, id, "lee el README", "msg-1")
	live := map[string]koewire.ChatItem{}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("live chat %v: %v", live, err)
		}
		if up, ok := ev.Frame.(*koewire.ChatUpsert); ok {
			live[up.Item.ID] = up.Item
		}
		if _, ok := live["msg-1"]; ok && len(live) >= 3 && slices.ContainsFunc(mapsValues(live), func(it koewire.ChatItem) bool {
			return it.Assistant != nil && it.Assistant.Text == "Leído: lee el README"
		}) {
			break
		}
	}
	var liveIDs []string
	for _, it := range live {
		if it.User != nil || it.Assistant != nil || it.Tool != nil {
			liveIDs = append(liveIDs, string(it.Kind)+":"+it.ID)
		}
	}
	slices.Sort(liveIDs)

	rec, _ := h.m.Store().Session(id)
	hr := prov.(provider.HistoryReader)
	testutil.Eventually(t, "the history has the reply", 10*time.Second, func() bool {
		hist, err := hr.History(context.Background(), provider.SessionConfig{SessionID: id, Cwd: rec.Session.FullPath, AgentSessionID: rec.AgentSessionID})
		if err != nil {
			t.Fatal(err)
		}
		var histIDs []string
		for _, it := range hist {
			histIDs = append(histIDs, string(it.Kind)+":"+it.ID)
		}
		slices.Sort(histIDs)
		if slices.Equal(histIDs, liveIDs) {
			return true
		}
		t.Logf("live %v, history %v", liveIDs, histIDs)
		return false
	})
	if len(liveIDs) != 3 {
		t.Fatalf("live items %v", liveIDs)
	}
	// So the whole chat holds each of them once.
	all, err := h.m.ChatHistory(context.Background(), id, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range all.Items {
		if _, n := findItem(all.Items, it.ID); n != 1 || (it.User != nil || it.Assistant != nil || it.Tool != nil) && it.Rev == 0 {
			t.Fatalf("item %+v in %s", it, itemIDs(all.Items))
		}
	}
}

func mapsValues[K comparable, V any](m map[K]V) []V {
	out := make([]V, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func TestHistorySkipsEmptyImageRows(t *testing.T) {
	f := newChatFixture(t, nil)
	f.p.mu.Lock()
	f.p.history = []koewire.ChatItem{{ID: "empty", Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{}}}
	f.p.mu.Unlock()
	if _, i := findItem(f.page(t, "", "", 100).Items, "empty"); i != 0 {
		t.Fatal("empty user item")
	}
}

func TestChatHistoryBudget(t *testing.T) {
	f := newChatFixture(t, nil)
	now := time.Now()
	f.peers(t, "base", 1, now)
	base := f.page(t, "", "", 1).Cursor
	for i := range 5 {
		f.emit(provider.Event{Kind: provider.EvPeerMessage, ID: fmt.Sprint("big", i), Text: strings.Repeat("x", 400<<10), Time: now.Add(time.Duration(i+1) * time.Second)})
	}
	testutil.Eventually(t, "five large messages", 10*time.Second, func() bool { return itemIDs(f.page(t, "", "", 1).Items) == "big4" })
	c := connect(t, f.m)
	read := func(p koewire.ChatHistoryParams, want string, more bool) *string {
		p.SessionID = f.id
		r, err := koewire.RPCChatHistory.ParseResult(call(t, c, koewire.MethodChatHistory, &p))
		if err != nil {
			t.Fatal(err)
		}
		if itemIDs(r.Items) != want || r.HasMore != more || r.Cursor == nil {
			t.Fatalf("got %s more=%v, want %s more=%v", itemIDs(r.Items), r.HasMore, want, more)
		}
		return r.Cursor
	}
	newest := read(koewire.ChatHistoryParams{}, "big3,big4", true)
	older := read(koewire.ChatHistoryParams{Before: newest}, "big1,big2", true)
	read(koewire.ChatHistoryParams{Before: older}, "base0,big0", false)
	next := read(koewire.ChatHistoryParams{After: &base}, "big0,big1", true)
	next = read(koewire.ChatHistoryParams{After: next}, "big2,big3", true)
	read(koewire.ChatHistoryParams{After: next}, "big4", false)
}

func TestChatHistoryGap(t *testing.T) {
	f := newChatFixture(t, func(c *session.Config) { c.ChatLimit = 4 })
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	f.emit(provider.Event{Kind: provider.EvSubagentStarted, SubagentID: "sa", Source: "general-purpose"})
	f.settled(t)
	now := time.Now().Add(time.Second)
	f.peers(t, "p", 2, now)
	old := f.page(t, "", "", 1).Cursor
	f.peers(t, "q", 1, now.Add(2*time.Second))
	boundary := f.page(t, "", "", 1).Cursor
	f.peers(t, "r", 3, now.Add(3*time.Second))
	if card, _ := findItem(f.page(t, "", "", 4).Items, "sa"); card.Subagent == nil || !card.Subagent.Running {
		t.Fatal("active card was evicted")
	}
	c := connect(t, f.m)
	page, err := koewire.RPCChatHistory.ParseResult(call(t, c, koewire.MethodChatHistory, &koewire.ChatHistoryParams{SessionID: f.id, After: &old, Limit: new(int64(2))}))
	if err != nil {
		t.Fatal(err)
	}
	if page.Reset == nil || !*page.Reset || !page.HasMore || page.Cursor == nil || *page.Cursor != f.page(t, "", "", 2).Cursor {
		t.Fatalf("expected replacement page: %+v", page)
	}
	if got := itemIDs(page.Items); got != "r1,r2" {
		t.Fatalf("stale cursor returned %s instead of newest page", got)
	}
	if got := itemIDs(f.page(t, "", boundary, 2).Items); got != "r0,r1" {
		t.Fatalf("valid cursor returned %s", got)
	}
}
