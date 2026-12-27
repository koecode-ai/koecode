// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A queue delivers one entry at a time, in order, and the next only after
// the turn-ended signal of the one before (or, for one delivered inside a
// running turn, at once): on each trigger (a session's change on the bus,
// the input gate's change signal, a turn-ended signal, Koe's resume, a new
// entry) its session's queue is tried once (try).
// Nothing expires: an entry waits until
// it is delivered, its target stops or is deleted, or its sender withdraws
// it.
//
//  1. while a delivery runs, or the turn of the last one has not ended,
//     it stops;
//  2. a target that is gone, or stopped and no longer open
//     (Sessions.IsOpen: the user's or Koe's stop, its agent's end, a
//     reopening that failed or that the start does not make), drops the
//     queue; one stopped with the engine (still open), one that is not
//     running yet, or one that holds its head (Config.Hold) stops it;
//  3. the session's held item (Config.Held: a clear asked mid-turn, its
//     handoff, Koe's handoff, a mode change's continuation) goes before any
//     entry, when the session can take input: the session runs or delivers
//     it and settles it in its record;
//  4. a head the session can take now (Input.CanTakeInput) is delivered as
//     a turn of its own (Config.Deliver); a session's or Koe's message to a
//     session that runs a turn its agent can take it in (Config.InTurn) is
//     delivered into that turn; else it stops;
//  5. the delivery runs on its own goroutine, and marks the head in
//     flight and saves it only once the gates let it go
//     (session.Delivery.Typing); acknowledged, it leaves the queue and,
//     for a turn of its own, that turn's end is awaited; typed and not
//     taken, it is dropped and reported, never typed again; not sent, or
//     held by the drain before an exit (session.ErrNotTyped), it stays at
//     the head, not in flight.

// dropped is an entry dropped, and why, for its sender's notice or its
// report.
type dropped struct {
	e     *Entry
	why   string
	cause Cause
}

// The reasons of a drop, as the sender's notice says them.
const (
	whyStopped   = "the session stopped before it was free to receive it"
	whyRemoved   = "the session was deleted before it was free to receive it"
	whyRestarted = "the engine stopped while it was being delivered, and it is never typed twice"
	whyTaken     = "the user took the session over from you before it was free to receive it, and you sent it in a turn the user did not open"
)

// whyFailed is the reason of a drop of an entry typed and not taken.
func whyFailed(err error) string {
	if de, ok := errors.AsType[*session.DeliveryError](err); ok {
		return de.Reason.Error()
	}
	return err.Error()
}

// causeFailed is the cause of a drop of an entry typed and not taken.
func causeFailed(err error) Cause {
	if errors.Is(err, session.ErrNotAcknowledged) {
		return CauseNotAcknowledged
	}
	return CauseFailed
}

// wake asks for session id's queue to be tried.
func (s *Service) wake(id string) {
	id = ids.Norm(id)
	s.wmu.Lock()
	if !s.pending[id] {
		s.pending[id] = true
		s.busy++
	}
	s.wmu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// wakeAll asks for every queue to be tried.
func (s *Service) wakeAll() {
	s.mu.Lock()
	targets := make([]string, 0, len(s.queues))
	for id := range s.queues {
		targets = append(targets, id)
	}
	s.mu.Unlock()
	for _, id := range targets {
		s.wake(id)
	}
}

// done ends one unit of work (a wake tried, a delivery).
func (s *Service) done() {
	s.wmu.Lock()
	s.busy--
	if s.busy == 0 {
		s.idle.Broadcast()
	}
	s.wmu.Unlock()
}

// Settle waits until no queue woken is still to be tried and no delivery
// runs: what the triggers so far set going has settled (tests).
func (s *Service) Settle() {
	s.wmu.Lock()
	for s.busy > 0 {
		s.idle.Wait()
	}
	s.wmu.Unlock()
}

// loop tries the queues woken, until Close. It never runs on a clock.
func (s *Service) loop() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.kick:
		}
		s.wmu.Lock()
		batch := s.pending
		s.pending = map[string]bool{}
		s.wmu.Unlock()
		targets := make([]string, 0, len(batch))
		for id := range batch {
			targets = append(targets, id)
		}
		slices.Sort(targets)
		for _, id := range targets {
			if s.ctx.Err() == nil {
				s.try(id)
			}
			s.done()
		}
	}
}

// readiness is whether a queue's head may go now.
type readiness int

const (
	readyGo readiness = iota + 1
	// readyInTurn: the head may go into the turn the target runs.
	readyInTurn
	readyWait
	readyRemoved
	readyStopped
)

// ready tells whether head, at the head of session id's queue (nil: its
// held item), may be delivered now: the target runs (gone: removed;
// stopped and no longer open: stopped), does not hold
// it (Config.Hold, never a held item) and can take input
// (Input.CanTakeInput), or, for an entry that may go in a turn (inTurn),
// runs a turn its agent can take it in. head is a copy of the entry taken
// under s.mu: another try or the entry's own delivery may begin it
// meanwhile, writing its fields under s.mu.
func (s *Service) ready(id string, head *Entry) readiness {
	snap, ok := s.cfg.Sessions.Session(id)
	if !ok {
		return readyRemoved
	}
	if snap.Dormant != nil && *snap.Dormant && s.cfg.WakeSession != nil {
		s.cfg.WakeSession(id)
		return readyWait
	}
	if snap.Status == koewire.SessionStatusStopped {
		if s.cfg.Sessions.IsOpen(id) {
			return readyWait
		}
		return readyStopped
	}
	if head != nil && s.cfg.Hold != nil && s.cfg.Hold(snap, *head) {
		return readyWait
	}
	if s.cfg.Input.CanTakeInput(id).OK() {
		return readyGo
	}
	if head != nil && s.inTurnMode(id, head) != 0 {
		return readyInTurn
	}
	return readyWait
}

// inTurnMode is when e, an entry of session id's queue, may go into the
// turn the session runs: 0 when it may not now. Only a session's message
// and Koe's go in a turn (not the app's notices, digests, handoffs, first
// prompts nor continuations), and not one its agent cannot carry there
// (unfit).
func (s *Service) inTurnMode(id string, e *Entry) provider.InTurnMode {
	if s.cfg.InTurn == nil || e.Kind != KindMessage || e.unfit {
		return 0
	}
	return s.cfg.InTurn.InTurnMode(id)
}

// waiting is what e, queued for session id, waits for now: the entries
// before it, the engine's hold, or what holds its target's input.
func (s *Service) waiting(id string, e *Entry) Waiting {
	s.mu.Lock()
	q := s.queues[id]
	// e's own delivery, begun meanwhile, does not put it behind anything:
	// it waits for what holds its target, below.
	own := e.delivering || q != nil && q.awaiting == e.ID
	behind := q != nil && !own && (q.delivering || q.awaiting != "" || len(q.items) > 0 && q.items[0] != e)
	seen := *e
	s.mu.Unlock()
	if behind {
		return WaitBehind
	}
	if snap, ok := s.cfg.Sessions.Session(id); ok && s.cfg.Hold != nil && s.cfg.Hold(snap, seen) {
		return WaitHeld
	}
	h := s.cfg.Input.CanTakeInput(id)
	switch {
	case h.Has(session.HoldAwaiting | session.HoldAgentDialog | session.HoldStartupDialog | session.HoldPeerMessage):
		return WaitUser
	case h.Has(session.HoldNotRunning | session.HoldStarting | session.HoldRestarting):
		return WaitStarting
	case h.Has(session.HoldTurn|session.HoldCompacting|session.HoldCancelling) && s.inTurnMode(id, &seen) == provider.InTurnSafePoint:
		return WaitSafePoint
	case h.Has(session.HoldTurn | session.HoldCompacting | session.HoldCancelling):
		return WaitTurnEnd
	case h.Has(session.HoldsUserTyping | session.HoldVoice):
		return WaitTyping
	}
	return WaitBehind
}

// try tries session id's queue once (see the top of this file). Every
// trigger of it (the target's input gate, its session's change, a turn's
// end, Koe's pause) may change what its entries wait for, which the view
// reads live: it marks the queue and flushes first, telling the view again
// when it is not the one told last, before a delivery it begins tells its
// own.
func (s *Service) try(id string) {
	s.mu.Lock()
	if s.queues[id] != nil {
		s.markLocked(id)
	}
	s.mu.Unlock()
	s.flush()
	s.mu.Lock()
	q := s.queues[id]
	var head *Entry
	var seen Entry
	busy := false
	if q != nil {
		if q.delivering {
			q.dirty = true
		}
		busy = q.delivering || q.awaiting != ""
		if !busy && len(q.items) > 0 && q.items[0].sending {
			// A head its sender delivers is left to it (Entry.sending).
			q.keptOff, busy = true, true
		}
		if !busy && len(q.items) > 0 {
			head, seen = q.items[0], *q.items[0]
		}
		s.gcLocked(id, q)
	}
	s.mu.Unlock()
	if s.cfg.Tried != nil {
		s.cfg.Tried(id)
	}
	if busy {
		return
	}
	kind, held := s.nextHeld(id)
	if !held && head == nil {
		return
	}
	first := &seen
	if held {
		first = nil
	}
	switch s.ready(id, first) {
	case readyRemoved:
		s.dropAll(id, whyRemoved, nil)
		return
	case readyStopped:
		s.dropAll(id, whyStopped, nil)
		return
	case readyWait:
		return
	case readyInTurn:
		if held {
			// A held item waits for the session to be free, and goes
			// first.
			return
		}
	}
	if held {
		s.beginHeld(id, kind)
		return
	}
	s.spawn(id, q, head)
}

// spawn begins the delivery of head, the head of session id's queue q, on
// its own goroutine, when it still is.
func (s *Service) spawn(id string, q *queue, head *Entry) {
	s.mu.Lock()
	if s.closed || !s.beginLocked(id, q, head) {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.wmu.Lock()
	s.busy++
	s.wmu.Unlock()
	s.wg.Go(func() {
		defer s.done()
		// What became of it is settled and told inside (a drop's notice
		// or report, its log line).
		_, _ = s.deliver(s.ctx, q, head, nil)
	})
}

// nextHeld is session id's next held item (Config.Held).
func (s *Service) nextHeld(id string) (session.HeldKind, bool) {
	if s.cfg.Held == nil {
		return "", false
	}
	return s.cfg.Held.NextHeld(id)
}

// beginHeld runs or delivers session id's held item kind on its own
// goroutine, as one delivery of its queue: a handoff's or a
// continuation's turn is awaited as an entry's; a clear opens no turn.
func (s *Service) beginHeld(id string, kind session.HeldKind) {
	mid := ids.UUID()
	s.mu.Lock()
	q := s.queueLocked(id)
	if s.closed || q.delivering || q.awaiting != "" {
		s.gcLocked(id, q)
		s.mu.Unlock()
		return
	}
	q.delivering, q.dirty = true, false
	if kind != session.HeldClear {
		q.awaiting = mid
	}
	s.mu.Unlock()
	s.wmu.Lock()
	s.busy++
	s.wmu.Unlock()
	s.wg.Go(func() {
		defer s.done()
		s.deliverHeld(q, id, kind, mid)
	})
}

// deliverHeld runs or delivers session id's held item kind under mid
// (beginHeld): the session settles it in its record, and the queue goes
// on. A clear run, a held item gone meanwhile (session.ErrNoHeld) or one
// typed and not taken (dropped by the session, never typed again) tries
// the queue again at once; nothing sent waits for the next trigger.
func (s *Service) deliverHeld(q *queue, id string, kind session.HeldKind, mid string) {
	notNow, err := s.cfg.Held.DeliverHeld(s.ctx, id, kind, mid)
	_, typed := errors.AsType[*session.DeliveryError](err)
	s.mu.Lock()
	q.delivering = false
	again := false
	switch {
	case err == nil && notNow == "":
		if kind == session.HeldClear {
			q.awaiting = ""
		}
		again = true
	case err == nil:
		q.awaiting = ""
		again = q.dirty
	case s.ctx.Err() != nil:
		q.awaiting = ""
	default:
		q.awaiting = ""
		again = typed || errors.Is(err, session.ErrNoHeld) || q.dirty
	}
	q.dirty = false
	s.gcLocked(id, q)
	s.mu.Unlock()
	if err != nil && !errors.Is(err, session.ErrNoHeld) && s.ctx.Err() == nil {
		s.cfg.Log.Warn("messages: a held item was not delivered", "session", id, "kind", string(kind), "message_id", mid, "err", err)
	}
	if again {
		s.wake(id)
	}
}

// beginLocked begins the delivery of head, still the head of id's queue q
// with no delivery running nor turn awaited; false when it no longer is.
// It is marked in flight later, once it may be typed (typing). The turn it
// opens is awaited from now: its end may come before the delivery
// returns. s.mu is held.
func (s *Service) beginLocked(id string, q *queue, head *Entry) bool {
	if s.queues[id] != q || q.delivering || q.awaiting != "" || len(q.items) == 0 || q.items[0] != head {
		return false
	}
	q.delivering, q.dirty, q.awaiting = true, false, head.ID
	head.delivering = true
	return true
}

// errClosing: the service closed before e could be typed.
var errClosing = errors.New("messages: the service is closing")

// errWithdrawn: e's sender withdrew it while it waited for a turn's safe
// point.
var errWithdrawn = errors.New("messages: withdrawn by its sender")

// typing marks e in flight and saves it, once the gates let its delivery
// type it (session.Delivery.Typing): from now on it may reach the agent.
// An error (the service closing, the file not saved) types nothing.
func (s *Service) typing(e *Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errClosing
	}
	if e.withdrawn {
		return errWithdrawn
	}
	e.InFlight = true
	if err := s.persistLocked(); err != nil {
		e.InFlight = false
		return notSaved(err)
	}
	return nil
}

// deliver delivers e, the head of q, whose delivery began (beginLocked),
// and settles what became of it: Delivered (DeliveredInTurn: into the
// turn its target runs) once acknowledged; Queued when nothing was typed
// (it stays at the head, not in flight) or the service closed after it was
// typed (it stays in flight in the file); Rejected when it was dropped,
// with the error. It goes into the target's turn when the target is not
// free and runs a turn its agent can take it in, else as a turn of its
// own. own, when set, is the entry whose sender hears the outcome from the
// caller instead of a notice.
func (s *Service) deliver(ctx context.Context, q *queue, e, own *Entry) (Outcome, error) {
	d := session.Delivery{ID: e.ID, Text: e.Text, Origin: e.Origin, User: e.userPrompt(),
		Typing: func() error { return s.typing(e) }}
	s.mu.Lock()
	seen := *e
	s.mu.Unlock()
	inTurn := !s.cfg.Input.CanTakeInput(e.Target).OK() && s.inTurnMode(e.Target, &seen) != 0
	deliverFn := s.cfg.Deliver
	if inTurn {
		deliverFn = s.cfg.InTurn.DeliverInTurn
		// Its sender may withdraw it while it waits for the turn.
		var stop context.CancelFunc
		ctx, stop = context.WithCancel(ctx)
		defer stop()
		s.mu.Lock()
		e.stopWait = stop
		s.mu.Unlock()
	}
	notNow, err := deliverFn(ctx, e.Target, d)
	var drops []dropped
	var delivered []*Entry
	out, again := Queued, false
	s.mu.Lock()
	q.delivering, e.delivering, e.stopWait = false, false, nil
	switch {
	case e.withdrawn:
		// Its sender withdrew it before it went, and took it out of q.
		e.InFlight, q.awaiting = false, ""
		s.removeLocked(q, e)
		out, again = Rejected, true
		err = errWithdrawn
	case err == nil && notNow == "" && inTurn:
		// It joined the running turn: no turn of its own is awaited, and
		// the next entry may go at the turn's next safe point.
		e.inTurn = true
		s.removeLocked(q, e)
		delivered = append(delivered, e)
		q.awaiting = ""
		out, again = DeliveredInTurn, true
	case err == nil && notNow == "":
		// Its turn may have ended before this: the try that heard it found
		// the delivery running and only marked the queue, so it is tried
		// again now.
		s.removeLocked(q, e)
		delivered = append(delivered, e)
		out, again = Delivered, q.dirty
	case err == nil && notNow == session.NotNowStopped && inTurn:
		// Its target stopped while the turn ran: nothing was sent, and it
		// goes with the target's queue.
		q.awaiting = ""
		s.removeLocked(q, e)
		drops = append(drops, dropped{e, whyStopped, CauseStopped})
		out = Rejected
	case err == nil:
		// Nothing was sent: it stays at the head, and the queue waits for
		// the next trigger (one that came meanwhile tries it again). One its
		// target's agent cannot carry in a turn waits for the turn's end.
		e.InFlight, q.awaiting = false, ""
		again = q.dirty
		if notNow == session.NotNowUnfit {
			e.unfit, again = true, true
		}
	case errors.Is(err, session.ErrNotTyped):
		// Nothing was typed: the drain before an exit held it, or ctx ended
		// first. It stays at the head, not in flight, for the next trigger
		// or the next start; a caller's ctx that ended (deliverOwn) leaves it
		// to the queue's own delivery.
		e.InFlight, q.awaiting = false, ""
		again = s.ctx.Err() == nil && ctx.Err() != nil
	case s.ctx.Err() != nil:
		// The engine stops after it was typed: it stays in flight in the
		// file, and the next load reports it.
		q.awaiting = ""
	case errors.Is(err, session.ErrNotFound):
		q.awaiting = ""
		drops = s.takeAllLocked(q, whyRemoved)
		out = Rejected
	default:
		// Typed and not taken, or it failed: dropped and reported, never
		// typed again. The next entry waits for the gate alone (a turn the
		// late prompt opens keeps it closed).
		s.removeLocked(q, e)
		q.awaiting = ""
		drops = append(drops, dropped{e, whyFailed(err), causeFailed(err)})
		out, again = Rejected, true
	}
	q.dirty = false
	s.changedLocked(e.Target)
	for _, d := range delivered {
		s.reporting[d.ID] = d
	}
	s.mu.Unlock()
	s.flush()
	s.finish(drops, delivered, own)
	if again {
		s.wake(e.Target)
	}
	return out, err
}

// deliverOwn delivers own, just queued for target, on the caller's
// goroutine when it is the head and may go now; else it waits in the
// queue.
func (s *Service) deliverOwn(ctx context.Context, own *Entry, target koewire.Session) Result {
	id := own.Target
	// Once the sender is done with it, what is left of it is the queue's:
	// a try it kept off meanwhile runs again.
	defer func() {
		s.mu.Lock()
		own.sending = false
		again := false
		if q := s.queues[id]; q != nil {
			again, q.keptOff = q.keptOff, false
		}
		s.mu.Unlock()
		if again {
			s.wake(id)
		}
	}()
	s.mu.Lock()
	q := s.queues[id]
	can := q != nil && !q.delivering && q.awaiting == "" && len(q.items) > 0 && q.items[0] == own
	seen := *own
	s.mu.Unlock()
	if can {
		// The session's held item goes first.
		_, held := s.nextHeld(id)
		can = !held
	}
	queued := func() Result {
		w := s.waiting(id, own)
		return Result{Outcome: Queued, Waiting: w, Pending: s.Pending(id), To: target}
	}
	if !can {
		s.wake(id)
		return queued()
	}
	switch s.ready(id, &seen) {
	case readyRemoved:
		s.dropAll(id, whyRemoved, own)
		return Result{Outcome: Rejected, Reason: ReasonUnknown, To: target}
	case readyStopped:
		s.dropAll(id, whyStopped, own)
		return Result{Outcome: Rejected, Reason: ReasonStopped, To: target}
	case readyWait:
		return queued()
	case readyInTurn:
		if s.inTurnMode(id, &seen) != provider.InTurnNow {
			// It waits for the turn's next safe point, which the caller
			// does not wait for: the queue's own delivery waits.
			res := queued()
			s.spawn(id, q, own)
			return res
		}
	}
	s.mu.Lock()
	if s.closed || !s.beginLocked(id, q, own) {
		s.mu.Unlock()
		s.wake(id)
		return queued()
	}
	s.mu.Unlock()
	switch out, err := s.deliver(ctx, q, own, own); out {
	case Delivered, DeliveredInTurn:
		return Result{Outcome: out, To: target}
	case Rejected:
		if errors.Is(err, session.ErrNotFound) {
			return Result{Outcome: Rejected, Reason: ReasonUnknown, To: target}
		}
		return Result{Outcome: Rejected, Reason: ReasonNotDelivered, Detail: whyFailed(err), To: target,
			Unacknowledged: errors.Is(err, session.ErrNotAcknowledged)}
	}
	return queued()
}

// removeLocked takes e out of q. s.mu is held.
func (s *Service) removeLocked(q *queue, e *Entry) {
	q.items = slices.DeleteFunc(q.items, func(x *Entry) bool { return x == e })
}

// takeAllLocked empties q but for an entry in flight (its delivery settles
// it): the drops, for why. s.mu is held.
func (s *Service) takeAllLocked(q *queue, why string) []dropped {
	var drops []dropped
	cause := CauseStopped
	if why == whyRemoved {
		cause = CauseRemoved
	}
	q.items = slices.DeleteFunc(q.items, func(e *Entry) bool {
		if e.taken() {
			return false
		}
		drops = append(drops, dropped{e, why, cause})
		return true
	})
	return drops
}

// dropAll drops session id's queue, for why (its stop seen in this run, its
// removal), and tells each sender but own's.
func (s *Service) dropAll(id, why string, own *Entry) {
	s.mu.Lock()
	q := s.queues[id]
	if q == nil {
		s.mu.Unlock()
		return
	}
	drops := s.takeAllLocked(q, why)
	if !q.delivering {
		q.awaiting = ""
	}
	s.changedLocked(id)
	s.gcLocked(id, q)
	s.mu.Unlock()
	s.flush()
	s.finish(drops, nil, own)
}

// gcLocked forgets session id's queue q once it has nothing to do. s.mu is
// held.
func (s *Service) gcLocked(id string, q *queue) {
	if len(q.items) == 0 && !q.delivering && q.awaiting == "" && s.queues[id] == q {
		delete(s.queues, id)
	}
}

// changedLocked saves the queues and marks the queues of targets changed:
// the caller flushes once it released s.mu. s.mu is held.
func (s *Service) changedLocked(targets ...string) {
	s.saveLocked()
	s.markLocked(targets...)
}

// finish tells what became of entries: each one delivered or dropped
// with no session sender is reported (Config.Report); each dropped one of
// a session, but own, gets its sender the app's notice, in the sender's
// own queue.
func (s *Service) finish(drops []dropped, delivered []*Entry, own *Entry) {
	report := func(e *Entry, why string, cause Cause) {
		r := Report{Entry: *e, Delivered: why == "", InTurn: e.inTurn, Why: why, Cause: cause}
		r.Entry.InFlight, r.Entry.delivering = false, false
		s.settleWaiters(r)
		told := s.cfg.Report != nil && e.From == ""
		if told {
			s.cfg.Report(r)
		}
		s.mu.Lock()
		delete(s.reporting, e.ID)
		s.mu.Unlock()
		if told && s.cfg.Settled != nil {
			s.cfg.Settled(r)
		}
	}
	for _, e := range delivered {
		report(e, "", "")
	}
	for _, d := range drops {
		s.cfg.Log.Info("messages: dropped", "to", d.e.Target, "message_id", d.e.ID, "kind", d.e.Kind, "from", d.e.From, "why", d.why)
		report(d.e, d.why, d.cause)
		if d.e.From == "" {
			continue
		}
		if d.e == own {
			continue
		}
		sender, ok := s.cfg.Sessions.Session(d.e.From)
		if !ok {
			continue
		}
		// A notice is always queued (addLocked).
		_, _ = s.enqueue(sender, Entry{Text: dropNotice(d.e, d.why), Kind: KindNotice, Origin: provenance.Digest()}, false)
		s.wake(sender.ID)
	}
}

// excerptLen bounds the message quoted in a drop notice.
const excerptLen = 200

// dropNotice is the app's notice to the sender of e, dropped for why.
func dropNotice(e *Entry, why string) string {
	// The excerpt is the sender's text: it cannot pass for the engine's
	// [KoeCode] header.
	text := ids.ClipEllipsis(strings.Join(strings.Fields(provenance.Neutralize(e.Text)), " "), excerptLen)
	return fmt.Sprintf("%sYour message to session «%s» was not delivered: %s. It said: %q", provenance.AppMessagePrefix, provenance.Label(e.TargetName), why, text)
}

// dropInFlight drops, at load, the entries whose delivery an earlier run
// began and never settled: they may have reached the agent, so they are
// never typed again. Each is logged, told to the clients and reported.
func (s *Service) dropInFlight() {
	var drops []dropped
	s.mu.Lock()
	for id, q := range s.queues {
		q.items = slices.DeleteFunc(q.items, func(e *Entry) bool {
			if !e.InFlight {
				return false
			}
			drops = append(drops, dropped{e, whyRestarted, CauseRestarted})
			return true
		})
		s.gcLocked(id, q)
	}
	if len(drops) > 0 {
		s.changedLocked()
		for _, d := range drops {
			s.markLocked(d.e.Target)
		}
	}
	s.mu.Unlock()
	s.flush()
	for _, d := range drops {
		s.cfg.Log.Warn("messages: an entry was being delivered when the engine stopped; it is not typed again",
			"session", d.e.Target, "message_id", d.e.ID, "kind", d.e.Kind)
		s.publishNotice(d.e.Target, fmt.Sprintf("a message to session «%s» was being delivered when the engine stopped; it is not typed again", provenance.Label(d.e.TargetName)))
	}
	s.finish(drops, nil, nil)
}

// publishNotice tells the clients of a trouble of the queue (an engine
// notice), about session id when it is not "".
func (s *Service) publishNotice(id, msg string) {
	if s.cfg.Publisher == nil {
		return
	}
	n := &koewire.EngineNotice{Level: koewire.EngineNoticeLevelWarning, Message: texts.SessionActionFailed(msg)}
	if id != "" {
		n.SessionID = &id
	}
	s.cfg.Publisher.Publish(session.Event{Topic: session.Topic{Kind: session.TopicEngine, SessionID: id}, Time: s.cfg.Now(), Frame: n})
}

// turnEnded hears a turn's end: the turn a queue awaited lets its next
// entry go.
func (s *Service) turnEnded(ev session.TurnEnded) {
	id := ids.Norm(ev.SessionID)
	s.mu.Lock()
	q := s.queues[id]
	if q != nil && q.awaiting != "" && slices.Contains(ev.MessageIDs, q.awaiting) {
		q.awaiting = ""
	}
	s.mu.Unlock()
	if q != nil {
		s.wake(id)
	}
}

// handle takes one event of the bus: a session's change tries its queue,
// its stop (once it is no longer open) or its removal drops it, Koe's
// pause and resume try every queue (the engine's hold of Koe's entries
// changes what they wait for).
func (s *Service) handle(ev session.Event) {
	switch f := ev.Frame.(type) {
	case *koewire.SessionUpsert:
		s.statusSeen(f.Session.ID, f.Session.Status)
	case *koewire.SessionPatch:
		if fp := f.Changes.KoeFootprint; fp != nil && *fp == koewire.SessionKoeFootprintTakenByUser {
			s.DropTaken(f.SessionID)
		}
		if f.Changes.Status != nil {
			s.statusSeen(f.SessionID, *f.Changes.Status)
		} else {
			s.wake(f.SessionID)
		}
	case *koewire.SessionRemoved:
		id := ids.Norm(f.SessionID)
		s.dropAll(id, whyRemoved, nil)
		s.mu.Lock()
		delete(s.sent, id)
		s.mu.Unlock()
		s.fmu.Lock()
		delete(s.told, id)
		s.fmu.Unlock()
	case *koewire.DecisionPaused:
		s.wakeAll()
	}
}

// statusSeen notes session id's status on the bus: stopped and no longer
// open (Sessions.IsOpen) drops its queue; any other tries it (a stop whose
// close comes after it drops it on the gate's change signal).
func (s *Service) statusSeen(id string, st koewire.SessionStatus) {
	id = ids.Norm(id)
	if st == koewire.SessionStatusStopped && !s.cfg.Sessions.IsOpen(id) {
		s.dropAll(id, whyStopped, nil)
		return
	}
	s.mu.Lock()
	q := s.queues[id]
	s.mu.Unlock()
	if q != nil {
		s.wake(id)
	}
}
