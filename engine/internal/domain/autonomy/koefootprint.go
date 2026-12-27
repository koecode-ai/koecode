// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"errors"
	"fmt"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's step and its footprint (session/footprint.go): whatever Koe does
// to a session that puts its footprint (a message, an answer, creating,
// opening or supervising it) goes by the same rule. A session the user
// took from Koe (taken_by_user) takes it only in a turn of Koe the user
// opened (KoeSendRequest.FootprintTurn); anything else is refused, with
// the reason in the answer and in Koe's log, and leaves the footprint as
// it was. What went puts the footprint (putFootprint).

// The actions of Koe's footprint tools (LogDelegationStep.Action).
const (
	ActionSuperviseSession PlanAction = "supervise_session"
	ActionReleaseSession   PlanAction = "release_session"
	ActionOpenSession      PlanAction = "open_session"
	ActionCreateSession    PlanAction = "create_session"
)

// FootprintTakenRefusal is why Koe may not put its footprint on a session
// the user took from it, outside a turn the user opened.
func FootprintTakenRefusal(name string) string {
	return fmt.Sprintf("the user took session '%s' over from you: you write to it, answer it or look after it again only in a turn "+
		"the user opened by writing to you (not one an engine notice or another session's message opened, nor one they spoke into). "+
		"Leave it to the user, or ask them", name)
}

// FootprintRefusal is why Koe's step refuses target for its footprint: the
// user took it and userTurn (TurnOpening.ByUserForFootprint) is false. ""
// lets it go.
func FootprintRefusal(target koewire.Session, userTurn bool) string {
	if f := target.KoeFootprint; f != nil && *f == koewire.SessionKoeFootprintTakenByUser && !userTurn {
		return FootprintTakenRefusal(target.Name)
	}
	return ""
}

// putFootprint puts Koe's footprint on session id, for cause, after
// something of Koe's went to it; userTurn is the FootprintTurn of Koe's
// turn. The session layer refuses, in the write itself, a session the user
// took outside a turn the user opened (it keeps taken_by_user), Koe
// itself, a stopped session and an id that is no session of this engine
// (a plan's agent, another engine's): those keep what they had, and only
// the engine's log says so.
func (s *KoeSendService) putFootprint(id string, cause session.FootprintCause, userTurn bool) {
	if s.deps.PutFootprint == nil || id == "" {
		return
	}
	if _, err := s.deps.PutFootprint(id, cause, userTurn); err != nil {
		s.deps.Logger.Info("koe footprint not put", "session", ids.Norm(id), "cause", string(cause), "err", err)
	}
}

// FootprintRequest is one supervise_session, open_session or
// create_session of Koe: the session, and the turn it came from.
type FootprintRequest struct {
	SessionID string
	// Unresolved: as AnswerRequest.Unresolved.
	Unresolved string
	// FootprintTurn: as KoeSendRequest.FootprintTurn.
	FootprintTurn bool
	ByUser        bool
	// Action is the tool, for the log: ActionSuperviseSession,
	// ActionOpenSession or ActionCreateSession.
	Action PlanAction
}

// FootprintOutcome is what became of a FootprintRequest: the session's
// name, or why it was refused. LogID is its log entry.
type FootprintOutcome struct {
	LogID   string
	Session string
	Refusal string
}

// CheckFootprint is the rule of Koe's step for a session it is about to
// open, before it opens it: "" lets it go. A refusal is logged.
func (s *KoeSendService) CheckFootprint(req FootprintRequest) FootprintOutcome {
	k := s.BeginKoeSend(KoeSendRequest{ByUser: req.ByUser, FootprintTurn: req.FootprintTurn})
	k.action = req.Action
	out := FootprintOutcome{LogID: k.LogID}
	snap, found := s.deps.Sessions.Session(req.SessionID)
	if req.Unresolved != "" || !found {
		return out
	}
	out.Session = snap.Name
	if why := FootprintRefusal(snap, req.FootprintTurn); why != "" {
		k.Done(snap, OutcomeRefused, why)
		out.Refusal = why
	}
	return out
}

// PutFootprint puts Koe's footprint on a session by req.Action: supervise
// it (the footprint and nothing sent), or after Koe opened or created it.
// The rule of Koe's step holds (FootprintRefusal); Koe itself and a
// stopped session are refused. A refusal and a supervise are logged.
func (s *KoeSendService) PutFootprint(req FootprintRequest) FootprintOutcome {
	k := s.BeginKoeSend(KoeSendRequest{ByUser: req.ByUser, FootprintTurn: req.FootprintTurn})
	k.action = req.Action
	out := FootprintOutcome{LogID: k.LogID}
	snap, found := s.deps.Sessions.Session(req.SessionID)
	refuse := func(why string) FootprintOutcome {
		k.s.append(k.at, k.step(snap, OutcomeRefused, why))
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
	case session.IsKoe(snap):
		return refuse("that is your own session: you never carry your own footprint")
	case snap.Status == koewire.SessionStatusStopped:
		return refuse(fmt.Sprintf("session '%s' is stopped: start it with open_session", snap.Name))
	}
	if why := FootprintRefusal(snap, req.FootprintTurn); why != "" {
		return refuse(why)
	}
	if s.deps.PutFootprint == nil {
		return refuse("Koe's footprint is not available")
	}
	if _, err := s.deps.PutFootprint(snap.ID, footprintCause(req.Action), req.FootprintTurn); err != nil {
		switch {
		case errors.Is(err, session.ErrFootprintTaken):
			return refuse(FootprintTakenRefusal(snap.Name))
		case errors.Is(err, session.ErrFootprintStopped):
			return refuse(fmt.Sprintf("session '%s' is stopped: start it with open_session", snap.Name))
		case errors.Is(err, session.ErrFootprintKoe):
			return refuse("that is your own session: you never carry your own footprint")
		}
		return refuse("session not found")
	}
	if req.Action == ActionSuperviseSession {
		k.s.append(k.at, k.step(snap, OutcomeDone, ""))
	}
	return out
}

// footprintCause is the session layer's cause of a footprint Koe put by
// action.
func footprintCause(a PlanAction) session.FootprintCause {
	switch a {
	case ActionOpenSession:
		return session.FootprintKoeOpened
	case ActionCreateSession:
		return session.FootprintKoeCreated
	case ActionSuperviseSession:
		return session.FootprintKoeSupervised
	}
	return session.FootprintKoeWrote
}

// ReleaseOutcome is what became of a release_session: the session's name,
// whether Koe's footprint left it, or why it was refused.
type ReleaseOutcome struct {
	LogID    string
	Session  string
	Released bool
	// Taken: the user had taken it already; nothing changed.
	Taken   bool
	Refusal string
}

// ReleaseFootprint takes Koe's footprint off a session (release_session):
// the session is then the user's, with nothing of Koe's left on it. A
// session the user took keeps its mark, so releasing never opens it to
// Koe again. Logged.
func (s *KoeSendService) ReleaseFootprint(sessionID, unresolved string) ReleaseOutcome {
	k := s.BeginKoeSend(KoeSendRequest{})
	k.action = ActionReleaseSession
	out := ReleaseOutcome{LogID: k.LogID}
	snap, found := s.deps.Sessions.Session(sessionID)
	refuse := func(why string) ReleaseOutcome {
		k.s.append(k.at, k.step(snap, OutcomeRefused, why))
		out.Refusal = why
		return out
	}
	switch {
	case unresolved != "":
		snap = koewire.Session{}
		return refuse(unresolved)
	case !found:
		snap = koewire.Session{ID: sessionID}
		return refuse("session not found")
	case session.IsKoe(snap):
		return refuse("that is your own session: you never carry your own footprint")
	case s.deps.Release == nil:
		return refuse("Koe's footprint is not available")
	}
	out.Session = snap.Name
	f := snap.KoeFootprint
	switch {
	case f == nil:
	case *f == koewire.SessionKoeFootprintTakenByUser:
		out.Taken = true
	default:
		changed, err := s.deps.Release(snap.ID)
		if err != nil {
			return refuse("session not found")
		}
		out.Released = changed
	}
	k.s.append(k.at, k.step(snap, OutcomeDone, ""))
	s.KoeActed(snap.ID, string(ActionReleaseSession))
	return out
}

// step is k's log step on target.
func (k *KoeSend) step(target koewire.Session, outcome LogOutcome, refusal string) LogDelegationStep {
	return LogDelegationStep{ID: k.LogID, SessionID: target.ID, SessionName: target.Name,
		Message: koeSendText(k.req.Text), Reason: ids.Clip(k.req.Reason, MaxKoeSendReason),
		Outcome: outcome, Refusal: refusal, ByUser: k.req.ByUser,
		Action: k.action, QuestionID: k.questionID}
}

// WithdrawnRefusal is the log's word for a message Koe took back from a
// session's queue before it was delivered (withdraw_message).
const WithdrawnRefusal = "Koe withdrew it"

// KoeWithdrew logs a message of Koe's that Koe took back from target's
// queue before it was delivered (the message service's WithdrawSent).
func (s *KoeSendService) KoeWithdrew(targetID, targetName, text string) {
	s.append(s.deps.Now(), LogDelegationStep{ID: ids.UUID(), SessionID: targetID, SessionName: targetName,
		Message: koeSendText(text), Outcome: OutcomeDiscarded, Refusal: WithdrawnRefusal})
}

// TakenDiscardRefusal is the log's word for Koe's messages dropped from a
// session's queue when the user took it.
const TakenDiscardRefusal = "the user took the session over"

// TakenDiscarded logs Koe's messages that left target's queue undelivered
// because the user took it (the message service's DropTaken): Koe sent
// them outside a turn the user opened. Koe hears of each from the message
// service's notice.
func (s *KoeSendService) TakenDiscarded(targetID, targetName string, texts []string) {
	at := s.deps.Now()
	for _, text := range texts {
		s.append(at, LogDelegationStep{ID: ids.UUID(), SessionID: targetID, SessionName: targetName,
			Message: koeSendText(text), Outcome: OutcomeDiscarded, Refusal: TakenDiscardRefusal})
	}
}
