// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The delivery service: it hears the sessions on the bus and hands Koe, at
// once and through its delivery queue, the attention events the session
// layer routed to Koe (a question, a block, a turn that ended, of a session
// with Koe's footprint; never a permission), and the plans' events. There
// is no clock: no scheduler, no scan, no budget, no follow list. What is
// not routed to Koe never reaches it (delivery.go).

// Sessions is what the service reads of the sessions (session.Manager).
type Sessions interface {
	Session(id string) (koewire.Session, bool)
	Sessions() []koewire.Session
	Project(id string) (koewire.Project, bool)
	// RecentChat is the chat the engine holds of a session: its last reply.
	RecentChat(id string) []koewire.ChatItem
	// OpenRequests are the session's open request ids by kind, read from
	// its queue (an engine-internal read, not KoeWire); ok is false for a
	// session that does not exist.
	OpenRequests(id string) (session.OpenRequests, bool)
}

// Events is the bus the service hears (session.Manager).
type Events interface {
	Subscribe(opts session.SubscribeOptions) *session.Subscription
}

// Turns is the engine's turn-ended signal (session.Manager.WatchTurns),
// never dropped: the end of the Koe turn that took an event settles it or
// hands it to the user.
type Turns interface {
	WatchTurns(fn func(session.TurnEnded)) (cancel func())
}

// The topics of what the autonomy services queue for Koe
// (messages.Entry.Topic): one of each waits at a time.
const (
	// TopicEvent: the attention events and the plans' events for Koe
	// (delivery.go), one entry with all those not yet delivered.
	TopicEvent = "koe_event"
	// TopicAnswers: the user's answers from the decision inbox.
	TopicAnswers = "koe_answers"
	// TopicNote: a note of the decision inbox («I didn't agree»).
	TopicNote = "koe_note"
)

// retiredTopics are the topics of earlier engines' wakes, dropped from
// Koe's queue at start.
var retiredTopics = []string{"koe_wake", "koe_question"}

// KoeTell is an app's message for Koe, queued under its topic, with the
// ids it carries (the decisions it answers) for its report.
type KoeTell struct {
	// ID, when set, is the queue entry's id (messages.Entry.ID): the
	// event's, matched later to Koe's turn and the queue's report.
	ID    string
	Topic string
	Text  string
	Refs  []string
}

// KoeQueue is Koe's way in: its delivery queue (the messages service) and
// its input gate (session.Manager.CanTakeInput).
type KoeQueue interface {
	// CanTakeInput: the session's input gate says yes now.
	CanTakeInput(id string) bool
	// Holds: the session's queue holds an entry of topic.
	Holds(id, topic string) bool
	// Hand puts t in the session's queue with the app's provenance; an
	// error says why it was refused (the session stopped or gone, or a
	// queue that could not be saved). It never waits for the agent.
	Hand(id string, t KoeTell) error
	// Withdraw takes the entry entryID out of the session's queue, with no
	// notice nor report, while it is not being delivered; false when it is
	// no longer there to take (taken by the delivery, or gone).
	Withdraw(id, entryID string) bool
	// WithdrawTopic takes every entry of topic not being delivered out of
	// the session's queue, with no notice nor report, and returns how many.
	WithdrawTopic(id, topic string) int
}

// ServiceDeps are what the service needs from the engine.
type ServiceDeps struct {
	Store    *Store
	Sessions Sessions
	// Events, when set, is followed from Start.
	Events Events
	// Turns, when set, is watched from Start for the end of Koe's turns.
	Turns Turns
	// Queue is Koe's delivery queue and input gate.
	Queue KoeQueue
	// Journal gets one entry per event handed to Koe. Nil: nothing logged.
	Journal *AutonomyLog
	Now     func() time.Time
	// Location is the zone of the events' clock (the local one when nil).
	Location *time.Location
	Log      *slog.Logger
	// HandAttention gives the user a session's attention event key, for
	// reason (session.Route…) (session.Manager.HandAttention). Nil:
	// nothing moves.
	HandAttention func(sessionID, key, reason string) (session.AttentionRouteOf, error)
	// SettleAttention marks a session's attention event key routed to Koe
	// as settled: Koe acted on the session or escalated it in its turn
	// (session.Manager.SettleAttention). Nil: nothing is settled.
	SettleAttention func(sessionID, key string) bool
	// ReleaseKoeAttention hands the user, while Koe is not available, the
	// events routed to Koe (session.Manager.ReleaseKoeAttention). Nil:
	// nothing moves.
	ReleaseKoeAttention func() int
	// Typing reports whether Koe's answers to question questionID of the
	// session are still being chosen (KoeSendService.Typing): the end of
	// Koe's turn leaves such a question with Koe. Nil: never.
	Typing func(sessionID, questionID string) bool
}

// Service hands Koe the events routed to it. It is safe for concurrent use.
type Service struct {
	deps ServiceDeps

	mu sync.Mutex
	// open is the attention event each session shows (its key), as the bus
	// last told; carrying is each event entry's id → the events it carries
	// (delivery.go); acted are the sessions Koe acted on or escalated in
	// its current turn.
	open     map[string]string
	carrying map[string][]carriedEvent
	acted    map[string]string
	// toUser are the sessions whose open event the bus last showed routed
	// to the user: one the user then gives to Koe goes to Koe
	// (session.Manager.GiveToKoe).
	toUser map[string]bool

	// turnsMu guards turns, the ends of turns noted by the WatchTurns
	// callback, which must not block, for the loop to act on (turnsKick).
	turnsMu   sync.Mutex
	turns     []session.TurnEnded
	turnsKick chan struct{}

	stop context.CancelFunc

	// watchMu guards watchers, told after each change of Koe's
	// availability (WatchKoeAvailability).
	watchMu  sync.Mutex
	watchers []func()
	wg       sync.WaitGroup
}

// NewService makes the service; Start sets it going.
func NewService(deps ServiceDeps) *Service {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Log == nil {
		deps.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{
		deps: deps,
		open: map[string]string{}, carrying: map[string][]carriedEvent{}, acted: map[string]string{}, toUser: map[string]bool{},
		turnsKick: make(chan struct{}, 1),
		stop:      func() {},
	}
}

// Start follows the bus until Close.
func (s *Service) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	s.dropLoadedEvents()
	if s.deps.Events != nil {
		s.wg.Go(session.Follow(ctx, s.deps.Events, session.SubscribeOptions{}, s.Handle, s.resync))
	}
	if s.deps.Turns != nil {
		cancelTurns := s.deps.Turns.WatchTurns(s.noteTurn)
		s.wg.Go(func() {
			defer cancelTurns()
			for {
				select {
				case <-ctx.Done():
					return
				case <-s.turnsKick:
					for _, ev := range s.takeTurns() {
						s.KoeTurnEnded(ev)
					}
				}
			}
		})
	}
}

// dropLoadedEvents takes the events an earlier run left in Koe's queue
// (and its retired wakes): which events each carried is not persisted, so
// none of them could be withdrawn, rebuilt or handed to the user, and an
// event still open at start is the user's (the session layer routes it so).
func (s *Service) dropLoadedEvents() {
	if s.deps.Queue == nil {
		return
	}
	koe, ok := s.koe(s.deps.Sessions.Sessions())
	if !ok {
		return
	}
	n := 0
	for _, topic := range append([]string{TopicEvent}, retiredTopics...) {
		n += s.deps.Queue.WithdrawTopic(koe.ID, topic)
	}
	if n > 0 {
		s.deps.Log.Info("events of an earlier run dropped from Koe's queue", "entries", n)
	}
}

// WatchKoeAvailability calls fn after each change that may change Koe's
// availability (session.KoeAvailability): Koe's session appearing, going,
// stopping, waiting for the user, its input gate, «Pause Koe». The
// decision service hands Koe what waits for it then. fn runs on the
// service's goroutines and must not block.
func (s *Service) WatchKoeAvailability(fn func()) {
	s.watchMu.Lock()
	s.watchers = append(s.watchers, fn)
	s.watchMu.Unlock()
}

// koeAvailabilityChanged tells the watchers.
func (s *Service) koeAvailabilityChanged() {
	s.watchMu.Lock()
	ws := slices.Clone(s.watchers)
	s.watchMu.Unlock()
	for _, fn := range ws {
		fn()
	}
}

// Close stops the service and waits for its goroutines.
func (s *Service) Close() {
	s.stop()
	s.wg.Wait()
}

// MARK: The decision inbox

// TellKoe hands t to Koe's delivery queue: the user's answers and notes
// reach Koe anyway. It reports false, with nothing queued, when Koe is
// missing, or its queue already holds an entry of t's topic or refuses it
// (the caller tries again later).
func (s *Service) TellKoe(t KoeTell) bool {
	koe, ok := s.koe(s.deps.Sessions.Sessions())
	if !ok || s.deps.Queue.Holds(koe.ID, t.Topic) {
		return false
	}
	return s.deps.Queue.Hand(koe.ID, t) == nil
}

// koe is Koe's session among snaps.
func (s *Service) koe(snaps []koewire.Session) (koewire.Session, bool) {
	for _, snap := range snaps {
		if session.IsKoe(snap) {
			return snap, true
		}
	}
	return koewire.Session{}, false
}

// MARK: Event sources

// Handle takes one event of the bus.
func (s *Service) Handle(ev session.Event) {
	switch f := ev.Frame.(type) {
	case *koewire.SessionRemoved:
		s.sessionSeen(ids.Norm(f.SessionID))
		// Koe's own session may be the one gone.
		s.checkRoutes()
	case *koewire.SessionUpsert:
		s.sessionSeen(ids.Norm(f.Session.ID))
		if session.IsKoe(f.Session) {
			s.checkRoutes()
		}
	case *koewire.SessionPatch:
		s.sessionSeen(ids.Norm(f.SessionID))
		s.koePatched(f)
	case *koewire.DecisionPaused:
		if f.KoePaused {
			s.withdrawAll()
		}
		s.checkRoutes()
	}
}

// group is the heading of a session's lines: its project's name.
func (s *Service) group(snap koewire.Session) string {
	if snap.ProjectID == nil {
		return ""
	}
	if p, ok := s.deps.Sessions.Project(*snap.ProjectID); ok {
		return p.Name
	}
	return ""
}

// lastReply is the text of the last assistant item of a chat.
func lastReply(items []koewire.ChatItem) string {
	for i := len(items) - 1; i >= 0; i-- {
		if it := items[i]; it.Kind == koewire.ChatItemKindAssistant && it.Assistant != nil {
			return it.Assistant.Text
		}
	}
	return ""
}

// koePatched checks the routes when Koe's own session changed what it
// does: it stopped, or waits for the user (or no longer does).
func (s *Service) koePatched(f *koewire.SessionPatch) {
	c := f.Changes
	if c.Status == nil && c.State == nil && c.WaitingFor == nil && !slices.Contains(f.Unset, "waiting_for") {
		return
	}
	if snap, ok := s.deps.Sessions.Session(ids.Norm(f.SessionID)); ok && session.IsKoe(snap) {
		s.checkRoutes()
	}
}
