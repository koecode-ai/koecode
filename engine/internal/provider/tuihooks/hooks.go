// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"encoding/json"
	"sync"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agenttext"
)

// HookEvent is the body of a hook, in the schema the agents with hooks
// share (hook names and fields). Fields that only some hooks, or only some
// agents, carry are empty for the rest; payloads of any shape stay raw
// (tool_response is an object for native tools and an array for MCP tools).
type HookEvent struct {
	SessionID      string `json:"session_id"`
	Cwd            string `json:"cwd"`
	HookEventName  string `json:"hook_event_name"`
	TranscriptPath string `json:"transcript_path,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	// PromptID names the main thread's turn of the hook (UserPromptSubmit,
	// Stop, the tools): empty from a CLI that does not send it.
	PromptID string `json:"prompt_id,omitempty"`

	// Notification
	NotificationType string `json:"notification_type,omitempty"`
	Message          string `json:"message,omitempty"`

	// PreToolUse, PostToolUse, PostToolUseFailure, PermissionRequest
	ToolName     string          `json:"tool_name,omitempty"`
	ToolInput    json.RawMessage `json:"tool_input,omitempty"`
	ToolResponse json.RawMessage `json:"tool_response,omitempty"`
	ToolUseID    string          `json:"tool_use_id,omitempty"`
	// ToolCallID is the id the model gave the call, from an agent whose
	// tool hooks carry it beside its own tool_use_id: the id its other
	// channels name the call by (PairByCallID).
	ToolCallID string `json:"tool_call_id,omitempty"`
	// DurationMs (PostToolUse, PostToolUseFailure) is how long the call
	// ran, in milliseconds, from an agent that gives it; nil otherwise.
	DurationMs *int64 `json:"duration_ms,omitempty"`
	// Error is PostToolUseFailure's error, and StopFailure's (rate_limit,
	// authentication_failed, …).
	Error string `json:"error,omitempty"`

	// UserPromptSubmit
	Prompt string `json:"prompt,omitempty"`

	// Stop, SubagentStop
	StopHookActive bool `json:"stop_hook_active,omitempty"`
	// BackgroundTasks (Stop, from the CLIs that send it): the session's
	// work in the background as the turn ends (commands, monitors,
	// subagents); nil when the CLI does not send the field.
	BackgroundTasks      *[]BackgroundTask `json:"background_tasks,omitempty"`
	AgentID              string            `json:"agent_id,omitempty"`
	AgentTranscriptPath  string            `json:"agent_transcript_path,omitempty"`
	LastAssistantMessage string            `json:"last_assistant_message,omitempty"`

	// SessionStart, SubagentStart; Interrupt: who stopped the turn (user,
	// session, system).
	Source    string `json:"source,omitempty"`
	Model     string `json:"model,omitempty"`
	AgentType string `json:"agent_type,omitempty"`

	// SessionEnd; Interrupt: what ended the turn (stop, permission_denied,
	// rewind, other).
	Reason string `json:"reason,omitempty"`
	// Interrupt: how the stop arrived (terminal, client), when known.
	Via string `json:"via,omitempty"`

	// PreCompact
	Trigger            string `json:"trigger,omitempty"`
	CustomInstructions string `json:"custom_instructions,omitempty"`

	// PostToolBatch: the calls of the batch that just resolved.
	ToolCalls []BatchCall `json:"tool_calls,omitempty"`

	// Elicitation, ElicitationResult: the MCP server that asks.
	MCPServerName string `json:"mcp_server_name,omitempty"`

	// PermissionRequest: when not empty, «always» is offered.
	PermissionSuggestions json.RawMessage `json:"permission_suggestions,omitempty"`

	// Raw is the whole body as received.
	Raw json.RawMessage `json:"-"`

	// MessageID (UserPromptSubmit) is the client's id of the prompt, found
	// by the engine's provenance record when it typed it. The hook route
	// sets it; it is never read from the body.
	MessageID string `json:"-"`
	// Queued (UserPromptSubmit): the agent only queues the prompt for a
	// turn of its own to come (HookRouteConfig.Queued), whose hook reports
	// it. The hook route sets it; it is never read from the body.
	Queued bool `json:"-"`
}

// BackgroundTask is one entry of a Stop's background_tasks: id, type
// (shell, monitor, subagent…) and status (running while it runs).
type BackgroundTask struct {
	AgentType   string `json:"agent_type"`
	Description string `json:"description"`
	ID          string `json:"id"`
	Type        string `json:"type"`
	Status      string `json:"status"`
}

// Running is the work of a Stop's background_tasks that still runs, and
// whether the CLI sent the list.
func (ev HookEvent) Running() ([]provider.BackgroundTask, bool) {
	if ev.BackgroundTasks == nil {
		return nil, false
	}
	out := []provider.BackgroundTask{}
	for _, t := range *ev.BackgroundTasks {
		if t.ID != "" && t.Status == "running" {
			task := provider.BackgroundTask{ID: t.ID, Kind: t.Type}
			if t.Type == "subagent" {
				task.AgentType, task.Description = t.AgentType, t.Description
			}
			out = append(out, task)
		}
	}
	return out, true
}

// BatchCall is one call of a PostToolBatch's tool_calls, with the same
// ids as the call's tool hooks.
type BatchCall struct {
	ToolUseID  string `json:"tool_use_id"`
	ToolCallID string `json:"tool_call_id,omitempty"`
}

// ParseHookEvent decodes a hook body. A body without hook_event_name or
// session_id is an error: it cannot be routed.
func ParseHookEvent(body []byte) (HookEvent, error) {
	var ev HookEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		return HookEvent{}, err
	}
	if ev.HookEventName == "" || ev.SessionID == "" {
		return HookEvent{}, errMissingFields
	}
	ev.Raw = append(json.RawMessage(nil), body...)
	return ev, nil
}

type hookError string

func (e hookError) Error() string { return string(e) }

const errMissingFields = hookError("tuihooks: hook without hook_event_name or session_id")

// Restarts is an agent's in-place restart rule: how one conversation ends
// to start the next in the same process. The session filter adopts the new
// conversation by it (Starts), and the translator reports the end as no
// stop of the agent's (Ends).
type Restarts struct {
	// FollowPrompt adopts an interactive conversation even without SessionStart.
	FollowPrompt func(HookEvent) bool
	// Ends are the SessionEnd reasons that end a conversation for an
	// in-place restart: the agent did not stop.
	Ends []string
	// Starts are the SessionStart sources that, right after the session's
	// SessionEnd, start the next conversation, each with the SessionEnd
	// reason it needs ("" for any).
	Starts map[string]string
}

// sessionFilter keeps only the hooks of the conversation a session owns:
// the session_id must be the owner's. With no foreground prompt rule, after a
// SessionEnd, a SessionStart of an in-place restart (the agent's Restarts)
// in the same cwd is the same session with a new id, and is adopted.
type sessionFilter struct {
	mu            sync.Mutex
	agentID       string
	cwd           string // canonical
	restarts      Restarts
	ended         bool
	lastEndReason string
}

func newSessionFilter(agentID, cwd string, restarts Restarts) *sessionFilter {
	f := &sessionFilter{agentID: agentID, restarts: restarts}
	if cwd != "" {
		f.cwd = folderkey.Canonical(cwd)
	}
	return f
}

// accept tells whether ev belongs to the session, and updates the owned id
// on SessionStart / SessionEnd.
func (f *sessionFilter) accept(ev HookEvent) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.restarts.FollowPrompt != nil && f.restarts.FollowPrompt(ev) &&
		(f.cwd == "" || ev.Cwd == "" || folderkey.Canonical(ev.Cwd) == f.cwd):
		// Let the launch context reach a new conversation before its
		// first prompt. Only the prompt changes the foreground session.
		if ev.HookEventName == "SessionStart" {
			return true
		}
		f.agentID, f.ended = ev.SessionID, false
	case ev.SessionID == f.agentID:
	case f.agentID == "" && ev.HookEventName == "SessionStart":
		// No id assigned before launch: the first conversation is ours.
		f.agentID = ev.SessionID
	case ev.HookEventName == "SessionStart" && f.ended && f.inPlaceRestart(ev):
		f.agentID = ev.SessionID
	default:
		return false
	}
	switch ev.HookEventName {
	case "SessionStart":
		f.ended = false
	case "SessionEnd":
		f.ended = true
		f.lastEndReason = ev.Reason
	}
	return true
}

func (f *sessionFilter) inPlaceRestart(ev HookEvent) bool {
	after, ok := f.restarts.Starts[ev.Source]
	restart := ok && (after == "" || after == f.lastEndReason)
	return restart && (f.cwd == "" || folderkey.Canonical(ev.Cwd) == f.cwd)
}

func (f *sessionFilter) current() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.agentID
}

// Answers is how an agent's hooks read for the answers the engine gives
// them.
type Answers struct {
	// InTurnHook replaces PostToolUse as the safe point for an in-turn message.
	InTurnHook string
	// Decode and Encode adapt agents with a different wire format.
	Decode func([]byte) (HookEvent, error)
	Encode func(event HookEvent, context, decision, reason string) ([]byte, error)

	StartContext string
	ToolName     func(string) string
	// PromptText is the text the engine typed for a UserPromptSubmit's
	// prompt, which the agent may have wrapped; nil takes it as it is.
	PromptText func(string) string
	// PromptTyped, when set, compares a UserPromptSubmit's prompt the agent
	// wrapped in a way that loses what exactly was typed: whether a text
	// the engine typed is the one it is of. Nil for a prompt PromptText
	// gives as it was typed.
	PromptTyped func(prompt string) func(typed string) bool
	// QuestionTool is the agent's own question tool, whose requests are
	// questions (Requests) and whose PostToolUse carries the answers in its
	// tool_response; "" for none.
	QuestionTool string
	// QuestionAnswers reads the answers of that tool's tool_response
	// (question → the chosen option's label), nil when it has none.
	QuestionAnswers func(response json.RawMessage) map[string]string
}

// hookSpecificOutput is the JSON a hook answers with. One answer carries
// every part the engine has for the hook (HookRoute.handle): the context
// for the model and the decision on a tool.
type hookSpecificOutput struct {
	HookEventName            string `json:"hookEventName"`
	AdditionalContext        string `json:"additionalContext,omitempty"`
	PermissionDecision       string `json:"permissionDecision,omitempty"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
}

// empty tells whether out answers nothing.
func (out hookSpecificOutput) empty() bool {
	return out.AdditionalContext == "" && out.PermissionDecision == ""
}

// body is the hook's answer for out, nil (an empty 200) when out answers
// nothing.
func (out hookSpecificOutput) body() []byte {
	if out.empty() {
		return nil
	}
	return hookAnswer(out)
}

func hookAnswer(out hookSpecificOutput) []byte {
	b, _ := json.Marshal(map[string]hookSpecificOutput{"hookSpecificOutput": out})
	return b
}

// promptSubmitted is the engine's answer for a UserPromptSubmit's prompt,
// whose text is text: found by the agent's comparison when it has one for
// it (Answers.PromptTyped), else by its text.
func promptSubmitted(host provider.Host, sessionID, prompt, text string, a Answers) provider.PromptContext {
	if m, ok := host.(provider.PromptMatcher); ok && a.PromptTyped != nil {
		if typed := a.PromptTyped(prompt); typed != nil {
			return m.PromptMatched(sessionID, text, typed)
		}
	}
	return host.PromptSubmitted(sessionID, text)
}

// hookResponse is the host's part of the answer to ev, empty for none.
// UserPromptSubmit gets the voice context when the engine says the prompt
// was spoken (and whatever else it adds), asked with the prompt's text as
// the engine typed it (promptSubmitted); PreToolUse gets a denial only
// when the engine asks for one; the PostToolUse of the agent's question
// tool gets the host's QuestionHost answer.
//
// For UserPromptSubmit it also returns the engine's answer for the prompt.
func hookResponse(host provider.Host, sessionID string, ev HookEvent, a Answers) (hookSpecificOutput, provider.PromptContext) {
	out := hookSpecificOutput{HookEventName: ev.HookEventName}
	switch ev.HookEventName {
	case "SessionStart":
		out.AdditionalContext = a.StartContext
	case "UserPromptSubmit":
		text := ev.Prompt
		if a.PromptText != nil {
			text = a.PromptText(text)
		}
		pc := promptSubmitted(host, sessionID, ev.Prompt, text, a)
		out.AdditionalContext = agenttext.PromptContext(pc.Voice, pc.Language, pc.Extra)
		return out, pc
	case "PreToolUse":
		d := host.ToolUse(sessionID, provider.ToolRequest{Tool: ev.ToolName, ToolUseID: ev.ToolUseID, Input: ev.ToolInput})
		if d.Deny {
			out.PermissionDecision, out.PermissionDecisionReason = "deny", d.Reason
		}
	case "PostToolUse":
		// A question's answers may be the ones the engine chose for the
		// user.
		qh, ok := host.(provider.QuestionHost)
		if !ok || a.QuestionTool == "" || ev.ToolName != a.QuestionTool || a.QuestionAnswers == nil {
			break
		}
		if answers := a.QuestionAnswers(ev.ToolResponse); answers != nil {
			out.AdditionalContext = qh.QuestionAnswered(sessionID, answers)
		}
	}
	return out, provider.PromptContext{}
}
