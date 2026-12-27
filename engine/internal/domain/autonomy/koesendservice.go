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

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The answers Koe chooses in a session's question dialog (answer_question,
// koesend.go): chosen through the same path as a tap on the card, paced,
// and checked against the dialog's tool result, which the log records.
// What Koe sends as a message goes by the message service (send_message).

const (
	// QuestionAnswerPacing: between the options chosen in one dialog, so it
	// moves to the next question before the next key.
	QuestionAnswerPacing = 400 * time.Millisecond
	// answerTimeout bounds one choice.
	answerTimeout = 30 * time.Second
)

// SessionReader reads the engine's sessions (session.Manager).
type SessionReader interface {
	Session(id string) (koewire.Session, bool)
}

// KoeSendDeps are what Koe's sends need from the engine.
type KoeSendDeps struct {
	// Store holds «Pause Koe».
	Store *Store
	Log   *AutonomyLog
	// Sessions are the engine's sessions.
	Sessions SessionReader
	// AnswerQuestion picks option for question index of the session's open
	// AskUserQuestion questionID, as a tap on the card does (session.Manager).
	AnswerQuestion func(ctx context.Context, sessionID, questionID string, index, option int) error
	// CanTakeInput is what holds the engine from sending a session input
	// on its own now (session.Manager.CanTakeInput): an answer is not
	// typed into a dialog while a person uses the input box
	// (session.HoldsUserTyping). Nil: nothing holds it.
	CanTakeInput func(sessionID string) session.InputHolds
	Now          func() time.Time
	Logger       *slog.Logger
	// Pacing replaces the default (tests).
	Pacing time.Duration
	// HandQuestion hands a session's open question to the user, or sets
	// Koe's note on it (session.Manager.HandQuestion): pass_question, and
	// an answer that could not be chosen. Nil: neither is available.
	HandQuestion func(sessionID, questionID, reason string, note *string) (session.QuestionRoute, error)
	// PutFootprint is Koe's step putting its footprint on a session
	// (session.Manager.PutKoeFootprint): what Koe sends, answers, opens,
	// creates or supervises puts it (koefootprint.go), unless the user took
	// the session and userTurn is false, checked in the same write. Nil:
	// none is put.
	PutFootprint func(sessionID string, cause session.FootprintCause, userTurn bool) (bool, error)
	// Release takes Koe's footprint off a session
	// (session.Manager.ReleaseFromKoe): release_session. The end of its turn
	// Koe had is settled; a question or a block goes to the user. Nil:
	// release_session is not available.
	Release func(sessionID string) (bool, error)
	// Acted tells the delivery to Koe that Koe acted on a session in its
	// current turn (Service.KoeActed): what it sent, answered, passed,
	// released or stopped. The end of that turn then settles the session's
	// event Koe took. Nil: nobody is told.
	Acted func(sessionID, how string)
}

// typedAnswers are the options the engine chose in a session's question
// dialog, until its tool result says what was answered.
type typedAnswers struct {
	logID string
	// questionID is the question the answers are for (answer_question's
	// question_id); "" when it was not named.
	questionID string
	// choices: question → the label chosen.
	choices map[string]string
	// labels in the order of the questions.
	labels  []string
	expires time.Time
}

// KoeSendService carries Koe's sends: its step before the message
// service (BeginKoeSend) and the answers to question dialogs. It is safe
// for concurrent use.
type KoeSendService struct {
	deps KoeSendDeps

	mu    sync.Mutex
	typed map[string]typedAnswers // by session, lower case
	// promptUses are the device prompts that backed an order, per target, with
	// the prompt's time.
	promptUses map[string]time.Time

	wg sync.WaitGroup
}

// NewKoeSendService makes the service.
func NewKoeSendService(deps KoeSendDeps) *KoeSendService {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.DiscardHandler)
	}
	if deps.Pacing <= 0 {
		deps.Pacing = QuestionAnswerPacing
	}
	return &KoeSendService{deps: deps, typed: map[string]typedAnswers{}, promptUses: map[string]time.Time{}}
}

// Close waits for any dialog being answered.
func (s *KoeSendService) Close() { s.wg.Wait() }

// chooseAnswers prepares the choice of the options in the session's open
// dialog, one per question left, through the same path as a tap on the card
// and at the same pace. It returns the labels and the start of the choosing,
// or a nil start when the dialog is gone or is no longer the question Koe
// named. Nothing is kept or typed until start runs, so the caller logs Koe's
// send first and no result of the choosing (an expired answer, the dialog's
// verified result) can precede it in the log. start keeps the labels first,
// so the dialog's result can be matched, then types. Before each choice the
// open question must still be ta.questionID: when it is not, it stops without
// typing. A choice that fails while the question is still open hands it to
// the user (session.RouteAnswerFailed) and forgets the answers.
func (s *KoeSendService) chooseAnswers(sessionID string, q koewire.Question, indices []int, ta typedAnswers, at time.Time) (labels []string, start func()) {
	if s.deps.AnswerQuestion == nil {
		return nil, nil
	}
	done := min(len(q.Answers), len(q.Questions))
	remaining := q.Questions[done:]
	ta.choices, ta.labels, ta.expires = map[string]string{}, nil, at.Add(answersLifetime)
	for i, item := range remaining {
		label := item.Options[indices[i]].Label
		ta.choices[item.Question] = label
		ta.labels = append(ta.labels, label)
	}
	key := strings.ToLower(sessionID)
	first := done
	if _, ok := s.openQuestion(sessionID, ta.questionID); !ok {
		return nil, nil
	}
	return slices.Clone(ta.labels), func() { s.startChoosing(key, sessionID, first, indices, ta) }
}

// startChoosing keeps ta and types its choices from the question's index
// first, in the background.
func (s *KoeSendService) startChoosing(key, sessionID string, first int, indices []int, ta typedAnswers) {
	logID := ta.logID
	s.mu.Lock()
	s.typed[key] = ta
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for i, option := range indices {
			if i > 0 {
				time.Sleep(s.deps.Pacing)
			}
			snap, ok := s.openQuestion(sessionID, ta.questionID)
			if !ok {
				// Closed, or another question is open now: nothing more is
				// typed into it.
				s.forgetTyped(key, logID)
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), answerTimeout)
			err := s.deps.AnswerQuestion(ctx, sessionID, ta.questionID, first+i, option)
			cancel()
			if err != nil {
				s.answerFailed(snap, ta, err)
				return
			}
		}
	}()
}

// openQuestion is the session when its open request is a question and,
// when qid is not "", the question qid.
func (s *KoeSendService) openQuestion(sessionID, qid string) (koewire.Session, bool) {
	snap, ok := s.deps.Sessions.Session(sessionID)
	if !ok || snap.PendingPermission == nil || snap.PendingPermission.Question == nil {
		return snap, false
	}
	if qid != "" && snap.PendingPermission.RequestID != qid {
		return snap, false
	}
	return snap, true
}

// answerFailed is a choice of Koe's answers that returned err: the answers
// are forgotten, the failure goes to the autonomy log and, when the
// question is still open, it goes to the user.
func (s *KoeSendService) answerFailed(snap koewire.Session, ta typedAnswers, err error) {
	s.deps.Logger.Warn("answer not chosen", "session", snap.ID, "question_id", ta.questionID, "err", err)
	s.forgetTyped(strings.ToLower(snap.ID), ta.logID)
	s.append(s.deps.Now(), LogDelegationStep{ID: ta.logID, SessionID: snap.ID, SessionName: snap.Name, Action: ActionAnswerQuestion,
		QuestionID: ta.questionID, Outcome: OutcomeExpired, Refusal: "the options could not be chosen: " + err.Error()})
	if s.deps.HandQuestion == nil || ta.questionID == "" {
		return
	}
	if _, open := s.openQuestion(snap.ID, ta.questionID); !open {
		return
	}
	if _, err := s.deps.HandQuestion(snap.ID, ta.questionID, session.RouteAnswerFailed, nil); err != nil {
		s.deps.Logger.Info("question not handed to the user", "session", snap.ID, "question_id", ta.questionID, "err", err)
	}
}

// Typing reports whether the engine is still choosing Koe's answers to
// the session's question questionID: they are kept until the dialog's
// result, within their lifetime. Kept answers for no named question count
// for any. The end of Koe's turn leaves such a question with Koe.
func (s *KoeSendService) Typing(sessionID, questionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ta, ok := s.typed[strings.ToLower(sessionID)]
	return ok && ta.expires.After(s.deps.Now()) && (ta.questionID == "" || ta.questionID == questionID)
}

func (s *KoeSendService) forgetTyped(key, logID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ta, ok := s.typed[key]; ok && ta.logID == logID {
		delete(s.typed, key)
	}
}

// QuestionAnswered is the session's AskUserQuestion that finished with
// these answers (question → label), as a provenance.QuestionHook: the log
// records Koe's answers verified when they are the ones the engine chose,
// expired when the user answered otherwise. It adds no context: Koe's
// answers are the user's word.
func (s *KoeSendService) QuestionAnswered(sessionID string, answers map[string]string) string {
	at := s.deps.Now()
	key := strings.ToLower(sessionID)
	s.mu.Lock()
	ta, ok := s.typed[key]
	delete(s.typed, key)
	s.mu.Unlock()
	if !ok || !ta.expires.After(at) {
		return ""
	}
	matches := true
	for q, label := range ta.choices {
		if answers[q] != label {
			matches = false
			break
		}
	}
	step := LogDelegationStep{ID: ta.logID, SessionID: sessionID, SessionName: s.name(sessionID), Outcome: OutcomeVerified}
	if !matches {
		step.Outcome = OutcomeExpired
		step.Refusal = "the dialog was answered with other choices"
	}
	s.append(at, step)
	return ""
}

func (s *KoeSendService) name(sessionID string) string {
	if snap, ok := s.deps.Sessions.Session(sessionID); ok {
		return snap.Name
	}
	return ""
}

func (s *KoeSendService) append(at time.Time, step LogDelegationStep) {
	if s.deps.Log == nil {
		return
	}
	if err := s.deps.Log.Append(LogEntry{At: at, Kind: LogDelegation, Delegation: &step}); err != nil {
		s.deps.Logger.Warn("autonomy log not written", "err", err)
	}
}

// KoeActed tells the delivery to Koe that Koe acted on session id (how:
// the tool), for the end of its turn (KoeSendDeps.Acted).
func (s *KoeSendService) KoeActed(id, how string) {
	if s.deps.Acted != nil && id != "" {
		s.deps.Acted(id, how)
	}
}
