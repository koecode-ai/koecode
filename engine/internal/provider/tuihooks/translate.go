// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Translator turns the hooks of one session into provider events. It is a
// mapping: a hook's events depend only on that hook, never on earlier
// hooks. The session pairs a permission request with its tool call
// (Requests), and the session's state machine alone decides whether a
// turn is open, compacting or cancelling, and what a hook means in that
// state.
//
// It maps the hook names agents share, which Claude Code's schema set and
// others follow. What their bodies mean beyond the common fields (the
// agent's tools, the messages it injects as prompts, its error codes) is
// the agent's (Translation); a hook only one agent has goes to the agent's
// own translation (Translation.OwnHooks).
//
// Nothing here assumes how a turn opens or ends: a turn may open with no
// UserPromptSubmit and end with no Stop, and a Notification is only
// reported, whatever its type, since an agent may notify that it is idle
// in the middle of a turn. The session decides from the events.
type Translator struct {
	Translation
	// Cwd is the session's folder: files_modified paths are relative to
	// it.
	Cwd string
	// Pairing is how the agent's calls are known (Pairing.CallID): the id
	// its tool events carry.
	Pairing Pairing
	// RestartEnds are the SessionEnd reasons that end the conversation for
	// an in-place restart (Restarts.Ends), whose SessionStart follows in
	// the same process: the agent did not stop.
	RestartEnds []string
}

// Translation is how one agent's hooks read, for the translator. Every
// value may be left zero: the hook is then read by its common fields only.
type Translation struct {
	// Launch reads a structured child launch result, when supplied.
	Launch func(json.RawMessage) *provider.BackgroundTask
	// FailureCauses are the external causes of StopFailure's error codes:
	// the session's block reason (any other code: a block without one).
	FailureCauses map[string]provider.ExternalCause
	// Prompt reads a UserPromptSubmit's prompt; nil: the person's prompt,
	// as the hook gives it.
	Prompt func(prompt string) Prompt
	// Permission is a permission request's text, from the agent's message
	// or its call; nil: the message, or that the tool needs permission.
	Permission func(tool string, input json.RawMessage, message string) koewire.Text
	// Question is the question a permission request asks, nil for one that
	// is no question.
	Question func(tool string, input json.RawMessage) *koewire.Question
	// Diff is the change a tool's result shows, nil for none, its path
	// through provider.RelPath against cwd.
	Diff func(cwd, tool string, input, response json.RawMessage) *koewire.Diff
	// Files are the files a tool's success changed, their paths relative
	// to cwd.
	Files func(cwd, tool string, input json.RawMessage, diff *koewire.Diff) []koewire.FileChange
	// Kind is what a call of tool does, from the agent's one table, which
	// its history reads too; nil: the chat shows no kind.
	Kind func(tool string) koewire.ChatToolKind
	// Locations are the files a call works on, read from structured fields
	// of its input, their paths as the agent gave them (the session places
	// them); nil, or none: the call names no file.
	Locations func(tool string, input json.RawMessage) []koewire.ToolLocation
	// Output is what a finished call printed, read from structured fields
	// of its result, whole (the session cuts its tail); nil, or nil for
	// the call: none.
	Output func(tool string, response json.RawMessage) *provider.CommandOutput
	// Plan reads a call of the agent's plan tool: ok when tool is that
	// tool, whose calls are the turn's plan, not calls the chat shows. Its
	// start is an EvPlan with the entries, under the call's id (nil
	// entries: unreadable, no EvPlan); its end is a bare hook event. nil:
	// the agent has no plan tool.
	Plan func(tool string, input json.RawMessage) (entries []koewire.ChatPlanEntry, ok bool)
	// OwnHooks translates the hooks of a name this translator does not
	// map, which only this agent has; nil, or no event, and such a hook is
	// a bare event the session only logs.
	OwnHooks func(ev HookEvent, mk MakeEvent) []provider.Event
}

// Prompt is what a prompt the agent took is, as its provider reads it.
type Prompt struct {
	// Text is the prompt as the agent took it, unwrapped of anything the
	// engine's typing wrapped it in.
	Text string
	// Background: a message the agent opens a turn for on its own, not
	// the person's prompt (EvBackgroundTurnStarted).
	Background bool
	// Peer is the message shown as another sender's, nil when the agent's
	// own channel shows it (Background only).
	Peer *PeerPrompt
}

// PeerPrompt is a prompt shown as another sender's message.
type PeerPrompt struct {
	Kind koewire.ChatPeerKind
	// Body is what to show; From is the sender's name, when there is one.
	Body, From string
}

// MakeEvent makes an event of the hook being translated.
type MakeEvent func(provider.EventKind) provider.Event

// Translate returns the events of one accepted hook, in order. Every event
// carries the hook's name and body; the first one that has no kind of its
// own is a bare hook event (Kind 0) so the session can still log it.
func (t *Translator) Translate(ev HookEvent) []provider.Event {
	base := provider.Event{Time: time.Now(), AgentSessionID: ev.SessionID, HookName: ev.HookEventName, Raw: ev.Raw}
	mk := func(kind provider.EventKind) provider.Event {
		e := base
		e.Kind = kind
		return e
	}
	var out []provider.Event
	switch ev.HookEventName {
	case "SessionStart":
		out = sessionStart(ev, mk)
	case "SessionEnd":
		// A conversation that ends to start the next one in the same
		// process (its SessionStart, which the session filter adopts:
		// Restarts): the agent did not stop.
		e := mk(provider.EvEnded)
		e.Reason = ev.Reason
		e.Restart = slices.Contains(t.RestartEnds, ev.Reason)
		out = append(out, e)
	case "Stop":
		// A Stop ends the turn, also after a PreCompact: an automatic
		// compaction may run in the background, PreCompact coming when the
		// summary starts, the turn going on (its tools and its Stop), and
		// PostCompact only when the summary is applied, maybe turns later.
		// A late PostCompact then changes
		// nothing. Its background_tasks is the work that runs on and wakes
		// the agent when it ends.
		end := mk(provider.EvProcessingFinished)
		end.Background, end.BackgroundKnown = ev.Running()
		out = append(out, end)
	case "StopFailure":
		out = t.stopFailure(ev, mk)
	case "UserPromptSubmit":
		out = t.promptSubmitted(ev, mk)
	case "PreCompact", "PostCompact":
		// Only the session's state machine keeps the compaction: it ends
		// with PostCompact, the turn's next tool, reply or permission, a
		// cancel, or the turn's Stop. A subagent's compaction is not the
		// session's.
		if ev.AgentID == "" {
			kind := provider.EvCompactingStarted
			if ev.HookEventName == "PostCompact" {
				kind = provider.EvCompactingFinished
			}
			out = append(out, mk(kind))
		}
	case "PreToolUse":
		out = t.toolStarted(ev, mk)
	case "PostToolUse", "PostToolUseFailure":
		out = t.toolFinished(ev, mk)
	case "PermissionDenied":
		out = t.permissionDenied(ev, mk)
	case "PermissionRequest":
		out = t.permissionRequested(ev, mk)
	case "Notification":
		e := mk(provider.EvNotification)
		e.Message, e.Source = ev.Message, ev.NotificationType
		out = append(out, e)
	case "SubagentStart":
		if ev.AgentID != "" {
			e := mk(provider.EvSubagentStarted)
			e.SubagentID, e.Source = ev.AgentID, ev.AgentType
			out = append(out, e)
		}
	case "SubagentStop":
		if ev.AgentID != "" {
			e := mk(provider.EvSubagentStopped)
			e.SubagentID = ev.AgentID
			out = append(out, e)
		}
	default:
		if t.OwnHooks != nil {
			out = t.OwnHooks(ev, mk)
		}
	}
	if len(out) == 0 {
		out = append(out, base)
	}
	return out
}

// The per-hook steps of Translate.

// sessionStart reports the session's start; a SessionStart of source
// compact is also the end of a compaction, whatever the session believes:
// the state machine decides what it ends.
func sessionStart(ev HookEvent, mk MakeEvent) []provider.Event {
	e := mk(provider.EvStarted)
	e.Source, e.Model, e.TranscriptPath = ev.Source, ev.Model, ev.TranscriptPath
	out := []provider.Event{e}
	if ev.Source == "compact" {
		out = append(out, mk(provider.EvCompactingFinished))
	}
	return out
}

// stopFailure ends the turn as failed, with the agent's error (unknown
// when it gives none). Its last_assistant_message, when there is one, is
// the error as the agent showed it.
func (t *Translator) stopFailure(ev HookEvent, mk MakeEvent) []provider.Event {
	var out []provider.Event
	if text := strings.TrimSpace(ev.LastAssistantMessage); text != "" {
		e := mk(provider.EvResponse)
		e.Text = ev.LastAssistantMessage
		out = append(out, e)
	}
	end := mk(provider.EvProcessingFinished)
	end.Failure = strings.TrimSpace(ev.Error)
	if end.Failure == "" {
		end.Failure = "unknown"
	}
	end.External = t.FailureCauses[end.Failure]
	return append(out, end)
}

// readPrompt is the hook's prompt as the agent's provider reads it.
func (t *Translator) readPrompt(prompt string) Prompt {
	if t.Prompt == nil {
		return Prompt{Text: prompt}
	}
	return t.Prompt(prompt)
}

// promptSubmitted is the agent's start of a prompt's turn. Its
// EvProcessingStarted names the prompt (its client id, when the engine's
// provenance knew it, and its text) as the prompt's own event does: the
// session matches a hook that comes after its prompt was cancelled to that
// cancelled turn, which it then does not reopen.
func (t *Translator) promptSubmitted(ev HookEvent, mk MakeEvent) []provider.Event {
	var out []provider.Event
	p := t.readPrompt(ev.Prompt)
	if p.Background || p.Peer != nil {
		bg := mk(provider.EvBackgroundTurnStarted)
		bg.Text = p.Text
		out = append(out, bg)
	}
	start := mk(provider.EvProcessingStarted)
	start.MessageID, start.Text = ev.MessageID, p.Text
	out = append(out, start)
	switch {
	case p.Peer != nil:
		// Under the client's id when it sent one (its user item becomes
		// this one), so one prompt is one chat item.
		e := mk(provider.EvPeerMessage)
		e.Text = p.Peer.Body
		e.ID = ev.MessageID
		if e.ID == "" {
			e.ID = ids.UUID()
		}
		e.PeerKind = p.Peer.Kind
		e.Source = p.Peer.From
		out = append(out, e)
	case p.Background:
		// The agent's own channel is the one source of such a message.
	default:
		e := mk(provider.EvPromptSubmitted)
		e.Text = p.Text
		e.MessageID = ev.MessageID
		out = append(out, e)
	}
	return out
}

// toolStarted reports a tool call. A subagent's (SubagentID) is shown in
// the chat but changes neither the main turn nor the session's state: the
// session tells them apart.A call of the agent's plan tool is
// its plan instead (Translation.Plan), which a subagent's never shows.
func (t *Translator) toolStarted(ev HookEvent, mk MakeEvent) []provider.Event {
	if entries, ok := t.plan(ev); ok {
		if entries == nil {
			return nil
		}
		e := mk(provider.EvPlan)
		e.Plan, e.ID, e.SubagentID = entries, t.Pairing.CallID(ev), ev.AgentID
		return []provider.Event{e}
	}
	e := mk(provider.EvToolStarted)
	e.Tool, e.ToolUseID, e.Input, e.SubagentID = ToolName(ev), t.Pairing.CallID(ev), ev.ToolInput, ev.AgentID
	t.describe(&e)
	return []provider.Event{e}
}

// describe gives a tool event what the agent's tables say of its call (e's
// Tool and Input): its kind and its locations.
func (t *Translator) describe(e *provider.Event) {
	if t.Kind != nil {
		e.ToolKind = t.Kind(e.Tool)
	}
	if t.Locations != nil {
		e.Locations = t.Locations(e.Tool, e.Input)
	}
}

// plan reads a tool hook's call of the agent's plan tool
// (Translation.Plan); false for any other call.
func (t *Translator) plan(ev HookEvent) ([]koewire.ChatPlanEntry, bool) {
	if t.Plan == nil {
		return nil, false
	}
	return t.Plan(ToolName(ev), ev.ToolInput)
}

func (t *Translator) toolFinished(ev HookEvent, mk MakeEvent) []provider.Event {
	if _, ok := t.plan(ev); ok {
		// The plan was the call's start: its end shows nothing.
		return nil
	}
	success := ev.HookEventName == "PostToolUse"
	e := mk(provider.EvToolFinished)
	e.Tool, e.ToolUseID, e.Input, e.Output, e.SubagentID = ToolName(ev), t.Pairing.CallID(ev), ev.ToolInput, ev.ToolResponse, ev.AgentID
	e.Success = success
	if success && t.Launch != nil && ev.AgentID == "" {
		e.Launch = t.Launch(ev.ToolResponse)
	}
	t.describe(&e)
	if t.Output != nil {
		e.CommandOutput = t.Output(e.Tool, ev.ToolResponse)
	}
	if ev.DurationMs != nil && *ev.DurationMs >= 0 {
		d := time.Duration(*ev.DurationMs) * time.Millisecond
		e.Duration = &d
	}
	if t.Diff != nil {
		e.Diff = t.Diff(t.Cwd, e.Tool, ev.ToolInput, ev.ToolResponse)
	}
	out := []provider.Event{e}
	if success && ev.AgentID == "" && t.Files != nil {
		if files := t.Files(t.Cwd, e.Tool, ev.ToolInput, e.Diff); len(files) > 0 {
			f := mk(provider.EvFilesModified)
			f.Files = files
			out = append(out, f)
		}
	}
	return out
}

// permissionDenied: the agent denied a tool call (PermissionDenied names
// it as the other tool hooks do).
func (t *Translator) permissionDenied(ev HookEvent, mk MakeEvent) []provider.Event {
	e := mk(provider.EvPermissionDenied)
	e.Tool, e.ToolUseID, e.Input, e.SubagentID, e.Reason = ToolName(ev), t.Pairing.CallID(ev), ev.ToolInput, ev.AgentID, ev.Reason
	t.describe(&e)
	return []provider.Event{e}
}

// permissionRequested reports a permission request. The hook names no
// tool call: the session gives the event its call's id and subagent
// (Requests). A subagent's opens no main turn in the session.
func (t *Translator) permissionRequested(ev HookEvent, mk MakeEvent) []provider.Event {
	e := t.Requested(mk(provider.EvPermissionRequested), ToolName(ev), ev.ToolInput, ev.Message, HasSuggestions(ev.PermissionSuggestions))
	e.Signal = provider.SignalHook
	e.SubagentID = ev.AgentID
	return []provider.Event{e}
}

// Requested is e, a permission request about a call of tool with input,
// with what the person is asked: the agent's message ("" for none) or a
// summary of the call (Translation.Permission), the question it asks
// (Translation.Question), and whether «always» can be offered.
func (t *Translator) Requested(e provider.Event, tool string, input json.RawMessage, message string, allowAlways bool) provider.Event {
	e.Tool, e.Input = tool, input
	switch {
	case t.Permission != nil:
		e.Permission = t.Permission(tool, input, message)
	case message != "":
		e.Permission = texts.PermissionMessage(message)
	default:
		e.Permission = texts.PermissionRequired(tool)
	}
	e.AllowAlways = allowAlways
	if t.Question != nil {
		e.Question = t.Question(tool, input)
	}
	return e
}
