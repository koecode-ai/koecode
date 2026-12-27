// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The delivery service, fed by hand with the bus's frames, its session
// layer faked: the routes are set on the snapshots and the moves are
// recorded.

const (
	idKoe    = "0c000000-0000-4000-8000-0000000000ee"
	idWorker = "0c000000-0000-4000-8000-000000000001"
	idOther  = "0c000000-0000-4000-8000-000000000002"
	idProj   = "0c000000-0000-4000-8000-0000000000aa"
)

type fakeSessions struct {
	mu       sync.Mutex
	sessions map[string]koewire.Session
	chats    map[string][]koewire.ChatItem
	// requests are the open requests of the sessions, by id.
	requests map[string]session.OpenRequests
}

// OpenRequests, like the engine's: the session's open request ids, and
// whether it is running from its status.
func (f *fakeSessions) OpenRequests(id string) (session.OpenRequests, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[strings.ToLower(id)]
	if !ok {
		return session.OpenRequests{}, false
	}
	open := f.requests[strings.ToLower(id)]
	open.Running = s.Status != koewire.SessionStatusStopped
	return open, true
}

// setRequests sets the open requests of session id.
func (f *fakeSessions) setRequests(id string, open session.OpenRequests) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.requests == nil {
		f.requests = map[string]session.OpenRequests{}
	}
	f.requests[id] = open
}

func (f *fakeSessions) Session(id string) (koewire.Session, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[strings.ToLower(id)]
	return s, ok
}

func (f *fakeSessions) Sessions() []koewire.Session {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []koewire.Session
	for _, id := range []string{idKoe, idWorker, idOther} {
		if s, ok := f.sessions[id]; ok {
			out = append(out, s)
		}
	}
	return out
}

func (f *fakeSessions) Project(id string) (koewire.Project, bool) {
	if id == idProj {
		return koewire.Project{ID: idProj, Name: "Web"}, true
	}
	return koewire.Project{}, false
}

func (f *fakeSessions) RecentChat(id string) []koewire.ChatItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.chats[id]
}

// engineTag is the tag of the fake engine: its Claude Code sessions go by
// "name@engineTag" in Claude Code's own messaging.
const engineTag = "mac-1a2b"

// NativeRecipient, like the engine's: a running Claude Code session named
// by its exact address name@engineTag.
func (f *fakeSessions) NativeRecipient(address string) (koewire.Session, bool) {
	address = strings.TrimSpace(address)
	for _, s := range f.Sessions() {
		if (s.Provider == nil || *s.Provider == koewire.AgentProviderClaudeCode) && s.Name+"@"+engineTag == address {
			return s, true
		}
	}
	return koewire.Session{}, false
}

func (f *fakeSessions) update(id string, fn func(*koewire.Session)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessions[id]
	fn(&s)
	f.sessions[id] = s
}

type publisher struct {
	mu     sync.Mutex
	events []session.Event
}

func (p *publisher) Publish(ev session.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, ev)
}

type harness struct {
	svc       *Service
	sessions  *fakeSessions
	store     *Store
	pub       *publisher
	now       time.Time
	delivered []string
	typing    bool
	voice     bool
	failNext  error
	journal   *AutonomyLog
	// queued are the entries handed to Koe's queue and not delivered yet:
	// they wait while Koe cannot take input, and go one per turn.
	queued []KoeTell
	// handed are every entry handed to Koe's queue, in order.
	handed []KoeTell
	// turnOnDelivery: a delivery opens Koe's turn (Koe works until the
	// test ends it).
	turnOnDelivery bool
	// told hears each entry delivered from Koe's queue.
	told func(KoeTell)
	// logged is the service's log.
	logged bytes.Buffer
}

// harnessQueue is Koe's queue and input gate for the harness: an entry
// handed goes at once when Koe can take input and nothing waits before
// it, else it waits; the gate follows Koe's snapshot, the typing and the
// voice.
type harnessQueue harness

func (q *harnessQueue) CanTakeInput(id string) bool {
	h := (*harness)(q)
	s, ok := h.sessions.Session(id)
	return ok && session.Idle(s) && !h.typing && !h.voice
}

func (q *harnessQueue) Holds(_, topic string) bool {
	return slices.ContainsFunc(q.queued, func(t KoeTell) bool { return t.Topic == topic })
}

func (q *harnessQueue) Hand(id string, t KoeTell) error {
	h := (*harness)(q)
	if id != idKoe {
		panic("handed to " + id)
	}
	if err := h.failNext; err != nil {
		h.failNext = nil
		return err
	}
	h.queued = append(h.queued, t)
	h.handed = append(h.handed, t)
	h.deliverQueued()
	return nil
}

func (q *harnessQueue) Withdraw(_, entryID string) bool {
	n := len(q.queued)
	q.queued = slices.DeleteFunc(q.queued, func(t KoeTell) bool { return t.ID != "" && t.ID == entryID })
	return len(q.queued) < n
}

func (q *harnessQueue) WithdrawTopic(_, topic string) int {
	n := len(q.queued)
	q.queued = slices.DeleteFunc(q.queued, func(t KoeTell) bool { return t.Topic == topic })
	return n - len(q.queued)
}

// deliverQueued delivers the head of Koe's queue when Koe can take input.
func (h *harness) deliverQueued() {
	if len(h.queued) == 0 || !(*harnessQueue)(h).CanTakeInput(idKoe) {
		return
	}
	t := h.queued[0]
	h.queued = h.queued[1:]
	h.delivered = append(h.delivered, t.Text)
	if h.turnOnDelivery {
		h.sessions.update(idKoe, func(s *koewire.Session) { s.Activity = koewire.SessionActivityWorking })
	}
	if h.told != nil {
		h.told(t)
	}
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{now: time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC), pub: &publisher{}}
	proj := idProj
	running := func(id, name string) koewire.Session {
		return koewire.Session{ID: id, Name: name, Kind: koewire.SessionKindAgent, Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle}
	}
	koe := running(idKoe, "Koe")
	koe.IsOrchestrator = true
	worker := running(idWorker, "worker")
	worker.ProjectID = &proj
	h.sessions = &fakeSessions{
		sessions: map[string]koewire.Session{idKoe: koe, idWorker: worker, idOther: running(idOther, "other")},
		chats: map[string][]koewire.ChatItem{
			idWorker: {{Kind: koewire.ChatItemKindAssistant, Assistant: &koewire.ChatAssistant{Text: "Done:\n\nall tests pass"}}},
		},
	}
	var err error
	if h.store, err = OpenStore(StoreConfig{Dir: t.TempDir(), Now: h.clock}); err != nil {
		t.Fatal(err)
	}
	// The suites start in Assistant, a new store's mode, and turn Manager
	// on where they need it.
	h.journal = OpenLog(LogConfig{Dir: t.TempDir(), Now: h.clock})
	h.svc = NewService(ServiceDeps{
		Store: h.store, Sessions: h.sessions, Now: h.clock, Location: time.UTC, Journal: h.journal,
		Queue: (*harnessQueue)(h), Log: slog.New(slog.NewTextHandler(&h.logged, nil)),
	})
	return h
}

func (h *harness) clock() time.Time { return h.now }

func (h *harness) advance(d time.Duration) { h.now = h.now.Add(d) }
