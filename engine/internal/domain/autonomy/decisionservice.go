// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's escalations in the running engine: it
// keeps the DecisionBook on disk, closes items when their cause goes away,
// and hands the user's answers to Koe's delivery queue. Everything runs on
// a signal (a change, an answer, the queue's report, Koe becoming
// available), never on a clock. The book's rules are the pure
// DecisionBook's and AutoResolver's; the service feeds them the facts and
// tells the clients (decision.upsert, decision.removed, decision.paused)
// and the log. The alerts of the open items are the alerts service's.

// DecisionDeps are what the service needs from the engine.
type DecisionDeps struct {
	Store *Store
	// Log gets each change of an item and each pause (nil: nothing logged).
	Log *AutonomyLog
	// Sessions are read for auto-resolve and the log's names.
	Sessions Sessions
	// PlanFate is what became of a plan, for the items it causes; ok false
	// for a plan that no longer exists. Nil: every plan is gone.
	PlanFate func(planID string) (PlanFate, bool)
	// PlanProject is a plan's project, for the log (nil: none).
	PlanProject func(planID string) string
	// Publisher gets decision.upsert, decision.removed and decision.paused.
	Publisher session.Publisher
	// TellKoe hands a [KoeCode] message to Koe's delivery queue and
	// reports whether it did (the wake service's TellKoe): false while one
	// of its topic still waits there. Answers count as told only once the
	// queue reports them delivered (AnswersReported). Nil: never.
	TellKoe func(t KoeTell) bool
	// Escalated tells the delivery to Koe that Koe escalated a session to
	// the user in its current turn (an item posted tied to the session):
	// the end of that turn settles the session's event Koe took
	// (Service.KoeActed). Nil: nobody is told.
	Escalated func(sessionID, how string)
	// PauseChanged is told when «Pause Koe» turns on or off. Nil: nobody.
	PauseChanged func(paused bool)
	// KoeAgent is Koe's agent as the catalogue describes it; ok false
	// while it is not known (no Koe yet). Nil: never known, and Manager is
	// not checked against it.
	KoeAgent func() (KoeAgent, bool)
	// DiscardKoeSends drops the messages Koe queued for other sessions
	// when it pauses (the message service's DiscardFrom). Nil: none.
	DiscardKoeSends func() []DiscardedSend
	Now             func() time.Time
	Logger          *slog.Logger
}

// DecisionService is the decision inbox. It is safe for concurrent use.
type DecisionService struct {
	deps DecisionDeps

	// mu serializes the changes of the book.
	mu       sync.Mutex
	resolver AutoResolver

	// policyMu orders the changes of the policy with what they log and tell.
	policyMu sync.Mutex

	// deliverMu keeps one hand-over to Koe at a time.
	deliverMu sync.Mutex
	notesMu   sync.Mutex
	// notes are the [KoeCode] notes for Koe (the log's «I didn't agree»), handed
	// to its queue one at a time; lost on restart until handed.
	notes []string
	// handed are the decisions whose answers wait in Koe's queue, handed
	// in this run and not reported yet: never handed twice.
	handed map[string]bool

	kick chan struct{}
	stop context.CancelFunc
	wg   sync.WaitGroup
}

// NewDecisionService makes the service; Start sets its delivery going.
func NewDecisionService(deps DecisionDeps) *DecisionService {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.DiscardHandler)
	}
	return &DecisionService{deps: deps, handed: map[string]bool{}, kick: make(chan struct{}, 1), stop: func() {}}
}

// Start prunes the old items and runs the delivery to Koe until Close: it
// hands over what waits for Koe now (also the answers an earlier run did
// not deliver) and again on each Kick. There is no clock.
func (s *DecisionService) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	s.prune(s.deps.Now())
	s.wg.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.kick:
				s.deliver()
			}
		}
	})
	s.Kick()
}

// Close stops the delivery and waits for it.
func (s *DecisionService) Close() {
	s.stop()
	s.wg.Wait()
}

// Kick asks the delivery to hand Koe now what waits for it: called on an
// answer, a note, the queue's report of an entry dropped and each change
// of Koe's availability (Service.WatchKoeAvailability).
func (s *DecisionService) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// MARK: Reading

// Book is a copy of the inbox.
func (s *DecisionService) Book() DecisionBook { return s.deps.Store.Decisions() }

// Open are the open items, blocking first, then oldest.
func (s *DecisionService) Open() []Decision {
	b := s.deps.Store.Decisions()
	return b.Open()
}

// OpenOnPlan reports whether one of Koe's escalations about plan planID is
// open (its cause's plan).
func (s *DecisionService) OpenOnPlan(planID string) bool {
	b := s.deps.Store.Decisions()
	return slices.ContainsFunc(b.Items, func(d Decision) bool {
		return d.IsOpen() && d.Cause.PlanID != "" && strings.EqualFold(d.Cause.PlanID, planID)
	})
}

// List is what decision.list answers: the open items and, with
// includeClosed, the closed ones (kept 30 days), newest first after them.
func (s *DecisionService) List(includeClosed bool) []Decision {
	b := s.deps.Store.Decisions()
	out := b.Open()
	if !includeClosed {
		return out
	}
	var closed []Decision
	for _, it := range b.Items {
		if !it.IsOpen() {
			closed = append(closed, it.clone())
		}
	}
	slices.SortStableFunc(closed, func(x, y Decision) int { return closedOrCreated(y).Compare(closedOrCreated(x)) })
	return append(out, closed...)
}

// Paused reports whether «Pause Koe» is on.
func (s *DecisionService) Paused() bool { return s.deps.Store.Paused() }

// MARK: From Koe

// Post opens draft (its ID, Status and CreatedAt are the service's), or
// updates the open item with the same kind, title and origin; isNew tells
// which. A new item is logged. An item tied to a session's permission or
// question is bound to the session's oldest open request of that kind, or
// to none when none is open; an update re-binds it. An item about a
// session and none of its requests is bound to the session's block when there is one (BindCause).
func (s *DecisionService) Post(draft Decision) (Decision, bool, error) {
	draft.ID = ids.UpperUUID()
	draft.Status = StatusOpen
	draft.CreatedAt = s.deps.Now()
	draft.Answer, draft.ClosedAt, draft.DeliveredAt, draft.ClosedReason = nil, nil, nil, ""
	draft.Cause = BindCause(draft.Cause, s.facts())
	var out Decision
	isNew := false
	s.mu.Lock()
	err := s.deps.Store.UpdateDecisions(func(b *DecisionBook) (bool, error) {
		d, n, err := b.Post(draft)
		if err != nil {
			return false, err
		}
		out, isNew = d, n
		return true, nil
	})
	s.mu.Unlock()
	if err != nil {
		return Decision{}, false, err
	}
	s.publish(&koewire.DecisionUpsert{Decision: DecisionToKoeWire(out)})
	if s.deps.Escalated != nil && out.Cause.SessionID != "" {
		how := "post_decision"
		if out.Kind == DecisionAction {
			how = "post_user_action"
		}
		s.deps.Escalated(out.Cause.SessionID, how)
	}
	if isNew {
		s.record(out, "posted")
	}
	return out, isNew, nil
}

// Withdraw closes an open item Koe no longer needs.
func (s *DecisionService) Withdraw(id, reason string) (Decision, error) {
	if strings.TrimSpace(reason) == "" {
		reason = "withdrawn by Koe"
	}
	now := s.deps.Now()
	return s.finish(func(b *DecisionBook) (Decision, error) { return b.Withdraw(id, reason, now) }, "withdrawn")
}

// RecordFromKoe records the answer the user told Koe (record_user_answer;
// the caller checked that the user opened Koe's turn). Koe already knows
// it, so nothing is typed back.
func (s *DecisionService) RecordFromKoe(id string, option *int, text string) (Decision, error) {
	at := s.deps.Now()
	ans := DecisionAnswer{OptionIndex: option, Text: strings.TrimSpace(text), At: at, Device: "Koe"}
	return s.finish(func(b *DecisionBook) (Decision, error) {
		d, err := b.Answer(id, ans)
		if err != nil {
			return Decision{}, err
		}
		b.MarkDelivered([]string{d.ID}, at)
		d.DeliveredAt = &at
		return d, nil
	}, "answered through Koe")
}

// MARK: From the user

// AnswerSource is who gives an answer: the name it is saved with, and the
// answering device's id by the engine's record of the connection (empty
// when it is not a device, or unknown).
type AnswerSource struct {
	Device   string
	DeviceID string
}

// Answer records a tap, free text or «Done» on device, with no record of
// the connection (AnswerFrom).
func (s *DecisionService) Answer(id string, option *int, text, device string) (Decision, error) {
	return s.AnswerFrom(id, option, text, AnswerSource{Device: device})
}

// AnswerFrom records a tap, free text or «Done» from a client; the answer
// reaches Koe as soon as it is free.
func (s *DecisionService) AnswerFrom(id string, option *int, text string, from AnswerSource) (Decision, error) {
	ans := from.answer(option, text, s.deps.Now())
	d, err := s.finish(func(b *DecisionBook) (Decision, error) { return b.Answer(id, ans) }, "answered")
	if err == nil {
		s.Kick()
	}
	return d, err
}

// answer is the answer from gave, at at.
func (from AnswerSource) answer(option *int, text string, at time.Time) DecisionAnswer {
	return DecisionAnswer{OptionIndex: option, Text: strings.TrimSpace(text), At: at, Device: from.Device, DeviceID: from.DeviceID}
}

// Tell leaves a [KoeCode] note for Koe (the log's «I didn't agree»):
// typed when Koe is free, like an answer.
func (s *DecisionService) Tell(text string) {
	s.notesMu.Lock()
	s.notes = append(s.notes, text)
	s.notesMu.Unlock()
	s.Kick()
}

// MARK: Policy

// Now is the service's clock.
func (s *DecisionService) Now() time.Time { return s.deps.Now() }

// finish applies a closing change to the book, then tells the clients and
// logs it, and prunes the old items.
func (s *DecisionService) finish(change func(*DecisionBook) (Decision, error), what string) (Decision, error) {
	var out Decision
	s.mu.Lock()
	err := s.deps.Store.UpdateDecisions(func(b *DecisionBook) (bool, error) {
		d, err := change(b)
		if err != nil {
			return false, err
		}
		out = d
		return true, nil
	})
	s.mu.Unlock()
	if err != nil {
		return Decision{}, err
	}
	s.publish(&koewire.DecisionUpsert{Decision: DecisionToKoeWire(out)})
	s.record(out, what)
	s.prune(s.deps.Now())
	return out, nil
}

// MARK: Causes

// CloseLostCauses closes the escalations whose cause went away (the
// request answered, the session deleted, the plan ended) and binds the
// ones saved without a binding: the engine calls it on every change of the
// sessions, the plans and the escalations, before it works out the alerts.
func (s *DecisionService) CloseLostCauses() {
	s.autoResolve(s.deps.Now())
}

// autoResolve closes the items whose event happened, and binds the items
// saved without a binding to the request they wait for.
func (s *DecisionService) autoResolve(now time.Time) {
	var due []Resolution
	s.mu.Lock()
	err := s.deps.Store.UpdateDecisions(func(b *DecisionBook) (bool, error) {
		var binds []Binding
		due, binds = s.resolver.Check(b.Open(), s.facts())
		changed := false
		for _, bd := range binds {
			changed = b.Bind(bd.ID, bd.Request) || changed
		}
		return changed, nil
	})
	s.mu.Unlock()
	if err != nil {
		s.deps.Logger.Warn("decision bindings not saved", "err", err)
	}
	for _, r := range due {
		if _, err := s.finish(func(b *DecisionBook) (Decision, error) { return b.Resolve(r.ID, r.Reason, now) }, "resolved"); err != nil {
			s.deps.Logger.Debug("decision not resolved", "id", r.ID, "err", err)
		}
	}
}

// facts are the sessions and plans as auto-resolve judges them.
func (s *DecisionService) facts() ResolveFacts {
	f := ResolveFacts{
		Session: func(id string) (session.OpenRequests, bool) {
			if s.deps.Sessions == nil {
				return session.OpenRequests{}, false
			}
			return s.deps.Sessions.OpenRequests(id)
		},
	}
	if s.deps.PlanFate != nil {
		f.Plan = s.deps.PlanFate
	}
	return f
}

// deliver hands Koe's queue every answer not delivered nor handed yet (in
// one message) and then one note, one of each waiting there at a time.
func (s *DecisionService) deliver() {
	if s.deps.TellKoe == nil {
		return
	}
	s.deliverMu.Lock()
	defer s.deliverMu.Unlock()
	s.deliverAnswers()
	s.deliverNote()
}

func (s *DecisionService) deliverAnswers() {
	b := s.deps.Store.Decisions()
	var pending []Decision
	s.notesMu.Lock()
	for _, d := range b.Undelivered() {
		if !s.handed[d.ID] {
			pending = append(pending, d)
		}
	}
	s.notesMu.Unlock()
	if len(pending) == 0 {
		return
	}
	refs := make([]string, len(pending))
	for i, d := range pending {
		refs[i] = d.ID
	}
	if !s.deps.TellKoe(KoeTell{Topic: TopicAnswers, Text: DecisionAnswersMessage(pending), Refs: refs}) {
		return
	}
	s.notesMu.Lock()
	for _, id := range refs {
		s.handed[id] = true
	}
	s.notesMu.Unlock()
	s.deps.Logger.Info("decision answers queued for Koe", "answers", len(pending))
}

// AnswersReported hears what became of the answers to the decisions refs
// handed to Koe's queue: told (delivered, or typed and possibly taken,
// never typed again) marks them delivered; dropped leaves them for the
// next hand-over.
func (s *DecisionService) AnswersReported(refs []string, told bool) {
	s.notesMu.Lock()
	for _, id := range refs {
		delete(s.handed, id)
	}
	s.notesMu.Unlock()
	if !told {
		s.deps.Logger.Info("decision answers not delivered to Koe; they go again", "answers", len(refs))
		s.Kick()
		return
	}
	now := s.deps.Now()
	s.mu.Lock()
	err := s.deps.Store.UpdateDecisions(func(b *DecisionBook) (bool, error) {
		b.MarkDelivered(refs, now)
		return true, nil
	})
	s.mu.Unlock()
	if err != nil {
		s.deps.Logger.Warn("decision answers delivered but not marked", "err", err)
		return
	}
	s.deps.Logger.Info("decision answers delivered to Koe", "answers", len(refs))
}

func (s *DecisionService) deliverNote() {
	s.notesMu.Lock()
	if len(s.notes) == 0 {
		s.notesMu.Unlock()
		return
	}
	next := s.notes[0]
	s.notesMu.Unlock()
	if !s.deps.TellKoe(KoeTell{Topic: TopicNote, Text: next}) {
		return
	}
	s.notesMu.Lock()
	if len(s.notes) > 0 && s.notes[0] == next {
		s.notes = s.notes[1:]
	}
	s.notesMu.Unlock()
}

// prune drops the items closed more than 30 days ago: at start and each
// time an item closes.
func (s *DecisionService) prune(now time.Time) {
	s.mu.Lock()
	var gone []string
	err := s.deps.Store.UpdateDecisions(func(b *DecisionBook) (bool, error) {
		before := make([]string, len(b.Items))
		for i, it := range b.Items {
			before[i] = it.ID
		}
		if !b.Prune(now) {
			return false, nil
		}
		for _, id := range before {
			if _, ok := b.Item(id); !ok {
				gone = append(gone, id)
			}
		}
		return true, nil
	})
	s.mu.Unlock()
	if err != nil {
		s.deps.Logger.Warn("old decisions not pruned", "err", err)
		return
	}
	for _, id := range gone {
		s.publish(&koewire.DecisionRemoved{DecisionID: strings.ToLower(id)})
	}
}

// MARK: Telling

func (s *DecisionService) publish(frame koewire.Message) {
	if s.deps.Publisher == nil {
		return
	}
	s.deps.Publisher.Publish(session.Event{Topic: session.Topic{Kind: session.TopicEngine}, Time: s.deps.Now(), Frame: frame})
}

// record logs a change of an item with what happened to it.
func (s *DecisionService) record(d Decision, what string) {
	s.appendLog(LogEntry{At: s.deps.Now(), Kind: LogDecision, Decision: &d, Detail: what})
}

func (s *DecisionService) appendLog(e LogEntry) {
	if s.deps.Log == nil {
		return
	}
	if err := s.deps.Log.Append(e); err != nil {
		s.deps.Logger.Warn("autonomy log entry not written", "kind", string(e.Kind), "err", err)
	}
}

// LogLookup resolves the names of the log's items now, from the sessions,
// the plans and the policy.
func (s *DecisionService) LogLookup() LogLookup {
	l := LogLookup{
		PlanProject: s.deps.PlanProject,
	}
	if s.deps.Sessions == nil {
		return l
	}
	l.SessionName = func(id string) string {
		if snap, ok := s.deps.Sessions.Session(id); ok {
			return snap.Name
		}
		return ""
	}
	l.SessionProject = func(id string) string {
		if snap, ok := s.deps.Sessions.Session(id); ok && snap.ProjectID != nil {
			return *snap.ProjectID
		}
		return ""
	}
	l.ProjectName = func(id string) string {
		if p, ok := s.deps.Sessions.Project(id); ok {
			return p.Name
		}
		return ""
	}
	return l
}

// MARK: KoeWire

func msPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	ms := t.UnixMilli()
	return &ms
}

func lowerPtr(s string) *string { return koewire.OptString(strings.ToLower(s)) }

// DecisionToKoeWire is an item as KoeWire sends it: ids in lower case.
func DecisionToKoeWire(d Decision) koewire.Decision {
	out := koewire.Decision{
		ID: strings.ToLower(d.ID), Kind: koewire.DecisionKind(d.Kind), Title: d.Title, Context: d.Context,
		Options: []koewire.DecisionOption{}, RecommendationReason: koewire.OptString(d.RecommendationReason),
		ProjectID: lowerPtr(d.ProjectID), SessionID: lowerPtr(d.Cause.SessionID),
		Urgency: koewire.DecisionUrgency(d.Urgency), Status: koewire.DecisionStatus(d.Status),
		ClosedReason: koewire.OptString(d.ClosedReason), CreatedAt: d.CreatedAt.UnixMilli(),
		ClosedAt: msPtr(d.ClosedAt),
	}
	for _, o := range d.Options {
		out.Options = append(out.Options, koewire.DecisionOption{ID: koewire.OptString(o.ID), Label: o.Label, Detail: koewire.OptString(o.Detail)})
	}
	if d.Recommendation != nil {
		r := int64(*d.Recommendation)
		out.Recommendation = &r
	}
	if c := d.Cause; !c.IsZero() {
		pc := &koewire.DecisionCause{SessionID: lowerPtr(c.SessionID), PlanID: lowerPtr(c.PlanID)}
		if c.RequestID != nil && *c.RequestID != "" {
			pc.RequestID = koewire.OptString(*c.RequestID)
		}
		out.Cause = pc
	}
	if a := d.Answer; a != nil {
		pa := &koewire.DecisionAnswer{Text: koewire.OptString(a.Text), At: a.At.UnixMilli(), Device: a.Device, DeviceID: koewire.OptString(a.DeviceID)}
		if a.OptionIndex != nil {
			i := int64(*a.OptionIndex)
			pa.OptionIndex = &i
		}
		out.Answer = pa
	}
	for _, id := range d.Series {
		out.Series = append(out.Series, strings.ToLower(id))
	}
	if c := d.ClosedBy; c != nil {
		out.ClosedBy = &koewire.DecisionCloser{Kind: koewire.DecisionCloserKind(c.Kind), Name: koewire.OptString(c.Name)}
	}
	kind := AnswerKindOf(d)
	out.AnswerKind = &kind
	return out
}

// AnswerKindOf is how the user settles d (Answer takes it): an action by
// «Done», a decision by choosing or in words.
func AnswerKindOf(d Decision) koewire.DecisionAnswerKind {
	if d.Kind == DecisionAction {
		return koewire.DecisionAnswerKindDone
	}
	return koewire.DecisionAnswerKindChoose
}

// LogItemToKoeWire is an item of the feed as KoeWire sends it.
func LogItemToKoeWire(it LogItem) koewire.AutonomyLogItem {
	out := koewire.AutonomyLogItem{
		ID: strings.ToLower(it.ID), At: it.At.UnixMilli(), Kind: koewire.AutonomyLogKind(it.Kind), DecisionID: lowerPtr(it.DecisionID),
		SessionID: lowerPtr(it.SessionID), SessionName: koewire.OptString(it.SessionName),
		ProjectID: lowerPtr(it.ProjectID), ProjectName: koewire.OptString(it.ProjectName),
		Text: koewire.OptString(it.Text), Reason: koewire.OptString(it.Reason), Answer: koewire.OptString(it.Answer),
		NeedsLook: it.NeedsLook,
	}
	if it.Outcome != "" {
		o := koewire.AutonomyLogOutcome(it.Outcome)
		out.Outcome = &o
	}
	if it.DecisionStatus != "" {
		st := koewire.DecisionStatus(it.DecisionStatus)
		out.DecisionStatus = &st
	}
	switch it.Kind {
	case LogWake:
		out.WakeSessions = slices.Clone(it.WakeSessions)
		n := int64(it.WakeEventCount)
		out.WakeEventCount = &n
	case LogPause:
		paused := it.Paused
		out.Paused = &paused
	case LogProjectContext:
		before, after := it.ContextBefore, it.ContextAfter
		out.ContextBefore, out.ContextAfter = &before, &after
	}
	return out
}

// ReplaceOpen makes items (the app's open decisions) the inbox's open ones:
// the engine's open items, and any item with one of their ids, go. The
// closed items stay. Each item gone gets decision.removed and each one
// brought decision.upsert. It returns the ids removed.
func (s *DecisionService) ReplaceOpen(items []Decision) ([]string, error) {
	incoming := map[string]bool{}
	for _, d := range items {
		incoming[strings.ToLower(d.ID)] = true
	}
	var removed []string
	s.mu.Lock()
	err := s.deps.Store.UpdateDecisions(func(b *DecisionBook) (bool, error) {
		kept := b.Items[:0:0]
		for _, it := range b.Items {
			id := strings.ToLower(it.ID)
			if it.IsOpen() || incoming[id] {
				if !incoming[id] {
					removed = append(removed, id)
				}
				continue
			}
			kept = append(kept, it)
		}
		for _, d := range items {
			kept = append(kept, d.clone())
		}
		b.Items = kept
		return true, nil
	})
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for _, id := range removed {
		s.publish(&koewire.DecisionRemoved{DecisionID: id})
	}
	for _, d := range items {
		s.publish(&koewire.DecisionUpsert{Decision: DecisionToKoeWire(d)})
	}
	return removed, nil
}
