// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"errors"
	"fmt"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// slotSpawner records the slots closed.
type slotSpawner struct{ closed []string }

func (s *slotSpawner) Start(string, term.Spec) (*term.Terminal, error)   { return nil, nil }
func (s *slotSpawner) StartPiped(string, term.Spec) (*term.Piped, error) { return nil, nil }
func (s *slotSpawner) Get(string) *term.Terminal                         { return nil }
func (s *slotSpawner) Close(slot string) error {
	s.closed = append(s.closed, slot)
	return nil
}

func TestCheckOpen(t *testing.T) {
	sp := &slotSpawner{}
	if _, _, err := CheckOpen(provider.SessionConfig{StateDir: "d", Spawner: sp}, nil, "x"); err == nil {
		t.Fatal("no session id accepted")
	}
	host, served, err := CheckOpen(provider.SessionConfig{SessionID: "S", StateDir: "d", Spawner: sp}, nil, "x")
	if err != nil || !served {
		t.Fatalf("open: %v %v", served, err)
	}
	if _, ok := host.(provider.AllowAll); !ok {
		t.Fatalf("host %T, want AllowAll", host)
	}
	_, served, _ = CheckOpen(provider.SessionConfig{SessionID: "S", StateDir: "d", Spawner: sp, HistoryOnly: true}, nil, "x")
	if served {
		t.Fatal("a history-only session without a conversation starts a server")
	}
	_, served, _ = CheckOpen(provider.SessionConfig{SessionID: "S", StateDir: "d", Spawner: sp, HistoryOnly: true, AgentSessionID: "a"}, nil, "x")
	if !served {
		t.Fatal("a history-only session of a saved conversation has no server")
	}
}

func TestServerSessionBeginPrompt(t *testing.T) {
	h := provenanceHost{text: "known", id: "client-1", promptID: "p-known"}
	s := NewServerSession(provider.SessionConfig{SessionID: "S"}, h, &PromptIDs{})
	if _, err := s.BeginPrompt(provider.Prompt{Text: " \n"}, func() error { t.Fatal("ready asked for an empty prompt"); return nil }); !errors.Is(err, ErrEmptyPrompt) {
		t.Fatalf("empty prompt: %v", err)
	}
	notReady := errors.New("no thread")
	if _, err := s.BeginPrompt(provider.Prompt{Text: "/clear"}, func() error { return notReady }); !errors.Is(err, notReady) {
		t.Fatalf("not ready: %v", err)
	}
	if bp, err := s.BeginPrompt(provider.Prompt{Text: "/compact now"}, nil); err != nil || bp.Slash != CompactCommand || bp.ClientID != "" {
		t.Fatalf("slash: %+v %v", bp, err)
	}
	bp, err := s.BeginPrompt(provider.Prompt{Text: "known", MessageID: "own", ID: "p-known"}, nil)
	if err != nil || bp.Slash != "" || bp.ClientID != "client-1" || bp.Context() != "" {
		t.Fatalf("known prompt: %+v %v", bp, err)
	}
	// A sent prompt is found by its id, never by its text.
	if bp, _ = s.BeginPrompt(provider.Prompt{Text: "known", MessageID: "own", ID: "p-other"}, nil); bp.ClientID != "own" {
		t.Fatalf("a sent prompt found by its text: %+v", bp)
	}
	// A slash command sent as a prompt takes its provenance by id, and
	// gets no context.
	bp, _ = s.BeginPrompt(provider.Prompt{Text: "/review", ID: "p-known", Voice: true}, nil)
	if bp.ClientID != "" {
		t.Fatalf("a slash command took its provenance before it was sent: %+v", bp)
	}
	s.SendsAsPrompt(&bp)
	if bp.ClientID != "client-1" || bp.Context() != "" {
		t.Fatalf("slash sent as a prompt: %+v, context %q", bp, bp.Context())
	}
	bp, _ = s.BeginPrompt(provider.Prompt{Text: "other", MessageID: "own", Voice: true}, nil)
	if bp.ClientID != "own" || !bp.Voice || bp.Context() == "" {
		t.Fatalf("spoken prompt: %+v, context %q", bp, bp.Context())
	}
}

func TestServerSessionResolvePromptID(t *testing.T) {
	prompts := &PromptIDs{}
	prompts.Put("p-1", "client-1")
	s := NewServerSession(provider.SessionConfig{SessionID: "S"}, provenanceHost{text: "known", id: "client-2"}, prompts)
	for _, c := range []struct {
		name, promptID, text, want string
	}{
		{"sent", "p-1", "sent", "client-1"},
		{"typed and known", "p-9", "known", "client-2"},
		{"typed", "", "typed", "item"},
	} {
		ev := provider.Event{Kind: provider.EvPromptSubmitted, ID: "item", Text: c.text}
		s.ResolvePromptID(&ev, c.promptID)
		if ev.MessageID != c.want {
			t.Errorf("%s: %q, want %q", c.name, ev.MessageID, c.want)
		}
	}
}

func TestServerSessionAbortAndClose(t *testing.T) {
	sp := &slotSpawner{}
	s := NewServerSession(provider.SessionConfig{SessionID: "S", Spawner: sp}, provider.AllowAll{}, &PromptIDs{})
	read := false
	err := s.Abort(errors.New("refused"), koewire.Text{Text: "failed"}, func() string { read = true; return "tail" })
	var se *provider.StartError
	if !errors.As(err, &se) || se.Message.Text != "failed" || se.Output != "tail" || !read {
		t.Fatalf("abort: %v", err)
	}
	if s.Ctx.Err() == nil || len(sp.closed) != 1 || sp.closed[0] != ServerSlot {
		t.Fatalf("abort left the context %v, slots closed %v", s.Ctx.Err(), sp.closed)
	}
	own := &provider.StartError{Message: koewire.Text{Text: "own"}}
	if err := s.Abort(fmt.Errorf("open: %w", own), koewire.Text{Text: "other"}, nil); !errors.As(err, &se) || se != own {
		t.Fatalf("a start error of its own: %v", err)
	}

	s = NewServerSession(provider.SessionConfig{SessionID: "S", Spawner: sp}, provider.AllowAll{}, &PromptIDs{})
	s.SetAgentSessionID("a-1")
	if ev := s.ServerExited("Agent", 3); ev.Kind != provider.EvFailed || ev.AgentSessionID != "a-1" {
		t.Fatalf("server exited: %+v", ev)
	}
	go s.Cleared("a-1", "a-2", "m")
	if ev := <-s.Events(); ev.Kind != provider.EvEnded || ev.AgentSessionID != "a-1" || ev.Reason != provider.SourceClear || !ev.Restart {
		t.Fatalf("cleared, ended: %+v", ev)
	}
	if ev := <-s.Events(); ev.Kind != provider.EvStarted || ev.AgentSessionID != "a-2" || ev.Source != provider.SourceClear || ev.Model != "m" {
		t.Fatalf("cleared, started: %+v", ev)
	}
	if err := s.Close(); err != nil || s.Ctx.Err() == nil || len(sp.closed) != 3 {
		t.Fatalf("close: %v, slots closed %v", err, sp.closed)
	}
	if _, open := <-s.Events(); open {
		t.Fatal("events open after Close")
	}
}

func TestHistory(t *testing.T) {
	h := NewHistory("S", func(id string) (string, bool) {
		if id == "p-1" {
			return "client-1", true
		}
		return "", false
	})
	h.User("u-1", "p-1", 1, "sent")
	h.User("u-2", "p-2", 2, "typed")
	h.Add("a-1", 3, koewire.ChatItemKindAssistant).Assistant = &koewire.ChatAssistant{Text: "reply"}
	items := h.Items()
	if len(items) != 3 || items[0].ID != "client-1" || items[1].ID != "u-2" || items[2].SessionID != "S" || items[2].Ts != 3 ||
		items[0].User.Delivery != koewire.ChatUserDeliveryDelivered {
		t.Fatalf("items %+v", items)
	}
	h.At(2).Assistant.Text = "amended"
	if h.Items()[2].Assistant.Text != "amended" {
		t.Fatal("At does not amend the item")
	}
	for i := range 2*provider.HistoryItemLimit + 1 {
		h.Add(fmt.Sprint(i), 0, koewire.ChatItemKindAssistant)
		h.Bound()
	}
	if h.Len() > 2*provider.HistoryItemLimit {
		t.Fatalf("Bound kept %d items", h.Len())
	}
	items = h.Items()
	if len(items) != provider.HistoryItemLimit || items[len(items)-1].ID != fmt.Sprint(2*provider.HistoryItemLimit) {
		t.Fatalf("last items: %d, last %q", len(items), items[len(items)-1].ID)
	}
}
