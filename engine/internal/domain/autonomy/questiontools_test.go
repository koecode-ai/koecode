// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"context"
	"errors"
	"strings"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's question tools on the delegation harness: answer_question and
// pass_question name the question by its question_id (case 13 of
// «The guarantees»), a failed answer hands it to the
// user, and in Assistant only the user's turn answers. The clock never
// advances.

// passing makes the service's HandQuestion behave as the session layer's
// on the harness's sessions: a stale id is refused, a permission too, a koe
// route becomes user dated now, a user one keeps its routed_at; the note
// is set when given. It returns the calls, "session question_id reason".
func (h *delegationHarness) passing() *[]string {
	var calls []string
	h.del.deps.HandQuestion = func(id, qid, reason string, note *string) (session.QuestionRoute, error) {
		snap, ok := h.sessions.Session(id)
		if !ok {
			return session.QuestionRoute{}, session.ErrNotFound
		}
		pp := snap.PendingPermission
		switch {
		case pp == nil:
			return session.QuestionRoute{}, session.ErrNoQuestion
		case pp.Question == nil:
			return session.QuestionRoute{}, session.ErrNotAQuestion
		case qid == "":
			return session.QuestionRoute{}, session.ErrQuestionIDRequired
		case pp.RequestID != qid:
			return session.QuestionRoute{}, &session.StaleQuestionError{Asked: qid, Open: pp.RequestID}
		}
		h.mu.Lock()
		calls = append(calls, id+" "+qid+" "+reason)
		h.mu.Unlock()
		cp := *pp
		moved := cp.Route == nil || *cp.Route == koewire.QuestionRouteKoe
		if moved {
			cp.Route, cp.RoutedAt = new(koewire.QuestionRouteUser), new(h.now.UnixMilli())
		}
		if note != nil {
			cp.KoeNote = koewire.OptString(*note)
		}
		h.sessions.update(id, func(s *koewire.Session) { s.PendingPermission = &cp })
		return session.QuestionRoute{QuestionID: qid, Route: *cp.Route, Note: strVal(cp.KoeNote), Moved: moved}, nil
	}
	return &calls
}

// askWith opens in the worker a question qid with route; the dialog is
// openDialog's.
func (h *delegationHarness) askWith(qid string, route koewire.QuestionRoute, routedAt int64) {
	h.sessions.update(idWorker, func(s *koewire.Session) {
		openDialog(s)
		s.PendingPermission.RequestID = qid
		s.PendingPermission.Route = new(route)
		s.PendingPermission.RoutedAt = new(routedAt)
	})
}

func (h *delegationHarness) pending(t *testing.T) koewire.PendingPermission {
	t.Helper()
	snap, _ := h.sessions.Session(idWorker)
	if snap.PendingPermission == nil {
		t.Fatal("nothing open")
	}
	return *snap.PendingPermission
}

func (h *delegationHarness) chosen() [][2]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([][2]int(nil), h.answered...)
}

// lastStep is the log's last delegation step.
func (h *delegationHarness) lastStep(t *testing.T) LogDelegationStep {
	t.Helper()
	steps := h.steps(t)
	if len(steps) == 0 {
		t.Fatal("nothing logged")
	}
	return steps[len(steps)-1]
}

var twoAnswers = []string{"postgresql", "todavia no"}

// Case 13: the worker's first question (id A) was answered and its second
// (id B) is open. An answer_question for A chooses nothing in B, a
// pass_question for A changes neither B's route nor its note, and both
// refusals name B and are logged with A.
func TestAttacker13AnswerQuestion(t *testing.T) {
	h := newDelegationHarness(t)
	h.askWith("B", koewire.QuestionRouteKoe, 1)
	out := h.del.AnswerQuestion(context.Background(), AnswerRequest{SessionID: idWorker, QuestionID: "A", Answers: twoAnswers, ByUser: true})
	h.del.Close()
	if !strings.Contains(out.Refusal, "question A is not the open question") || !strings.Contains(out.Refusal, "the open question is now B") {
		t.Fatalf("refusal %q", out.Refusal)
	}
	if got := h.chosen(); len(got) != 0 {
		t.Fatalf("chosen in B: %v", got)
	}
	if s := h.lastStep(t); s.Outcome != OutcomeRefused || s.QuestionID != "A" || s.Action != ActionAnswerQuestion {
		t.Fatalf("log %+v", s)
	}
}

func TestAttacker13PassQuestion(t *testing.T) {
	h := newDelegationHarness(t)
	calls := h.passing()
	h.askWith("B", koewire.QuestionRouteKoe, 1)
	out := h.del.PassQuestion(context.Background(), PassRequest{SessionID: idWorker, QuestionID: "A", Note: "staging"})
	if !strings.Contains(out.Refusal, "the open question is now B") {
		t.Fatalf("refusal %q", out.Refusal)
	}
	if pp := h.pending(t); *pp.Route != koewire.QuestionRouteKoe || pp.KoeNote != nil || len(*calls) != 0 {
		t.Fatalf("B changed: %+v, calls %v", pp, *calls)
	}
	if s := h.lastStep(t); s.Outcome != OutcomeRefused || s.QuestionID != "A" || s.Action != ActionPassQuestion || s.Message != "staging" {
		t.Fatalf("log %+v", s)
	}
}

// Another session's id, one that never existed and none at all are refused
// by both tools as case 13 is; the missing one says where Koe reads it. A
// permission is never Koe's to answer or pass.
func TestQuestionToolsRefuseOtherIDs(t *testing.T) {
	h := newDelegationHarness(t)
	h.passing()
	h.askWith("B", koewire.QuestionRouteKoe, 1)
	h.sessions.update(idOther, func(s *koewire.Session) {
		openDialog(s)
		s.PendingPermission.RequestID = "OTHER"
	})
	for _, qid := range []string{"OTHER", "never-there"} {
		a := h.del.AnswerQuestion(context.Background(), AnswerRequest{SessionID: idWorker, QuestionID: qid, Answers: twoAnswers, ByUser: true})
		p := h.del.PassQuestion(context.Background(), PassRequest{SessionID: idWorker, QuestionID: qid, Note: "n"})
		for _, r := range []string{a.Refusal, p.Refusal} {
			if !strings.Contains(r, "the open question is now B") {
				t.Errorf("%s: %q", qid, r)
			}
		}
	}
	a := h.del.AnswerQuestion(context.Background(), AnswerRequest{SessionID: idWorker, Answers: twoAnswers, ByUser: true})
	p := h.del.PassQuestion(context.Background(), PassRequest{SessionID: idWorker, Note: "n"})
	for _, r := range []string{a.Refusal, p.Refusal} {
		if r != QuestionIDRequiredRefusal || !strings.Contains(r, "question event") || !strings.Contains(r, "get_sessions_overview") {
			t.Errorf("missing id: %q", r)
		}
	}
	h.del.Close()
	if got := h.chosen(); len(got) != 0 {
		t.Fatalf("chosen: %v", got)
	}
	if pp := h.pending(t); *pp.Route != koewire.QuestionRouteKoe || pp.KoeNote != nil {
		t.Fatalf("B changed: %+v", pp)
	}

	// A permission head, named by an id.
	h.sessions.update(idWorker, func(s *koewire.Session) {
		s.PendingPermission = &koewire.PendingPermission{Tool: "Bash", Route: new(koewire.QuestionRouteUser), RequestID: "P"}
	})
	a = h.del.AnswerQuestion(context.Background(), AnswerRequest{SessionID: idWorker, QuestionID: "P", Answers: twoAnswers, ByUser: true})
	p = h.del.PassQuestion(context.Background(), PassRequest{SessionID: idWorker, QuestionID: "P", Note: "n"})
	for _, r := range []string{a.Refusal, p.Refusal} {
		if !strings.Contains(r, "a permission is the user's") {
			t.Errorf("permission: %q", r)
		}
	}
	// Nothing open at all.
	h.sessions.update(idWorker, func(s *koewire.Session) { s.PendingPermission = nil })
	if p := h.del.PassQuestion(context.Background(), PassRequest{SessionID: idWorker, QuestionID: "B", Note: "n"}); !strings.Contains(p.Refusal, "no question dialog open") {
		t.Errorf("nothing open: %q", p.Refusal)
	}
}

// The id belongs to the whole dialog: with the first of three questions
// already answered by the user, Koe's answer with that id chooses the two
// left.
func TestAnswerQuestionPartlyAnsweredDialog(t *testing.T) {
	h := newDelegationHarness(t)
	h.sessions.update(idWorker, func(s *koewire.Session) {
		openDialog(s)
		q := s.PendingPermission.Question
		q.Questions = append(q.Questions, koewire.QuestionItem{Question: "¿Puerto?", Options: []koewire.QuestionOption{{Label: "5432"}, {Label: "6543"}}})
		q.Answers = []int64{1}
	})
	out := h.del.AnswerQuestion(context.Background(), AnswerRequest{SessionID: idWorker, QuestionID: dialogQID,
		Answers: []string{"si", "6543"}, Reason: "routine"})
	h.del.Close()
	if out.Refusal != "" {
		t.Fatalf("refused: %q", out.Refusal)
	}
	if got := h.chosen(); len(got) != 2 || got[0] != [2]int{1, 0} || got[1] != [2]int{2, 1} {
		t.Fatalf("chosen %v", got)
	}
}

// While Koe's answers are being chosen another question opens (its id
// changes): the goroutine types nothing more into it and forgets the
// answers; the new question's route is not touched.
func TestAnswerStopsWhenTheQuestionChanges(t *testing.T) {
	h := newDelegationHarness(t)
	calls := h.passing()
	h.askWith(dialogQID, koewire.QuestionRouteKoe, 1)
	h.del.deps.AnswerQuestion = func(_ context.Context, id, _ string, index, option int) error {
		h.mu.Lock()
		h.answered = append(h.answered, [2]int{index, option})
		h.mu.Unlock()
		// The first choice closes the dialog and another one opens.
		h.sessions.update(idWorker, func(s *koewire.Session) { s.PendingPermission.RequestID = "NEXT" })
		return nil
	}
	out := h.del.AnswerQuestion(context.Background(), AnswerRequest{SessionID: idWorker, QuestionID: dialogQID, Answers: twoAnswers, Reason: "routine"})
	h.del.Close()
	if out.Refusal != "" {
		t.Fatalf("refused: %q", out.Refusal)
	}
	if got := h.chosen(); len(got) != 1 {
		t.Fatalf("typed into the next question: %v", got)
	}
	if h.del.Typing(idWorker, dialogQID) || h.del.Typing(idWorker, "NEXT") {
		t.Fatal("the answers are still kept")
	}
	if len(*calls) != 0 || *h.pending(t).Route != koewire.QuestionRouteKoe {
		t.Fatalf("the next question was handed on: %v", *calls)
	}
}

// A choice that fails while the question is still open hands it to the
// user (answer failed), forgets the answers and logs the failure.
func TestAnswerFailedHandsTheQuestionToTheUser(t *testing.T) {
	h := newDelegationHarness(t)
	calls := h.passing()
	h.askWith(dialogQID, koewire.QuestionRouteKoe, 1)
	h.del.deps.AnswerQuestion = func(context.Context, string, string, int, int) error { return errors.New("no such option") }
	out := h.del.AnswerQuestion(context.Background(), AnswerRequest{SessionID: idWorker, QuestionID: dialogQID, Answers: twoAnswers, Reason: "routine"})
	h.del.Close()
	if out.Refusal != "" {
		t.Fatalf("refused: %q", out.Refusal)
	}
	if want := idWorker + " " + dialogQID + " " + session.RouteAnswerFailed; len(*calls) != 1 || (*calls)[0] != want {
		t.Fatalf("calls %v, want %s", *calls, want)
	}
	if *h.pending(t).Route != koewire.QuestionRouteUser {
		t.Fatal("still Koe's")
	}
	if h.del.Typing(idWorker, dialogQID) {
		t.Fatal("the answers are still kept")
	}
	steps := h.steps(t)
	if len(steps) != 2 || steps[0].Outcome != OutcomeSent || steps[1].ID != out.LogID || steps[1].Outcome != OutcomeExpired ||
		!strings.Contains(steps[1].Refusal, "no such option") || steps[1].QuestionID != dialogQID {
		t.Fatalf("log %+v", steps)
	}
}

// Koe answers a session's question in a turn the user did not open (a
// digest, a notice, a session's message): there is no Assistant refusal
// any more.
func TestAnswerOutsideTheUsersTurn(t *testing.T) {
	h := newDelegationHarness(t)
	h.askWith(dialogQID, koewire.QuestionRouteKoe, 1)
	req := AnswerRequest{SessionID: idWorker, QuestionID: dialogQID, Answers: twoAnswers, Reason: "the staging fixture is the safe one"}
	if out := h.del.AnswerQuestion(context.Background(), req); out.Refusal != "" {
		t.Fatalf("outside the user's turn: %q", out.Refusal)
	}
	h.del.Close()
	if got := h.chosen(); len(got) != 2 {
		t.Fatalf("chosen %v", got)
	}
	if s := h.lastStep(t); s.ByUser || s.QuestionID != dialogQID || s.Action != ActionAnswerQuestion {
		t.Fatalf("log %+v", s)
	}
}

// pass_question on a question routed to Koe makes it the user's with the
// note; on the user's question (Assistant) it sets, then replaces, the
// note and keeps routed_at. It is refused while Koe is paused, without a
// note, with one over 500 characters, and on Koe's own session.
func TestPassQuestion(t *testing.T) {
	h := newDelegationHarness(t)
	calls := h.passing()
	h.askWith("Q1", koewire.QuestionRouteKoe, 1)
	note := "I'd pick the staging fixture: production data is not anonymised"
	out := h.del.PassQuestion(context.Background(), PassRequest{SessionID: idWorker, QuestionID: "Q1", Note: note})
	if out.Refusal != "" || !out.Route.Moved || out.Route.Route != koewire.QuestionRouteUser {
		t.Fatalf("pass: %+v", out)
	}
	if pp := h.pending(t); *pp.Route != koewire.QuestionRouteUser || *pp.RoutedAt != h.now.UnixMilli() || strVal(pp.KoeNote) != note {
		t.Fatalf("pending %+v", pp)
	}
	if want := idWorker + " Q1 " + session.RoutePassed; len(*calls) != 1 || (*calls)[0] != want {
		t.Fatalf("calls %v", *calls)
	}
	if s := h.lastStep(t); s.Outcome != OutcomeDone || s.Action != ActionPassQuestion || s.QuestionID != "Q1" || s.Message != note ||
		s.SessionID != idWorker {
		t.Fatalf("log %+v", s)
	}

	// The user already has it.
	h.askWith("Q2", koewire.QuestionRouteUser, 7)
	for _, n := range []string{"first proposal", "second proposal"} {
		out := h.del.PassQuestion(context.Background(), PassRequest{SessionID: idWorker, QuestionID: "Q2", Note: n})
		if out.Refusal != "" || out.Route.Moved {
			t.Fatalf("%s: %+v", n, out)
		}
		if pp := h.pending(t); *pp.Route != koewire.QuestionRouteUser || *pp.RoutedAt != 7 || strVal(pp.KoeNote) != n {
			t.Fatalf("%s: pending %+v", n, pp)
		}
	}
	if s := h.lastStep(t); s.Outcome != OutcomeDone {
		t.Fatalf("log %+v", s)
	}

	before := len(*calls)
	for name, req := range map[string]PassRequest{
		"missing `note`":            {SessionID: idWorker, QuestionID: "Q2", Note: "  "},
		"longer than 500":           {SessionID: idWorker, QuestionID: "Q2", Note: strings.Repeat("ñ", 501)},
		"that is your own session":  {SessionID: idKoe, QuestionID: "Q2", Note: "n"},
		"session not found":         {SessionID: "0b000000-0000-4000-8000-00000000ffff", QuestionID: "Q2", Note: "n"},
		"'nowhere' names no single": {Unresolved: "'nowhere' names no single session", QuestionID: "Q2", Note: "n"},
	} {
		if out := h.del.PassQuestion(context.Background(), req); !strings.Contains(out.Refusal, name) {
			t.Errorf("%s: %q", name, out.Refusal)
		}
	}
	if _, err := h.store.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if out := h.del.PassQuestion(context.Background(), PassRequest{SessionID: idWorker, QuestionID: "Q2", Note: "n"}); out.Refusal != KoePausedRefusal {
		t.Errorf("paused: %q", out.Refusal)
	}
	if out := h.del.AnswerQuestion(context.Background(), AnswerRequest{SessionID: idWorker, QuestionID: "Q2", Answers: twoAnswers, ByUser: true}); out.Refusal != KoePausedRefusal {
		t.Errorf("paused answer: %q", out.Refusal)
	}
	if len(*calls) != before || strVal(h.pending(t).KoeNote) != "second proposal" {
		t.Fatalf("a refused pass changed the question: %v %+v", *calls, h.pending(t))
	}
}

func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
