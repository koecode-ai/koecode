// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// State is a state of the session FSM.
type State string

// States of the session FSM.
const (
	StateDisconnected       State = "disconnected"
	StateStarting           State = "starting"
	StateReady              State = "ready"
	StateProcessing         State = "processing"
	StateAwaitingPermission State = "awaitingPermission"
	StateCompacting         State = "compacting"
	// StateCancelling: the interrupt of a cancel was written to the agent,
	// and the turn waits for the agent's own signal that it ended (its
	// interrupted end, a Stop, a permission request, or the session's end).
	// No clock ends it.
	StateCancelling State = "cancelling"
	// StateRestarting: the agent's conversation ends, or ended, and a new
	// one starts in the same process (/clear, an in-process /resume): the
	// engine typed /clear (EvClearSent), or the agent said its conversation
	// ended to restart in place (EvSessionEnded with Restart). The session
	// runs and takes no input until the new conversation starts
	// (EvSessionConnected); the process's own end ends it. No clock ends it.
	StateRestarting State = "restarting"
	StateEnded      State = "ended"
)

// AllStates lists every state.
var AllStates = []State{
	StateDisconnected, StateStarting, StateReady, StateProcessing,
	StateAwaitingPermission, StateCompacting, StateCancelling, StateRestarting, StateEnded,
}

// BusyStates are the states in which the agent holds a turn or a prompt
// the user must answer: each handles a cancel, a permission request, an end
// of turn, an interrupted end and the subagent events.
var BusyStates = []State{StateProcessing, StateAwaitingPermission, StateCompacting, StateCancelling}

// IsActive reports whether the session is connected and working.
func (s State) IsActive() bool {
	switch s {
	case StateReady, StateProcessing, StateAwaitingPermission, StateCompacting, StateCancelling:
		return true
	}
	return false
}

// IsBusy reports whether the agent is working on a turn (compacting too; a
// turn being cancelled still runs until the agent says it ended).
func (s State) IsBusy() bool {
	return s == StateProcessing || s == StateCompacting || s == StateCancelling
}

// EventKind names an event of the FSM.
type EventKind int

// Events of the session FSM.
const (
	EvStartSession EventKind = iota + 1
	EvSessionConnected
	EvSessionFailed
	EvSessionEnded
	EvUserPromptSubmitted
	EvUserCancelled
	EvPermissionResponded
	EvProcessingStarted
	EvProcessingFinished
	EvPermissionRequested
	EvCompactingStarted
	EvCompactingFinished
	EvResponseReceived
	EvToolStarted
	EvToolFinished
	// EvSubagentStarted, EvSubagentStopped only update the context.
	EvSubagentStarted
	EvSubagentStopped
	// EvTurnInterrupted: the agent's own signal that the turn ended
	// because it was interrupted (Dropped: the agent dropped a turn that
	// had no output, its prompt unread).
	EvTurnInterrupted
	// EvPromptNotSent: the engine knows the agent got nothing for the
	// prompt that opened the turn (its typing failed or stopped before
	// Enter, the command is not supported, or the agent reports it runs no
	// turn: NoTurn).
	EvPromptNotSent
	// EvPeerMessage: something that is not the user's (another session,
	// the app, a background task) spoke within the open turn.
	EvPeerMessage
	// EvPromptAccepted: the agent reports it took a prompt (the provider's
	// EvPromptSubmitted): the open turn is confirmed and takes the
	// provenance the engine knew the prompt by. It never opens a turn.
	EvPromptAccepted
	// EvPermissionResolved: the provider reports that the agent's request
	// ToolUseID closed (provider.EvPermissionResolved), with the Outcome it
	// knows (closed when it does not know how). It closes only an agent
	// request; an engine question is closed by the engine alone.
	EvPermissionResolved
	// EvQuestionAnswered: one question of the open request ToolUseID was
	// answered and the next one shows (Question has the answers so far).
	EvQuestionAnswered
	// EvPromptAbsorbed: the running turn took the prompt PromptID, written
	// while the agent worked (the provider's EvPromptAbsorbed). It never
	// opens a turn: the open one records the prompt among those it took.
	EvPromptAbsorbed
	// EvClearSent: the engine is about to send the agent /clear
	// (provider.ClearCommand). While idle the session restarts in place and
	// takes no input until the new conversation starts. While the agent
	// works the CLI runs it after the turn: the session records it
	// (Context.ClearQueued), and the turn's end restarts it in place.
	EvClearSent
	// EvClearNotSent: the /clear of EvClearSent never reached the agent:
	// the session is idle again, as long as the agent did not end its
	// conversation meanwhile; sent while the agent worked, nothing waits for
	// it any more.
	EvClearNotSent
	// EvAutoModeDenied: the agent's automatic mode (its classifier, Codex's
	// reviewer) denied something of the main thread within the open turn
	// (provider.EvPermissionDenied). It only marks the turn
	// (Turn.AutoDenied); the turn goes on.
	EvAutoModeDenied
	// EvBackgroundListed: the agent said, as its turn ends, what it still
	// runs in the background (Background, maybe nothing): the list replaces
	// Context.BackgroundIDs. Like the subagent events, it only updates the
	// context, and comes right before the turn's end.
	EvBackgroundListed
	// EvPromptUnacknowledged: the engine gave up on the prompt it typed, of
	// which the agent gave no sign: the turn it opened ends, unless the
	// agent works in it. The prompt may still be in the agent's input box
	// (Context.LeftInBox), and the agent may take it late, which opens its
	// turn again.
	EvPromptUnacknowledged
)

var eventNames = map[EventKind]string{
	EvStartSession:        "startSession",
	EvSessionConnected:    "connected",
	EvSessionFailed:       "failed",
	EvSessionEnded:        "ended",
	EvUserPromptSubmitted: "userPrompt",
	EvUserCancelled:       "userCancel",
	EvPermissionResponded: "permResp",
	EvProcessingStarted:   "procStart",
	EvProcessingFinished:  "procEnd",
	EvPermissionRequested: "permReq",
	EvCompactingStarted:   "compactStart",
	EvCompactingFinished:  "compactEnd",
	EvResponseReceived:    "response",
	EvToolStarted:         "tool",
	EvToolFinished:        "toolEnd",
	EvSubagentStarted:     "subagentStart",
	EvSubagentStopped:     "subagentStop",
	EvTurnInterrupted:     "turnInterrupted",
	EvPromptNotSent:       "promptNotSent",
	EvPeerMessage:         "peerMessage",
	EvPromptAccepted:      "promptAccepted",
	EvPermissionResolved:  "permResolved",
	EvQuestionAnswered:    "questionAnswered",
	EvPromptAbsorbed:      "promptAbsorbed",
	EvClearSent:           "clearSent",
	EvClearNotSent:        "clearNotSent",
	EvAutoModeDenied:      "autoModeDenied",
	EvBackgroundListed:    "backgroundListed",

	EvPromptUnacknowledged: "promptUnacknowledged",
}

func (k EventKind) String() string {
	if n, ok := eventNames[k]; ok {
		return n
	}
	return fmt.Sprintf("event(%d)", int(k))
}

// Input is one input of the FSM with its payload. Only the fields of its
// kind are read.
type Input struct {
	Kind EventKind

	AgentSessionID string // EvSessionConnected
	// Source (EvSessionConnected) is how the agent's conversation began
	// (provider.Source*: startup, resume, clear, compact; "" when the agent
	// does not say).
	Source string
	Error  string // EvSessionFailed; EvProcessingFinished of a failed turn
	// External and RetryAt (EvSessionFailed, EvProcessingFinished of a
	// failed turn) are why the turn failed, from a structured field of the
	// agent ("" when none says), and when the agent said it can be used
	// again (zero when it did not); Signal is where the provider learned of
	// the failure.
	External      provider.ExternalCause
	RetryAt       time.Time
	ToolSucceeded bool         // EvToolFinished
	Granted       bool         // EvPermissionResponded
	Always        bool         // EvPermissionResponded
	Tool          string       // EvPermissionRequested, EvToolStarted, EvToolFinished
	Message       koewire.Text // EvPermissionRequested
	Text          string       // EvResponseReceived
	// Outcome (EvPermissionResolved) is how the request closed: allowed,
	// denied, or closed when the provider does not know.
	Outcome koewire.ChatPermissionOutcome
	// ToolUseID is the request of EvPermissionRequested,
	// EvPermissionResponded, EvPermissionResolved and EvQuestionAnswered,
	// and the call of EvToolFinished ("" = unknown).
	ToolUseID string
	// ToolCallID is the tool call that asks (EvPermissionRequested).
	ToolCallID string
	// RequestID is the engine's id of the request of EvPermissionRequested
	// (Pending.RequestID).
	RequestID string
	// AllowAlways, Question and Holder: the request of
	// EvPermissionRequested offers «always allow», is a question with these
	// options (EvQuestionAnswered: with its answers so far), is held by the
	// agent or by the engine (Pending.Kind).
	AllowAlways bool
	Question    *koewire.Question
	Holder      PendingKind
	// Options: the options the request of EvPermissionRequested lists
	// (Pending.Options).
	Options []koewire.PermissionOption
	// OptionID (EvPermissionResponded) is the option the answer chose
	// (Closed.OptionID); "" on a question.
	OptionID string
	// SubagentID: EvSubagentStarted, EvSubagentStopped (also the end of
	// other background work), and the subagent that asks an
	// EvPermissionRequested ("" = the main thread).
	SubagentID string
	// Background: EvBackgroundListed's ids.
	Background []string
	// Signal: where the provider learned of EvPermissionRequested's
	// request (Pending.Signal).
	Signal provider.WaitSignal
	// The turn an input may open (EvUserPromptSubmitted,
	// EvProcessingStarted, and the main thread's EvToolStarted or
	// EvPermissionRequested from ready): its origin ("" = user), when it
	// happened. Provenance is the origin of the prompt: the one the engine
	// typed (EvUserPromptSubmitted), or the one it knew the agent's
	// accepted prompt by (EvPromptAccepted, and an EvProcessingStarted of
	// origin background: BackgroundTurnStarted).
	//
	// Whether the agent confirmed the turn follows from the input's kind:
	// EvUserPromptSubmitted is the engine typing (not confirmed yet); every
	// other opening input is the agent's own evidence.
	Origin     koewire.TurnOrigin
	Provenance provenance.Origin
	At         time.Time
	// PromptID and PromptText name the prompt of EvUserPromptSubmitted,
	// EvPromptNotSent, EvPromptAccepted and the EvProcessingStarted of a
	// prompt hook (its client id when it has one, its text).
	PromptID   string
	PromptText string
	// Dropped: EvTurnInterrupted for a turn the agent dropped unread.
	Dropped bool
	// Left: part of the prompt of EvPromptNotSent stays in the agent's
	// input box.
	Left bool
	// NoTurn: EvPromptNotSent because the agent runs no turn at all.
	NoTurn bool
	// Refused: EvPromptNotSent because the provider refused to type the
	// prompt (the agent busy, the user's draft in its input box): nothing
	// reached the agent, and the prompt waits to be sent again.
	Refused bool
	// Restart: EvSessionEnded of a conversation the agent ends to start a
	// new one in the same process (provider.Event.Restart).
	Restart bool
}

// TurnFailed is the agent's report that its open turn failed (provider
// EvFailed), before the turn's end: the turn records it, and ends failed
// (Turn.Failure). From starting it is the failed start (SessionFailed).
func TurnFailed(err string, cause provider.ExternalCause, retryAt time.Time, signal provider.WaitSignal) Input {
	return Input{Kind: EvSessionFailed, Error: err, External: cause, RetryAt: retryAt, Signal: signal}
}

// Constructors of the events.

func StartSession() Input { return Input{Kind: EvStartSession} }
func SessionConnected(agentID, source string) Input {
	return Input{Kind: EvSessionConnected, AgentSessionID: agentID, Source: source}
}
func SessionFailed(err string) Input { return Input{Kind: EvSessionFailed, Error: err} }
func SessionEnded() Input            { return Input{Kind: EvSessionEnded} }

// SessionRestarting is the agent's report that its conversation ended and a
// new one starts in the same process (Claude Code's SessionEnd of a /clear
// or an in-process /resume): the session restarts, it does not stop.
func SessionRestarting() Input { return Input{Kind: EvSessionEnded, Restart: true} }

// ClearSent is the engine about to send the agent /clear; ClearNotSent
// says it never reached the agent.
func ClearSent() Input          { return Input{Kind: EvClearSent} }
func ClearNotSent() Input       { return Input{Kind: EvClearNotSent} }
func UserCancelled() Input      { return Input{Kind: EvUserCancelled} }
func ProcessingStarted() Input  { return Input{Kind: EvProcessingStarted} }
func ProcessingFinished() Input { return Input{Kind: EvProcessingFinished} }

// ProcessingFailed is the agent's end of a turn that failed with err (Claude
// Code's StopFailure): the turn ends as a finished one does, and its record
// keeps the error (Turn.Failure).
func ProcessingFailed(err string) Input  { return Input{Kind: EvProcessingFinished, Error: err} }
func CompactingStarted() Input           { return Input{Kind: EvCompactingStarted} }
func CompactingFinished() Input          { return Input{Kind: EvCompactingFinished} }
func ResponseReceived(text string) Input { return Input{Kind: EvResponseReceived, Text: text} }
func ToolStarted(name string) Input      { return Input{Kind: EvToolStarted, Tool: name} }

// AutoModeDenied: the agent's automatic mode denied something of the main
// thread (EvAutoModeDenied).
func AutoModeDenied() Input { return Input{Kind: EvAutoModeDenied} }

func SubagentStarted(id string) Input { return Input{Kind: EvSubagentStarted, SubagentID: id} }
func SubagentStopped(id string) Input { return Input{Kind: EvSubagentStopped, SubagentID: id} }

// BackgroundListed is the agent's list, as its turn ends, of the work it
// still runs in the background (EvBackgroundListed).
func BackgroundListed(ids []string) Input {
	return Input{Kind: EvBackgroundListed, Background: slices.Clone(ids)}
}
func PeerMessage() Input { return Input{Kind: EvPeerMessage} }
func ToolFinished(name, toolUseID string) Input {
	return Input{Kind: EvToolFinished, Tool: name, ToolUseID: toolUseID}
}

// PermissionResponded is the engine's answer to the open request
// toolUseID: granted (always: for the rest of the session) or not.
func PermissionResponded(toolUseID string, granted, always bool) Input {
	return Input{Kind: EvPermissionResponded, ToolUseID: toolUseID, Granted: granted, Always: always}
}

// PermissionResolved is the provider's report that the agent's request
// toolUseID closed with outcome: allowed, denied, or closed when the
// provider does not know how.
func PermissionResolved(toolUseID string, outcome koewire.ChatPermissionOutcome) Input {
	return Input{Kind: EvPermissionResolved, ToolUseID: toolUseID, Outcome: outcome}
}

// QuestionAnswered records the answers so far of the open question
// toolUseID, which stays open.
func QuestionAnswered(toolUseID string, q *koewire.Question) Input {
	return Input{Kind: EvQuestionAnswered, ToolUseID: toolUseID, Question: q}
}

// Requested is the request p joining the session's queue.
func Requested(p Pending) Input {
	return Input{Kind: EvPermissionRequested, RequestID: p.RequestID, Tool: p.Tool, ToolUseID: p.ToolUseID, ToolCallID: p.ToolCallID, Message: p.Message,
		AllowAlways: p.AllowAlways, Options: p.Options, Question: p.Question, Holder: p.Kind, SubagentID: p.SubagentID,
		Signal: p.Signal}
}

// PermissionRequested is a permission request of the agent's main thread.
func PermissionRequested(tool, toolUseID string, message koewire.Text) Input {
	return Requested(Pending{Tool: tool, ToolUseID: toolUseID, Message: message})
}

// SubagentPermissionRequested is a permission request of the subagent
// subagentID: it never opens, reopens or extends the main turn.
func SubagentPermissionRequested(subagentID, tool, toolUseID string, message koewire.Text) Input {
	return Requested(Pending{Tool: tool, ToolUseID: toolUseID, Message: message, SubagentID: subagentID})
}

// UserPromptSubmitted is the engine typing a prompt: it opens a turn of
// origin ("" = user) for the prompt id (its client id, "" when none) and
// text.
func UserPromptSubmitted(origin koewire.TurnOrigin, id, text string) Input {
	return Input{Kind: EvUserPromptSubmitted, Origin: origin, PromptID: id, PromptText: text}
}

// PromptTyped is UserPromptSubmitted for a prompt of provenance prov: the
// turn it opens says who wrote it from the start, before the agent's
// acceptance confirms it.
func PromptTyped(origin koewire.TurnOrigin, id, text string, prov provenance.Origin) Input {
	in := UserPromptSubmitted(origin, id, text)
	in.Provenance = prov
	return in
}

// AgentStarted is the agent's own start of a turn (ProcessingStarted) for
// the prompt id/text its hook carried ("" when it named none).
func AgentStarted(id, text string) Input {
	return Input{Kind: EvProcessingStarted, PromptID: id, PromptText: text}
}

// BackgroundTurnStarted is the agent starting a turn for a prompt the user
// did not write (a [KoeCode] message, a peer message, a task
// notification), accepted with provenance prov: from idle it opens a
// background turn; within an open turn it only marks that turn mixed, which
// keeps its origin.
func BackgroundTurnStarted(prov provenance.Origin) Input {
	return Input{Kind: EvProcessingStarted, Origin: koewire.TurnOriginBackground, Provenance: prov}
}

// PromptAccepted is the agent's report that it took the prompt id/text,
// which the engine knew by the provenance prov (zero: it did not type it).
func PromptAccepted(id, text string, prov provenance.Origin) Input {
	return Input{Kind: EvPromptAccepted, PromptID: id, PromptText: text, Provenance: prov}
}

// PromptAbsorbed is the agent's report that the running turn took the
// prompt id, written while it worked. Its Provenance, when set (the
// engine's message in the turn), is the turn's as a prompt accepted within
// it.
func PromptAbsorbed(id string) Input { return Input{Kind: EvPromptAbsorbed, PromptID: id} }

// TurnInterrupted is the agent's own signal that the turn ended because it
// was interrupted.
func TurnInterrupted() Input { return Input{Kind: EvTurnInterrupted} }

// TurnDropped is the agent's own signal that it dropped the cancelled turn
// before any output, its prompt unread.
func TurnDropped() Input { return Input{Kind: EvTurnInterrupted, Dropped: true} }

// PromptNotSent says the prompt id/text reached nothing in the agent: the
// turn it opened ends, unless the agent took it (the turn is confirmed) or
// the open turn is another prompt's.
func PromptNotSent(id, text string) Input {
	return Input{Kind: EvPromptNotSent, PromptID: id, PromptText: text}
}

// PromptRefused says the provider refused to type the prompt id/text
// (provider.ErrBusy, provider.ErrInputInUse): the turn its typing opened
// never ran (TurnEndRefused).
func PromptRefused(id, text string) Input {
	in := PromptNotSent(id, text)
	in.Refused = true
	return in
}

// PromptUnacknowledged says the engine gave up on the prompt id it typed:
// the turn it opened ends, unless the agent gave a sign of work in it.
func PromptUnacknowledged(id string) Input {
	return Input{Kind: EvPromptUnacknowledged, PromptID: id}
}

// NoTurnInAgent says the agent runs no turn at all (a cancel found none):
// the open turn ends, whatever opened it.
func NoTurnInAgent() Input { return Input{Kind: EvPromptNotSent, NoTurn: true} }

func (e Input) String() string {
	switch e.Kind {
	case EvSessionConnected:
		if e.Source == "" {
			return fmt.Sprintf("connected(%.8s)", e.AgentSessionID)
		}
		return fmt.Sprintf("connected(%.8s, %s)", e.AgentSessionID, e.Source)
	case EvSessionFailed:
		return fmt.Sprintf("failed(%.20s)", e.Error)
	case EvPermissionResponded:
		switch {
		case !e.Granted:
			return "permResp(" + e.ToolUseID + ", no)"
		case e.Always:
			return "permResp(" + e.ToolUseID + ", always)"
		}
		return "permResp(" + e.ToolUseID + ", yes)"
	case EvPermissionResolved:
		return "permResolved(" + e.ToolUseID + ", " + string(e.Outcome) + ")"
	case EvQuestionAnswered:
		return "questionAnswered(" + e.ToolUseID + ")"
	case EvPermissionRequested:
		in := e.Tool + ", " + e.ToolUseID
		if e.Holder != PendingAgent {
			in += ", engine"
		}
		if e.SubagentID != "" {
			in += ", subagent " + e.SubagentID
		}
		return "permReq(" + in + ")"
	case EvToolStarted:
		return "tool(" + e.Tool + ")"
	case EvToolFinished:
		return "toolEnd(" + e.Tool + ")"
	case EvSubagentStarted, EvSubagentStopped:
		return e.Kind.String() + "(" + e.SubagentID + ")"
	case EvBackgroundListed:
		return e.Kind.String() + "(" + strings.Join(e.Background, ", ") + ")"
	case EvTurnInterrupted:
		if e.Dropped {
			return "turnInterrupted(dropped)"
		}
	case EvPromptNotSent:
		switch {
		case e.NoTurn:
			return "promptNotSent(no turn)"
		case e.Refused:
			return "promptNotSent(refused)"
		}
	case EvSessionEnded:
		if e.Restart {
			return "ended(restart)"
		}
	}
	return e.Kind.String()
}

// TurnEnd is how a turn ended ("" while it is open).
type TurnEnd string

// Ends of a turn.
const (
	// TurnEndFinished: the agent ended it (Stop, StopFailure, its normal
	// end of turn). The session then waits for the user.
	TurnEndFinished TurnEnd = "finished"
	// TurnEndInterrupted: the agent ended it because it was interrupted.
	TurnEndInterrupted TurnEnd = "interrupted"
	// TurnEndDropped: the agent dropped it before any output.
	TurnEndDropped TurnEnd = "dropped"
	// TurnEndNotSent: the agent never got its prompt.
	TurnEndNotSent TurnEnd = "notSent"
	// TurnEndRefused: the provider refused to type its prompt (the agent
	// busy, the user's draft in its input box). Nothing reached the agent
	// and no turn ran: the record closes with no end of a turn
	// (TurnEnded), and the prompt waits to be sent again.
	TurnEndRefused TurnEnd = "refused"
	// TurnEndUnacknowledged: the engine gave up on its prompt, of which the
	// agent gave no sign. The agent may still take it, which opens the turn
	// again.
	TurnEndUnacknowledged TurnEnd = "unacknowledged"
	// TurnEndSessionEnded: the agent's session ended or its process exited.
	TurnEndSessionEnded TurnEnd = "sessionEnded"
)

// Turn is the record of the session's current or last turn: the one place
// that says whether a turn is open, what opened it and how it ended. Its
// phase (running, compacting, cancelling) is the FSM's state; whether it
// awaits a permission is the pending queue's (Context.Pending). Only
// Transition changes it.
type Turn struct {
	// Open: the turn runs (its End is "").
	Open bool
	// Origin is who opened it: user or background.
	Origin koewire.TurnOrigin
	// Mixed: something that is not the user's spoke within it.
	Mixed bool
	// Provenance is the origin of the prompt that opened it; Kind "" when
	// the engine did not type it.
	Provenance provenance.Origin
	// At is when it opened.
	At time.Time
	// PromptID and PromptText name the prompt the engine typed for it.
	PromptID   string
	PromptText string
	// Confirmed: the agent said the turn runs (its prompt hook, a tool or
	// permission of its main thread, its own start).
	Confirmed bool
	// Output: it showed something (a reply, a tool, a permission).
	Output bool
	// MessageIDs are the prompts the agent reported taking within the turn,
	// by message id, in the order it took them: the one that opened it, and
	// each one a mixed turn took after (its prompt hook's start, its
	// accepted report). A prompt the engine typed is acknowledged once its
	// id is here while the turn is open (Manager.DeliverMessage).
	MessageIDs []string
	// Other: the agent said it runs the turn for a prompt that is not the
	// one the engine typed for it: a line the user submitted in the terminal
	// first. How such a turn ends says nothing of the engine's prompt.
	Other bool
	// Denied: a request closed denied while the turn was open, and the
	// user did not cancel the turn after.
	Denied bool
	// Failure is the agent's error when the turn failed: its end said so
	// (ProcessingFailed), or the agent reported it while the turn was open
	// (TurnFailed). Cause and RetryAt are why, from a structured field of
	// the agent ("" when none said), and when it can be used again;
	// FailureSignal is where the provider learned of it.
	Failure       string
	Cause         provider.ExternalCause
	RetryAt       time.Time
	FailureSignal provider.WaitSignal
	// Cancelled: the user cancelled the turn (EvUserCancelled). A failure
	// the cancel brings is no failed turn.
	Cancelled bool
	// AutoDenied: the agent's automatic mode denied something of its main
	// thread with no successful call since (EvAutoModeDenied). A turn that ends with it
	// leaves the session blocked with auto_mode_denied (AutoModeBlocked).
	AutoDenied bool
	// End is how it ended.
	End TurnEnd
}

// failed is t with the failure ev reports (TurnFailed, ProcessingFailed).
func (t Turn) failed(ev Input) Turn {
	t.Failure, t.Cause, t.RetryAt, t.FailureSignal = ev.Error, ev.External, ev.RetryAt, ev.Signal
	if t.Failure == "" {
		t.Failure = "failed"
	}
	return t
}

// Took reports whether the agent took the prompt id within the turn: it
// named it (Taken).
func (t Turn) Took(id string) bool { return id != "" && slices.Contains(t.Taken(), id) }

// Holds reports whether the prompt id is the turn's: the one that opened
// it, or one the agent took within it.
func (t Turn) Holds(id string) bool { return id != "" && (t.PromptID == id || t.Took(id)) }

// Taken are the prompts the agent took within the turn, by message id:
// only those it named, by its report of the prompt (EvPromptAccepted, as
// Claude Code's UserPromptSubmit), its absorbing it (EvPromptAbsorbed) or
// its own start of the turn naming it (EvProcessingStarted). Other work of
// the agent (Confirmed: a tool, a subagent, its output) never makes the
// prompt the engine typed taken: a prompt written without its Enter is no
// delivery.
func (t Turn) Taken() []string { return slices.Clone(t.MessageIDs) }

// took records that the agent took the prompt id within the turn.
func (t *Turn) took(id string) {
	if id != "" && !slices.Contains(t.MessageIDs, id) {
		t.MessageIDs = append(t.MessageIDs, id)
	}
}

// named records that the agent named the prompt id/text as the one it runs:
// Other when the turn has another.
func (t *Turn) named(id, text string) {
	if (id != "" || text != "") && (t.PromptID != "" || t.PromptText != "") && !t.isPrompt(id, text) {
		t.Other = true
	}
}

// isPrompt reports whether the turn is the one the prompt id/text opened:
// by its id when the turn has one, else by normalised text. A prompt the
// engine typed with an id is known by it whenever the agent takes it (the
// hook finds its record), so a prompt with no id and the same text is
// another one: typed in the terminal after the engine's never reached the
// agent, whose record went with it.
func (t Turn) isPrompt(id, text string) bool {
	if t.PromptID != "" {
		return t.PromptID == id
	}
	return t.PromptText != "" && normPrompt(t.PromptText) == normPrompt(text)
}

// normPrompt is a prompt's text as compared between the engine's typing and
// the agent's report of it: line breaks as LF, no surrounding space.
func normPrompt(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.TrimSpace(strings.ReplaceAll(text, "\r", "\n"))
}

// PendingKind is who holds a pending request.
type PendingKind int

const (
	// PendingAgent: the agent's own request (a permission, or a question
	// of its own), answered through the provider. The provider reports its
	// close (EvPermissionResolved).
	PendingAgent PendingKind = iota
	// PendingEngineQuestion: an ask_user question the engine holds; the
	// agent never sees the prompt, and nothing the agent does closes it.
	PendingEngineQuestion
	// PendingEngineApproval: a call of a KoeCode tool that always asks,
	// which the engine holds until the user answers (alwaysasked.go); like
	// a question of the engine's, nothing the agent does closes it.
	PendingEngineApproval
)

// Pending is one open request of the session, keyed by its ToolUseID.
type Pending struct {
	// RequestID is the engine's id of the request, new for each one: the
	// only name a client's answer gives it (pending_permission.request_id).
	RequestID string
	// ToolUseID is the provider's id of the request, ToolCallID the tool
	// call that asks ("" when the agent names none).
	ToolUseID  string
	ToolCallID string
	Kind       PendingKind
	Tool       string
	Message    koewire.Text
	// AllowAlways: «always allow» can be offered for it: with Options, it
	// lists an allow_always option.
	AllowAlways bool
	// Options are the answers it offers (permissionOptions): the agent's
	// own or the engine's; none on a question. Never changed in place.
	Options []koewire.PermissionOption
	// Question is the question asked, with its answers so far; nil for a
	// plain permission. It is never changed in place: an answer replaces it.
	Question *koewire.Question
	// SubagentID is the subagent that asked it ("" = the main thread).
	SubagentID string
	// Signal is where the provider learned of it (provider.Event.Signal):
	// the session's waiting_for.signal while it is the one shown.
	Signal provider.WaitSignal
}

// IsQuestion reports whether p is a question (with its options or not).
func (p Pending) IsQuestion() bool {
	return p.Question != nil || p.Tool == provider.QuestionTool
}

// Context is the data that goes with the state. Empty strings mean «none».
type Context struct {
	AgentSessionID string
	CurrentTool    string
	// Pending are the session's open requests, in the order they came: the
	// one record of them. The first is the one shown. The session is
	// awaitingPermission exactly while it is not empty.
	Pending           []Pending
	ActiveSubagentIDs []string
	// BackgroundIDs is the work the agent still runs in the background
	// (commands, monitors, subagents), as it listed it at its last turn's
	// end (EvBackgroundListed), less what ended since (EvSubagentStopped).
	// A subagent the agent lists is in ActiveSubagentIDs too. While either
	// is not empty and no turn is open, the session waits for its
	// background work (Context.Background).
	BackgroundIDs []string
	// Turn is the current or last turn.
	Turn Turn
	// ClearTyped: restarting because the engine sent /clear (EvClearSent),
	// and the agent has not ended its conversation yet.
	ClearTyped bool
	// ClearQueued: the engine sent /clear while the agent worked, and the
	// CLI runs it once the turn is over. The turn's end then restarts the
	// session in place (ClearTyped) instead of making it idle, so nothing
	// is typed into a CLI about to clear.
	ClearQueued bool
	// LeftInBox: the agent never took a prompt the engine typed, whole
	// (EvPromptUnacknowledged) or in part (EvPromptNotSent, Left), so its
	// input box may hold that text, which is the engine's and no draft of
	// the user's. Until the agent takes a prompt, which empties the box.
	LeftInBox bool
}

// Background reports whether the agent runs work in the background that
// will wake it when it ends: work it listed at its turn's end, or a
// subagent still running.
func (c Context) Background() bool {
	return len(c.BackgroundIDs) > 0 || len(c.ActiveSubagentIDs) > 0
}

// Head is the request the session shows, the oldest open one.
func (c Context) Head() (Pending, bool) {
	if len(c.Pending) == 0 {
		return Pending{}, false
	}
	return c.Pending[0], true
}

// Find is the open request toolUseID.
func (c Context) Find(toolUseID string) (Pending, bool) {
	if i := c.pendingIndex(toolUseID); i >= 0 {
		return c.Pending[i], true
	}
	return Pending{}, false
}

func (c Context) pendingIndex(toolUseID string) int {
	return slices.IndexFunc(c.Pending, func(p Pending) bool { return p.ToolUseID == toolUseID })
}

func (c Context) clone() Context {
	c.ActiveSubagentIDs = slices.Clone(c.ActiveSubagentIDs)
	c.BackgroundIDs = slices.Clone(c.BackgroundIDs)
	c.Pending = slices.Clone(c.Pending)
	c.Turn.MessageIDs = slices.Clone(c.Turn.MessageIDs)
	return c
}

// Effect is a side effect a transition asks of the layer that runs the FSM.
// The table only names it; the session layer acts on it.
type Effect int

// Effects of a transition.
const (
	// EffectTurnFinished: the agent ended its turn (TurnEndFinished). The
	// app puts the session in «Needs you».
	EffectTurnFinished Effect = iota + 1
	// EffectClearAwaitingReply: the agent took a new turn, or a closed or
	// restarted agent has no reply pending.
	EffectClearAwaitingReply
)

func (e Effect) String() string {
	switch e {
	case EffectTurnFinished:
		return "turnFinished"
	case EffectClearAwaitingReply:
		return "clearAwaitingReply"
	}
	return fmt.Sprintf("effect(%d)", int(e))
}

// Result is the outcome of one transition.
type Result struct {
	State   State
	Context Context
	Effects []Effect
	// Closed are the requests the transition closed, with their outcome.
	Closed []Closed
}

// Closed is a request that left the queue, and how it ended: the engine's
// answer, the provider's report (allowed, denied, or closed when the
// provider does not know how), or denied by a cancel or the end of the
// session. Only a denial marks the turn Denied.
type Closed struct {
	Pending
	Outcome koewire.ChatPermissionOutcome
	// OptionID is the option the engine's answer chose ("" when none did).
	OptionID string
}

// Transition is the pure transition table: the state, context and effects
// that follow event in state. ok is false when the event is not handled in
// that state; the session layer logs it.
//
// The pending queue decides awaitingPermission: an active session with an
// open request awaits it, whatever the table's row says, and one whose last
// request closed goes on with its turn (processing) or, when the turn ended
// meanwhile, waits for the user (ready).
func Transition(state State, ev Input, ctx Context) (res Result, ok bool) {
	next, update, ok := table(state, ev, ctx)
	if !ok {
		return Result{}, false
	}
	c := ctx.clone()
	if update != nil {
		c = update(c)
	}
	switch {
	case len(c.Pending) > 0 && next.IsActive():
		next = StateAwaitingPermission
	case len(c.Pending) == 0 && next == StateAwaitingPermission:
		next = turnOrIdle(c)
	}
	next, c = runQueuedClear(ctx, ev, next, c)
	cl := closed(ctx, c, ev)
	switch {
	case !ctx.Turn.Open:
	case ev.Kind == EvToolFinished && ev.ToolSucceeded:
		// Only a successful main-thread call proves progress. A reply
		// alone can be the agent explaining why it stopped.
		c.Turn.AutoDenied = false
	case ev.Kind == EvUserCancelled:
		// The user cancelled the turn: it ends interrupted, whatever its
		// requests' answers (the cancel's own closes are denials too) and
		// whatever failure it reports.
		c.Turn.Denied = false
		c.Turn.Cancelled = true
	case slices.ContainsFunc(cl, func(x Closed) bool { return x.Outcome == koewire.ChatPermissionOutcomeDenied }):
		c.Turn.Denied = true
	}
	if ctx.Turn.Open && !c.Turn.Open && ev.Kind == EvProcessingFinished && ev.Error != "" {
		c.Turn = c.Turn.failed(ev)
	}
	return Result{State: next, Context: c, Effects: effects(ctx, c, next, ev), Closed: cl}, true
}

// runQueuedClear is where a session with a /clear queued behind the
// agent's work goes once that work is over. The CLI runs its queued input
// after work it ended itself (a turn's Stop, a compaction that finished),
// and after a request closed with no turn open, so from that end the
// session restarts in place (as with a /clear typed while idle) and holds
// its input until the new conversation starts. Work the user interrupted
// drops the record and leaves the session idle: the CLI's handling of
// input queued behind an interrupt is not measured, and if it does run the
// /clear, its SessionEnd restarts the session as any /clear's does. A
// turn's end says whether it was interrupted (interrupted, dropped, its
// prompt never sent); with no turn open (a /compact typed while idle) the
// cancel itself interrupts the work, so the record goes with the cancel,
// whatever the session does until it is idle (a subagent's request, the
// compaction's end).
func runQueuedClear(before Context, ev Input, next State, c Context) (State, Context) {
	if !c.ClearQueued {
		return next, c
	}
	cancelled := !before.Turn.Open && ev.Kind == EvUserCancelled
	interrupted := before.Turn.Open && !c.Turn.Open && c.Turn.End != TurnEndFinished
	switch {
	case cancelled, interrupted:
		c.ClearQueued = false
	case next == StateReady:
		c.ClearQueued, c.ClearTyped = false, true
		return StateRestarting, c
	}
	return next, c
}

// queueClear records a /clear sent while the agent works (ClearQueued).
func queueClear(c Context) Context {
	c.ClearQueued = true
	return c
}

func closed(before, after Context, ev Input) []Closed {
	var out []Closed
	for _, p := range before.Pending {
		if after.pendingIndex(p.ToolUseID) >= 0 {
			continue
		}
		outcome := koewire.ChatPermissionOutcomeDenied
		optionID := ""
		if ev.Kind == EvPermissionResponded && ev.ToolUseID == p.ToolUseID {
			optionID = ev.OptionID
		}
		switch {
		case ev.Kind == EvPermissionResolved && ev.ToolUseID == p.ToolUseID:
			outcome = ev.Outcome
		case ev.Kind == EvPermissionResponded && ev.Granted && ev.Always:
			outcome = koewire.ChatPermissionOutcomeAllowedAlways
		case ev.Kind == EvPermissionResponded && ev.Granted:
			outcome = koewire.ChatPermissionOutcomeAllowed
		}
		out = append(out, Closed{Pending: p, Outcome: outcome, OptionID: optionID})
	}
	return out
}

// effects derives the side effects of a transition from the turn record:
// «turn finished» when the transition closed a main turn the agent ended,
// whatever state it left the session in; «clear awaiting reply» when the
// agent took a new prompt or began a turn of its own (takesPrompt: a
// background turn too), so that the end of each turn is an event of its
// own, dated anew, and when the agent closed or restarts.
func effects(before, after Context, to State, ev Input) []Effect {
	var out []Effect
	if before.Turn.Open && !after.Turn.Open && after.Turn.End == TurnEndFinished {
		out = append(out, EffectTurnFinished)
	}
	if takesPrompt(ev) || to == StateEnded || to == StateRestarting {
		out = append(out, EffectClearAwaitingReply)
	}
	return out
}

type ctxUpdate func(Context) Context

// then chains updates, left to right.
func then(us ...ctxUpdate) ctxUpdate {
	return func(c Context) Context {
		for _, u := range us {
			if u != nil {
				c = u(c)
			}
		}
		return c
	}
}

func withTool(name string) ctxUpdate {
	return func(c Context) Context { c.CurrentTool = name; return c }
}

// enqueue adds ev's request at the end of the queue.
func enqueue(ev Input) ctxUpdate {
	p := Pending{RequestID: ev.RequestID, ToolUseID: ev.ToolUseID, ToolCallID: ev.ToolCallID, Kind: ev.Holder, Tool: ev.Tool, Message: ev.Message,
		AllowAlways: ev.AllowAlways, Options: ev.Options, Question: ev.Question, SubagentID: ev.SubagentID, Signal: ev.Signal}
	return func(c Context) Context {
		c.Pending = append(c.Pending, p)
		return c
	}
}

// dequeue removes the request toolUseID.
func dequeue(toolUseID string) ctxUpdate {
	return func(c Context) Context {
		c.Pending = slices.DeleteFunc(c.Pending, func(p Pending) bool { return p.ToolUseID == toolUseID })
		return c
	}
}

// cancelRequests closes the requests a cancel ends: the main thread's,
// and the engine's own questions. A background subagent's request stays
// open: the interrupt stops the main turn, not the subagent, which goes on
// waiting for its answer (the provider keeps it open too), and its own
// close ends it (its answer, its refusal, its stop).
func cancelRequests(c Context) Context {
	c.Pending = slices.DeleteFunc(c.Pending, func(p Pending) bool { return p.Kind != PendingAgent || p.SubagentID == "" })
	return c
}

// resetCtx is a fresh context. The last turn stays readable, closed, so
// «current or last turn» still answers.
func resetCtx(c Context) Context {
	t := c.Turn
	if t.Open {
		t.Open, t.End = false, TurnEndSessionEnded
	}
	return Context{Turn: t}
}

// openTurn opens a new turn from ev (the agent confirmed it unless the
// engine is typing its prompt). A background turn is mixed from the start:
// the user did not open it.
func openTurn(ev Input, confirmed, output bool) ctxUpdate {
	return func(c Context) Context {
		origin := ev.Origin
		if origin == "" {
			origin = koewire.TurnOriginUser
		}
		c.Turn = Turn{Open: true, Origin: origin, Mixed: origin == koewire.TurnOriginBackground, Provenance: ev.Provenance, At: ev.At,
			PromptID: ev.PromptID, PromptText: ev.PromptText, Confirmed: confirmed, Output: output}
		if confirmed && ev.Kind == EvProcessingStarted {
			// The agent's own start names the prompt it took.
			c.Turn.took(ev.PromptID)
		}
		return c
	}
}

// agentWorks records the agent's evidence of the open turn (output: it
// showed something); a closed turn is opened, confirmed, by it. A
// background start (BackgroundTurnStarted) marks the turn mixed, and an
// open turn keeps its origin.
func agentWorks(ev Input, output bool) ctxUpdate {
	return func(c Context) Context {
		if ev.Kind == EvProcessingStarted && (ev.PromptID != "" || ev.PromptText != "") {
			c.LeftInBox = false
		}
		if !c.Turn.Open {
			c = openTurn(ev, true, output)(c)
		} else {
			c.Turn.Confirmed = true
			c.Turn.Output = c.Turn.Output || output
			if ev.Kind == EvProcessingStarted {
				c.Turn.named(ev.PromptID, ev.PromptText)
				c.Turn.took(ev.PromptID)
			}
		}
		if ev.Kind == EvProcessingStarted && ev.Origin == koewire.TurnOriginBackground {
			c.Turn.Mixed = true
			c = withProvenance(c, ev.Provenance)
		}
		return c
	}
}

// acceptPrompt records the agent's report of the prompt it took: the open
// turn is confirmed, named after the prompt when it was not yet (one typed
// in the terminal), and takes the provenance the engine knew it by.
func acceptPrompt(ev Input) ctxUpdate {
	return func(c Context) Context {
		c.Turn.Confirmed = true
		if c.Turn.PromptID == "" && c.Turn.PromptText == "" {
			c.Turn.PromptID, c.Turn.PromptText = ev.PromptID, ev.PromptText
		}
		c.Turn.named(ev.PromptID, ev.PromptText)
		c.Turn.took(ev.PromptID)
		c.LeftInBox = false
		return withProvenance(c, ev.Provenance)
	}
}

// withProvenance gives the open turn the provenance of a prompt the agent
// accepted within it. A turn that has none yet (the engine's typing or the
// agent's start opened it) takes it; one that has keeps it, and a prompt of
// another origin marks it mixed: someone else spoke within it.
func withProvenance(c Context, prov provenance.Origin) Context {
	switch {
	case c.Turn.Provenance == (provenance.Origin{}):
		c.Turn.Provenance = prov
	case c.Turn.Provenance != prov:
		c.Turn.Mixed = true
	}
	return c
}

// lateHook reports whether ev, the agent's start of a prompt's turn
// arriving in ready, is the hook of the last turn: that turn ended before
// the agent confirmed it (cancelled, dropped or never sent), and ev names
// its prompt. It needs no clock: the turn record says whose hook it is.
func lateHook(ev Input, ctx Context) bool {
	return !ctx.Turn.Confirmed && lastTurnsPrompt(ev, ctx)
}

// lastTurnsPrompt reports whether ev names the prompt of the last turn,
// closed by a cancel, a drop or a prompt never sent.
func lastTurnsPrompt(ev Input, ctx Context) bool {
	t := ctx.Turn
	if t.Open || (ev.PromptID == "" && ev.PromptText == "") {
		return false
	}
	switch t.End {
	case TurnEndInterrupted, TurnEndDropped, TurnEndNotSent:
		return t.isPrompt(ev.PromptID, ev.PromptText)
	}
	return false
}

// takenLate reports whether ev, the agent's start of a prompt's turn
// arriving in ready, is of the last turn's prompt, on which the engine had
// given up (TurnEndUnacknowledged).
func takenLate(ev Input, ctx Context) bool {
	return !ctx.Turn.Open && ctx.Turn.End == TurnEndUnacknowledged && ctx.Turn.isPrompt(ev.PromptID, ev.PromptText)
}

// reopenTurn opens the last turn again, as the one it was: the agent took
// its prompt late.
func reopenTurn(ev Input) ctxUpdate {
	return func(c Context) Context {
		c.Turn.Open, c.Turn.End, c.Turn.At = true, "", ev.At
		return c
	}
}

// confirmLast marks the last turn confirmed: its late hook arrived, and it
// stays closed.
func confirmLast(c Context) Context {
	c.Turn.Confirmed = true
	return c
}

// endTurn closes the open turn with end.
func endTurn(end TurnEnd) ctxUpdate {
	return func(c Context) Context {
		if c.Turn.Open {
			c.Turn.Open, c.Turn.End = false, end
		}
		return c
	}
}

// interruptedEnd is how EvTurnInterrupted ends a turn.
func interruptedEnd(ev Input) TurnEnd {
	if ev.Dropped {
		return TurnEndDropped
	}
	return TurnEndInterrupted
}

// Some terminal agents only name their conversation in the first
// submit hook, after the editor announced readiness without an ID.
func firstConversationID(ev Input, ctx Context) bool {
	return ctx.AgentSessionID == "" && ev.AgentSessionID != "" && ev.Source == ""
}

// newConversationEndsTurn reports whether ev, the agent's conversation
// starting while the session processes, ends the open turn as not sent:
// a new conversation of the agent (another id: a /clear, a /resume typed
// in its terminal) never takes the prompt the engine typed and the agent
// has not confirmed, and nothing else would end that turn. Two starts are
// no new conversation, and the turn goes on: a compaction's (source
// compact), whose conversation goes on and whose summary may come turns
// later; and one of the conversation the session already runs (the same
// id), which the agent reports again in the same process (Claude Code
// restarts its renderer, and sends SessionStart again, once the user
// answered its fullscreen renderer's offer), whose input box may already
// hold the prompt. The session's chat item of the prompt follows this
// (live.go).
func newConversationEndsTurn(ev Input, ctx Context) bool {
	return ctx.Turn.Open && !ctx.Turn.Confirmed && ev.Source != provider.SourceCompact &&
		ev.AgentSessionID != ctx.AgentSessionID && !firstConversationID(ev, ctx)
}

// notSentEnds reports whether EvPromptNotSent ends the open turn: the agent
// runs none, or the turn is that prompt's and the agent never took it.
func notSentEnds(ev Input, ctx Context) bool {
	if !ctx.Turn.Open {
		return false
	}
	return ev.NoTurn || (!ctx.Turn.Confirmed && ctx.Turn.isPrompt(ev.PromptID, ev.PromptText))
}

// notSentEnd is how EvPromptNotSent ends the turn: refused when the
// provider refused the typing, else not sent.
func notSentEnd(ev Input) TurnEnd {
	if ev.Refused {
		return TurnEndRefused
	}
	return TurnEndNotSent
}

// unacknowledgedEnds is the update of EvPromptUnacknowledged: it ends the
// open turn when it is that prompt's and the agent gave no sign of work in
// it; nil when it ends nothing. One the user cancelled ends interrupted,
// and the late hook of its prompt opens nothing.
func unacknowledgedEnds(ev Input, ctx Context) ctxUpdate {
	if !ctx.Turn.Open || ctx.Turn.Confirmed || !ctx.Turn.isPrompt(ev.PromptID, ev.PromptText) {
		return nil
	}
	end := TurnEndUnacknowledged
	if ctx.Turn.Cancelled {
		end = TurnEndInterrupted
	}
	return then(withTool(""), endTurn(end), func(c Context) Context { c.LeftInBox = true; return c })
}

// leftInBox records that part of the prompt of ev stays in the input box.
func leftInBox(ev Input) ctxUpdate {
	return func(c Context) Context {
		c.LeftInBox = c.LeftInBox || ev.Left
		return c
	}
}

// markMixed marks the open turn: something not the user's spoke in it.
func markMixed(c Context) Context {
	if c.Turn.Open {
		c.Turn.Mixed = true
	}
	return c
}

// turnOrIdle is where a session goes once its last request or a compaction
// is over and the agent goes on: the main turn's work, or idle when none is
// open (a subagent asked after the main turn ended, the turn ended while a
// request was open, /compact while idle).
func turnOrIdle(ctx Context) State {
	if ctx.Turn.Open {
		return StateProcessing
	}
	return StateReady
}

// table is the body of the transition table, state by state: every busy state
// handles a cancel, a permission request, the end of turn, the interrupted
// end and the subagent events.
func table(state State, ev Input, ctx Context) (State, ctxUpdate, bool) {
	// Engine addition: subagents and peer messages only update the
	// context, in any active state, without a state change.
	switch ev.Kind {
	case EvSubagentStarted, EvSubagentStopped:
		if !state.IsActive() || ev.SubagentID == "" {
			return "", nil, false
		}
		id := ev.SubagentID
		if ev.Kind == EvSubagentStarted {
			return state, func(c Context) Context {
				if !slices.Contains(c.ActiveSubagentIDs, id) {
					c.ActiveSubagentIDs = append(c.ActiveSubagentIDs, id)
				}
				return c
			}, true
		}
		return state, func(c Context) Context {
			c.ActiveSubagentIDs = slices.DeleteFunc(c.ActiveSubagentIDs, func(s string) bool { return s == id })
			c.BackgroundIDs = slices.DeleteFunc(c.BackgroundIDs, func(s string) bool { return s == id })
			return c
		}, true
	case EvBackgroundListed:
		if !state.IsActive() {
			return "", nil, false
		}
		ids := slices.Clone(ev.Background)
		return state, func(c Context) Context { c.BackgroundIDs = ids; return c }, true
	case EvAutoModeDenied:
		// It never opens a turn: it marks the open one.
		if !ctx.Turn.Open {
			return "", nil, false
		}
		return state, func(c Context) Context { c.Turn.AutoDenied = true; return c }, true
	case EvSessionFailed:
		// The agent's failure of its open turn: the turn records it and
		// goes on until its end (ended failed: turnEndedOf). From
		// starting it is the failed start, below.
		if ctx.Turn.Open && state != StateStarting {
			return state, func(c Context) Context { c.Turn = c.Turn.failed(ev); return c }, true
		}
	case EvPeerMessage:
		// It never opens a turn: it marks the open one, if any.
		if !state.IsActive() {
			return "", nil, false
		}
		return state, markMixed, true
	case EvPromptAccepted:
		// The agent's report of the prompt it took never opens a turn (its
		// start does): it confirms the open one, or, from ready, the last
		// turn whose late hook it is.
		switch {
		case state.IsActive() && ctx.Turn.Open:
			return state, acceptPrompt(ev), true
		case state == StateReady && lastTurnsPrompt(ev, ctx):
			// The report that follows the late hook's start.
			return StateReady, confirmLast, true
		}
		return "", nil, false
	case EvClearNotSent:
		// A /clear sent while the agent worked never reached it: nothing
		// waits for it any more. (Sent while idle, the session restarts in
		// place, and its row handles it.)
		if state.IsActive() && ctx.ClearQueued {
			return state, func(c Context) Context { c.ClearQueued = false; return c }, true
		}
	case EvPromptAbsorbed:
		// The running turn took a prompt written while it worked: it is
		// one of the turn's prompts (its turn_ended lists it). With no turn
		// open there is nothing to take it.
		if !state.IsActive() || !ctx.Turn.Open || ev.PromptID == "" {
			return "", nil, false
		}
		id, prov := ev.PromptID, ev.Provenance
		return state, func(c Context) Context {
			c.Turn.took(id)
			if prov != (provenance.Origin{}) {
				c = withProvenance(c, prov)
			}
			return c
		}, true
	case EvSessionEnded:
		switch state {
		case StateStarting:
			return StateDisconnected, resetCtx, true
		case StateDisconnected, StateEnded:
			return "", nil, false
		}
		if ev.Restart {
			// The agent ends its conversation to start a new one in the same
			// process: the turn closes and nothing waits any more, but the
			// session runs on, holding input until the new one starts.
			return StateRestarting, resetCtx, true
		}
		// The agent's session ended or its process exited, in any active
		// state (or while restarting): the turn closes and nothing waits
		// any more.
		return StateEnded, resetCtx, true
	}

	// The pending queue's own inputs. Only a request's own close takes it
	// out of the queue: the engine's answer to it, the provider's report of
	// it, a cancel, the end of the session. Nothing else the agent does
	// closes one. A request that closes or is answered in part while the
	// session is not active (restarting: a background subagent's, open when
	// the engine typed /clear) only changes the queue: the session keeps its
	// state, and takes no input before the new conversation starts.
	queued := StateAwaitingPermission
	if !state.IsActive() {
		queued = state
	}
	switch ev.Kind {
	case EvPermissionRequested:
		if !state.IsActive() || ctx.pendingIndex(ev.ToolUseID) >= 0 {
			// Not running, or reported twice while open: the queue never
			// holds an id twice.
			return "", nil, false
		}
		if state == StateReady && ev.SubagentID == "" && !ctx.Turn.Open {
			// Claude Code protocol: ExitPlanMode's permission after
			// «continue with clear», with no UserPromptSubmit. (A background
			// subagent asking after the main turn ended opens no turn.)
			return StateAwaitingPermission, then(agentWorks(ev, true), enqueue(ev)), true
		}
		return StateAwaitingPermission, then(mainOutput(ev), enqueue(ev)), true
	case EvPermissionResponded:
		// The engine answered the request: it closes, and the agent goes on
		// with its turn (a refused tool is the agent's to end it).
		if ctx.pendingIndex(ev.ToolUseID) < 0 {
			return "", nil, false
		}
		return queued, dequeue(ev.ToolUseID), true
	case EvPermissionResolved:
		// The provider reports that the agent's request closed (answered in
		// its terminal or elsewhere, refused, ended with the turn). One the
		// engine answered, or one the engine holds, is not the provider's.
		if p, ok := ctx.Find(ev.ToolUseID); !ok || p.Kind != PendingAgent || ev.Outcome == "" {
			return "", nil, false
		}
		return queued, dequeue(ev.ToolUseID), true
	case EvQuestionAnswered:
		i := ctx.pendingIndex(ev.ToolUseID)
		if i < 0 || ev.Question == nil {
			return "", nil, false
		}
		q := ev.Question
		return queued, func(c Context) Context {
			c.Pending[i].Question = q
			return c
		}, true
	}

	if state == StateAwaitingPermission {
		return awaiting(ev, ctx)
	}

	switch state {
	case StateDisconnected:
		if ev.Kind == EvStartSession {
			return StateStarting, nil, true
		}

	case StateStarting:
		switch ev.Kind {
		case EvSessionConnected:
			id := ev.AgentSessionID
			return StateReady, func(c Context) Context { c.AgentSessionID = id; return c }, true
		case EvSessionFailed:
			return StateDisconnected, nil, true
		}

	case StateReady:
		switch ev.Kind {
		case EvUserPromptSubmitted:
			// The engine typed a prompt: the turn opens now, before the
			// agent's hook confirms it.
			return StateProcessing, openTurn(ev, false, false), true
		case EvProcessingStarted:
			if lateHook(ev, ctx) {
				// The hook of the prompt whose turn was cancelled or never
				// sent, arriving after that turn ended: it is that turn's
				// own, and it opens nothing, however late it comes.
				return StateReady, confirmLast, true
			}
			if takenLate(ev, ctx) {
				return StateProcessing, then(reopenTurn(ev), agentWorks(ev, false)), true
			}
			// Claude Code protocol: a prompt typed in the agent's terminal,
			// or a peer message the transcript shows reaching an idle
			// session, starts a turn the engine did not type.
			return StateProcessing, agentWorks(ev, false), true
		case EvToolStarted:
			// Claude Code protocol: plan mode's «continue with clear» starts
			// work with no UserPromptSubmit, straight with a main-thread tool.
			return StateProcessing, then(agentWorks(ev, true), withTool(ev.Tool)), true
		case EvCompactingStarted:
			// A compaction with no turn open (/compact typed in the
			// terminal): it ends back in ready.
			return StateCompacting, nil, true
		case EvClearSent:
			// The engine sends /clear: no input goes until the new
			// conversation starts, so nothing is typed into a CLI still
			// clearing.
			return StateRestarting, func(c Context) Context { c.ClearTyped = true; return c }, true
		}

	case StateProcessing:
		switch ev.Kind {
		case EvProcessingStarted:
			// The agent's own start of the turn the engine typed (its prompt
			// hook): the turn is confirmed.
			return StateProcessing, agentWorks(ev, false), true
		case EvProcessingFinished:
			return StateReady, then(withTool(""), endTurn(TurnEndFinished)), true
		case EvCompactingStarted:
			return StateCompacting, nil, true
		case EvToolStarted:
			return StateProcessing, then(agentWorks(ev, true), withTool(ev.Tool)), true
		case EvToolFinished:
			return StateProcessing, withTool(""), true
		case EvResponseReceived:
			return StateProcessing, agentWorks(ev, true), true
		case EvUserCancelled:
			return StateCancelling, withTool(""), true
		case EvTurnInterrupted:
			return StateReady, then(withTool(""), endTurn(interruptedEnd(ev))), true
		case EvPromptNotSent:
			if notSentEnds(ev, ctx) {
				return StateReady, then(withTool(""), endTurn(notSentEnd(ev)), leftInBox(ev)), true
			}
		case EvPromptUnacknowledged:
			if end := unacknowledgedEnds(ev, ctx); end != nil {
				return StateReady, end, true
			}
		case EvClearSent:
			// The CLI runs the /clear after the turn (runQueuedClear).
			return StateProcessing, queueClear, true
		case EvSessionConnected:
			if firstConversationID(ev, ctx) {
				return StateProcessing, func(c Context) Context { c.AgentSessionID = ev.AgentSessionID; return c }, true
			}
			if newConversationEndsTurn(ev, ctx) {
				id := ev.AgentSessionID
				return StateReady, then(withTool(""), endTurn(TurnEndNotSent), func(c Context) Context { c.AgentSessionID = id; return c }), true
			}
		}

	case StateCompacting:
		switch ev.Kind {
		case EvCompactingFinished:
			// Back to what the compaction interrupted: the turn, or idle.
			return turnOrIdle(ctx), nil, true
		case EvProcessingFinished:
			return StateReady, then(withTool(""), endTurn(TurnEndFinished)), true
		case EvUserCancelled:
			return StateCancelling, withTool(""), true
		case EvProcessingStarted:
			// The agent starts a turn while a summary is written in the
			// background.
			return StateProcessing, agentWorks(ev, false), true
		case EvToolStarted:
			// A tool means compacting ended implicitly.
			return StateProcessing, then(agentWorks(ev, true), withTool(ev.Tool)), true
		case EvToolFinished:
			return turnOrIdle(ctx), withTool(""), true
		case EvResponseReceived:
			return StateProcessing, agentWorks(ev, true), true
		case EvTurnInterrupted:
			return StateReady, then(withTool(""), endTurn(interruptedEnd(ev))), true
		case EvPromptNotSent:
			if notSentEnds(ev, ctx) {
				return StateReady, then(withTool(""), endTurn(notSentEnd(ev)), leftInBox(ev)), true
			}
		case EvPromptUnacknowledged:
			// The compaction goes on, with no turn to go back to.
			if end := unacknowledgedEnds(ev, ctx); end != nil {
				return StateCompacting, end, true
			}
		case EvClearSent:
			// The CLI runs the /clear after the compaction, or after the
			// turn it is part of (runQueuedClear).
			return StateCompacting, queueClear, true
		}

	case StateCancelling:
		switch ev.Kind {
		case EvUserCancelled:
			// Cancelled again: the interrupt was sent again, the turn still
			// waits for the agent's end.
			return StateCancelling, nil, true
		case EvProcessingFinished:
			// The turn finished before the interrupt took effect: it ends as
			// a finished turn.
			return StateReady, then(withTool(""), endTurn(TurnEndFinished)), true
		case EvTurnInterrupted:
			return StateReady, then(withTool(""), endTurn(interruptedEnd(ev))), true
		case EvPromptNotSent:
			if notSentEnds(ev, ctx) {
				return StateReady, then(withTool(""), endTurn(notSentEnd(ev)), leftInBox(ev)), true
			}
		case EvPromptUnacknowledged:
			if end := unacknowledgedEnds(ev, ctx); end != nil {
				return StateReady, end, true
			}
		case EvProcessingStarted:
			// The interrupt is still taking effect: the same turn.
			return StateCancelling, agentWorks(ev, false), true
		case EvToolStarted:
			return StateCancelling, then(agentWorks(ev, true), withTool(ev.Tool)), true
		case EvToolFinished:
			return StateCancelling, withTool(""), true
		case EvResponseReceived:
			return StateCancelling, agentWorks(ev, true), true
		case EvCompactingFinished:
			// The compaction the cancel interrupted ended. With no turn
			// open (/compact typed while idle) nothing else will end the
			// cancel: no turn sends a Stop, so the session is idle. An open
			// turn still waits for the agent's end.
			if !ctx.Turn.Open {
				return StateReady, withTool(""), true
			}
			return StateCancelling, nil, true
		case EvClearSent:
			// The CLI runs the /clear after the turn, if the turn finishes
			// (runQueuedClear). With no turn open the cancel already
			// interrupted the work it would wait for: nothing is queued.
			if !ctx.Turn.Open {
				return StateCancelling, nil, true
			}
			return StateCancelling, queueClear, true
		}

	case StateRestarting:
		switch ev.Kind {
		case EvSessionConnected:
			// The new conversation started (Claude Code's SessionStart of
			// source clear or resume, a server agent's new thread).
			id := ev.AgentSessionID
			return StateReady, func(c Context) Context { c.AgentSessionID, c.ClearTyped = id, false; return c }, true
		case EvClearNotSent:
			// The /clear never reached the agent, whose conversation goes on.
			if ctx.ClearTyped {
				return StateReady, func(c Context) Context { c.ClearTyped = false; return c }, true
			}
		}

	case StateEnded:
		switch ev.Kind {
		case EvStartSession:
			return StateStarting, resetCtx, true
		case EvSessionConnected:
			// An agent that started a new conversation in the same process
			// after ending its own without saying it restarts (a SessionEnd
			// of another reason, then a SessionStart).
			id := ev.AgentSessionID
			return StateReady, func(c Context) Context { c.AgentSessionID = id; return c }, true
		}
	}
	return "", nil, false
}

// awaiting is the row of awaitingPermission for every input but the queue's
// own: the agent's activity goes on while requests are open (a parallel
// tool, its text, a compaction, the end of its turn) and updates the turn
// as it would without them (the row of processing while the turn is open,
// of ready when it ended), never the queue; Transition keeps the session
// awaiting while the queue is not empty. A cancel closes the main thread's
// requests (cancelRequests): the turn waits for the agent's end in
// cancelling, or, with no turn open, the session is idle. A background
// subagent's request stays open, and keeps the session awaiting.
func awaiting(ev Input, ctx Context) (State, ctxUpdate, bool) {
	switch ev.Kind {
	case EvUserCancelled:
		if !ctx.Turn.Open {
			return StateReady, then(cancelRequests, withTool("")), true
		}
		return StateCancelling, then(cancelRequests, withTool("")), true
	case EvCompactingStarted, EvCompactingFinished:
		// A summary written while a request is open: nothing to change.
		return StateAwaitingPermission, nil, true
	}
	return table(turnOrIdle(ctx), ev, ctx)
}

// mainOutput records a main-thread permission request as the open turn's
// output; a subagent's changes no turn.
func mainOutput(ev Input) ctxUpdate {
	if ev.SubagentID != "" {
		return nil
	}
	return func(c Context) Context {
		if c.Turn.Open {
			c.Turn.Confirmed, c.Turn.Output = true, true
		}
		return c
	}
}
