// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// The route of a session's reason for attention: who has it, Koe or the user. A session has at most one
// reason at a time, its attention event (AttentionEventOf): the
// permission, question or block it waits for the user for, or else the
// turn that ended and awaits a reply. The engine gives an event its route
// once, in apply, when the change that brings it is published, so the
// patch that shows the event carries its route (Session.attention_route,
// and pending_permission.route for a request). The rule is RouteAttention,
// with Koe's availability (KoeAvailability). The route lives in memory
// beside the session's Session and goes with its event, and every change
// of it is saved in the session's record (Record.Attention), so a restart
// keeps it: an event that shows again (after a restart, or when its
// session runs again) keeps the route saved for its key when Koe settled
// it or it was the user's already (savedRouteLocked); any other event
// follows the rule, which gives it to the user while Koe does not run
// yet.
// It only moves from koe to user, on a signal (HandAttention, the
// footprint's loss); an event Koe resolved or escalated is settled
// (SettleAttention) and no later signal moves it, nor a restart. Koe
// letting the session go (ReleaseFromKoe) settles an ended turn it has
// before the footprint leaves (settledByRelease): the footprint's loss
// then moves only what still needs someone, a question or a block.

// KoePaused reads Koe's pause, the one condition of Koe's availability
// the session layer does not keep. It runs under the session table's
// lock: it must not call into the Manager, and it must not block.
type KoePaused func() bool

// SetKoePaused installs (nil: removes) the reader of Koe's pause. Without
// one Koe is never paused.
func (m *Manager) SetKoePaused(fn KoePaused) {
	if fn == nil {
		m.koePaused.Store(nil)
		return
	}
	m.koePaused.Store(&fn)
}

// The reasons a route was set, as the engine's log gives them.
const (
	// RouteOpened: the route the event got when it began.
	RouteOpened = "opened"
	// RoutePermission: a permission is always the user's.
	RoutePermission = "a permission"
	// RouteNoFootprint: the session has no footprint of Koe's.
	RouteNoFootprint = "no footprint"
	// RouteFootprintLost: the session lost Koe's footprint (the user took
	// it, it stopped, Koe let go of it).
	RouteFootprintLost = "footprint lost"
	// RoutePassed: Koe handed the question to the user (pass_question).
	RoutePassed = "passed by Koe" //nolint:gosec // G101: a reason in the log, not a credential
	// RouteTurnEnded: Koe's turn that carried the event ended without
	// resolving it or handing it on.
	RouteTurnEnded = "turn ended"
	// RouteNotDelivered: the message carrying the event never reached
	// Koe's agent.
	RouteNotDelivered = "not delivered"
	// RouteKoePaused, RouteKoeStopped, RouteKoeWaiting: Koe is paused, its
	// session is not running (stopped, never started, gone), or it waits
	// for the user (a permission, a question, a block of its own that is
	// no koeTakesEvents).
	RouteKoePaused  = "Koe paused"
	RouteKoeStopped = "Koe stopped"
	RouteKoeWaiting = "Koe waiting for the user"
	// RouteUserGave: the user gave the session to Koe from a client
	// (GiveToKoe), the one move of a route from the user to Koe.
	RouteUserGave = "given to Koe by the user"
	// RouteAnswerFailed: Koe's answer could not be chosen while the
	// question was still open.
	RouteAnswerFailed = "answer failed"
)

// KoeAvailability is whether Koe can take an event now: Available, or the
// reason (RouteKoePaused, RouteKoeStopped or RouteKoeWaiting) it cannot.
type KoeAvailability struct {
	Available bool
	Reason    string
}

// KoeAvailability is the one definition of Koe being available: not
// paused, its session exists and runs, and it waits for nothing of the
// user's (WaitOf; its block by its own plans is none, waitsForUser).
// Koe's input gate does not count: while its user types to it or talks
// with it, an event routed to Koe waits in its queue and reaches it when
// the gate lets it go, with the user's message or after it; the end of
// that turn settles it or hands it to the user.
func (m *Manager) KoeAvailability() KoeAvailability {
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	return m.koeAvailabilityLocked()
}

// koeAvailabilityLocked is KoeAvailability under the table's lock.
func (m *Manager) koeAvailabilityLocked() KoeAvailability {
	if fn := m.koePaused.Load(); fn != nil && (*fn)() {
		return KoeAvailability{Reason: RouteKoePaused}
	}
	var koe *koewire.Session
	for _, s := range m.tab.sessions {
		if IsKoe(*s) {
			koe = s
			break
		}
	}
	if koe == nil || koe.Status == koewire.SessionStatusStopped {
		return KoeAvailability{Reason: RouteKoeStopped}
	}
	if waitsForUser(*koe) {
		return KoeAvailability{Reason: RouteKoeWaiting}
	}
	return KoeAvailability{Available: true}
}

// waitsForUser reports whether Koe's session waits for the user for
// itself (WaitOf). Two blocks of Koe's are no such wait (koeTakesEvents):
// the classifier ranks both below every wait that holds Koe (a question,
// a permission, a dialog, the agent's retry), so when one shows, nothing
// else of Koe's waits.
func waitsForUser(koe koewire.Session) bool {
	w, _ := WaitOf(koe)
	if w == WaitNone {
		return false
	}
	c := classOf(koe)
	return w != WaitBlocked || c.WaitingFor == nil || c.WaitingFor.Reason == nil ||
		!koeTakesEvents(*c.WaitingFor.Reason)
}

// koeTakesEvents reports whether Koe, blocked for reason, still takes the
// events of the sessions it supervises:
//   - the block by its own plans (plan_needs_attention) follows from Koe's
//     availability (the plans' block rule reads it), so counting it would
//     keep Koe blocked by a plan through the very turn that carries the
//     plan's message, and would block it at once by any other plan of its;
//   - the denial of its agent's auto mode (auto_mode_denied) is Koe's guard
//     at work within a turn Koe ended by itself: its agent takes the next
//     prompt as usual, and that prompt ends the block. The block stays the
//     user's alert until then; counting it would send every event of the
//     sessions Koe supervises to the user until the user writes to Koe.
func koeTakesEvents(reason koewire.SessionBlockReason) bool {
	return reason == koewire.SessionBlockReasonPlanNeedsAttention || reason == koewire.SessionBlockReasonAutoModeDenied
}

// RouteAttention is the rule of a new attention event's route, with the
// reason: a permission is the user's; so is everything of a session
// without Koe's footprint (footprint: it has koe, not taken_by_user);
// with it, Koe's when Koe is available, else the user's for the reason Koe
// is not.
func RouteAttention(kind AttentionKind, footprint bool, koe KoeAvailability) (koewire.QuestionRoute, string) {
	switch {
	case kind == AttentionPermission:
		return koewire.QuestionRouteUser, RoutePermission
	case !footprint:
		return koewire.QuestionRouteUser, RouteNoFootprint
	case !koe.Available:
		return koewire.QuestionRouteUser, koe.Reason
	}
	return koewire.QuestionRouteKoe, RouteOpened
}

// AttentionEvent is a session's current reason for attention (AttentionOf)
// with its stable key: a permission's or a question's request
// (permission:<request_id>, question:<request_id>), a block's reason and
// start (blocked:<reason>:<since>), an ended turn's awaiting_reply_since
// (turn_ended:<ms>). Key is "" with AttentionNone.
type AttentionEvent struct {
	Kind AttentionKind
	Key  string
}

// AttentionEventOf is session s's attention event.
func AttentionEventOf(s koewire.Session) AttentionEvent {
	a := AttentionOf(s)
	ms := func(p *int64) string {
		if p == nil {
			return "0"
		}
		return strconv.FormatInt(*p, 10)
	}
	pp := s.PendingPermission
	switch a.Kind {
	case AttentionPermission:
		if pp != nil {
			return AttentionEvent{a.Kind, "permission:" + pp.RequestID}
		}
		return AttentionEvent{a.Kind, "permission:" + ms(s.WaitingSince)}
	case AttentionQuestion:
		if pp != nil {
			return AttentionEvent{a.Kind, QuestionKey(pp.RequestID)}
		}
		return AttentionEvent{a.Kind, "question:" + ms(s.WaitingSince)}
	case AttentionBlocked:
		reason := ""
		if a.Wait != nil && a.Wait.Reason != nil {
			reason = string(*a.Wait.Reason)
		}
		return AttentionEvent{a.Kind, "blocked:" + reason + ":" + ms(s.WaitingSince)}
	case AttentionTurnEnded:
		return AttentionEvent{a.Kind, "turn_ended:" + ms(s.AwaitingReplySince)}
	}
	return AttentionEvent{}
}

// QuestionKey is the attention event key of question requestID.
func QuestionKey(requestID string) string { return "question:" + requestID }

// attentionRoute is the route of a session's attention event.
type attentionRoute struct {
	key    string
	kind   AttentionKind
	route  koewire.QuestionRoute
	at     time.Time
	reason string
	// settled: Koe resolved or escalated the event in its turn; no
	// signal moves it any more.
	settled bool
}

// hasKoeFootprint reports whether s has Koe's footprint (koe, not
// taken_by_user) and may be Koe's: it is not Koe itself.
func hasKoeFootprint(s koewire.Session) bool {
	return !IsKoe(s) && s.KoeFootprint != nil && *s.KoeFootprint == koewire.SessionKoeFootprintKoe
}

// routeAttentionLocked gives s's attention event its route when it is new
// (RouteAttention), moves a route of Koe's not settled to the user when s
// lost the footprint, forgets the route when s has no event, and projects
// the route into s (attention_route, attention_routed_at, and
// pending_permission's route). Every change of a Session passes here,
// under the table's lock, after dateWait.
func (m *Manager) routeAttentionLocked(s *koewire.Session) {
	ev := AttentionEventOf(*s)
	r := m.tab.attention[s.ID]
	switch {
	case ev.Kind == AttentionNone:
		delete(m.tab.attention, s.ID)
		r = nil
	case r == nil || r.key != ev.Key:
		if r = m.savedRouteLocked(s.ID, ev); r == nil {
			fp := hasKoeFootprint(*s)
			var koe KoeAvailability
			if fp && ev.Kind != AttentionPermission {
				// Only asked when it decides.
				koe = m.koeAvailabilityLocked()
			}
			route, reason := RouteAttention(ev.Kind, fp, koe)
			r = &attentionRoute{key: ev.Key, kind: ev.Kind, route: route, at: m.cfg.Now(), reason: reason}
			m.cfg.Log.Info("attention routed", "session", s.ID, "event", r.key, "route", string(r.route), "reason", reason)
			m.saveRouteLocked(s.ID, r)
		}
		if m.tab.attention == nil {
			m.tab.attention = map[string]*attentionRoute{}
		}
		m.tab.attention[s.ID] = r
	case r.route == koewire.QuestionRouteKoe && !r.settled && !hasKoeFootprint(*s):
		m.moveToUserLocked(s.ID, r, RouteFootprintLost)
	}
	if r == nil {
		s.AttentionRoute, s.AttentionRoutedAt = nil, nil
	} else {
		s.AttentionRoute, s.AttentionRoutedAt = new(r.route), new(r.at.UnixMilli())
	}
	if pp := s.PendingPermission; pp != nil {
		switch {
		case r != nil && (r.kind == AttentionQuestion || r.kind == AttentionPermission):
			pp.Route, pp.RoutedAt = new(r.route), new(r.at.UnixMilli())
		case pp.Route == nil || *pp.Route != koewire.QuestionRouteUser:
			// A request that is not the session's reason (a block wins):
			// the user's.
			pp.Route, pp.RoutedAt = new(koewire.QuestionRouteUser), new(m.cfg.Now().UnixMilli())
		}
	}
}

// moveToUserLocked moves r, a route of session id's, to the user for
// reason. Under the table's lock.
func (m *Manager) moveToUserLocked(id string, r *attentionRoute, reason string) {
	r.route, r.at, r.reason = koewire.QuestionRouteUser, m.cfg.Now(), reason
	m.cfg.Log.Info("attention routed to the user", "session", id, "event", r.key, "reason", reason)
	m.saveRouteLocked(id, r)
}

// saveRouteLocked queues r, session id's route, to be saved in its record
// (Record.Attention) once the table's lock is released (flushRoutes):
// writing the registry waits on its file, and nothing else that changes a
// session may wait on it. Under the table's lock.
func (m *Manager) saveRouteLocked(id string, r *attentionRoute) {
	if m.tab.routeSaves == nil {
		m.tab.routeSaves = map[string]SavedAttention{}
	}
	m.tab.routeSaves[id] = SavedAttention{
		Key: r.key, Route: r.route, At: r.at.UnixMilli(), Reason: r.reason, Settled: r.settled,
	}
}

// flushRoutes writes the routes saveRouteLocked queued. Never under the
// table's lock. It does not wait for another writer: whoever holds saveMu
// looks again after releasing it, so no route is left queued, and each
// session's routes reach its record in the order they were queued.
func (m *Manager) flushRoutes() {
	for {
		if !m.tab.saveMu.TryLock() {
			return
		}
		m.writeRoutesLocked()
		m.tab.saveMu.Unlock()
		m.tab.mu.Lock()
		more := len(m.tab.routeSaves) > 0
		m.tab.mu.Unlock()
		if !more {
			return
		}
	}
}

// syncRoutes writes every route queued, waiting for a writer at work: when
// it returns, each route queued before the call is in its record.
func (m *Manager) syncRoutes() {
	m.tab.saveMu.Lock()
	defer m.tab.saveMu.Unlock()
	m.writeRoutesLocked()
}

// writeRoutesLocked takes the routes queued and writes them. Under saveMu,
// not under the table's lock.
func (m *Manager) writeRoutesLocked() {
	m.tab.mu.Lock()
	todo := m.tab.routeSaves
	m.tab.routeSaves, m.tab.routeWriting = nil, todo
	m.tab.mu.Unlock()
	for id, a := range todo {
		err := m.store.SaveAttention(id, a)
		if err != nil && !errors.Is(err, ErrNotFound) {
			m.cfg.Log.Warn("attention route not saved", "session", id, "event", a.Key, "err", err)
		}
	}
	m.tab.mu.Lock()
	m.tab.routeWriting = nil
	m.tab.mu.Unlock()
}

// savedRouteLocked is the route saved in session s's record for its event
// ev (Record.Attention) when Koe settled it or it is the user's: the route
// the event had before the engine restarted, or before the session
// stopped, when it shows again. Nil for any other, which the rule decides
// again. Under the table's lock.
func (m *Manager) savedRouteLocked(id string, ev AttentionEvent) *attentionRoute {
	// A route queued, or being written, is newer than the record's.
	a, queued := m.tab.routeSaves[id]
	if !queued {
		a, queued = m.tab.routeWriting[id]
	}
	if !queued {
		rec, ok := m.store.Session(id)
		if !ok || rec.Attention == nil {
			return nil
		}
		a = *rec.Attention
	}
	if a.Key != ev.Key {
		return nil
	}
	if a.Route != koewire.QuestionRouteUser && (a.Route != koewire.QuestionRouteKoe || !a.Settled) {
		return nil
	}
	m.cfg.Log.Info("attention route restored", "session", id, "event", ev.Key, "route", string(a.Route), "settled", a.Settled)
	return &attentionRoute{key: ev.Key, kind: ev.Kind, route: a.Route, at: time.UnixMilli(a.At), reason: a.Reason, settled: a.Settled}
}

// AttentionRouteOf is a session's attention event with its route, as
// HandAttention leaves it.
type AttentionRouteOf struct {
	Key      string
	Kind     AttentionKind
	Route    koewire.QuestionRoute
	RoutedAt time.Time
	Settled  bool
	// Moved: this call moved the route from koe to user.
	Moved bool
}

// ErrNoAttention: the session has no attention event.
var ErrNoAttention = errors.New("the session needs no attention now")

// StaleAttentionError: the event named is not the session's current one.
type StaleAttentionError struct {
	// Asked is the key named, Open the current event's.
	Asked, Open string
}

func (e *StaleAttentionError) Error() string {
	return fmt.Sprintf("event %s is not the session's current one: it is now %s", e.Asked, e.Open)
}

// HandAttention gives the user session id's current attention event key
// ("": whichever is current), for reason (Route…): a koe route becomes
// user, dated now, logged and published; a user one, or one Koe settled,
// stays as it is. ErrNotFound for an unknown session, ErrNoAttention when
// it has no event, StaleAttentionError when key is not the current one.
func (m *Manager) HandAttention(id, key, reason string) (AttentionRouteOf, error) {
	id = ids.Norm(id)
	var out AttentionRouteOf
	var err error
	found := m.apply(id, func(*koewire.Session) {
		r := m.tab.attention[id]
		switch {
		case r == nil:
			err = ErrNoAttention
			return
		case key != "" && key != r.key:
			err = &StaleAttentionError{Asked: key, Open: r.key}
			return
		}
		if r.route == koewire.QuestionRouteKoe && !r.settled {
			m.moveToUserLocked(id, r, reason)
			out.Moved = true
		}
		out.Key, out.Kind, out.Route, out.RoutedAt, out.Settled = r.key, r.kind, r.route, r.at, r.settled
	})
	if !found && out.Key == "" && err == nil {
		if _, ok := m.Session(id); !ok {
			return AttentionRouteOf{}, ErrNotFound
		}
	}
	return out, err
}

// routeToKoe moves session id's current attention event from the user to
// Koe, when the session has Koe's footprint, the event is not a permission
// and Koe is available: the user gave the session to Koe (RouteUserGave).
// It reports whether it moved it.
func (m *Manager) routeToKoe(id string) bool {
	id = ids.Norm(id)
	moved := false
	m.apply(id, func(s *koewire.Session) {
		r := m.tab.attention[id]
		if r == nil || r.route != koewire.QuestionRouteUser || r.kind == AttentionPermission || !hasKoeFootprint(*s) {
			return
		}
		if !m.koeAvailabilityLocked().Available {
			return
		}
		r.route, r.at, r.reason, r.settled = koewire.QuestionRouteKoe, m.cfg.Now(), RouteUserGave, false
		m.cfg.Log.Info("attention routed to Koe", "session", id, "event", r.key, "reason", RouteUserGave)
		m.saveRouteLocked(id, r)
		moved = true
	})
	return moved
}

// SettleAttention marks session id's current attention event key settled
// when it is routed to Koe: Koe resolved or escalated it in its turn, so
// no later signal moves it, nor a restart (it is saved). It reports
// whether it did.
func (m *Manager) SettleAttention(id, key string) bool {
	id = ids.Norm(id)
	defer m.flushRoutes() // after the table's lock is released
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	r := m.tab.attention[id]
	if r == nil || r.key != key || r.route != koewire.QuestionRouteKoe || r.settled {
		return false
	}
	r.settled = true
	m.cfg.Log.Info("attention settled by Koe", "session", id, "event", r.key)
	m.saveRouteLocked(id, r)
	return true
}

// settledByRelease reports whether Koe letting a session go settles its
// event of kind kind when Koe has it: an ended turn awaits only a reply,
// and letting the session go is Koe's answer to it, so the user does not
// get it again. A question or a block still waits for someone: it goes to
// the user with the footprint. A permission is never Koe's.
func settledByRelease(kind AttentionKind) bool {
	return kind == AttentionTurnEnded
}

// settleOnRelease settles session id's attention event, before Koe's
// footprint leaves it (ReleaseFromKoe), when the session has Koe's
// footprint, the event is routed to Koe and not settled, and the release
// settles its kind (settledByRelease).
func (m *Manager) settleOnRelease(id string) {
	id = ids.Norm(id)
	defer m.flushRoutes() // after the table's lock is released
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	s, r := m.tab.sessions[id], m.tab.attention[id]
	if s == nil || r == nil || !hasKoeFootprint(*s) || r.route != koewire.QuestionRouteKoe || r.settled || !settledByRelease(r.kind) {
		return
	}
	r.settled = true
	m.cfg.Log.Info("attention settled by Koe's release", "session", id, "event", r.key)
	m.saveRouteLocked(id, r)
}

// AttentionRoute is session id's current attention event with its route;
// false when it has none.
func (m *Manager) AttentionRoute(id string) (AttentionRouteOf, bool) {
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	r := m.tab.attention[ids.Norm(id)]
	if r == nil {
		return AttentionRouteOf{}, false
	}
	return AttentionRouteOf{Key: r.key, Kind: r.kind, Route: r.route, RoutedAt: r.at, Settled: r.settled}, true
}

// ReleaseKoeAttention gives the user, when Koe is not available, every
// event routed to Koe and not settled, for the reason Koe is not. It
// reports how many it moved.
func (m *Manager) ReleaseKoeAttention() int {
	av := m.KoeAvailability()
	if av.Available {
		return 0
	}
	var todo [][2]string
	m.tab.mu.Lock()
	for id, r := range m.tab.attention {
		if r.route != koewire.QuestionRouteKoe || r.settled {
			continue
		}
		todo = append(todo, [2]string{id, r.key})
	}
	m.tab.mu.Unlock()
	n := 0
	for _, t := range todo {
		if got, err := m.HandAttention(t[0], t[1], av.Reason); err == nil && got.Moved {
			n++
		}
	}
	return n
}

// isQuestion reports whether p is a question for routing: one with a
// question id, the agent's or the engine's ask_user one.
func isQuestion(p Pending) bool {
	return p.Kind == PendingEngineQuestion || p.IsQuestion()
}

// koeNoteLocked is Koe's note on the request ctx shows ("" for none), and
// drops the notes of the requests no longer open. Under l.mu.
func (l *liveSession) koeNoteLocked(ctx Context) string {
	for id := range l.koeNotes {
		if !slices.ContainsFunc(ctx.Pending, func(p Pending) bool { return p.RequestID == id }) {
			delete(l.koeNotes, id)
		}
	}
	head, _ := ctx.Head()
	return l.koeNotes[head.RequestID]
}

// pendingKoeWire is the request p as pending_permission shows it, with
// Koe's note on it ("" for none). Its route is the attention event's
// (routeAttentionLocked).
func pendingKoeWire(p Pending, note string) *koewire.PendingPermission {
	return &koewire.PendingPermission{
		RequestID:   p.RequestID,
		ToolUseID:   koewire.OptString(p.ToolCallID),
		Tool:        p.Tool,
		Message:     p.Message,
		AllowAlways: p.AllowAlways,
		Question:    p.Question,
		Options:     p.Options,
		KoeNote:     koewire.OptString(note),
	}
}

// QuestionRoute is an open question's route, as HandQuestion leaves it.
type QuestionRoute struct {
	// QuestionID is the question's request id.
	QuestionID string
	Route      koewire.QuestionRoute
	RoutedAt   time.Time
	Note       string
	// Moved: this call moved the route from koe to user.
	Moved bool
}

// ErrNoQuestion: the session has no open question (nothing is open, or
// it is not running).
var ErrNoQuestion = errors.New("the session has no question open")

// ErrNotAQuestion: the session's open request is a permission, which is
// always the user's.
var ErrNotAQuestion = errors.New("the session's open request is a permission, not a question: a permission is the user's")

// ErrQuestionIDRequired: the call names no question.
var ErrQuestionIDRequired = errors.New("question_id is required")

// StaleQuestionError: the question named is not the session's open one
// (answered, another session's, or never there).
type StaleQuestionError struct {
	// Asked is the id named, Open the open question's.
	Asked, Open string
}

func (e *StaleQuestionError) Error() string {
	return fmt.Sprintf("question %s is not open in this session: the open question is now %s", e.Asked, e.Open)
}

// HandQuestion hands session id's open question questionID to the user,
// for reason (Route…), through HandAttention: a koe route becomes user,
// dated now; a user one stays as it is, routedAt unchanged. When note is not nil it becomes Koe's note
// on the question. The change is published as a session patch and each
// move written to the engine's log. A question that is not the open one,
// or a permission, changes nothing: StaleQuestionError, ErrNotAQuestion,
// ErrNoQuestion; ErrNotFound for an unknown session.
func (m *Manager) HandQuestion(id, questionID, reason string, note *string) (QuestionRoute, error) {
	if _, ok := m.Session(id); !ok {
		return QuestionRoute{}, ErrNotFound
	}
	m.mu.Lock()
	l := m.live[ids.Norm(id)]
	m.mu.Unlock()
	if l == nil {
		return QuestionRoute{}, ErrNoQuestion
	}
	return l.handQuestion(questionID, reason, note)
}

func (l *liveSession) handQuestion(questionID, reason string, note *string) (QuestionRoute, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ctx := l.fsm.Snapshot()
	head, ok := ctx.Head()
	if !ok {
		return QuestionRoute{}, ErrNoQuestion
	}
	if !isQuestion(head) {
		return QuestionRoute{}, ErrNotAQuestion
	}
	if questionID == "" {
		return QuestionRoute{}, ErrQuestionIDRequired
	}
	if questionID != head.RequestID {
		return QuestionRoute{}, &StaleQuestionError{Asked: questionID, Open: head.RequestID}
	}
	if note != nil {
		if l.koeNotes == nil {
			l.koeNotes = map[string]string{}
		}
		l.koeNotes[head.RequestID] = *note
		l.projectLocked(st, ctx)
	}
	out := QuestionRoute{QuestionID: head.RequestID, Route: koewire.QuestionRouteUser, RoutedAt: l.m.cfg.Now(), Note: l.koeNotes[head.RequestID]}
	// The route is the attention event's: the question's, unless something
	// else is the session's reason now (a block wins), which leaves the
	// question the user's.
	if a, err := l.m.HandAttention(l.id, QuestionKey(head.RequestID), reason); err == nil {
		out.Route, out.RoutedAt, out.Moved = a.Route, a.RoutedAt, a.Moved
	}
	return out, nil
}
