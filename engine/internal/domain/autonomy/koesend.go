// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// What Koe sends to the sessions of its engine: a message
// goes by the engine's one send (send_message, the messages service) and
// reaches its target as a normal prompt, the user's word, with Koe's
// provenance and no note. Koe's step comes first: the checks of its own
// and one entry in the autonomy log per send. Koe answers a session's
// open question dialog with answer_question, which chooses the options as
// a tap on the card does.

// KoeSendRequest is one send of Koe: a message (send_message) or the
// answers to a question dialog (answer_question).
type KoeSendRequest struct {
	// Text is the message; for answers, the choices as Koe gave them.
	Text   string
	Reason string
	// ByUser: the user opened Koe's current turn.
	ByUser bool
	// FootprintTurn: the user opened Koe's current turn for the footprint
	// (session.TurnOpening.ByUserForFootprint: a device's or a local
	// prompt, nothing else within it). Only such a turn writes to a session
	// the user took from Koe (FootprintRefusal).
	FootprintTurn bool
	// LocalTurn: a local client the engine does not take as the user's
	// word opened Koe's turn (provenance.KindLocal: `koecode client`, or
	// the desktop app where the engine cannot tell it from a session's
	// process). The reason is still mandatory; the refusal says why.
	LocalTurn bool
}

// KoeSend is one send of Koe under way: its id in the log (the
// provenance's), the check the message service runs on the target
// (Check) and its log entry (Done).
type KoeSend struct {
	s      *KoeSendService
	at     time.Time
	req    KoeSendRequest
	paused bool
	LogID  string
	// action and questionID: an answer_question or a pass_question, and the
	// question it named, for its log step.
	action     PlanAction
	questionID string
}

// BeginKoeSend starts a send of Koe: the pause and the clock are read now.
func (s *KoeSendService) BeginKoeSend(req KoeSendRequest) *KoeSend {
	at := s.deps.Now()
	req.Reason = strings.TrimSpace(req.Reason)
	req.Text = strings.TrimSpace(req.Text)
	k := &KoeSend{s: s, at: at, req: req, paused: s.KoePaused(), LogID: ids.UUID()}
	return k
}

// KoePaused tells whether Koe is paused: no session's message reaches it
// and nothing it sends goes out until the user resumes it.
func (s *KoeSendService) KoePaused() bool {
	return s.deps.Store != nil && s.deps.Store.Paused()
}

// KoePausedRefusal is why Koe's send is refused while it is paused.
const KoePausedRefusal = "you are paused: nothing you send goes out until the user resumes you"

// Refusal is why this send is refused before it names a target: Koe
// paused, or the reason rule. "" lets it go on.
func (k *KoeSend) Refusal() string {
	if k.paused {
		return KoePausedRefusal
	}
	return koeReasonRefusal(k.req)
}

// Origin is the provenance the target records for this send.
func (k *KoeSend) Origin() provenance.Origin {
	return provenance.Koe(k.LogID)
}

// Text is what the send delivers: Koe's message.
func (k *KoeSend) Text() string { return k.req.Text }

// koeReasonRefusal is the reason rule of what Koe sends: mandatory
// outside a turn the user opened, and bounded.
func koeReasonRefusal(req KoeSendRequest) string {
	switch {
	case req.Reason == "" && req.LocalTurn:
		return "missing `reason`: this turn was typed on a client the engine does not take as the user's word " +
			"(`koecode client`, or the desktop app where the engine cannot verify it: on macOS, or on Linux without delegated cgroups), " +
			"so say why you send this (it goes to the user's log)"
	case req.Reason == "" && !req.ByUser:
		return "missing `reason`: outside a turn the user opened, say why you send this on your own (it goes to the user's log)"
	case utf8.RuneCountInString(req.Reason) > MaxKoeSendReason:
		return fmt.Sprintf("the reason is longer than %d characters", MaxKoeSendReason)
	}
	return ""
}

// Check is Koe's step on the target a message names, run by the message
// service after its own checks (it already refuses Koe itself and a
// session of no engine): the pause and the reason rule. A target that
// waits for the user (a question dialog open, say) is not refused: Koe's
// message is queued and goes when the wait ends, as any session's. ""
// lets it go.
func (k *KoeSend) Check(target koewire.Session) string {
	if r := k.Refusal(); r != "" {
		return r
	}
	return FootprintRefusal(target, k.req.FootprintTurn)
}

// Done logs the send: its target (zero when the recipient named none),
// what became of it and, for a refusal, why. A send that went (delivered,
// in the turn or queued) puts Koe's footprint on its target, by the rule
// of Check read again in the same write (the user may have taken the
// target meanwhile); a refusal never does.
func (k *KoeSend) Done(target koewire.Session, outcome LogOutcome, refusal string) {
	switch outcome {
	case OutcomeSent, OutcomeQueued:
		k.s.putFootprint(target.ID, session.FootprintKoeWrote, k.req.FootprintTurn)
		k.s.KoeActed(target.ID, k.how())
	case OutcomeDone:
		k.s.KoeActed(target.ID, k.how())
	}
	k.s.append(k.at, k.step(target, outcome, refusal))
}

// how is what Koe did, for the delivery to Koe (KoeActed).
func (k *KoeSend) how() string {
	if k.action != "" {
		return string(k.action)
	}
	return "send_message"
}

// Unacknowledged logs a send typed into target whose agent gave no sign
// of taking it (messages.Result.Unacknowledged): it may still take it,
// late, so it is no refusal.
func (k *KoeSend) Unacknowledged(target koewire.Session) {
	k.Done(target, OutcomeSent, "")
}

// koeSendText is the text of a send of Koe as the log keeps it, clipped.
func koeSendText(text string) string { return ids.Clip(text, MaxKoeSendMessage) }

// AnswerRequest is one answer_question: the choices for the open question
// dialog of a session.
type AnswerRequest struct {
	SessionID string
	// QuestionID is the open question's id (pending_permission.request_id),
	// required: an answer is for that question only.
	QuestionID string
	// Unresolved is why the session Koe named resolved to none (the
	// caller's words); the call is refused and logged with it.
	Unresolved string
	// Answers, one per question left: the option's label, its number or a
	// spoken form (MatchQuestionAnswers).
	Answers []string
	Reason  string
	ByUser  bool
	// FootprintTurn and LocalTurn: as in KoeSendRequest.
	FootprintTurn bool
	LocalTurn     bool
}

// AnswerOutcome is what became of an answer_question: the session's name
// and the labels chosen, or why it was refused. LogID is its log entry.
type AnswerOutcome struct {
	LogID   string
	Session string
	Chosen  []string
	Refusal string
}

// The refusals of Koe's question tools that name the question.
const (
	// QuestionIDRequiredRefusal: the call named no question_id.
	QuestionIDRequiredRefusal = "missing `question_id`: it is required, so an answer meant for one question never answers another. " +
		"Read it in the question event or in get_sessions_overview"
)

// questionRefusal is why the question qid Koe named is not snap's open
// question: none open, a permission, no id, or another id. "" when it is.
func questionRefusal(snap koewire.Session, qid string) string {
	pp := snap.PendingPermission
	switch {
	case pp == nil:
		return fmt.Sprintf("session '%s' has no question dialog open: write to it with send_message", snap.Name)
	case pp.Question == nil:
		return fmt.Sprintf("session '%s' waits on a permission, not a question: a permission is the user's", snap.Name)
	case qid == "":
		return QuestionIDRequiredRefusal
	case pp.RequestID != qid:
		return fmt.Sprintf("question %s is not the open question of session '%s': the open question is now %s. "+
			"Read it (get_sessions_overview) before you decide again", qid, snap.Name, pp.RequestID)
	}
	return ""
}

// AnswerQuestion chooses Koe's answers in a session's open question
// dialog, through the same path as a tap on the card, only when the
// question is the one Koe named (question_id), the user is not at the
// session's input box (session.HoldsUserTyping) and the dialog is still
// open right before each choice. A session the user took is answered only
// in a turn the user opened (FootprintRefusal); outside one the reason
// rule holds. Every call is logged as a send of Koe.
func (s *KoeSendService) AnswerQuestion(_ context.Context, req AnswerRequest) AnswerOutcome {
	quoted := make([]string, len(req.Answers))
	for i, a := range req.Answers {
		quoted[i] = "«" + a + "»"
	}
	req.QuestionID = strings.TrimSpace(req.QuestionID)
	k := s.BeginKoeSend(KoeSendRequest{Text: strings.Join(quoted, ", "), Reason: req.Reason, ByUser: req.ByUser,
		FootprintTurn: req.FootprintTurn, LocalTurn: req.LocalTurn})
	k.action, k.questionID = ActionAnswerQuestion, req.QuestionID
	out := AnswerOutcome{LogID: k.LogID}
	snap, found := s.deps.Sessions.Session(req.SessionID)
	refuse := func(why string) AnswerOutcome {
		k.Done(snap, OutcomeRefused, why)
		out.Refusal = why
		return out
	}
	if req.Unresolved != "" {
		snap = koewire.Session{}
		return refuse(req.Unresolved)
	}
	if !found {
		snap = koewire.Session{ID: req.SessionID}
		return refuse("session not found")
	}
	out.Session = snap.Name
	if k.paused {
		return refuse(KoePausedRefusal)
	}
	if r := FootprintRefusal(snap, req.FootprintTurn); r != "" {
		return refuse(r)
	}
	if r := k.Refusal(); r != "" {
		return refuse(r)
	}
	switch {
	case session.IsKoe(snap):
		return refuse("that is your own session")
	case snap.Status == koewire.SessionStatusStopped:
		return refuse(fmt.Sprintf("session '%s' is stopped", snap.Name))
	}
	if r := questionRefusal(snap, req.QuestionID); r != "" {
		return refuse(r)
	}
	q := snap.PendingPermission.Question
	if s.deps.CanTakeInput != nil && s.deps.CanTakeInput(snap.ID).Has(session.HoldsUserTyping) {
		return refuse(fmt.Sprintf("the user is typing in session '%s' now: try again in a moment", snap.Name))
	}
	indices, refusal := MatchQuestionAnswers(req.Answers, *q)
	if refusal != "" {
		return refuse(refusal)
	}
	labels, start := s.chooseAnswers(snap.ID, *q, indices, typedAnswers{logID: k.LogID, questionID: req.QuestionID}, k.at)
	if start == nil {
		return refuse("the question dialog closed before KoeCode could answer it")
	}
	// Logged before the choosing starts, so its result follows it.
	k.Done(snap, OutcomeSent, "")
	start()
	out.Chosen = labels
	return out
}

// PassRequest is one pass_question: Koe's note on a session's open
// question, which goes to the user.
type PassRequest struct {
	SessionID  string
	QuestionID string
	Note       string
	// Unresolved: as AnswerRequest.Unresolved.
	Unresolved string
}

// PassOutcome is what became of a pass_question: the session's name and
// the question's route as it left it, or why it was refused. LogID is its
// log entry.
type PassOutcome struct {
	LogID   string
	Session string
	Route   session.QuestionRoute
	Refusal string
}

// MaxQuestionNote is the longest note Koe leaves on a question.
const MaxQuestionNote = 500

// PassQuestion hands a session's open question to the user with Koe's
// note (pass_question): a question routed to Koe becomes the user's, dated
// now; on one the user already has, the note is set or replaced and its
// routed_at stays, so nothing notifies again. It sends nothing to the
// session and posts no decision. Every call is logged.
func (s *KoeSendService) PassQuestion(_ context.Context, req PassRequest) PassOutcome {
	req.QuestionID = strings.TrimSpace(req.QuestionID)
	note := strings.TrimSpace(req.Note)
	k := s.BeginKoeSend(KoeSendRequest{Text: note})
	k.action, k.questionID = ActionPassQuestion, req.QuestionID
	out := PassOutcome{LogID: k.LogID}
	snap, found := s.deps.Sessions.Session(req.SessionID)
	refuse := func(why string) PassOutcome {
		k.Done(snap, OutcomeRefused, why)
		out.Refusal = why
		return out
	}
	if req.Unresolved != "" {
		snap = koewire.Session{}
		return refuse(req.Unresolved)
	}
	if !found {
		snap = koewire.Session{ID: req.SessionID}
		return refuse("session not found")
	}
	out.Session = snap.Name
	switch {
	case k.paused:
		return refuse(KoePausedRefusal)
	case session.IsKoe(snap):
		return refuse("that is your own session")
	case s.deps.HandQuestion == nil:
		return refuse("handing questions to the user is not available")
	}
	if r := questionRefusal(snap, req.QuestionID); r != "" {
		return refuse(r)
	}
	switch n := utf8.RuneCountInString(note); {
	case n == 0:
		return refuse("missing `note`: say what you recommend or propose, for the user's card")
	case n > MaxQuestionNote:
		return refuse(fmt.Sprintf("the note is longer than %d characters", MaxQuestionNote))
	}
	r, err := s.deps.HandQuestion(snap.ID, req.QuestionID, session.RoutePassed, &note)
	if err != nil {
		var stale *session.StaleQuestionError
		switch {
		case errors.As(err, &stale):
			return refuse(questionRefusal(koewire.Session{Name: snap.Name, PendingPermission: &koewire.PendingPermission{
				Question: &koewire.Question{}, RequestID: stale.Open}}, req.QuestionID))
		case errors.Is(err, session.ErrNotAQuestion):
			return refuse(fmt.Sprintf("session '%s' waits on a permission, not a question: a permission is the user's", snap.Name))
		case errors.Is(err, session.ErrQuestionIDRequired):
			return refuse(QuestionIDRequiredRefusal)
		}
		return refuse(fmt.Sprintf("session '%s' has no question open", snap.Name))
	}
	out.Route = r
	k.Done(snap, OutcomeDone, "")
	return out
}

// What Koe sends reaches its target as the user's word, with no header,
// note or rule: the only texts left here are the bounds of
// a send. What Koe never does alone is session.NeverDelegable.

// MaxKoeSendMessage is the longest text of a send of Koe the log keeps.
const MaxKoeSendMessage = 2000

// MaxKoeSendReason is the longest reason Koe gives for a send: it goes
// to the user's log (the engine's bound; the app has none).
const MaxKoeSendReason = 500

// answersLifetime is how long the options the engine chose in a session's
// question dialog wait for its tool result.
const answersLifetime = 10 * time.Minute
