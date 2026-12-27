// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// stubProvider is a provider without a process (TerminalNever) whose Open and
// session Close can be held, for the races of start and stop. Events are
// pushed by the test through its sessions.
type stubProvider struct {
	// openGate, when not nil, holds Open until it is closed.
	openGate chan struct{}
	// closeGate, when not nil, holds every session's Close until it is
	// closed.
	closeGate chan struct{}
	// openErr makes Open fail.
	openErr error
	// launch is every session's Launch; zero is TerminalNever.
	launch provider.Launch
	// kind is the provider's kind; zero is Claude Code.
	kind koewire.AgentProvider
	// caps are the provider's capabilities (none when nil).
	caps []koewire.ProviderCapability
	// silent: its sessions never acknowledge the engine's own messages.
	// Otherwise each one accepts a new turn's prompt (provider.Prompt.NewTurn,
	// DeliverMessage's) as a protocol agent's prompt call does: it reports
	// the prompt taken under its id (EvPromptSubmitted).
	silent bool
	// modes, when set, are the modes its sessions switch to while open
	// (provider.ModeSwitcher).
	modes []koewire.PermissionMode
	// wrap, when set, is what Open returns for each stub session (one
	// with more interfaces).
	wrap func(*stubSession) provider.Session

	opened chan string // receives the session id when Open is entered

	mu       sync.Mutex
	sessions map[string]*stubSession
	history  []koewire.ChatItem // what every session's History returns
}

func newStubProvider() *stubProvider {
	return &stubProvider{opened: make(chan string, 16), sessions: map[string]*stubSession{}}
}

func (p *stubProvider) Kind() koewire.AgentProvider {
	if p.kind != "" {
		return p.kind
	}
	return koewire.AgentProviderClaudeCode
}

func (p *stubProvider) Capabilities() []koewire.ProviderCapability { return p.caps }

func (p *stubProvider) Open(ctx context.Context, cfg provider.SessionConfig, host provider.Host) (provider.Session, error) {
	p.opened <- cfg.SessionID
	if p.openGate != nil {
		<-p.openGate
	}
	if p.openErr != nil {
		return nil, p.openErr
	}
	s := &stubSession{p: p, cfg: cfg, host: host, events: make(chan provider.Event, 64), done: make(chan struct{})}
	p.mu.Lock()
	p.sessions[cfg.SessionID] = s
	p.mu.Unlock()
	if p.wrap != nil {
		return p.wrap(s), nil
	}
	return s, nil
}

func (p *stubProvider) Close() error { return nil }

func (p *stubProvider) session(id string) *stubSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sessions[id]
}

type stubSession struct {
	p      *stubProvider
	cfg    provider.SessionConfig
	host   provider.Host // the engine's answers (provenance)
	events chan provider.Event
	// done is Done: closed by end, as an agent that ends by itself.
	done    chan struct{}
	endOnce sync.Once

	mu      sync.Mutex
	prompts []string
	// sent is every prompt SendPrompt was given, refused ones included.
	sent   []provider.Prompt
	closed bool
	// box, when set, is what InputText reads in the input box; discards
	// counts the DiscardInput calls.
	box      *string
	discards int
	// answers are the permission answers the engine sent; answerErr is
	// what AnswerPermission returns.
	answers []provider.PermissionAnswer
	// questionAnswers are the question answers the engine sent.
	questionAnswers []provider.QuestionAnswer
	answerErr       error
	// cancelErr is what Cancel returns; sendErr what SendPrompt does.
	cancelErr error
	sendErr   error
	// cancels counts the interrupts Cancel wrote (it returned nil).
	cancels int
	// cancelWait, when set, holds Cancel until it is closed (or Cancel's
	// context ends): an agent that takes the interrupt only after a call
	// it is inside returns.
	cancelWait chan struct{}
	// launch, when set (setLaunch), is this session's Launch in place of
	// the provider's; agentID, when set, its AgentSessionID.
	launch  *provider.Launch
	agentID string
	// attached counts the terminals the engine handed over (Attach).
	attached int
}

func (s *stubSession) Launch() provider.Launch {
	s.mu.Lock()
	own := s.launch
	s.mu.Unlock()
	if own != nil {
		return *own
	}
	if s.p.launch.Terminal != 0 {
		return s.p.launch
	}
	return provider.Launch{Terminal: provider.TerminalNever}
}

func (s *stubSession) Attach(provider.PTY) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attached++
}

func (s *stubSession) Done() <-chan struct{} { return s.done }

func (s *stubSession) AgentSessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.agentID != "" {
		return s.agentID
	}
	return "agent-" + s.cfg.SessionID
}

func (s *stubSession) Events() <-chan provider.Event { return s.events }

// setLaunch makes l this session's Launch.
func (s *stubSession) setLaunch(l provider.Launch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.launch = &l
}

// setAgentID makes id the session's conversation (AgentSessionID).
func (s *stubSession) setAgentID(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agentID = id
}

// attaches is how many terminals the engine handed over (Attach).
func (s *stubSession) attaches() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attached
}

func (s *stubSession) SendPrompt(_ context.Context, p provider.Prompt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, p)
	if s.sendErr != nil {
		return s.sendErr
	}
	s.prompts = append(s.prompts, p.Text)
	if p.NewTurn && p.MessageID != "" && !s.p.silent && !s.closed {
		s.events <- provider.Event{Kind: provider.EvPromptSubmitted, Text: p.Text, MessageID: p.MessageID, Time: time.Now()}
	}
	return nil
}

func (s *stubSession) SwitchModes() []koewire.PermissionMode { return s.p.modes }

func (s *stubSession) SetPermissionMode(context.Context, koewire.PermissionMode) error { return nil }

func (s *stubSession) AnswerPermission(_ context.Context, a provider.PermissionAnswer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = append(s.answers, a)
	return s.answerErr
}

func (s *stubSession) AnswerQuestion(_ context.Context, a provider.QuestionAnswer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.questionAnswers = append(s.questionAnswers, a)
	return nil
}
func (s *stubSession) Cancel(ctx context.Context) error {
	s.mu.Lock()
	wait := s.cancelWait
	s.mu.Unlock()
	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelErr == nil {
		s.cancels++
	}
	return s.cancelErr
}

// interrupts is how many interrupts Cancel wrote.
func (s *stubSession) interrupts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancels
}
func (s *stubSession) History(context.Context) ([]koewire.ChatItem, error) {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	return append([]koewire.ChatItem(nil), s.p.history...), nil
}

// end makes the agent end by itself.
func (s *stubSession) end() { s.endOnce.Do(func() { close(s.done) }) }

// emit hands ev to the engine as if the agent had produced it.
func (s *stubSession) emit(ev provider.Event) {
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	if ev.Kind == provider.EvPermissionRequested && ev.ToolCallID == "" {
		ev.ToolCallID = ev.ToolUseID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.events <- ev
	}
}

func (s *stubSession) Close() error {
	if s.p.closeGate != nil {
		<-s.p.closeGate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.events)
	}
	return nil
}

// newStubManager is a manager whose only provider is p.
func newStubManager(t *testing.T, p *stubProvider, configure func(*session.Config)) *session.Manager {
	t.Helper()
	cfg := session.Config{StateDir: t.TempDir(), Providers: []provider.Provider{p}, Grace: time.Second}
	if configure != nil {
		configure(&cfg)
	}
	m, err := session.NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = m.Shutdown(ctx)
	})
	return m
}

// within fails the test unless fn returns within d.
func within(t *testing.T, d time.Duration, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not return within %v", what, d)
	}
}

// state is the session's Session, as KoeWire clients get it (session.list).
func state(m *session.Manager, id string) (koewire.Session, error) {
	s, ok := m.Session(id)
	if !ok {
		return koewire.Session{}, session.ErrNotFound
	}
	return s, nil
}

// busEvents reads the events of sub as a KoeWire client does (a tracker seeded
// with the manager's sessions) and hands each to fn until sub ends.
func busEvents(m *session.Manager, sub *session.Subscription, fn func(event)) {
	tr := newTracker(m)
	for {
		ev, err := sub.Next(context.Background())
		if err != nil {
			return
		}
		fn(tr.apply(ev.Frame))
	}
}

// running tells whether the session's Session is not stopped.
func running(m *session.Manager, id string) bool {
	s, _ := m.Session(id)
	return s.Status != koewire.SessionStatusStopped
}

// InputText is the input box set with holding; unknown when none is.
func (s *stubSession) InputText() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.box == nil {
		return "", false
	}
	return *s.box, true
}

// DiscardInput counts the calls (discarded).
func (s *stubSession) DiscardInput() {
	s.mu.Lock()
	s.discards++
	s.mu.Unlock()
}

// discarded is how many times the engine said the box holds its own text.
func (s *stubSession) discarded() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.discards
}

var _ provider.InputDiscarder = (*stubSession)(nil)

// holding makes the input box show text.
func (s *stubSession) holding(text string) {
	s.mu.Lock()
	s.box = &text
	s.mu.Unlock()
}

var _ provider.InputReader = (*stubSession)(nil)
