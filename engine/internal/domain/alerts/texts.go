// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package alerts is the engine's one piece that decides every alert: which
// events of the sessions, the plans, Koe's escalations and Koe's messages are
// the user's, which of them sound under the user's four switches, what each
// alert says and when it goes. The clients only show and withdraw what it
// publishes.
package alerts

import (
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Title is an alert's title: a session's or a plan's name, or Koe's, written
// as it is.
func Title(name string) koewire.Text { return texts.PushTitle(name) }

// permissionBodyChars is how much of a request an alert says: more than a
// notification shows, and within what every system takes.
const permissionBodyChars = 1000

// PermissionBody is the body of a permission's alert: the tool with its
// request, as the agent wrote it, its cut marked with «…».
func PermissionBody(request string) koewire.Text {
	return texts.AlertPermission(ids.ClipWithin(request, permissionBodyChars))
}

// QuestionBody is the body of a question's alert: its words, with Koe's note
// when Koe passed the question on.
func QuestionBody(question, note string) koewire.Text {
	if note != "" {
		return texts.AlertQuestionNote(question, note)
	}
	return texts.AlertQuestion(question)
}

// BlockedBody is the body of a block's alert, by its reason; a block whose
// reason the engine does not know is a plain «Blocked».
func BlockedBody(reason *koewire.SessionBlockReason) koewire.Text {
	if reason == nil {
		return texts.AlertBlocked()
	}
	switch *reason {
	case koewire.SessionBlockReasonStartupDialog:
		return texts.AlertBlockedStartupDialog()
	case koewire.SessionBlockReasonAgentDialog:
		return texts.AlertBlockedAgentDialog()
	case koewire.SessionBlockReasonUsageLimit:
		return texts.AlertBlockedUsageLimit()
	case koewire.SessionBlockReasonCredentials:
		return texts.AlertBlockedCredentials()
	case koewire.SessionBlockReasonService:
		return texts.AlertBlockedService()
	case koewire.SessionBlockReasonAgentExited:
		return texts.AlertBlockedAgentExited()
	case koewire.SessionBlockReasonMessageNotDelivered:
		return texts.AlertBlockedMessageNotDelivered()
	case koewire.SessionBlockReasonAutoModeDenied:
		return texts.AlertBlockedAutoModeDenied()
	case koewire.SessionBlockReasonPlanNeedsAttention:
		return texts.AlertBlockedPlanNeedsAttention()
	}
	return texts.AlertBlocked()
}

// TurnEndedBody is the body of a turn's end.
func TurnEndedBody() koewire.Text { return texts.AlertTurnEnded() }

// PlanStepStoppedBody is the body of a plan made of steps with a stopped
// step: the step's number and title and why it is stopped, the stop's own
// Text (PlanStop.text), so the alert says the stop with the code a client
// shows it with.
func PlanStepStoppedBody(number int, title string, why koewire.Text) koewire.Text {
	return texts.AlertPlanStepStopped(number, title, why)
}

// PlanAgentHeldBody is the body of a plan whose agent is held by something
// the user has to do (its credentials, or an agent not allowed in plans):
// the agent and the hold's own reason.
func PlanAgentHeldBody(agent string, reason koewire.Text) koewire.Text {
	return texts.AlertPlanAgentHeld(agent, reason)
}

// PlanDiskPausedBody is the body of a plan paused for lack of disk, in whole
// GB.
func PlanDiskPausedBody(freeGB, needGB, minGB int) koewire.Text {
	return texts.AlertPlanDiskPaused(freeGB, needGB, minGB)
}

// PlanFinishedBody is the body of a plan completed.
func PlanFinishedBody() koewire.Text { return texts.AlertPlanFinished() }

// KoeMessageBody is the body of a message Koe sends to tell the user
// something: Koe's words.
func KoeMessageBody(text string) koewire.Text { return texts.AlertKoeMessage(text) }

// EscalationBody is the body of an escalation of Koe's: a decision to take,
// or, with action, something only the user can do.
func EscalationBody(title string, action bool) koewire.Text {
	if action {
		return texts.AlertAction(title)
	}
	return texts.AlertDecision(title)
}
