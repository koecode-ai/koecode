// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Outcome is what became of a message sent.
type Outcome string

const (
	// Delivered: the target's agent took it now, as a turn of its own.
	Delivered Outcome = "delivered"
	// DeliveredInTurn: the target's agent took it now inside the turn it
	// runs.
	DeliveredInTurn Outcome = "delivered_in_turn"
	// Queued: it waits in the target's queue until the target can take it
	// (Result.Waiting says for what).
	Queued Outcome = "queued"
	// Rejected: it was not sent (Result.Reason).
	Rejected Outcome = "rejected"
)

// Reason is why a message was rejected.
type Reason string

const (
	ReasonEmpty Reason = "empty"
	// ReasonSelf: a session writes to itself.
	ReasonSelf Reason = "self"
	// ReasonUnknown: the recipient names no session of this engine.
	ReasonUnknown Reason = "unknown"
	// ReasonAmbiguous: it names more than one (Result.Candidates).
	ReasonAmbiguous Reason = "ambiguous"
	// ReasonStopped: the target does not run; sending never starts it.
	ReasonStopped Reason = "stopped"
	// ReasonNoCapability: the target's agent cannot receive another
	// session's messages (koewire.ProviderCapabilityCrossSessionMessaging).
	ReasonNoCapability Reason = "no_capability"
	// ReasonNoSender: the sender is no session of this engine.
	ReasonNoSender Reason = "no_sender"
	// ReasonRefused: SendOptions.Check refused it (Result.Detail).
	ReasonRefused Reason = "refused"
	// ReasonTooLong: the text has more than MaxMessageRunes.
	ReasonTooLong Reason = "too_long"
	// ReasonQueueFull: MaxQueue messages already wait for the target.
	ReasonQueueFull Reason = "queue_full"
	// ReasonTooMany: MaxPendingPerTarget messages of the sender wait for
	// the target.
	ReasonTooMany Reason = "too_many"
	// ReasonTooFast: the sender sent MaxPerMinute in the last minute.
	ReasonTooFast Reason = "too_fast"
	// ReasonNotDelivered: it was typed and its agent did not take it
	// (Result.Detail says why). It is never typed again.
	ReasonNotDelivered Reason = "not_delivered"
	// ReasonNotSaved: the queue could not be saved (Result.Detail says
	// why), so it was neither delivered nor queued.
	ReasonNotSaved Reason = "not_saved"
)

// The limits of the messages between sessions: a looping session cannot
// fill the engine's memory, nor hold a terminal for minutes typing. The
// queue's limits are per target (MaxQueue in all, MaxPendingPerTarget of
// one sender), so a target that is busy for hours holds back only the
// messages to itself.
const (
	MaxMessageRunes     = 16000
	MaxQueue            = 50
	MaxPendingPerTarget = 20
	MaxPerMinute        = 30
)

// Waiting is what a queued message waits for.
type Waiting string

const (
	// WaitTurnEnd: the target works, and its agent takes the engine's
	// messages only when its turn ends (it has no way into a turn, or this
	// message cannot go into one).
	WaitTurnEnd Waiting = "turn_end"
	// WaitSafePoint: the target works; the message goes into its turn at
	// the turn's next safe point (Claude Code: after a tool), or when the
	// turn ends if it reaches none.
	WaitSafePoint Waiting = "safe_point"
	// WaitUser: the target waits for the user (a question, a permission,
	// a dialog, a message to approve): nothing goes in until it is
	// answered.
	WaitUser Waiting = "user"
	// WaitTyping: the user is typing into the target's terminal, or
	// speaking with it.
	WaitTyping Waiting = "user_typing"
	// WaitStarting: the target is starting.
	WaitStarting Waiting = "starting"
	// WaitBehind: messages sent to the target before go first.
	WaitBehind Waiting = "behind"
	// WaitHeld: the engine holds the target's messages (Koe is paused).
	WaitHeld Waiting = "held"
)

// Result is the answer to a send.
type Result struct {
	Outcome Outcome
	// Waiting is what a Queued one waits for.
	Waiting Waiting
	// Pending of a Queued one: how many entries wait for the target, this
	// one included.
	Pending int
	// ID is the entry's id, when it was queued (WithdrawSent takes it back
	// while it waits).
	ID string
	// Reason of a Rejected one.
	Reason Reason
	// Detail is the reason of a ReasonRefused.
	Detail string
	// Unacknowledged of a ReasonNotDelivered: it was typed and its agent
	// gave no sign of taking it (session.ErrNotAcknowledged), so it may
	// still take it, late.
	Unacknowledged bool
	// To is the target, when the recipient named one.
	To koewire.Session
	// Candidates of an ambiguous recipient.
	Candidates []Candidate
}

// Sessions are the engine's sessions (session.Manager).
type Sessions interface {
	Projects
	Session(id string) (koewire.Session, bool)
	Sessions() []koewire.Session
	// IsOpen tells whether session id is open (session.Manager.IsOpen):
	// its agent runs, or ran when the engine stopped and the start reopens
	// it. A stopped session keeps its queue while it is open, and drops it
	// once it is not: the user's or Koe's stop, its agent's end, a
	// reopening that failed or that the start does not make. The input
	// gate's change signal (Input.WatchInput) tells when it turns false.
	IsOpen(id string) bool
}

// Events is the bus the queues hear (session.Manager): a session's change
// tries its queue, its stop or removal drops it, Koe's resume tries every
// queue.
type Events interface {
	Subscribe(opts session.SubscribeOptions) *session.Subscription
}

// Input is the sessions' input gate and turns (session.Manager): whether a
// session can take input now, the gate's change signal and the turn-ended
// signal. A queue is tried on each signal and never on a clock.
type Input interface {
	CanTakeInput(id string) session.InputHolds
	WatchInput(fn func(id string)) (cancel func())
	WatchTurns(fn func(session.TurnEnded)) (cancel func())
}

// InTurn is the sessions' way to take the engine's messages inside the
// turn they run (session.Manager): when the session takes them now
// (provider.InTurnMode, 0 for not now) and the delivery.
type InTurn interface {
	InTurnMode(id string) provider.InTurnMode
	DeliverInTurn(ctx context.Context, id string, d session.Delivery) (session.NotNow, error)
}

// Held are the items the sessions' own records hold for their queues
// (session.Manager): a clear asked mid-turn, its handoff, Koe's handoff,
// the continuation after a change of mode. A queue delivers its session's
// next held item before any entry of its own.
type Held interface {
	// NextHeld is session id's next held item; false for none.
	NextHeld(id string) (session.HeldKind, bool)
	// DeliverHeld runs or delivers it, under messageID, and settles it in
	// the session's record.
	DeliverHeld(ctx context.Context, id string, kind session.HeldKind, messageID string) (session.NotNow, error)
}

// DeliverFunc is the engine's delivery entry
// (session.Manager.DeliverMessage): "" and nil only once the agent
// acknowledged the message.
type DeliverFunc func(ctx context.Context, id string, d session.Delivery) (session.NotNow, error)

// SendOptions change one send (SendWith).
type SendOptions struct {
	// Check looks at the target the recipient names, after the service's
	// own checks: a non-empty answer refuses the message (ReasonRefused,
	// with it as Detail).
	Check func(target koewire.Session) string
	// Origin, when its Kind is set, is the provenance the target records
	// instead of the sender's (provenance.Session): Koe's (provenance.Koe).
	Origin provenance.Origin
	// UserTurn: as Entry.UserTurn, for a message of Koe.
	UserTurn bool
}

// Report is what became of an entry: delivered, or dropped and why.
// Config.Report hears it for each entry with no session sender (a plan's
// notice, Koe's digest or answers); Await for the entry it waits on.
type Report struct {
	Entry     Entry
	Delivered bool
	// InTurn: it was delivered inside the turn its target ran.
	InTurn bool
	// Why it was dropped, in the sender's notice's words; Cause the same as
	// a value.
	Why   string
	Cause Cause
}

// Cause is why an entry was dropped.
type Cause string

const (
	// CauseStopped: its session stopped first.
	CauseStopped Cause = "stopped"
	// CauseRemoved: its session was deleted first.
	CauseRemoved Cause = "removed"
	// CauseNotAcknowledged: it was typed and the agent gave no sign of
	// taking it in time; it may still.
	CauseNotAcknowledged Cause = "not_acknowledged"
	// CauseFailed: it was typed and the agent did not take it.
	CauseFailed Cause = "failed"
	// CauseRestarted: the engine stopped while it was being delivered; it
	// may have reached the agent.
	CauseRestarted Cause = "restarted"
	// CauseTaken: a message of Koe whose target the user took from Koe,
	// sent in a turn the user did not open (DropTaken); never typed.
	CauseTaken Cause = "taken"
)

// MayHaveReached tells whether a dropped entry may still have reached its
// agent: its sender counts it as told, as it is never typed again.
func (r Report) MayHaveReached() bool {
	return r.Delivered || r.Cause == CauseNotAcknowledged || r.Cause == CauseRestarted
}

// Config are what the service needs from the engine.
type Config struct {
	WakeSession func(string)
	Sessions    Sessions
	// Input is the sessions' input gate and turn-ended signal.
	Input Input
	// Events, when set, is heard from Start.
	Events  Events
	Deliver DeliverFunc
	// InTurn, when set, delivers a session's or Koe's message into the
	// turn its target runs, when the target's agent can take it there.
	InTurn InTurn
	// Held, when set, are the sessions' held items, which go first.
	Held Held
	// Path is the queues' file (FileName in the service's directory);
	// "" keeps them in memory only (tests).
	Path string
	// Hold, when set, holds an entry at the head of target's queue while
	// it answers true (Koe paused): the queue is tried again on the bus's
	// change of it (Koe's resume).
	Hold func(target koewire.Session, e Entry) bool
	// Report, when set, hears what became of each entry with no session
	// sender.
	Report func(Report)
	// Settled, when set, hears each reported entry (Report) again once it
	// left Holds' view: while Report runs, Holds still sees the entry, so
	// whoever reads Holds to decide something works it out again here.
	Settled func(Report)
	// Taken, when set, hears the messages of Koe that left a session's
	// queue because the user took it from Koe (DropTaken), for Koe's log.
	Taken func(target koewire.Session, dropped []Discarded)
	// Publisher, when set, gets the engine notices of the queue (a file
	// that could not be read, an entry found in flight at load) and each
	// queue's view after it changed (session.queue_changed).
	Publisher session.Publisher
	// Count, when set, is told the length of a session's queue view after
	// it changed (Session.queued_messages: session.Manager.SetQueuedMessages).
	Count QueueCount
	// Now is the clock (time.Now when nil): the pace limit, the queue
	// times.
	Now func() time.Time
	// Tried, when set, is told each time session id's queue was tried
	// (tests: a try that only marked a queue whose delivery runs).
	Tried func(id string)
	// PerMinute replaces MaxPerMinute (tests).
	PerMinute int
	Log       *slog.Logger
}

// queue is a target session's entries, oldest first.
type queue struct {
	items []*Entry
	// awaiting is the message id whose turn-ended signal the queue waits
	// for before its next delivery: set when a delivery begins, cleared by
	// its turn's end or by a delivery that sent nothing. Not persisted: no
	// turn of an earlier run is open.
	awaiting string
	// delivering: a delivery of the queue runs (one at a time).
	delivering bool
	// dirty: the queue was tried while delivering, and is tried again when
	// the delivery sent nothing.
	dirty bool
	// keptOff: the queue was tried while its head's sender delivered it
	// (Entry.sending), and is tried again once the sender lets it go.
	keptOff bool
}

// Service sends the sessions' messages and keeps a persisted queue per
// target session for everything the engine sends a session on its own. It
// is safe for concurrent use.
type Service struct {
	cfg  Config
	file *jsonfile.File[stored]

	mu     sync.Mutex
	queues map[string]*queue
	// sent are when each sender's messages of the last minute were sent.
	sent map[string][]time.Time
	// waiters hear what became of an entry, by its id (Await).
	waiters map[string][]chan Report
	// reporting are the entries delivered and out of their queue whose
	// report has not been told yet, by id: Holds still sees them, so no
	// one reads a delivered entry as gone before its report says what
	// became of it.
	reporting map[string]*Entry
	closed    bool
	// unsaved: the last save of the queues failed, so the file is behind.
	unsaved bool
	// dirty are the queues changed since the last flush.
	dirty map[string]bool

	// fmu runs one flush at a time; told are the views it told last, by
	// session (nil: an empty queue).
	fmu  sync.Mutex
	told map[string][]koewire.QueueEntry

	// wmu guards the sessions whose queue is to be tried (wake) and the
	// work in progress (Settle).
	wmu     sync.Mutex
	pending map[string]bool
	busy    int
	idle    *sync.Cond

	kick    chan struct{}
	cancels []func()
	ctx     context.Context
	stop    context.CancelFunc
	wg      sync.WaitGroup
}

// New makes the service and loads its queues (Config.Path). Entries may be
// queued (Post, Queue) before Start begins the deliveries.
func New(cfg Config) (*Service, error) {
	if cfg.Sessions == nil || cfg.Input == nil || cfg.Deliver == nil {
		return nil, errors.New("messages: the sessions, their input gate and the delivery entry are required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.PerMinute <= 0 {
		cfg.PerMinute = MaxPerMinute
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	ctx, stop := context.WithCancel(context.Background())
	s := &Service{cfg: cfg, queues: map[string]*queue{}, sent: map[string][]time.Time{}, pending: map[string]bool{}, waiters: map[string][]chan Report{}, reporting: map[string]*Entry{},
		dirty: map[string]bool{}, told: map[string][]koewire.QueueEntry{}, kick: make(chan struct{}, 1), ctx: ctx, stop: stop}
	s.idle = sync.NewCond(&s.wmu)
	if cfg.Path != "" {
		if err := s.open(cfg.Path); err != nil {
			stop()
			return nil, err
		}
	}
	return s, nil
}

// Start begins delivering: on the gate's and the turns' signals, the bus's
// session changes and new entries. First an entry found in flight at load
// is reported as not delivered (once the services the reports go to run),
// and never typed again.
func (s *Service) Start() {
	s.dropInFlight()
	// The queues loaded are told once: their sessions know no count yet.
	s.mu.Lock()
	for id := range s.queues {
		s.markLocked(id)
	}
	s.mu.Unlock()
	s.flush()
	if s.cfg.Input != nil {
		s.cancels = append(s.cancels, s.cfg.Input.WatchInput(s.wake), s.cfg.Input.WatchTurns(s.turnEnded))
	}
	if s.cfg.Events != nil {
		// A loop cut off for being behind tries every queue.
		s.wg.Go(session.Follow(s.ctx, s.cfg.Events, session.SubscribeOptions{}, s.handle, s.wakeAll))
	}
	s.wg.Go(s.loop)
	s.wakeAll()
}

// Close stops the deliveries and waits for them. The queues stay in their
// file; a delivery cut off stays in flight there.
func (s *Service) Close() {
	for _, c := range s.cancels {
		c()
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.stop()
	s.wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unsaved {
		s.saveLocked()
	}
}

// Resolve is session.ResolveRecipient over the engine's sessions now.
func (s *Service) Resolve(to string) Resolution {
	return session.ResolveRecipient(s.cfg.Sessions.Sessions(), s.cfg.Sessions, to)
}

// Send sends text from the session from to the recipient to (Resolve):
// now when the target can take it, else into its queue. It never starts a
// session.
func (s *Service) Send(ctx context.Context, from, to, text string) Result {
	return s.SendWith(ctx, from, to, text, SendOptions{})
}

// SendWith is Send with the options o: a check of the caller's own on the
// target and the provenance the target records.
func (s *Service) SendWith(ctx context.Context, from, to, text string, o SendOptions) Result {
	text = strings.TrimSpace(text)
	if text == "" {
		return Result{Outcome: Rejected, Reason: ReasonEmpty}
	}
	if utf8.RuneCountInString(text) > MaxMessageRunes {
		return Result{Outcome: Rejected, Reason: ReasonTooLong}
	}
	sender, ok := s.cfg.Sessions.Session(from)
	if !ok {
		return Result{Outcome: Rejected, Reason: ReasonNoSender}
	}
	r := s.Resolve(to)
	if len(r.Candidates) > 0 {
		return Result{Outcome: Rejected, Reason: ReasonAmbiguous, Candidates: r.Candidates}
	}
	if !r.Found {
		return Result{Outcome: Rejected, Reason: ReasonUnknown}
	}
	target := r.Session
	res := Result{Outcome: Rejected, To: target}
	switch {
	case ids.Norm(target.ID) == ids.Norm(sender.ID):
		res.Reason = ReasonSelf
		return res
	case target.Status == koewire.SessionStatusStopped:
		res.Reason = ReasonStopped
		return res
	case !slices.Contains(target.ProviderCapabilities, koewire.ProviderCapabilityCrossSessionMessaging):
		res.Reason = ReasonNoCapability
		return res
	}
	if o.Check != nil {
		if why := o.Check(target); why != "" {
			res.Reason, res.Detail = ReasonRefused, why
			return res
		}
	}
	if r := s.overLimit(ids.Norm(sender.ID), ids.Norm(target.ID)); r != "" {
		res.Reason = r
		return res
	}
	origin := o.Origin
	if origin.Kind == "" {
		origin = provenance.Session(ids.Norm(sender.ID), sender.Name)
	}
	return s.Queue(ctx, Entry{Target: target.ID, Text: text, Kind: KindMessage, Origin: origin, From: ids.Norm(sender.ID),
		UserTurn: o.UserTurn})
}

// Queue puts the engine's entry e at the end of its target's queue and
// delivers it now when it is the head and the target can take input:
// another session's message, Koe's digest, a plan's notice, a first
// prompt. e.From defaults to the sender of a session's message; e.ID to
// a new id. Delivered (or DeliveredInTurn) only when it was e that went; a
// target that does not run rejects it.
func (s *Service) Queue(ctx context.Context, e Entry) Result {
	target, ok := s.cfg.Sessions.Session(e.Target)
	if !ok {
		return Result{Outcome: Rejected, Reason: ReasonUnknown}
	}
	if target.Status == koewire.SessionStatusStopped {
		return Result{Outcome: Rejected, Reason: ReasonStopped, To: target}
	}
	if e.From == "" && e.Origin.Kind == provenance.KindSession {
		e.From = ids.Norm(e.Origin.SenderID)
	}
	if e.Kind == "" {
		e.Kind = KindMessage
	}
	own, err := s.enqueue(target, e, true)
	if err != nil {
		return Result{Outcome: Rejected, Reason: ReasonNotSaved, Detail: err.Error(), To: target}
	}
	res := s.deliverOwn(ctx, own, target)
	res.ID = own.ID
	return res
}

// Post puts the engine's entry e at the end of its target's queue, as
// Queue does, and leaves its delivery to the queue's own goroutines: the
// caller never waits for the agent. Queued, or Rejected when the target
// does not run or exists no more, or the queue cannot be saved. Await hears
// what becomes of it.
func (s *Service) Post(e Entry) Result {
	target, ok := s.cfg.Sessions.Session(e.Target)
	if !ok {
		return Result{Outcome: Rejected, Reason: ReasonUnknown}
	}
	if target.Status == koewire.SessionStatusStopped {
		return Result{Outcome: Rejected, Reason: ReasonStopped, To: target}
	}
	if e.Kind == "" {
		e.Kind = KindMessage
	}
	own, err := s.enqueue(target, e, false)
	if err != nil {
		return Result{Outcome: Rejected, Reason: ReasonNotSaved, Detail: err.Error(), To: target}
	}
	s.wake(own.Target)
	return Result{Outcome: Queued, To: target}
}

// Await hears, once, what becomes of the entry whose id is id: its
// delivery or its drop. Ask before queueing it (e.ID set by the caller),
// so nothing is missed. cancel stops the wait.
func (s *Service) Await(id string) (<-chan Report, func()) {
	ch := make(chan Report, 1)
	s.mu.Lock()
	s.waiters[id] = append(s.waiters[id], ch)
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.waiters[id] = slices.DeleteFunc(s.waiters[id], func(c chan Report) bool { return c == ch })
		if len(s.waiters[id]) == 0 {
			delete(s.waiters, id)
		}
	}
}

// settleWaiters tells r to the waiters of its entry (Await).
func (s *Service) settleWaiters(r Report) {
	s.mu.Lock()
	ws := s.waiters[r.Entry.ID]
	delete(s.waiters, r.Entry.ID)
	s.mu.Unlock()
	for _, ch := range ws {
		ch <- r
	}
}

// Holds tells whether session id's queue holds an entry match accepts, in
// flight or not, or one delivered whose report is still on its way.
func (s *Service) Holds(id string, match func(Entry) bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.reporting {
		if ids.Norm(e.Target) == ids.Norm(id) && match(*e) {
			return true
		}
	}
	if q := s.queues[ids.Norm(id)]; q != nil {
		for _, e := range q.items {
			if match(*e) {
				return true
			}
		}
	}
	return false
}

// Withdraw takes out of session id's queue, with no notice nor report,
// every entry match accepts that is not in flight, and returns them (a
// plan's notices that go to its new owner). With an error, the queue could
// not be saved and they are all still in it.
func (s *Service) Withdraw(id string, match func(Entry) bool) ([]Entry, error) {
	id = ids.Norm(id)
	defer s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.queues[id]
	if q == nil {
		return nil, nil
	}
	return s.withdrawLocked(id, q, match)
}

// ErrNotWaiting: the sender has no such message waiting (WithdrawSent).
var ErrNotWaiting = errors.New("messages: no such message waits")

// WithdrawSent takes the message messageID that the session from sent
// out of its target's queue, with no notice nor report, while it waits:
// not once its delivery has it (but one that waits for a turn's safe
// point, whose wait it ends). It returns it; ErrNotWaiting when from has no
// such message waiting, and Withdraw's error when it goes on waiting.
func (s *Service) WithdrawSent(from, messageID string) (Entry, error) {
	from = ids.Norm(from)
	if from == "" || messageID == "" {
		return Entry{}, ErrNotWaiting
	}
	mine := func(e Entry) bool { return e.ID == messageID && e.From == from }
	s.mu.Lock()
	target := ""
	for id, q := range s.queues {
		if slices.ContainsFunc(q.items, func(e *Entry) bool { return mine(*e) }) {
			target = id
			break
		}
	}
	s.mu.Unlock()
	if target == "" {
		return Entry{}, ErrNotWaiting
	}
	out, err := s.Withdraw(target, mine)
	if err != nil {
		return Entry{}, err
	}
	if len(out) == 0 {
		return Entry{}, ErrNotWaiting
	}
	return out[0], nil
}

// overLimit is the limit a message from the session from to the session
// to would pass, "" when none: the target's queue, the sender's messages
// waiting for that target (a target that works for hours never keeps the
// sender from the others), its pace. A message within them counts
// towards the pace.
func (s *Service) overLimit(from, to string) Reason {
	s.mu.Lock()
	defer s.mu.Unlock()
	if q := s.queues[to]; q != nil && len(q.items) >= MaxQueue {
		return ReasonQueueFull
	}
	if q := s.queues[to]; q != nil {
		pending := 0
		for _, e := range q.items {
			if e.From == from {
				pending++
			}
		}
		if pending >= MaxPendingPerTarget {
			return ReasonTooMany
		}
	}
	now := s.cfg.Now()
	recent := s.sent[from][:0]
	for _, at := range s.sent[from] {
		if now.Sub(at) < time.Minute {
			recent = append(recent, at)
		}
	}
	if len(recent) >= s.cfg.PerMinute {
		s.sent[from] = recent
		return ReasonTooFast
	}
	s.sent[from] = append(recent, now)
	return ""
}

// Pending is how many entries wait for the session id: the entries its
// queue's view lists (View).
func (s *Service) Pending(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	if q := s.queues[ids.Norm(id)]; q != nil {
		for _, e := range q.items {
			if e.listed() {
				n++
			}
		}
	}
	return n
}

// enqueue appends e to target's queue, with its id, target and queue
// time filled in, and saves the queues (addLocked: an error queued
// nothing). sending keeps the queue's goroutines off it while its sender
// delivers it (deliverOwn).
func (s *Service) enqueue(target koewire.Session, e Entry, sending bool) (*Entry, error) {
	now := s.cfg.Now()
	e.Target, e.TargetName, e.QueuedAt, e.InFlight, e.sending = ids.Norm(target.ID), target.Name, now, false, sending
	if e.ID == "" {
		e.ID = ids.UUID()
	}
	s.mu.Lock()
	err := s.addLocked(e.Target, s.queueLocked(e.Target), &e)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	s.flush()
	return &e, nil
}

func (s *Service) queueLocked(id string) *queue {
	q := s.queues[id]
	if q == nil {
		q = &queue{}
		s.queues[id] = q
	}
	return q
}
