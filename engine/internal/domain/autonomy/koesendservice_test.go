// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's answers to a question dialog in the engine: the service on the wake
// harness, with a real provenance host as the session manager has it, so the
// dialog's tool result reaches the same question hook, driven with the
// injected clock. Koe's messages go by the message service (its queue and
// checks are tested there).

type delegationHarness struct {
	*harness
	del  *KoeSendService
	log  *AutonomyLog
	host *provenance.Host

	mu       sync.Mutex
	answered [][2]int
}

func newDelegationHarness(t *testing.T) *delegationHarness {
	t.Helper()
	h := &delegationHarness{harness: newHarness(t)}
	h.log = OpenLog(LogConfig{Dir: filepath.Join(t.TempDir(), DirName), Now: h.clock})
	h.del = NewKoeSendService(KoeSendDeps{
		Store: h.store, Log: h.log, Sessions: h.sessions, Now: h.clock, Pacing: time.Millisecond,
		AnswerQuestion: func(_ context.Context, id, _ string, index, option int) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.answered = append(h.answered, [2]int{index, option})
			return nil
		},
		CanTakeInput: func(string) session.InputHolds {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.typing {
				return session.HoldTyping
			}
			// A question is open: the gate holds for it, which does not
			// keep Koe from answering it.
			return session.HoldAwaiting
		},
	})
	h.host = &provenance.Host{Registry: provenance.New(0)}
	h.host.SetQuestionHook(h.del.QuestionAnswered)
	return h
}

// steps are the delegation steps of the log, as "outcome" or
// "outcome:refusal".
func (h *delegationHarness) steps(t *testing.T) []LogDelegationStep {
	t.Helper()
	entries, err := h.log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var out []LogDelegationStep
	for _, e := range entries {
		if e.Kind == LogDelegation && e.Delegation != nil {
			out = append(out, *e.Delegation)
		}
	}
	return out
}

// Koe answers a dialog with answer_question: refused without a reason
// outside a turn the user opened; chosen through the card's path; the tool
// result adds nothing for the session (the user's word) and the log
// records it verified, or expired when the user answered otherwise.
func TestKoeAnswersQuestion(t *testing.T) {
	h := newDelegationHarness(t)
	h.sessions.update(idWorker, openDialog)
	req := AnswerRequest{SessionID: idWorker, QuestionID: dialogQID, Answers: []string{"postgresql", "todavia no"}}
	if out := h.del.AnswerQuestion(context.Background(), req); !strings.Contains(out.Refusal, "reason") {
		t.Fatalf("no reason outside the user's turn: %+v", out)
	}
	req.ByUser = true
	out := h.del.AnswerQuestion(context.Background(), req)
	if out.Refusal != "" {
		t.Fatalf("answers: %+v", out)
	}
	h.del.Close() // waits for the options to be chosen
	h.mu.Lock()
	answered := h.answered
	h.mu.Unlock()
	if len(answered) != 2 || answered[0] != [2]int{0, 0} || answered[1] != [2]int{1, 1} {
		t.Fatalf("answered %v", answered)
	}
	if got := h.host.QuestionAnswered(idWorker, map[string]string{"¿Qué base de datos?": "PostgreSQL (Recomendado)", "¿Migrar ya?": "Todavía no"}); got != "" {
		t.Fatalf("a note for Koe's answers: %q", got)
	}

	second := h.del.AnswerQuestion(context.Background(), req)
	h.del.Close()
	h.host.QuestionAnswered(idWorker, map[string]string{"¿Qué base de datos?": "SQLite", "¿Migrar ya?": "Todavía no"})
	byID := map[string][]string{}
	for _, s := range h.steps(t) {
		byID[s.ID] = append(byID[s.ID], string(s.Outcome)+":"+s.Refusal)
	}
	if got := strings.Join(byID[out.LogID], " "); got != "sent: verified:" {
		t.Errorf("first: %s", got)
	}
	if got := strings.Join(byID[second.LogID], " "); got != "sent: expired:the dialog was answered with other choices" {
		t.Errorf("second: %s", got)
	}
}

// dialogQID is the question_id of openDialog's question.
const dialogQID = "q-dialog"

func openDialog(s *koewire.Session) {
	s.Activity = koewire.SessionActivityWaitingDialog
	s.PendingPermission = &koewire.PendingPermission{Tool: "AskUserQuestion", RequestID: dialogQID,
		Route: new(koewire.QuestionRouteKoe), Question: &koewire.Question{
			Questions: []koewire.QuestionItem{
				{Question: "¿Qué base de datos?", Options: []koewire.QuestionOption{{Label: "PostgreSQL (Recomendado)"}, {Label: "SQLite"}}},
				{Question: "¿Migrar ya?", Options: []koewire.QuestionOption{{Label: "Sí"}, {Label: "Todavía no"}}},
			},
			Answers: []int64{},
		}}
}

// Koe's step lets a message to a session with a question open go on (the
// message service queues it, as any session's); the pause and the reason
// rule still refuse it.
func TestKoeSendCheckQueuesForAnOpenQuestion(t *testing.T) {
	h := newDelegationHarness(t)
	h.sessions.update(idWorker, openDialog)
	target, _ := h.sessions.Session(idWorker)
	if why := h.del.BeginKoeSend(KoeSendRequest{Text: "PostgreSQL", Reason: "it asked"}).Check(target); why != "" {
		t.Fatalf("a question open refused Koe's message: %q", why)
	}
	if why := h.del.BeginKoeSend(KoeSendRequest{Text: "PostgreSQL", ByUser: true}).Check(target); why != "" {
		t.Fatalf("the user's turn refused: %q", why)
	}
	if why := h.del.BeginKoeSend(KoeSendRequest{Text: "PostgreSQL"}).Check(target); !strings.Contains(why, "missing `reason`") {
		t.Fatalf("no reason: %q", why)
	}
	if _, err := h.store.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if why := h.del.BeginKoeSend(KoeSendRequest{Text: "PostgreSQL", ByUser: true}).Check(target); why != KoePausedRefusal {
		t.Fatalf("paused: %q", why)
	}
}
