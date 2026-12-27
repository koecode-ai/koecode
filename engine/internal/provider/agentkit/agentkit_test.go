// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
)

func TestRecentForgetsTheOldest(t *testing.T) {
	r := NewRecent[string, int](2)
	r.Set("a", 1)
	r.Set("b", 2)
	r.Set("a", 3) // not new: a stays first
	r.Set("c", 4)
	if r.Has("a") || r.Value("b") != 2 || r.Value("c") != 4 || r.Len() != 2 {
		t.Fatalf("keys %v", r.Keys())
	}
	r.Delete("b")
	if got := r.Keys(); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("after delete: %v", got)
	}
	if _, ok := r.Get("b"); ok {
		t.Fatal("b still recorded")
	}
}

// TestQueueKeepsEveryRequestByKey: the queue only keeps the open requests
// in order to answer them by id; it reports nothing (each request is
// reported when the agent asks it, not once the ones before it close).
func TestQueueKeepsEveryRequestByKey(t *testing.T) {
	var q Queue[int]
	q.Ask("1", 1)
	q.Ask("2", 2)
	q.Ask("3", 3)
	if q.Len() != 3 || q.Head().Key != "1" {
		t.Fatalf("len %d head %+v", q.Len(), q.Head())
	}
	if e := q.Find(func(e *Entry[int]) bool { return e.Value == 2 }); e == nil || e.Key != "2" {
		t.Fatalf("find: %+v", e)
	}
	// A request that is not the first closes on its own.
	if e, i := q.Remove("2"); e == nil || i != 1 || e.Value != 2 {
		t.Fatalf("remove: %+v %d", e, i)
	}
	if e, i := q.Remove("2"); e != nil || i != -1 {
		t.Fatal("removed twice")
	}
	var keys []string
	for _, e := range q.Entries() {
		keys = append(keys, e.Key)
	}
	if !slices.Equal(keys, []string{"1", "3"}) || q.Index("3") != 1 {
		t.Fatalf("entries %v", keys)
	}
	q.Clear()
	if q.Len() != 0 || q.Head() != nil {
		t.Fatal("not cleared")
	}
}

func TestSubagents(t *testing.T) {
	var s Subagents
	if sub, ok := s.Owner("root", "root"); !ok || sub != "" {
		t.Fatal("root not owned")
	}
	if _, ok := s.Owner("x", "root"); ok {
		t.Fatal("stranger owned")
	}
	if got := s.Start("a", "explore"); len(got) != 1 || got[0].Kind != provider.EvSubagentStarted || got[0].Source != "explore" {
		t.Fatalf("start: %v", got)
	}
	if got := s.Start("a", ""); got != nil {
		t.Fatal("started twice")
	}
	s.Start("b", "")
	s.Follow("old")
	if sub, ok := s.Owner("old", "root"); !ok || sub != "old" || s.Running("old") {
		t.Fatal("followed subagent")
	}
	if got := s.Stop("a"); len(got) != 1 || got[0].SubagentID != "a" {
		t.Fatalf("stop: %v", got)
	}
	if got := s.Stop("a"); got != nil {
		t.Fatal("stopped twice")
	}
	s.Start("c", "")
	var ids []string
	for _, ev := range s.StopAll() {
		ids = append(ids, ev.SubagentID)
	}
	if !slices.Equal(ids, []string{"b", "c"}) {
		t.Fatalf("stop all: %v", ids)
	}
	s.Reset()
	if s.Known("b") {
		t.Fatal("not reset")
	}
}

func TestTailKeepsTheEnd(t *testing.T) {
	var tl Tail
	_, _ = tl.Write([]byte(strings.Repeat("x", 5*TailSize)))
	_, _ = tl.Write([]byte("end\n"))
	if s := tl.String(); len(s) != TailSize-1 || !strings.HasSuffix(s, "xend") {
		t.Fatalf("tail of %d bytes: …%q", len(s), s[len(s)-8:])
	}
	if n := len(tl.Bytes()); n > 4*TailSize {
		t.Fatalf("kept %d bytes", n)
	}
}

func TestTailLast(t *testing.T) {
	var tl Tail
	_, _ = tl.Write([]byte("first\n" + strings.Repeat("y", 100) + " last \n"))
	if s := tl.Last(10); s != "yyy last" {
		t.Fatalf("Last(10) = %q", s)
	}
	_, _ = tl.Write([]byte(strings.Repeat("z", 2*TailSize)))
	if s := tl.Last(10 * TailSize); len(s) != TailSize {
		t.Fatalf("Last beyond TailSize kept %d bytes", len(s))
	}
}

func TestSlash(t *testing.T) {
	for text, want := range map[string]string{
		"/clear":               provider.ClearCommand,
		"  /clear \n":          provider.ClearCommand,
		"/clear and then this": "",
		"/compact":             CompactCommand,
		"/compact keep tests":  CompactCommand,
		"/compacting":          "/compacting",
		"hello /clear":         "",
		"/foo":                 "/foo",
		"/review the diff":     "/review",
		"/src/app no compila":  "",
		"/":                    "",
		"/ hello":              "",
		"/foo/bar":             "",
	} {
		if got := Slash(text); got != want {
			t.Errorf("Slash(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestClientID(t *testing.T) {
	if got := ClientID(provider.PromptContext{MessageID: "engine"}, provider.Prompt{MessageID: "own"}); got != "engine" {
		t.Fatal(got)
	}
	if got := ClientID(provider.PromptContext{}, provider.Prompt{MessageID: "own"}); got != "own" {
		t.Fatal(got)
	}
}

// provenanceHost knows the provenance of one prompt: by its text, as a
// typed one, and by its prompt id promptID, as a sent one.
type provenanceHost struct {
	provider.AllowAll
	text, id string
	promptID string
}

func (h provenanceHost) PromptSent(_ string, p provider.Prompt) provider.PromptContext {
	if h.promptID != "" && p.ID == h.promptID {
		return provider.PromptContext{MessageID: h.id}
	}
	return provider.PromptContext{}
}

func (h provenanceHost) PromptSubmitted(_, text string) provider.PromptContext {
	if text == h.text {
		return provider.PromptContext{MessageID: h.id}
	}
	return provider.PromptContext{}
}

func TestTypedPromptID(t *testing.T) {
	h := provenanceHost{text: "known", id: "client-1"}
	if got := TypedPromptID(h, "S1", "known", "item-1"); got != "client-1" {
		t.Errorf("known prompt: %q", got)
	}
	if got := TypedPromptID(h, "S1", "typed", "item-2"); got != "item-2" {
		t.Errorf("typed prompt: %q, want its item id", got)
	}
}

func TestPromptIDs(t *testing.T) {
	var p PromptIDs
	if _, ok := p.Get("m"); ok {
		t.Fatal("empty record has m")
	}
	p.Put("m", "")
	if id, ok := p.Get("m"); !ok || id != "" {
		t.Fatal("engine prompt not recorded")
	}
}

func TestEmitterShutdown(t *testing.T) {
	e := NewEmitter()
	e.Emit(provider.Event{Kind: provider.EvResponse})
	if ev := <-e.Events(); ev.Time.IsZero() {
		t.Fatal("no time")
	}
	// An Emit blocked on a full channel gives up on Shutdown.
	for range EventBuffer {
		e.Emit(provider.Event{Kind: provider.EvResponse})
	}
	blocked := make(chan struct{})
	go func() {
		e.Emit(provider.Event{Kind: provider.EvResponse})
		close(blocked)
	}()
	stopErr := errors.New("stop")
	if err := e.Shutdown(func() error { return stopErr }); err != stopErr {
		t.Fatalf("shutdown: %v", err)
	}
	select {
	case <-blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("emit still blocked")
	}
	if err := e.Shutdown(nil); err != nil {
		t.Fatal("second shutdown")
	}
	e.Emit(provider.Event{}) // dropped, no panic
	n := 0
	for range e.Events() {
		n++
	}
	if n != EventBuffer {
		t.Fatalf("%d events left", n)
	}
}
