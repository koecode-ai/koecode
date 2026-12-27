// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// optionsProvider is an agent without a process that names options of its
// own: the test pushes its events and reads the answers it got.
type optionsProvider struct {
	mu       sync.Mutex
	sessions map[string]*optionsSession
}

func (p *optionsProvider) Kind() koewire.AgentProvider                { return koewire.AgentProviderClaudeCode }
func (p *optionsProvider) Capabilities() []koewire.ProviderCapability { return nil }
func (p *optionsProvider) Close() error                               { return nil }

func (p *optionsProvider) Open(_ context.Context, cfg provider.SessionConfig, _ provider.Host) (provider.Session, error) {
	s := &optionsSession{id: cfg.SessionID, events: make(chan provider.Event, 64), done: make(chan struct{})}
	s.events <- provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent-" + cfg.SessionID}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sessions == nil {
		p.sessions = map[string]*optionsSession{}
	}
	p.sessions[cfg.SessionID] = s
	return s, nil
}

func (p *optionsProvider) session(id string) *optionsSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sessions[id]
}

type optionsSession struct {
	id      string
	events  chan provider.Event
	done    chan struct{}
	mu      sync.Mutex
	closed  bool
	answers []provider.PermissionAnswer
}

func (s *optionsSession) Launch() provider.Launch {
	return provider.Launch{Terminal: provider.TerminalNever}
}
func (s *optionsSession) Attach(provider.PTY)                                           {}
func (s *optionsSession) Done() <-chan struct{}                                         { return s.done }
func (s *optionsSession) AgentSessionID() string                                        { return "agent-" + s.id }
func (s *optionsSession) Events() <-chan provider.Event                                 { return s.events }
func (s *optionsSession) SendPrompt(context.Context, provider.Prompt) error             { return nil }
func (s *optionsSession) AnswerQuestion(context.Context, provider.QuestionAnswer) error { return nil }
func (s *optionsSession) Cancel(context.Context) error                                  { return nil }
func (s *optionsSession) History(context.Context) ([]koewire.ChatItem, error)           { return nil, nil }

func (s *optionsSession) AnswerPermission(_ context.Context, a provider.PermissionAnswer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = append(s.answers, a)
	return nil
}

func (s *optionsSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.events)
		close(s.done)
	}
	return nil
}

func (s *optionsSession) sent() []provider.PermissionAnswer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.answers)
}

// emit pushes ev as the agent's, now.
func (s *optionsSession) emit(ev provider.Event) {
	ev.Time = time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.events <- ev
	}
}

// namedOptions are the options an agent names for request prefix.
func namedOptions(prefix string) []koewire.PermissionOption {
	yes, no := "Yes", "No"
	return []koewire.PermissionOption{
		{OptionID: prefix + "-yes", Kind: koewire.PermissionOptionKindAllowOnce, Name: &yes},
		{OptionID: prefix + "-always", Kind: koewire.PermissionOptionKindAllowAlways},
		{OptionID: prefix + "-no", Kind: koewire.PermissionOptionKindRejectOnce, Name: &no},
	}
}

// TestPermissionAnswerByOptionID: permission.answer with option_id picks
// that option whatever its decision says, and the card records it. Attacker:
// an option id that is not the open request's (unknown, another request's)
// or one on a question is invalid_params; nothing reaches the agent, the
// request stays open and its card unchanged.
func TestPermissionAnswerByOptionID(t *testing.T) {
	agent := &optionsProvider{}
	f := newDispatchFixtureWith(t, script.Script{}, func(c *session.Config) { c.Providers = []provider.Provider{agent} })
	w := newKoeWireWatch(t, testclient.ConnectKoeWire(t, f.dialLocal(t), true))
	id := f.createSessionKoeWire(t, w.KoeWire, koewireCreateProject(t, w.KoeWire, f.cwd))
	w.list(t)
	w.idle(t, id)
	s := agent.session(id)
	s.emit(provider.Event{Kind: provider.EvProcessingStarted})
	s.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Edit", ToolUseID: "tu_1", ToolCallID: "tu_1", Permission: texts.PermissionRun("edit a"), Options: namedOptions("tu_1")})
	s.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Write", ToolUseID: "tu_2", ToolCallID: "tu_2", Permission: texts.PermissionRun("edit b"), Options: namedOptions("tu_2")})
	s.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: provider.QuestionTool, ToolUseID: "q_1", Permission: texts.PermissionRun("which?"),
		Question: &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which?", Options: []koewire.QuestionOption{{Label: "A"}}}}, Answers: []int64{}}})
	pp := w.pending(t, id, func(p *koewire.PendingPermission) bool { return p.ToolUseID != nil && *p.ToolUseID == "tu_1" })
	if !slices.Equal(optionIDs(pp.Options), []string{"tu_1-yes", "tu_1-always", "tu_1-no"}) || !pp.AllowAlways {
		t.Fatalf("pending %+v, want the agent's options", pp)
	}
	card := w.item(t, id, "the card of tu_1", func(it koewire.ChatItem) bool { return it.ID == "perm-tu_1" })
	w.item(t, id, "the card of q_1", func(it koewire.ChatItem) bool { return it.ID == "perm-q_1" })

	for _, c := range []struct {
		name   string
		params koewire.PermissionAnswerParams
	}{
		{"unknown option", koewire.PermissionAnswerParams{Decision: koewire.PermissionAnswerParamsDecisionAllow, OptionID: ptr("nope")}},
		{"another request's option", koewire.PermissionAnswerParams{Decision: koewire.PermissionAnswerParamsDecisionAllow, OptionID: ptr("tu_2-yes")}},
		{"empty option", koewire.PermissionAnswerParams{Decision: koewire.PermissionAnswerParamsDecisionAllow, OptionID: ptr("")}},
		{"unknown decision", koewire.PermissionAnswerParams{Decision: "allow_for_a_week"}},
		{"empty decision", koewire.PermissionAnswerParams{}},
	} {
		c.params.SessionID, c.params.RequestID = id, pp.RequestID
		res := w.call(t, koewire.MethodPermissionAnswer, &c.params)
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("%s: %+v, want invalid_params", c.name, res.Error)
		}
	}
	if got := s.sent(); len(got) != 0 {
		t.Fatalf("the agent got %+v", got)
	}
	if p := w.session(id).PendingPermission; p == nil || p.ToolUseID == nil || *p.ToolUseID != "tu_1" {
		t.Fatalf("pending %+v, want tu_1 still open", p)
	}
	for _, it := range w.chat(id, koewire.ChatItemKindPermission) {
		if it.Permission.Outcome != nil || it.Permission.OptionID != nil {
			t.Fatalf("card %s changed: %+v", it.ID, it.Permission)
		}
	}
	if now := w.items[id+"/perm-tu_1"]; now.Rev != card.Rev {
		t.Fatalf("card of tu_1 republished: rev %d, was %d", now.Rev, card.Rev)
	}

	// A valid option: the decision says deny, the option allows always.
	w.mustCall(t, koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: id, RequestID: pp.RequestID, Decision: koewire.PermissionAnswerParamsDecisionDeny, OptionID: ptr("tu_1-always")})
	got := s.sent()
	if len(got) != 1 || got[0].ToolUseID != "tu_1" || got[0].OptionID != "tu_1-always" || !got[0].Granted || !got[0].Always {
		t.Fatalf("the agent got %+v", got)
	}
	done := w.item(t, id, "the card of tu_1 answered", func(it koewire.ChatItem) bool {
		return it.ID == "perm-tu_1" && it.Permission.Outcome != nil
	})
	if *done.Permission.Outcome != koewire.ChatPermissionOutcomeAllowedAlways || done.Permission.OptionID == nil || *done.Permission.OptionID != "tu_1-always" {
		t.Fatalf("card %+v", done.Permission)
	}
	// A decision alone takes the option of its kind.
	w.pending(t, id, func(p *koewire.PendingPermission) bool { return p.ToolUseID != nil && *p.ToolUseID == "tu_2" })
	w.answer(t, id, koewire.PermissionAnswerParamsDecisionDeny)
	if got := s.sent(); len(got) != 2 || got[1].OptionID != "tu_2-no" || got[1].Granted {
		t.Fatalf("the agent got %+v", got)
	}
}

// optionIDs are the ids of opts.
func optionIDs(opts []koewire.PermissionOption) []string {
	var out []string
	for _, o := range opts {
		out = append(out, o.OptionID)
	}
	return out
}
