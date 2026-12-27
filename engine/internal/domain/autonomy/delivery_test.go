// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"errors"
	"strings"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// moves records what the delivery asked of the session layer's routes.
type moves struct {
	handed, settled []string // "session key reason" / "session key"
}

// routed sets a question open on session id with route, as the session
// layer projects it, and tells the service.
func (h *harness) routed(id, qid string, route koewire.QuestionRoute) string {
	h.sessions.update(id, func(s *koewire.Session) {
		s.PendingPermission = &koewire.PendingPermission{RequestID: qid,
			Question: &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Ship " + qid + "?", Options: []koewire.QuestionOption{{Label: "yes"}}}}, Answers: []int64{}},
			Route:    &route}
		s.AttentionRoute = &route
	})
	h.svc.Handle(session.Event{Frame: &koewire.SessionPatch{SessionID: id}})
	snap, _ := h.sessions.Session(id)
	return session.AttentionEventOf(snap).Key
}

// closed closes session id's question and tells the service.
func (h *harness) closed(id string) {
	h.sessions.update(id, func(s *koewire.Session) { s.PendingPermission = nil; s.AttentionRoute = nil })
	h.svc.Handle(session.Event{Frame: &koewire.SessionPatch{SessionID: id}})
}

func newDeliveryHarness(t *testing.T) (*harness, *moves) {
	t.Helper()
	h := newHarness(t)
	m := &moves{}
	h.svc.deps.HandAttention = func(id, key, reason string) (session.AttentionRouteOf, error) {
		m.handed = append(m.handed, id+" "+key+" "+reason)
		return session.AttentionRouteOf{}, nil
	}
	h.svc.deps.SettleAttention = func(id, key string) bool {
		m.settled = append(m.settled, id+" "+key)
		return true
	}
	return h, m
}

// Events that come while an entry waits in Koe's queue ride one entry,
// rebuilt with all of them; a permission and a user route never reach
// Koe; an event that closes leaves the entry.
func TestDeliveryGroupsAndWithdraws(t *testing.T) {
	h, m := newDeliveryHarness(t)
	h.sessions.update(idKoe, func(s *koewire.Session) { s.Activity = koewire.SessionActivityWorking }) // Koe busy: entries wait
	h.routed(idWorker, "q1", koewire.QuestionRouteKoe)
	h.routed(idOther, "q2", koewire.QuestionRouteUser)
	h.routed(idOther, "q3", koewire.QuestionRouteKoe)
	if len(h.queued) != 1 || len(h.handed) != 2 {
		t.Fatalf("queued %d handed %d, want one entry rebuilt", len(h.queued), len(h.handed))
	}
	text := h.queued[0].Text
	for _, want := range []string{"question_id q1", "question_id q3", DigestFooter} {
		if !strings.Contains(text, want) {
			t.Errorf("entry lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "question_id q2") {
		t.Errorf("the user's question reached Koe:\n%s", text)
	}
	if h.queued[0].Topic != TopicEvent {
		t.Fatalf("topic %q", h.queued[0].Topic)
	}
	// q1 closes: the entry is rebuilt with q3 alone.
	h.closed(idWorker)
	if len(h.queued) != 1 || strings.Contains(h.queued[0].Text, "q1") || !strings.Contains(h.queued[0].Text, "q3") {
		t.Fatalf("after close: %+v", h.queued)
	}
	// q3 closes: nothing left for Koe.
	h.closed(idOther)
	if len(h.queued) != 0 || len(h.svc.Carrying()) != 0 {
		t.Fatalf("after both closed: queued %d carrying %v", len(h.queued), h.svc.Carrying())
	}
	if len(m.handed) != 0 {
		t.Fatalf("moved to the user: %v", m.handed)
	}
}

// Koe's queue refuses the entry (Koe gone, or a queue that could not be
// saved): the event is the user's, and the log says why.
func TestDeliveryQueueRefused(t *testing.T) {
	h, m := newDeliveryHarness(t)
	h.failNext = errors.New("the disk is full")
	key := h.routed(idWorker, "q1", koewire.QuestionRouteKoe)
	if len(m.handed) != 1 || m.handed[0] != idWorker+" "+key+" "+session.RouteNotDelivered {
		t.Fatalf("handed %v", m.handed)
	}
	if got := h.logged.String(); !strings.Contains(got, `err="the disk is full"`) || strings.Contains(got, "does not run") {
		t.Fatalf("logged %q", got)
	}
}

// The end of Koe's turn settles what Koe acted on or escalated and hands
// the rest to the user; a turn of another session, or one that took no
// entry, moves nothing.
func TestDeliveryKoeTurnEnded(t *testing.T) {
	h, m := newDeliveryHarness(t)
	h.sessions.update(idKoe, func(s *koewire.Session) { s.Activity = koewire.SessionActivityWorking })
	k1 := h.routed(idWorker, "q1", koewire.QuestionRouteKoe)
	k2 := h.routed(idOther, "q2", koewire.QuestionRouteKoe)
	eid := h.queued[0].ID
	h.svc.KoeTurnEnded(session.TurnEnded{SessionID: idWorker, PromptID: eid})
	h.svc.KoeTurnEnded(session.TurnEnded{SessionID: idKoe, PromptID: "other"})
	if len(m.handed)+len(m.settled) != 0 {
		t.Fatalf("moved early: %v %v", m.handed, m.settled)
	}
	h.svc.EventReported(eid, true)
	h.svc.KoeActed(idWorker, "post_decision")
	h.svc.KoeTurnEnded(session.TurnEnded{SessionID: idKoe, MessageIDs: []string{eid}})
	if len(m.settled) != 1 || m.settled[0] != idWorker+" "+k1 {
		t.Fatalf("settled %v", m.settled)
	}
	if len(m.handed) != 1 || m.handed[0] != idOther+" "+k2+" "+session.RouteTurnEnded {
		t.Fatalf("handed %v", m.handed)
	}
	// What Koe acted on is forgotten with the turn.
	h.svc.mu.Lock()
	n := len(h.svc.acted)
	h.svc.mu.Unlock()
	if n != 0 {
		t.Fatalf("acted kept across turns: %d", n)
	}
}

// Start drops the events an earlier run left in Koe's queue, and the
// retired wakes: which events they carried was not kept.
func TestDeliveryStartDropsLoadedEvents(t *testing.T) {
	h, _ := newDeliveryHarness(t)
	h.sessions.update(idKoe, func(s *koewire.Session) { s.Activity = koewire.SessionActivityWorking })
	h.queued = []KoeTell{{ID: "a", Topic: TopicEvent}, {ID: "b", Topic: "koe_wake"}, {ID: "c", Topic: "koe_question"}, {ID: "d", Topic: TopicAnswers}}
	h.svc.Start()
	defer h.svc.Close()
	if len(h.queued) != 1 || h.queued[0].ID != "d" {
		t.Fatalf("left %+v", h.queued)
	}
}

// A change of a project's context is logged and never reaches Koe.
func TestDeliveryProjectContextDoesNotWake(t *testing.T) {
	h, _ := newDeliveryHarness(t)
	h.svc.ProjectContextChanged(LogProjectContextChange{ProjectID: idProj, ProjectName: "Web"})
	if len(h.handed) != 0 {
		t.Fatalf("handed %+v", h.handed)
	}
	items, err := h.journal.Entries()
	if err != nil || len(items) != 1 || items[0].Kind != LogProjectContext {
		t.Fatalf("log %+v %v", items, err)
	}
}
