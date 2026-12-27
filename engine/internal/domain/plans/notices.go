// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
)

// Plan events for the sessions that drive a plan: the session does not poll;
// the engine sends it a `[KoeCode]` message. Events are coalesced for a few
// seconds and handed as one digest to the session's delivery queue, which
// delivers it when the session can take input, so a burst of parallel steps
// costs one turn, not ten. The queue reports what became of each digest
// (Report).

// Delivery is what became of a digest handed to a session's queue.
type Delivery int

const (
	// Queued: the session's delivery queue took it.
	Queued Delivery = iota
	// Drop: the session is closed or gone. Events are not kept for when it
	// opens again: by then they would be stale.
	Drop
)

// NoticeDigest is a digest for a session, with the plan its
// events are about (the prompt's provenance: origin plan).
type NoticeDigest struct {
	Text string
	// PlanID is the plan when all the events are about one ("" otherwise).
	PlanID string
	// PlanIDs are all the plans of its events, in the order they came: the
	// queue keeps them in the entry's Refs, so what waits for a session is
	// read from the queue, also after a restart.
	PlanIDs []string
}

// NoticeCoalesce: the events of this window go as one digest. A digest never
// expires in the session's queue: it waits until the session takes it, or
// until it is withdrawn because it no longer applies (Take) or its session
// stops or goes.
const NoticeCoalesce = 5 * time.Second

// NoticesConfig configures the inbox.
type NoticesConfig struct {
	// Queue hands a digest, under the message id messageID, to the
	// session's delivery queue (required): Queued, or Drop when the session
	// is closed or gone.
	Queue func(sessionID, messageID string, d NoticeDigest) Delivery
	// Withdraw takes out of the session's queue the digests of messageIDs
	// not in flight yet, and returns the ids it took (Take). Nil: none.
	Withdraw func(sessionID string, messageIDs []string) []string
	// Coalesce: NoticeCoalesce when zero.
	Coalesce time.Duration
	// Now is the clock (time.Now when nil).
	Now func() time.Time
	// Changed is told, outside the inbox's lock, after each change of what
	// waits for a session (Post, Report, TurnEnded, Take): whether a
	// session has its opportunity for a plan may have changed (nil:
	// nobody).
	Changed func()
}

// NoticeReport is what became of a digest in its session's queue, as the
// queue's report hook tells it.
type NoticeReport struct {
	PlanID string
	// Text is the digest's.
	Text string
	// PlanIDs are the plans the digest is about (its Refs). Report needs
	// them for a digest queued before a restart, which the inbox does not
	// remember.
	PlanIDs []string
	// Delivered: it reached the session, whose turn that took it ends
	// with TurnEnded naming it; otherwise it was dropped (the session
	// closed or went, or its agent did not take it).
	Delivered bool
}

// Notice is one event for a session.
type Notice struct {
	// Header groups lines in the digest (one per plan).
	Header string
	Line   string
	// Footer is what the session should do about this kind of event; each
	// distinct one is printed once at the end of the digest.
	Footer string
	PlanID string
	// Relevant is checked again at the hand-over: e.g. the question was
	// answered from a device meanwhile. Nil is always relevant.
	Relevant func() bool
}

type pendingNotice struct {
	Notice
	postedAt time.Time
}

// handedDigest is a digest in a session's queue: its notices, until the
// queue reports it.
type handedDigest struct {
	session string
	notices []pendingNotice
}

// maxEnded bounds Notices.ended.
const maxEnded = 256

// turnDigest is a digest delivered to session, with its plans, until the
// turn that took it ends.
type turnDigest struct {
	session string
	plans   []string
}

// Notices is the inbox. It is safe for concurrent use. Close ends its
// coalescing.
type Notices struct {
	cfg NoticesConfig

	mu       sync.Mutex
	pending  map[string][]pendingNotice
	order    []string // sessions in the order their first event came
	flushing bool
	closed   bool
	// handed are the digests in the sessions' queues, by message id.
	handed map[string]handedDigest
	// inTurn are the plans of each digest delivered whose turn has not
	// ended yet, by message id: the session's opportunity for them. Only
	// in memory: after a restart the queue tells what waits.
	inTurn map[string]turnDigest
	// ended are the message ids of turns that ended before the queue
	// reported them delivered (also ones queued before a restart, which
	// the inbox does not know): their late report opens nothing. Kept
	// bounded.
	ended map[string]bool
	// delivering are the sessions whose digest is being handed over now;
	// Take waits on idle until its session's is over.
	delivering map[string]bool
	idle       *sync.Cond
	// stop is closed by Close; wg waits for the coalescing loop.
	stop chan struct{}
	wg   sync.WaitGroup
}

// NewNotices is an empty inbox.
func NewNotices(cfg NoticesConfig) *Notices {
	if cfg.Coalesce <= 0 {
		cfg.Coalesce = NoticeCoalesce
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	b := &Notices{cfg: cfg, pending: map[string][]pendingNotice{}, handed: map[string]handedDigest{},
		inTurn: map[string]turnDigest{}, ended: map[string]bool{}, delivering: map[string]bool{}, stop: make(chan struct{})}
	b.idle = sync.NewCond(&b.mu)
	return b
}

// Post queues n for the session; the digest goes to the session's queue
// after the coalescing window.
func (b *Notices) Post(sessionID string, n Notice) {
	if sessionID == "" {
		return
	}
	b.mu.Lock()
	b.postLocked(sessionID, pendingNotice{Notice: n, postedAt: b.cfg.Now()})
	b.mu.Unlock()
	b.changed()
}

// changed tells Changed. b.mu is not held.
func (b *Notices) changed() {
	if b.cfg.Changed != nil {
		b.cfg.Changed()
	}
}

// Waiting reports whether something of plan planID waits for the session:
// a notice pending, a digest in its queue, or one delivered whose turn has
// not ended. That is the session's opportunity for the plan.
func (b *Notices) Waiting(sessionID, planID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.ContainsFunc(b.pending[sessionID], func(e pendingNotice) bool { return e.PlanID == planID }) {
		return true
	}
	for _, h := range b.handed {
		if h.session == sessionID && slices.ContainsFunc(h.notices, func(e pendingNotice) bool { return e.PlanID == planID }) {
			return true
		}
	}
	for _, d := range b.inTurn {
		if d.session == sessionID && slices.Contains(d.plans, planID) {
			return true
		}
	}
	return false
}

// TurnEnded hears that a turn of the session ended, with the message ids
// it took: the digests among them no longer give the session an
// opportunity.
func (b *Notices) TurnEnded(sessionID string, messageIDs []string) {
	b.mu.Lock()
	n := 0
	for _, mid := range messageIDs {
		if d, ok := b.inTurn[mid]; ok && d.session == sessionID {
			delete(b.inTurn, mid)
			n++
			continue
		}
		if h, ok := b.handed[mid]; ok && h.session == sessionID {
			// The turn ended before the queue's report came.
			delete(b.handed, mid)
			n++
		}
		// Its report may still come (one handed, or one queued before a
		// restart): it must not open a turn that is over.
		if len(b.ended) >= maxEnded {
			clear(b.ended)
		}
		b.ended[mid] = true
	}
	b.mu.Unlock()
	if n > 0 {
		b.changed()
	}
}

// postLocked adds e to the session's pending notices and starts the
// coalescing window. b.mu is held.
func (b *Notices) postLocked(sessionID string, e pendingNotice) {
	if _, ok := b.pending[sessionID]; !ok {
		b.order = append(b.order, sessionID)
	}
	b.pending[sessionID] = append(b.pending[sessionID], e)
	if b.flushing || b.closed {
		return
	}
	b.flushing = true
	b.wg.Add(1)
	go b.loop()
}

// Close stops the coalescing and waits for it. What is still pending is
// dropped: at the next start it would be stale. What is in the sessions'
// queues stays there.
func (b *Notices) Close() {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		close(b.stop)
	}
	b.mu.Unlock()
	b.wg.Wait()
}

// loop hands what is pending to the queues after each coalescing window,
// until nothing is pending.
func (b *Notices) loop() {
	defer b.wg.Done()
	for {
		if !b.wait(b.cfg.Coalesce) {
			return
		}
		b.Flush()
		b.mu.Lock()
		if len(b.pending) == 0 {
			b.flushing = false
			b.mu.Unlock()
			return
		}
		b.mu.Unlock()
	}
}

// wait sleeps for d, false when Close came first.
func (b *Notices) wait(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-b.stop:
		return false
	case <-t.C:
		return true
	}
}

// Take removes and returns the notices for sessionID about the plan
// planID, in the order they came: a new owner gets them. Those still
// pending, and those in a digest still in the session's queue and not in
// flight (Withdraw: the digest's other notices go back to pending). While
// a digest is being handed to sessionID it waits for it to end.
func (b *Notices) Take(sessionID, planID string) []Notice {
	taken := b.take(sessionID, planID)
	b.changed()
	return taken
}

func (b *Notices) take(sessionID, planID string) []Notice {
	b.mu.Lock()
	defer b.mu.Unlock()
	// The session no longer has an opportunity for the plan.
	for mid, d := range b.inTurn {
		if d.session != sessionID || !slices.Contains(d.plans, planID) {
			continue
		}
		if d.plans = slices.DeleteFunc(slices.Clone(d.plans), func(p string) bool { return p == planID }); len(d.plans) == 0 {
			delete(b.inTurn, mid)
		} else {
			b.inTurn[mid] = d
		}
	}
	for b.delivering[sessionID] {
		b.idle.Wait()
	}
	var taken []Notice
	var rest []pendingNotice
	var mids []string
	for mid, h := range b.handed {
		if h.session == sessionID && slices.ContainsFunc(h.notices, func(e pendingNotice) bool { return e.PlanID == planID }) {
			mids = append(mids, mid)
		}
	}
	slices.Sort(mids)
	var withdrawn []pendingNotice
	if len(mids) > 0 && b.cfg.Withdraw != nil {
		for _, mid := range b.cfg.Withdraw(sessionID, mids) {
			withdrawn = append(withdrawn, b.handed[mid].notices...)
			delete(b.handed, mid)
		}
		slices.SortStableFunc(withdrawn, func(x, y pendingNotice) int { return x.postedAt.Compare(y.postedAt) })
	}
	for _, e := range append(withdrawn, b.pending[sessionID]...) {
		if e.PlanID == planID {
			taken = append(taken, e.Notice)
		} else {
			rest = append(rest, e)
		}
	}
	if len(taken) == 0 {
		return nil
	}
	delete(b.pending, sessionID)
	b.order = slices.DeleteFunc(b.order, func(x string) bool { return x == sessionID })
	for _, e := range rest {
		b.postLocked(sessionID, e)
	}
	return taken
}

// Flush hands what is pending now to the sessions' queues and returns how
// many sessions still have notices pending (posted meanwhile). A digest
// the session's queue drops (the session closed) is forgotten. The tests
// call it directly.
func (b *Notices) Flush() int {
	b.mu.Lock()
	sessions := append([]string(nil), b.order...)
	b.mu.Unlock()
	for _, id := range sessions {
		b.flush(id)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pending)
}

// flush hands the session's pending notices to its queue as one digest,
// kept as handed until the queue reports it. Its delivering mark is
// cleared once the hand-over ends, so Take never misses what this digest
// carried.
func (b *Notices) flush(id string) {
	b.mu.Lock()
	events := b.pending[id]
	delete(b.pending, id)
	b.order = slices.DeleteFunc(b.order, func(x string) bool { return x == id })
	var live []pendingNotice
	for _, e := range events {
		if e.Relevant == nil || e.Relevant() {
			live = append(live, e)
		}
	}
	mid := ""
	if len(live) > 0 {
		mid = ids.UUID()
		b.handed[mid] = handedDigest{session: id, notices: live}
		b.delivering[id] = true
	}
	b.mu.Unlock()
	if mid == "" {
		if len(events) > 0 {
			// None was relevant any longer: nothing waits now.
			b.changed()
		}
		return
	}
	d := digest(live)
	defer func() {
		// Also when the hand-over panics: Take never waits on it.
		b.mu.Lock()
		delete(b.delivering, id)
		b.idle.Broadcast()
		b.mu.Unlock()
	}()
	if b.cfg.Queue(id, mid, d) != Drop {
		return
	}
	b.mu.Lock()
	delete(b.handed, mid)
	b.mu.Unlock()
	b.changed()
}

// Report hears what the session's queue did with the digest messageID.
// Delivered, its plans give the session an opportunity until the turn
// that took it ends (TurnEnded); dropped, the inbox forgets it. Nothing
// escalates from a drop: whether the plan still needs something is
// derived from its state.
func (b *Notices) Report(sessionID, messageID string, r NoticeReport) {
	b.mu.Lock()
	h, ok := b.handed[messageID]
	delete(b.handed, messageID)
	ended := b.ended[messageID]
	delete(b.ended, messageID)
	switch {
	case !r.Delivered:
	case ok:
		var plans []string
		for _, e := range h.notices {
			if !slices.Contains(plans, e.PlanID) {
				plans = append(plans, e.PlanID)
			}
		}
		b.inTurn[messageID] = turnDigest{session: h.session, plans: plans}
	case !ended:
		// A digest queued before a restart: the inbox forgot it, but it
		// is the session's opportunity all the same, until its turn ends.
		plans := slices.Clone(r.PlanIDs)
		if len(plans) == 0 && r.PlanID != "" {
			plans = []string{r.PlanID}
		}
		if len(plans) > 0 {
			b.inTurn[messageID] = turnDigest{session: sessionID, plans: plans}
		}
	}
	b.mu.Unlock()
	b.changed()
}

// digest is the text of one digest: the lines under their headers, then each
// distinct footer once.
func digest(events []pendingNotice) NoticeDigest {
	var headers, footers []string
	lines := map[string][]string{}
	d := NoticeDigest{PlanID: events[0].PlanID}
	for _, e := range events {
		if _, ok := lines[e.Header]; !ok {
			headers = append(headers, e.Header)
		}
		lines[e.Header] = append(lines[e.Header], "- "+e.Line)
		if !slices.Contains(d.PlanIDs, e.PlanID) {
			d.PlanIDs = append(d.PlanIDs, e.PlanID)
		}
		if e.PlanID != d.PlanID {
			d.PlanID = ""
		}
	}
	for _, e := range events {
		if !slices.Contains(footers, e.Footer) {
			footers = append(footers, e.Footer)
		}
	}
	body := make([]string, len(headers))
	for i, h := range headers {
		body[i] = h + ":\n" + strings.Join(lines[h], "\n")
	}
	// The lines quote the plan's titles and its agents' text: none of them
	// passes for the engine's [KoeCode] header.
	d.Text = provenance.AppMessagePrefix + provenance.Neutralize(strings.Join(body, "\n\n")) + "\n\n" + strings.Join(footers, "\n")
	return d
}
