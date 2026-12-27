// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The delivery to Koe. The session layer routes each
// attention event of a session (session.AttentionEventOf) when it opens:
// to Koe only a question, a block or a turn that ended of a session with
// Koe's footprint while Koe is available. The service sees the event's
// key and route on the bus, in the session change that publishes them, and
// hands it to Koe at once, straight into its delivery queue (TopicEvent):
// no clock. Events that come while an entry still waits in Koe's queue
// ride one entry with all of them (it is withdrawn and rebuilt). The
// service keeps which entry carries which events, so that the end of the
// Koe turn that took it (KoeTurnEnded), or its failed delivery
// (EventReported), settles them or hands them to the user.

// carriedEvent is an event an entry for Koe carries: a session's
// attention event (key set) or a plan's event (key "").
type carriedEvent struct {
	sessionID, key string
	// questionID is a question's id (kind question).
	questionID string
	line       WakeEvent
	at         time.Time
	// delivered: the queue reported the entry that carries it delivered to
	// Koe's agent (EventReported); it is no longer withdrawn.
	delivered bool
}

// KoePaused is the session layer's reader of Koe's pause
// (session.Manager.SetKoePaused). It runs under the session layer's locks:
// it reads only the store, never the sessions nor mu.
func (s *Service) KoePaused() bool {
	return s.deps.Store.Paused()
}

// sessionSeen reads session id as it is now and acts on its attention
// event: a new key routed to Koe is handed to Koe; a key that closed, or
// that moved to the user, leaves the entries that carry it, and an entry
// left without it is withdrawn or rebuilt (dropCarriedLocked).
func (s *Service) sessionSeen(id string) {
	snap, ok := s.deps.Sessions.Session(id)
	var ev session.AttentionEvent
	route := koewire.QuestionRouteUser
	if ok && !session.IsKoe(snap) && snap.Status == koewire.SessionStatusRunning {
		ev = session.AttentionEventOf(snap)
		if snap.AttentionRoute != nil {
			route = *snap.AttentionRoute
		}
	}
	var lost []carriedEvent
	defer func() { s.handToUser(lost, session.RouteNotDelivered) }()
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.open[id]
	wasUser := s.toUser[id]
	if route == koewire.QuestionRouteUser && ev.Key != "" {
		s.toUser[id] = true
	} else {
		delete(s.toUser, id)
	}
	if ev.Key != "" && ev.Key == prev {
		if route == koewire.QuestionRouteUser {
			lost = s.dropCarriedLocked(id, prev)
			return
		}
		if !wasUser || ev.Kind == session.AttentionPermission {
			return
		}
		// The user gave the session to Koe with this event open.
	} else {
		if prev != "" {
			lost = s.dropCarriedLocked(id, prev)
			delete(s.open, id)
		}
		if ev.Key == "" {
			return
		}
		s.open[id] = ev.Key
		if route != koewire.QuestionRouteKoe || ev.Kind == session.AttentionPermission {
			return
		}
	}
	more, _ := s.handLocked([]carriedEvent{s.eventOf(snap, ev)}, s.deps.Now())
	lost = append(lost, more...)
}

// SessionGiven tells Koe, in its queue of events, that the user gave it
// session id to look after from a client (session.Manager.GiveToKoe): a
// message of the engine that names the session. The session's open event,
// when it goes to Koe, rides the same entry. It reports whether Koe's queue
// took it.
func (s *Service) SessionGiven(id string) bool {
	snap, ok := s.deps.Sessions.Session(id)
	if !ok {
		return false
	}
	now := s.deps.Now()
	sid := ids.Norm(snap.ID)
	line := fmt.Sprintf("The user gave you %s (session %s) to look after: its questions, blocks and turn ends now come to you.",
		provenance.Label(snap.Name), sid)
	ev := carriedEvent{sessionID: sid, at: now,
		line: WakeEvent{Kind: WakeSessionGiven, Group: s.group(snap), Key: "given:" + sid + ":" + ids.UUID(), SessionID: sid, Line: line, At: now}}
	s.mu.Lock()
	lost, queued := s.handLocked([]carriedEvent{ev}, now)
	s.mu.Unlock()
	s.handToUser(lost, session.RouteNotDelivered)
	return queued
}

// eventOf is session snap's attention event ev as Koe gets it: its line,
// with the question and its options, the block's reason or the turn's
// last reply inside the session's data mark.
func (s *Service) eventOf(snap koewire.Session, ev session.AttentionEvent) carriedEvent {
	id := ids.Norm(snap.ID)
	now := s.deps.Now()
	c := carriedEvent{sessionID: id, key: ev.Key, at: now}
	label := fmt.Sprintf("%s (session %s)", provenance.Label(snap.Name), id)
	var line string
	switch ev.Kind {
	case session.AttentionQuestion:
		pp := snap.PendingPermission
		if pp != nil {
			c.questionID = pp.RequestID
		}
		line = label + " asks a question, question_id " + c.questionID
		if pp != nil && pp.Question != nil {
			line += ":\n" + provenance.SessionData(snap.Name, QuestionData(*pp.Question))
		}
	case session.AttentionBlocked:
		line = label + " is blocked and cannot go on alone"
		if wf := session.WaitingFor(snap); wf != nil && wf.Reason != nil {
			line += ": " + strings.ReplaceAll(string(*wf.Reason), "_", " ")
		}
	default:
		line = label + " finished its turn"
		if reply := lastReply(s.deps.Sessions.RecentChat(id)); reply != "" {
			line += ": " + provenance.SessionData(snap.Name, Excerpt(reply, ExcerptLimit))
		}
	}
	c.line = WakeEvent{Kind: WakeWaitingForUser, Group: s.group(snap), Key: ev.Key, SessionID: id, Line: line, At: now}
	if ev.Kind == session.AttentionTurnEnded {
		c.line.Kind = WakeTurnFinished
	}
	return c
}

// handLocked hands Koe one entry with evs and every event still waiting in
// an entry not yet delivered, which it withdraws: both ride Koe's next
// input. It reports whether the entry was queued, and returns the
// sessions' events that no entry carries because Koe's queue refused it,
// for the caller to hand to the user once mu is released.
func (s *Service) handLocked(evs []carriedEvent, now time.Time) (lost []carriedEvent, ok bool) {
	koe, haveKoe := s.koe(s.deps.Sessions.Sessions())
	var earlier []carriedEvent
	if haveKoe {
		for eid, waiting := range s.carrying {
			if s.deps.Queue.Withdraw(koe.ID, eid) {
				earlier = append(earlier, waiting...)
				delete(s.carrying, eid)
			}
		}
	}
	merged := len(earlier) > 0
	evs = append(earlier, evs...)
	slices.SortStableFunc(evs, func(a, b carriedEvent) int { return a.at.Compare(b.at) })
	if !haveKoe {
		return s.notQueued(evs, errNoKoe), false
	}
	eid, err := s.queueLocked(koe.ID, evs)
	if err != nil {
		return s.notQueued(evs, err), false
	}
	for _, e := range evs {
		s.deps.Log.Info("event queued for Koe", "session", e.sessionID, "event", e.line.Key,
			"message", eid, "merged", merged)
	}
	if s.deps.Journal != nil && !merged {
		lines := make([]WakeEvent, 0, len(evs))
		for _, e := range evs {
			lines = append(lines, e.line)
		}
		if err := s.deps.Journal.Append(LogEntry{At: now, Kind: LogWake, Events: lines}); err != nil {
			s.deps.Log.Warn("event for Koe not logged", "err", err)
		}
	}
	return nil, true
}

// queueLocked puts one entry with evs in Koe's queue (koeID), under a new
// entry id, and keeps which events it carries; an error when the queue
// refused it.
func (s *Service) queueLocked(koeID string, evs []carriedEvent) (string, error) {
	eid := ids.UUID()
	if err := s.deps.Queue.Hand(koeID, KoeTell{ID: eid, Topic: TopicEvent, Text: s.eventText(evs)}); err != nil {
		return "", err
	}
	s.carrying[eid] = evs
	return eid, nil
}

// eventText is the [KoeCode] prompt of an entry: the events' lines grouped
// as a digest's, with its footer.
func (s *Service) eventText(evs []carriedEvent) string {
	lines := make([]WakeEvent, 0, len(evs))
	for _, e := range evs {
		lines = append(lines, e.line)
	}
	return RenderDigest(lines, time.Time{}, s.deps.Location)
}

// errNoKoe: there is no session of Koe to hand an entry to.
var errNoKoe = errors.New("there is no Koe session")

// notQueued logs an entry Koe's queue did not take, with why, and returns
// the sessions' events it carried, which go to the user.
func (s *Service) notQueued(evs []carriedEvent, why error) (lost []carriedEvent) {
	s.deps.Log.Warn("event for Koe not queued", "events", len(evs), "err", why)
	for _, e := range evs {
		if e.key != "" {
			lost = append(lost, e)
		}
	}
	return lost
}

// dropCarriedLocked takes event key of session id out of the entries that
// carry it. An entry not yet delivered that it changes leaves Koe's
// queue, so that Koe never gets an event that closed or is the user's: it
// is withdrawn when no event is left, and rebuilt with those left
// otherwise. An entry Koe's queue no longer holds (its delivery began)
// stays, and its report or the end of Koe's turn decides. It returns the
// sessions' events of a rebuilt entry the queue refused.
func (s *Service) dropCarriedLocked(id, key string) (lost []carriedEvent) {
	for eid, evs := range s.carrying {
		delivered := slices.ContainsFunc(evs, func(e carriedEvent) bool { return e.delivered })
		n := len(evs)
		evs = slices.DeleteFunc(evs, func(e carriedEvent) bool { return e.sessionID == id && e.key == key })
		if len(evs) == n {
			continue
		}
		if len(evs) == 0 {
			delete(s.carrying, eid)
		} else {
			s.carrying[eid] = evs
		}
		if delivered {
			continue
		}
		koe, ok := s.koe(s.deps.Sessions.Sessions())
		if !ok || !s.deps.Queue.Withdraw(koe.ID, eid) {
			continue
		}
		delete(s.carrying, eid)
		s.deps.Log.Info("event withdrawn from Koe's queue", "session", id, "event", key, "message", eid, "left", len(evs))
		if len(evs) == 0 {
			continue
		}
		if neid, err := s.queueLocked(koe.ID, evs); err == nil {
			s.deps.Log.Info("event entry rebuilt", "message", neid, "events", len(evs))
		} else {
			lost = append(lost, s.notQueued(evs, err)...)
		}
	}
	return lost
}

// withdrawAll takes every entry not yet delivered out of Koe's queue: Koe
// was paused. The sessions' events they carried go to the user through the
// routes (checkRoutes); the plans' events stay in the inbox.
func (s *Service) withdrawAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	koe, ok := s.koe(s.deps.Sessions.Sessions())
	if !ok {
		return
	}
	for eid, evs := range s.carrying {
		if slices.ContainsFunc(evs, func(e carriedEvent) bool { return e.delivered }) {
			continue
		}
		if s.deps.Queue.Withdraw(koe.ID, eid) {
			delete(s.carrying, eid)
			s.deps.Log.Info("event entry withdrawn from Koe's queue: Koe paused", "message", eid, "events", len(evs))
		}
	}
}

// handToUser hands each session event of evs to the user for reason
// (without mu).
func (s *Service) handToUser(evs []carriedEvent, reason string) {
	if s.deps.HandAttention == nil {
		return
	}
	for _, e := range evs {
		if e.key == "" {
			continue
		}
		if _, err := s.deps.HandAttention(e.sessionID, e.key, reason); err != nil {
			s.deps.Log.Debug("event not handed to the user", "session", e.sessionID, "event", e.key, "err", err)
		}
	}
}

// Carrying are the sessions' events each entry carries, by its entry id:
// (session id, event key) pairs.
func (s *Service) Carrying() map[string][][2]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][][2]string{}
	for eid, evs := range s.carrying {
		for _, e := range evs {
			if e.key != "" {
				out[eid] = append(out[eid], [2]string{e.sessionID, e.key})
			}
		}
	}
	return out
}

// resync rebuilds, after the bus subscription was cut, what the missed
// frames would have done.
func (s *Service) resync() {
	present := map[string]bool{}
	for _, snap := range s.deps.Sessions.Sessions() {
		id := ids.Norm(snap.ID)
		present[id] = true
		s.sessionSeen(id)
	}
	s.mu.Lock()
	var gone []string
	for id := range s.open {
		if !present[id] {
			gone = append(gone, id)
		}
	}
	s.mu.Unlock()
	for _, id := range gone {
		s.sessionSeen(id)
	}
	s.checkRoutes()
}

// MARK: Exits to the user

// An event routed to Koe goes to the user (session.Manager.HandAttention,
// which logs each move with its reason) on a signal, never on a clock:
// the end of the Koe turn that took it without Koe resolving it, acting on
// the session or escalating it (KoeTurnEnded), the entry not reaching
// Koe's agent (EventReported), and Koe ceasing to be available
// (checkRoutes, session.KoeAvailability): Koe paused, stopped or waiting
// for the user. Koe's input gate is none of them: while its user types to
// it or talks with it, the entry waits in Koe's queue and reaches Koe when
// the gate lets it go, and the end of that turn decides. The session
// losing Koe's footprint moves it in the session layer. A route already
// the user's never comes back.

// checkRoutes hands to the user, while Koe is not available, every event
// routed to Koe and not settled (session.Manager.ReleaseKoeAttention). It
// runs without mu, after the change, and then tells the watchers of Koe's
// availability.
func (s *Service) checkRoutes() {
	defer s.koeAvailabilityChanged()
	if s.deps.ReleaseKoeAttention != nil {
		s.deps.ReleaseKoeAttention()
	}
}

// KoeActed tells that Koe acted on session id in its current turn (how:
// wrote to it, answered its question, stopped or released it) or escalated
// it to the user (post_decision or post_user_action tied to it): the end
// of that turn settles the session's event Koe took instead of handing it
// to the user.
func (s *Service) KoeActed(id, how string) {
	id = ids.Norm(id)
	if id == "" {
		return
	}
	s.mu.Lock()
	s.acted[id] = how
	s.mu.Unlock()
}

// noteTurn is the WatchTurns callback: it notes the end of a turn the
// engine typed, for the loop, and never blocks.
func (s *Service) noteTurn(ev session.TurnEnded) {
	s.turnsMu.Lock()
	s.turns = append(s.turns, ev)
	s.turnsMu.Unlock()
	select {
	case s.turnsKick <- struct{}{}:
	default:
	}
}

// takeTurns are the ends noted since the last call.
func (s *Service) takeTurns() []session.TurnEnded {
	s.turnsMu.Lock()
	defer s.turnsMu.Unlock()
	out := s.turns
	s.turns = nil
	return out
}

// KoeTurnEnded is the end of a turn, from the engine's turn-ended signal,
// whatever its outcome. For a turn of Koe's, each session event the entry
// it took carries (its message id is the turn's PromptID or among its
// MessageIDs) is settled when Koe acted on the session or escalated it in
// the turn, kept with Koe while Koe's answers to its question are still
// being chosen (Typing), and handed to the user otherwise. An event the
// session already left behind (resolved: the question answered or closed,
// the block gone, another turn begun) is no longer current and does not
// move. The sessions Koe acted on are forgotten with the turn.
func (s *Service) KoeTurnEnded(ev session.TurnEnded) {
	if snap, ok := s.deps.Sessions.Session(ids.Norm(ev.SessionID)); !ok || !session.IsKoe(snap) {
		return
	}
	s.mu.Lock()
	var took []carriedEvent
	for _, mid := range append([]string{ev.PromptID}, ev.MessageIDs...) {
		if evs, ok := s.carrying[mid]; ok && mid != "" {
			took = append(took, evs...)
			delete(s.carrying, mid)
		}
	}
	acted := s.acted
	s.acted = map[string]string{}
	s.mu.Unlock()
	var moved []carriedEvent
	for _, e := range took {
		if e.key == "" {
			continue
		}
		if how, ok := acted[e.sessionID]; ok {
			if s.deps.SettleAttention != nil && s.deps.SettleAttention(e.sessionID, e.key) {
				s.deps.Log.Info("event settled by Koe's turn", "session", e.sessionID, "event", e.key, "by", how)
			}
			continue
		}
		if e.questionID != "" && s.deps.Typing != nil && s.deps.Typing(e.sessionID, e.questionID) {
			s.deps.Log.Info("question kept with Koe: its answers are being chosen", "session", e.sessionID, "question_id", e.questionID)
			continue
		}
		moved = append(moved, e)
	}
	s.handToUser(moved, session.RouteTurnEnded)
}

// EventReported is the queue's report of entry entryID
// (messages.Config.Report): delivered, the end of Koe's turn decides; not
// delivered (dropped, not typed, or not taken by Koe's agent), the
// sessions' events it carries go to the user at once.
func (s *Service) EventReported(entryID string, delivered bool) {
	if entryID == "" {
		return
	}
	s.mu.Lock()
	evs := s.carrying[entryID]
	if delivered {
		for i := range evs {
			evs[i].delivered = true
		}
		s.mu.Unlock()
		return
	}
	delete(s.carrying, entryID)
	s.mu.Unlock()
	s.handToUser(evs, session.RouteNotDelivered)
}

// QuestionData is the questions of a dialog and their options, as the
// event and get_sessions_overview quote them, each clipped at the digest's
// limits.
func QuestionData(q koewire.Question) string {
	var b strings.Builder
	for i, it := range q.Questions {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%d. ", i+1)
		if it.Header != nil && *it.Header != "" {
			fmt.Fprintf(&b, "[%s] ", Excerpt(*it.Header, 80))
		}
		b.WriteString(Excerpt(it.Question, ExcerptLimit))
		if i < len(q.Answers) {
			b.WriteString(" (answered)")
		}
		for _, o := range it.Options {
			b.WriteString("\n   - " + Excerpt(o.Label, 200))
			if o.Description != nil && *o.Description != "" {
				b.WriteString(": " + Excerpt(*o.Description, 200))
			}
		}
	}
	return b.String()
}
