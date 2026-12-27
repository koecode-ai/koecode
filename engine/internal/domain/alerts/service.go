// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package alerts

import (
	"log/slog"
	"reflect"
	"slices"
	"sync"
	"time"

	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The engine's one point of alert: the Service reads the
// state (the sessions, the plans' source, the escalations, Koe's messages
// and the switches), works out with the rule the alerts in force and «What's
// waiting for you», and brings both to the user's devices: through the
// connection (alert.upsert, alert.removed and waiting.changed on the bus)
// and through the push relay (Post on entering in force, Resolve on
// leaving), the same id on both. Nothing in it runs by time: it reconciles
// when told to, after a change of what it reads.

// Source is one of the sources the service reads, each of which says when
// it is loaded (MarkLoaded): the first reconciliation waits for all of
// them, so a restart neither withdraws nor sends again an alert still in
// force.
type Source string

// The sources the first reconciliation waits for.
const (
	// SourceSessions: the sessions are restored.
	SourceSessions Source = "sessions"
	// SourceDecisions: the escalations (decisions.json) are loaded.
	SourceDecisions Source = "decisions"
	// SourcePlans: the plans and their needs are restored.
	SourcePlans Source = "plans"
)

// Sources are every source the first reconciliation waits for.
var Sources = []Source{SourceSessions, SourceDecisions, SourcePlans}

// Relay is the part of the push relay (pushrelay.Relay) the service uses:
// it sends an alert once by id to every device registered, withdraws it by
// id, and says which ids it sent and did not withdraw.
type Relay interface {
	Post(id string, a koewire.Alert) *pushrelay.Pending
	Resolve(id string)
	SentIDs() []string
}

// Deps are what the service reads and where it tells.
type Deps struct {
	// Store keeps the switches and Koe's messages (required).
	Store *Store
	// Sessions are the sessions' snapshots (nil: none).
	Sessions func() []koewire.Session
	// Plans is the plans' source (nil: none).
	Plans func() []PlanItem
	// Decisions are the escalations (nil: none).
	Decisions func() []Escalation
	// Publisher gets alert.upsert, alert.removed, waiting.changed and
	// alert.settings_changed (nil: nobody).
	Publisher session.Publisher
	// Relay is the push relay (nil: the engine has none, and the alerts
	// reach a device only through its connection).
	Relay Relay
	// Now is the clock (nil: time.Now).
	Now    func() time.Time
	Logger *slog.Logger
}

// Service is the engine's one point of alert. It is safe for concurrent
// use.
type Service struct {
	deps Deps

	// mu orders the reconciliations: each compares with what the previous
	// one published.
	mu      sync.Mutex
	loaded  map[Source]bool
	started bool
	// inForce are the alerts in force last published, in the rule's order.
	inForce []koewire.Alert
	// waiting is «What's waiting for you» last published.
	waiting []koewire.Alert
}

// NewService makes the service. It publishes nothing until every source
// is loaded (MarkLoaded).
func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	if r, ok := d.Relay.(*pushrelay.Relay); ok && r == nil {
		d.Relay = nil // a binary without the relay
	}
	return &Service{deps: d, loaded: map[Source]bool{}, inForce: []koewire.Alert{}, waiting: []koewire.Alert{}}
}

// MarkLoaded records that src is loaded; once every source is, the first
// reconciliation runs. It also withdraws from the devices every alert the
// relay sent and that is no longer in force (one resolved while the engine
// was stopped). Marking a source twice does nothing more.
func (s *Service) MarkLoaded(src Source) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded[src] {
		return
	}
	s.loaded[src] = true
	for _, src := range Sources {
		if !s.loaded[src] {
			return
		}
	}
	s.started = true
	s.reconcile()
	if s.deps.Relay == nil {
		return
	}
	for _, id := range s.deps.Relay.SentIDs() {
		if !slices.ContainsFunc(s.inForce, func(a koewire.Alert) bool { return a.ID == id }) {
			s.deps.Relay.Resolve(id)
		}
	}
}

// Started reports whether the first reconciliation ran.
func (s *Service) Started() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started
}

// Reconcile works the alerts out again from the state and brings the
// changes to the devices: an alert that enters in force is published and
// sent through the relay, one that changes is published again with its
// id, one that leaves is removed from the connection and withdrawn from
// the relay, and «What's waiting for you» is published whole when it
// changes. Before every source is loaded it does nothing.
func (s *Service) Reconcile() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		s.reconcile()
	}
}

// reconcile is Reconcile with mu held.
func (s *Service) reconcile() {
	events := Events(s.inputs())
	inForce := InForce(events, s.deps.Store.Settings())
	waiting := Waiting(events)

	before := make(map[string]koewire.Alert, len(s.inForce))
	for _, a := range s.inForce {
		before[a.ID] = a
	}
	now := make(map[string]bool, len(inForce))
	for _, a := range inForce {
		now[a.ID] = true
	}
	for _, a := range s.inForce {
		if !now[a.ID] {
			s.publish(&koewire.AlertRemoved{AlertID: a.ID})
			if s.deps.Relay != nil {
				s.deps.Relay.Resolve(a.ID)
			}
		}
	}
	for _, a := range inForce {
		old, had := before[a.ID]
		if had && reflect.DeepEqual(old, a) {
			continue
		}
		s.publish(&koewire.AlertUpsert{Alert: a})
		if !had && s.deps.Relay != nil {
			s.deps.Relay.Post(a.ID, a)
		}
	}
	s.inForce = inForce
	if !reflect.DeepEqual(waiting, s.waiting) {
		s.waiting = waiting
		s.publish(&koewire.WaitingChanged{Alerts: slices.Clone(waiting)})
	}
}

// inputs reads the state the rule works on.
func (s *Service) inputs() Inputs {
	in := Inputs{KoeMessages: s.deps.Store.KoeMessages()}
	if s.deps.Sessions != nil {
		in.Sessions = s.deps.Sessions()
	}
	if s.deps.Plans != nil {
		in.Plans = s.deps.Plans()
	}
	if s.deps.Decisions != nil {
		in.Decisions = s.deps.Decisions()
	}
	return in
}

// InForce are the alerts in force (alert.list), as last published.
func (s *Service) InForce() []koewire.Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.inForce)
}

// Waiting is «What's waiting for you» (waiting.list), the latest first, as
// last published.
func (s *Service) Waiting() []koewire.Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.waiting)
}

// Settings are the switches in force.
func (s *Service) Settings() koewire.AlertSettings { return s.deps.Store.Settings() }

// UpdateSettings applies a change of the switches (the latest by `at`
// wins), publishes alert.settings_changed when anything kept changed and
// reconciles: the alerts of a family switched off are withdrawn, and
// those of one switched on are published again with their same id.
func (s *Service) UpdateSettings(p koewire.AlertUpdateSettingsParams) (koewire.AlertSettings, error) {
	settings, changed, err := s.deps.Store.UpdateSettings(p, s.deps.Now())
	if err != nil || !changed {
		return settings, err
	}
	s.publish(&koewire.AlertSettingsChanged{Settings: settings})
	s.Reconcile()
	return settings, nil
}

// AddKoeMessage keeps a message Koe sends the user (inform_user) and
// reconciles, so its informational alert goes out.
func (s *Service) AddKoeMessage(text string) (KoeMessage, error) {
	m, err := s.deps.Store.AddKoeMessage(text, s.deps.Now())
	if err != nil {
		return KoeMessage{}, err
	}
	s.Reconcile()
	return m, nil
}

// ClearKoeMessages drops Koe's messages once the user writes to Koe, and
// reconciles when there was any, so their alerts are withdrawn.
func (s *Service) ClearKoeMessages() error {
	return s.ClearKoeMessagesBefore(time.Time{})
}

// ClearKoeMessagesBefore is ClearKoeMessages for the messages sent before
// t, when the user wrote to Koe: what Koe sends within that turn stays.
func (s *Service) ClearKoeMessagesBefore(t time.Time) error {
	cleared, err := s.deps.Store.ClearKoeMessagesBefore(t)
	if err != nil || !cleared {
		return err
	}
	s.Reconcile()
	return nil
}

func (s *Service) publish(frame koewire.Message) {
	if s.deps.Publisher == nil {
		return
	}
	s.deps.Publisher.Publish(session.Event{Topic: session.Topic{Kind: session.TopicEngine}, Time: s.deps.Now(), Frame: frame})
}
