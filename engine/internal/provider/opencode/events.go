// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// recentMax is how many ids of each kind (tools, prompts) the mapper
// remembers: a session open for days forgets the oldest.
const recentMax = 1024

// mapper turns the events of one OpenCode session (and of its children,
// the subagents) into the provider's session events. Ids: a tool call is
// named by its
// message and call ids (toolKey), its permission or question by the
// request's own id with the call as ToolCallID, and a reply by its message
// and ordinal (replyKey); History gives the same ids.
type mapper struct {
	mu   sync.Mutex
	root string
	cwd  string
	// diff reads GET /api/session/:id/diff for files_modified; nil or an
	// error gives the edited files without counts.
	diff func(sessionID string) ([]fileDiff, error)

	// turn is the record of our session's turn: whether one is open, its
	// replies (our session's texts, handed once whole when they end, or
	// with what came when the turn ends), its tools started and not
	// finished, and the subagents' sessions (running those not stopped).
	turn *agentkit.Turn[struct{}]
	// busy: OpenCode said our session runs (processing_started was sent)
	// since the last turn's end.
	busy       bool
	compacting bool
	// asked: the engine sent a prompt (or /compact) since the last turn's
	// end; OpenCode may not have started yet, and a Cancel still stops it.
	asked bool
	// names are the tools' names by toolKey, known from their input's
	// start; inputs their input, known once called.
	names  *agentkit.Recent[string, string]
	inputs *agentkit.Recent[string, json.RawMessage]
	// enqueued are the texts of the user's messages queued and not
	// delivered yet, by id; prompts the ids already reported.
	enqueued *agentkit.Recent[string, string]
	prompts  *agentkit.Recent[string, bool]
	// requests are the open permission and question requests in the
	// order they were asked, each reported when it was asked. Keyed by the
	// request's id.
	requests agentkit.Queue[Request]
	// models are the model of each step of our session, by its message.
	models *agentkit.Recent[string, string]
	// jobs are our session's jobs in the background that run
	// (experimental.job.updated), in the order they started: OpenCode
	// wakes the session when each ends, and the turn that ends while they
	// run lists them (provider.Event.Background). listed are those a
	// turn's end listed: only their end is reported (a subagent that ends
	// within the turn already reported its own).
	jobs   []provider.BackgroundTask
	listed map[string]bool

	// created are the root sessions the server created since the stream
	// opened (session.created without a parent), kept across reset; stranger
	// is a root session other than ours where a user's message was just
	// queued, not taken yet (TakeStranger): the user typed in another
	// conversation in OpenCode's terminal.
	created  *agentkit.Recent[string, bool]
	stranger string
}

func newMapper(root, cwd string, diff func(string) ([]fileDiff, error)) *mapper {
	m := &mapper{cwd: cwd, diff: diff, turn: agentkit.NewTurn[struct{}](recentMax), created: agentkit.NewRecent[string, bool](recentMax)}
	m.reset(root)
	return m
}

// reset follows another OpenCode session (a new one after /clear),
// forgetting everything about the previous one.
func (m *mapper) reset(root string) {
	m.root = root
	m.busy, m.compacting, m.asked = false, false, false
	m.turn.Reset()
	m.names = agentkit.NewRecent[string, string](recentMax)
	m.inputs = agentkit.NewRecent[string, json.RawMessage](recentMax)
	m.enqueued = agentkit.NewRecent[string, string](recentMax)
	m.prompts = agentkit.NewRecent[string, bool](recentMax)
	m.models = agentkit.NewRecent[string, string](recentMax)
	m.requests.Clear()
	m.jobs, m.listed = nil, nil
	m.stranger = ""
}

// toolKey names a tool call: its call id is the model's, unique only
// within its message.
func toolKey(messageID, callID string) string {
	if messageID == "" || callID == "" {
		return ""
	}
	return messageID + "/" + callID
}

// replyKey names a text of an assistant message: its message and ordinal.
func replyKey(messageID string, ordinal int) string {
	return messageID + "#" + strconv.Itoa(ordinal)
}

// Request is an open permission or question request of the session.
type Request struct {
	// ID is OpenCode's request id (a permission's, or a question's form):
	// the one its EvPermissionRequested carried (ToolUseID), never
	// reused.
	ID string
	// Part is the tool call it is about (its EvPermissionRequested's
	// ToolCallID), "" when OpenCode named none.
	Part string
	// Question is set for a question (a form of the question tool): its
	// questions and options, in order; Fields are the form's fields, one
	// per question, by which it is answered.
	Question *koewire.Question
	Fields   []formField

	// sessionID is the OpenCode session that asked (ours or a child).
	sessionID string
}

// Open is the open request id (the ToolUseID its EvPermissionRequested
// carried): any open one, not only the oldest. ok is false when there is
// none (answered meanwhile, from OpenCode's own terminal, or an empty id).
func (m *mapper) Open(id string) (Request, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" {
		return Request{}, false
	}
	e := m.requests.Find(func(e *agentkit.Entry[Request]) bool { return e.Key == id })
	if e == nil {
		return Request{}, false
	}
	return e.Value, true
}

// Asked records that the engine sent a prompt (asked) or that sending it
// failed (not asked).
func (m *mapper) Asked(asked bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = asked
}

// Running tells whether a turn runs or was asked for: what a Cancel
// stops.
func (m *mapper) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.turn.IsOpen() || m.asked
}

// ask opens request r and reports ev, its EvPermissionRequested, at once,
// whatever other requests are open: by the request's own id, with its
// tool call.
func (m *mapper) ask(r Request, ev provider.Event) []provider.Event {
	if r.sessionID == m.root {
		m.turn.Open("")
	}
	ev.ToolUseID, ev.ToolCallID = r.ID, r.Part
	m.requests.Ask(r.ID, r)
	return []provider.Event{ev}
}

// replied closes request id, answered (permission.replied, form.replied)
// or refused (a permission's reject, form.cancelled), here or from
// OpenCode's own terminal: EvPermissionResolved for each request it
// closes. A rejected permission stops the session's execution, and
// OpenCode drops every other permission of the session with it, with no
// reply of theirs (measured with 2.5.1), so they close with it. A refusal
// also ends the tool: tool_rejected. A request the engine answered is
// reported too; the session, which closed it already, changes nothing.
func (m *mapper) replied(id string, refused, permission bool) []provider.Event {
	i := m.requests.Index(id)
	if i < 0 {
		return nil
	}
	entries := m.requests.Entries()
	r := entries[i].Value
	closed := []Request{r}
	if refused && permission {
		for _, e := range entries {
			if e.Value.Question == nil && e.Value.sessionID == r.sessionID && e.Key != id {
				closed = append(closed, e.Value)
			}
		}
	}
	var out []provider.Event
	for _, c := range closed {
		m.requests.Remove(c.ID)
		outcome := provider.PermissionGranted
		if refused {
			outcome = provider.PermissionDenied
		}
		out = append(out, provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: c.ID, Resolution: outcome})
	}
	if refused {
		out = append(out, provider.Event{Kind: provider.EvToolRejected, ToolUseID: r.Part, Text: replyReject})
	}
	return out
}

// closeRequests closes every open request of the sessions owned matches,
// reported resolved with no outcome known: the session they were of was
// left (/clear), its execution ended, or the server ended, and nobody can
// answer them any more (m.mu held).
func (m *mapper) closeRequests(owned func(sessionID string) bool) []provider.Event {
	var out []provider.Event
	for _, e := range m.requests.Entries() {
		if owned != nil && !owned(e.Value.sessionID) {
			continue
		}
		m.requests.Remove(e.Key)
		out = append(out, provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: e.Key, Resolution: provider.PermissionClosed})
	}
	return out
}

// Root is the OpenCode session the mapper follows.
func (m *mapper) Root() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.root
}

// Reset is reset under the mapper's lock. The session left has its open
// requests closed (closeRequests), and its turn, if one is open, ends for
// the session through the one end of a turn (endTurn), the requests
// closed among its closing events.
func (m *mapper) Reset(root string) []provider.Event {
	m.mu.Lock()
	closed := m.closeRequests(nil)
	out := m.endTurn(provider.Event{Kind: provider.EvProcessingFinished}, closed...)
	if out == nil {
		out = append(closed, m.turn.CloseChildrenAndTools()...)
	}
	out = m.stamp(out)
	m.reset(root)
	m.mu.Unlock()
	return out
}

// serverEnded ends the turn when the server is gone
// (agentkit.ServerWatch.End), through the one end of a turn: the replies
// still open, with what came, then the open requests (closeRequests), then
// failure, then the tools left open, the subagents still running and the
// turn's end.
func (m *mapper) serverEnded(failure provider.Event) []provider.Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.turn.ServerEnded(m.closeRequests(nil), failure, provider.Event{Kind: provider.EvProcessingFinished})
	m.busy, m.compacting, m.asked = false, false, false
	return m.stamp(out)
}

// owner tells whether events of session id are ours, and the subagent's
// id when it is a child.
func (m *mapper) owner(id string) (subagent string, ok bool) {
	return m.turn.Subagents.Owner(id, m.root)
}

// Handle maps one event's data (its JSON envelope).
func (m *mapper) Handle(raw []byte) []provider.Event {
	var env envelope
	if json.Unmarshal(raw, &env) != nil || env.Type == "" {
		return nil
	}
	var d eventData
	if len(env.Data) > 0 && json.Unmarshal(env.Data, &d) != nil {
		return nil
	}
	m.mu.Lock()
	out := m.stamp(m.handle(env.Type, &d, env.Data))
	root := m.root
	m.mu.Unlock()
	return m.withDiffs(root, out)
}

// stamp gives every event of out the time and the OpenCode session they
// are of (m.mu held).
func (m *mapper) stamp(out []provider.Event) []provider.Event {
	now := time.Now()
	for i := range out {
		out[i].Time = now
		out[i].AgentSessionID = m.root
	}
	return out
}

func (m *mapper) handle(typ string, d *eventData, raw json.RawMessage) []provider.Event {
	if typ == evJobUpdated {
		return m.jobUpdated(raw)
	}
	if typ == evSessionCreated {
		if d.ParentID == "" && d.SessionID != "" {
			m.created.Set(d.SessionID, true)
		}
		return m.childCreated(d.SessionID, d.ParentID, d.Agent)
	}
	if typ == evFormCreated {
		if d.Form == nil {
			return nil
		}
		d.SessionID = d.Form.SessionID
	}
	sub, ok := m.owner(d.SessionID)
	if !ok {
		if typ == evInboxEnqueued && d.SessionID != "" && d.Item != nil && d.Item.Type == messageUser {
			m.stranger = d.SessionID
		}
		return nil
	}
	switch typ {
	case evExecutionStarted:
		if sub != "" {
			return m.turn.Subagents.Resume(sub, d.Agent)
		}
		if m.busy {
			return nil
		}
		m.busy = true
		m.turn.Open("")
		return []provider.Event{{Kind: provider.EvProcessingStarted}}
	case evExecutionSucceeded:
		return m.executionEnded(sub, provider.Event{Kind: provider.EvProcessingFinished})
	case evExecutionFailed:
		if sub != "" {
			return m.executionEnded(sub, provider.Event{})
		}
		// The reply cut short is handed first, with what came, then the
		// error, then the turn's end.
		out := m.turn.Replies.CloseAll()
		if f := failedEvent(d.Error); f != nil {
			out = append(out, *f)
		}
		return append(out, m.executionEnded(sub, provider.Event{Kind: provider.EvProcessingFinished})...)
	case evExecutionInterrupted:
		// A cancel, a refused permission or question, or the user's
		// interrupt in another client: the agent's interrupted end of the
		// turn.
		return m.executionEnded(sub, provider.Event{Kind: provider.EvTurnInterrupted})

	case evInboxEnqueued:
		if sub == "" && d.Item != nil && d.Item.Type == messageUser {
			m.enqueued.Set(d.InboxID, d.Item.Payload.Text)
		}
	case evInboxDelivered:
		text, queued := m.enqueued.Get(d.InboxID)
		if sub != "" || !queued || m.prompts.Has(d.InboxID) {
			return nil
		}
		m.prompts.Set(d.InboxID, true)
		m.turn.Open("")
		// ID is OpenCode's id of the user message: the session finds the
		// client's message id by it.
		return []provider.Event{{Kind: provider.EvPromptSubmitted, Text: text, ID: d.InboxID}}

	case evModelSelected:
		if sub == "" && d.Model != nil {
			return []provider.Event{{Kind: provider.EvModelSelected, Model: d.Model.String()}}
		}
	case evStepStarted:
		if sub == "" && d.Model != nil {
			m.models.Set(d.AssistantMessageID, d.Model.String())
		}
	case evStepEnded, evStepFailed:
		// A failed step still names the files it changed; its error is
		// the execution's (session.execution.failed or interrupted).
		return m.stepEnded(sub, d)

	case evTextStarted, evTextDelta, evTextEnded:
		if sub != "" {
			// A subagent's answer goes to its parent, not to the chat.
			return nil
		}
		id := replyKey(d.AssistantMessageID, d.Ordinal)
		if m.turn.Replies.Handed(id) {
			return nil
		}
		m.turn.Open("")
		out := m.turn.Replies.Begin(id)
		switch typ {
		case evTextDelta:
			m.turn.Replies.Append(id, d.Delta)
		case evTextEnded:
			out = append(out, m.turn.Replies.Complete(id, d.Text)...)
		}
		return out

	case evToolInputStarted:
		if key := toolKey(d.AssistantMessageID, d.ID); key != "" && d.Name != "" {
			m.names.Set(key, d.Name)
		}
	case evToolCalled:
		return m.toolCalled(sub, d)
	case evToolSuccess, evToolFailed:
		return m.toolEnded(sub, d, typ == evToolSuccess)

	case evRetryScheduled:
		// OpenCode tries the model's call again on its own: blocked while
		// it waits when its error says a usage limit, the service's
		// failure or no answer from it; otherwise the turn works on.
		if sub != "" || !m.busy {
			return nil
		}
		cause, retryAt := d.Error.cause(time.Now())
		if cause != provider.ExternalUsageLimit && cause != provider.ExternalService && cause != provider.ExternalNetwork {
			return nil
		}
		ev := provider.Event{Kind: provider.EvRetrying, External: cause, RetryAt: retryAt}
		if d.At > 0 {
			ev.RetryAt = time.UnixMilli(d.At)
		}
		return []provider.Event{ev}

	case evCompactionStarted:
		if sub != "" || m.compacting {
			return nil
		}
		var out []provider.Event
		if !m.busy {
			m.busy = true
			out = append(out, provider.Event{Kind: provider.EvProcessingStarted})
		}
		m.compacting = true
		m.turn.Open("")
		return append(out, provider.Event{Kind: provider.EvCompactingStarted})
	case evCompactionEnded, evCompactionFailed:
		if sub != "" || !m.compacting {
			return nil
		}
		m.compacting = false
		out := []provider.Event{{Kind: provider.EvCompactingFinished}}
		if typ == evCompactionFailed {
			if f := failedEvent(d.Error); f != nil {
				out = append(out, *f)
			}
		}
		return out

	case evPermissionAsked:
		return m.permissionAsked(sub, d, raw)
	case evPermissionReplied:
		return m.replied(d.RequestID, d.Reply == replyReject, true)
	case evFormCreated:
		return m.formCreated(sub, d.Form, raw)
	case evFormReplied, evFormCancelled:
		return m.replied(d.ID, typ == evFormCancelled, false)
	}
	return nil
}

// TakeStranger is the session where the user's message just queued is,
// when it is not ours nor a subagent's (Handle saw it), and whether the
// server created it since the stream opened; "" when there is none. It is
// taken once.
func (m *mapper) TakeStranger() (id string, created bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, m.stranger = m.stranger, ""
	if id == "" {
		return "", false
	}
	return id, m.created.Has(id)
}

// childCreated follows a subagent's session (a child of ours, from
// session.created) and reports it, once.
func (m *mapper) childCreated(id, parentID, agent string) []provider.Event {
	if id == "" || parentID == "" {
		return nil
	}
	if _, ok := m.owner(parentID); !ok {
		return nil
	}
	return m.turn.Subagents.Start(id, agent)
}

// executionEnded is the end of an execution of our session (the turn
// ended, end its end) or of a subagent's (it stopped). The requests still
// open of the session that ended are closed: OpenCode drops them with it.
func (m *mapper) executionEnded(sub string, end provider.Event) []provider.Event {
	if sub != "" {
		out := m.closeRequests(func(id string) bool { return id == sub })
		out = append(out, m.turn.FailTools(sub)...)
		return append(out, m.turn.Subagents.Stop(sub)...)
	}
	closed := m.closeRequests(func(id string) bool { return id == m.root })
	if end.Kind == provider.EvProcessingFinished {
		// What OpenCode still runs in the background and will wake the
		// session for.
		end.Background, end.BackgroundKnown = slices.Clone(m.jobs), true
		if end.Background == nil {
			end.Background = []provider.BackgroundTask{}
		}
		for _, j := range m.jobs {
			if m.listed == nil {
				m.listed = map[string]bool{}
			}
			m.listed[j.ID] = true
		}
	}
	out := m.turn.EndMain(func() []provider.Event { return closed }, end)
	if out != nil {
		m.busy, m.compacting, m.asked = false, false, false
	}
	if out == nil {
		return closed
	}
	return out
}

// jobUpdated follows our session's jobs in the background: a running one
// joins m.jobs, and one that ended leaves it, reported as the end of that
// work (EvSubagentStopped with its id) when a turn's end listed it. Another session's jobs (a
// subagent's own) are its own (m.mu held).
func (m *mapper) jobUpdated(raw json.RawMessage) []provider.Event {
	var d struct {
		Info jobInfo `json:"info"`
	}
	if json.Unmarshal(raw, &d) != nil || d.Info.ID == "" || d.Info.SessionID != m.root {
		return nil
	}
	i := slices.IndexFunc(m.jobs, func(j provider.BackgroundTask) bool { return j.ID == d.Info.ID })
	if d.Info.Status == "running" {
		if i < 0 {
			m.jobs = append(m.jobs, provider.BackgroundTask{ID: d.Info.ID, Kind: d.Info.Kind, Description: d.Info.Description, AgentType: d.Info.Agent})
		}
		return nil
	}
	if i < 0 {
		return nil
	}
	m.jobs = slices.Delete(m.jobs, i, i+1)
	if !m.listed[d.Info.ID] {
		return nil
	}
	delete(m.listed, d.Info.ID)
	return []provider.Event{{Kind: provider.EvSubagentStopped, SubagentID: d.Info.ID}}
}

// endTurn ends our session's turn, if one is open, through the one end of
// a turn (agentkit.Turn.End): a reply cut short handed with what came,
// closing (the requests closed with it), the tools left open finished as
// failed, the subagents still running stopped, then end (processing
// finished, or turn_interrupted). Nothing when no turn is open (m.mu
// held).
func (m *mapper) endTurn(end provider.Event, closing ...provider.Event) []provider.Event {
	out := m.turn.End(func() []provider.Event { return closing }, end)
	if out != nil {
		m.busy, m.compacting, m.asked = false, false, false
	}
	return out
}

// stepEnded is the end of a step: the files it changed, and for our
// session its tokens.
func (m *mapper) stepEnded(sub string, d *eventData) []provider.Event {
	var out []provider.Event
	if len(d.Files) > 0 {
		files := make([]koewire.FileChange, 0, len(d.Files))
		for _, f := range d.Files {
			files = append(files, koewire.FileChange{Path: m.rel(f), Status: "modified"})
		}
		out = append(out, provider.Event{Kind: provider.EvFilesModified, Files: files, SubagentID: sub})
	}
	if sub != "" || d.Tokens.zero() {
		return out
	}
	t := d.Tokens
	model := m.models.Value(d.AssistantMessageID)
	u := &provider.TokenUsage{
		Input:         t.Input,
		Output:        t.Output + t.Reasoning,
		CacheRead:     t.Cache.Read,
		CacheCreate5m: t.Cache.Write,
		Model:         model,
	}
	return append(out, provider.Event{Kind: provider.EvUsage, Usage: u, Model: model})
}

// toolCalled starts a tool call (tool_started, with its input). A tool of
// our session ends the replies still open: the agent went on from them.
func (m *mapper) toolCalled(sub string, d *eventData) []provider.Event {
	key := toolKey(d.AssistantMessageID, d.ID)
	if key == "" {
		return nil
	}
	var out []provider.Event
	if sub == "" {
		out = m.turn.Replies.CloseAll()
	}
	input := d.Input
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	m.inputs.Set(key, input)
	return append(out, m.startTool(key, m.names.Value(key), input, sub)...)
}

// startTool records tool call id as started in the turn's record, which
// opens the turn (a tool runs in one), and reports it.
func (m *mapper) startTool(id, name string, input json.RawMessage, sub string) []provider.Event {
	if sub == "" {
		m.turn.Open("")
	}
	if _, ok := m.turn.StartTool(id, name, input, sub, "", struct{}{}); !ok {
		return nil
	}
	return []provider.Event{{Kind: provider.EvToolStarted, Tool: name, ToolUseID: id, Input: input, SubagentID: sub}}
}

// toolEnded finishes a tool call (tool_finished, with its output or its
// error).
func (m *mapper) toolEnded(sub string, d *eventData, success bool) []provider.Event {
	key := toolKey(d.AssistantMessageID, d.ID)
	t := m.turn.FinishTool(key)
	if t == nil {
		// Over already, or never started: its end was reported, or the
		// end of the turn finished it as failed.
		return nil
	}
	text := contentText(d.Content)
	if !success && d.Error != nil && d.Error.Message != "" {
		text = d.Error.Message
	}
	ev := provider.Event{Kind: provider.EvToolFinished, Tool: t.Name, ToolUseID: key, Input: t.Input, SubagentID: sub, Success: success}
	ev.Output, _ = json.Marshal(text)
	return []provider.Event{ev}
}

func (m *mapper) permissionAsked(sub string, d *eventData, raw json.RawMessage) []provider.Event {
	if d.ID == "" || m.requests.Index(d.ID) >= 0 {
		return nil
	}
	var part, tool string
	var input json.RawMessage
	if d.Source != nil {
		part = toolKey(d.Source.MessageID, d.Source.ID)
		tool = m.names.Value(part)
		input = m.inputs.Value(part)
	}
	if tool == codeModeTool && d.Action != "" && d.Action != codeModeTool {
		// A tool a Code Mode script calls (a KoeCode tool, koecode_<tool>,
		// when the engine turns Code Mode on for them) asks under its own
		// action and with its own input, from the script's call: the
		// permission names that tool and its input, not the script.
		tool, input = d.Action, nestedInput(d.Metadata)
	}
	if tool == "" {
		tool = d.Action
	}
	if len(input) == 0 {
		input, _ = json.Marshal(map[string]any{"action": d.Action, "resources": d.Resources})
	}
	return m.ask(Request{ID: d.ID, Part: part, sessionID: d.SessionID}, provider.Event{
		Kind:   provider.EvPermissionRequested,
		Signal: provider.SignalProtocol,
		Tool:   tool,
		// The tool's input (the command, the file…) is what a plan
		// agent's rule judges (provider.PlanPolicy).
		Input:       input,
		Permission:  m.permissionMessage(d),
		AllowAlways: len(d.Save) > 0,
		SubagentID:  sub,
		Raw:         raw,
	})
}

// nestedInput is the input of a tool a Code Mode script calls, as its
// permission's metadata carries it ({"input": …}); nil when it has none.
func nestedInput(metadata json.RawMessage) json.RawMessage {
	var md struct {
		Input json.RawMessage `json:"input"`
	}
	if json.Unmarshal(metadata, &md) != nil || string(md.Input) == "null" {
		return nil
	}
	return md.Input
}

// permissionMessage says what a permission is for: its resources (the
// command, the file, the address), the files relative to the session's
// folder.
func (m *mapper) permissionMessage(d *eventData) koewire.Text {
	res := slices.Clone(d.Resources)
	if d.Action == "edit" || d.Action == "read" || d.Action == "external_directory" {
		for i, r := range res {
			res[i] = m.rel(r)
		}
	}
	if len(res) == 0 {
		return texts.PermissionMessage(d.Action)
	}
	return texts.PermissionMessage(strings.Join(res, ", "))
}

// formCreated asks a question: a form of the question tool, one field
// per question. Other forms (an integration's, a plugin's) are not the
// agent's questions and are left to OpenCode's own clients.
func (m *mapper) formCreated(sub string, f *formInfo, raw json.RawMessage) []provider.Event {
	if f.ID == "" || f.Metadata.Kind != formQuestion || m.requests.Index(f.ID) >= 0 {
		return nil
	}
	q := formQuestions(f.Fields)
	if q == nil {
		return nil
	}
	var part string
	if t := f.Metadata.Tool; t != nil {
		part = toolKey(t.MessageID, t.ID)
	}
	return m.ask(Request{ID: f.ID, Part: part, Question: q, Fields: f.Fields, sessionID: f.SessionID}, provider.Event{
		Kind:       provider.EvPermissionRequested,
		Signal:     provider.SignalProtocol,
		Tool:       provider.QuestionTool,
		Permission: texts.PermissionMessage(q.Questions[0].Question),
		Question:   q,
		SubagentID: sub,
		Raw:        raw,
	})
}

// formQuestions are the questions of a question form: each field's
// description is the question, its title the header, its options the
// choices. nil when a field is not a choice the engine can answer.
func formQuestions(fields []formField) *koewire.Question {
	type option struct {
		Label       string `json:"label"`
		Description string `json:"description,omitempty"`
	}
	type question struct {
		Question string   `json:"question"`
		Header   string   `json:"header,omitempty"`
		Options  []option `json:"options"`
	}
	var list []question
	for _, f := range fields {
		if f.Type != fieldString && f.Type != fieldMultiselect || len(f.Options) == 0 {
			return nil
		}
		q := question{Question: f.Description, Header: f.Title}
		if q.Question == "" {
			q.Question = f.Title
		}
		for _, o := range f.Options {
			q.Options = append(q.Options, option{Label: o.Label, Description: o.Description})
		}
		list = append(list, q)
	}
	raw, _ := json.Marshal(list)
	q := provider.ParseQuestions(raw)
	if q == nil || len(q.Questions) != len(fields) {
		return nil
	}
	return q
}

// withDiffs completes the files_modified events of out from GET
// /api/session/:id/diff of root (read once), which gives the counts and
// the kind; a file it does not list (a folder without commits) keeps its
// own. It runs without m.mu: the call must not hold up the stream.
func (m *mapper) withDiffs(root string, out []provider.Event) []provider.Event {
	if m.diff == nil || root == "" {
		return out
	}
	var diffs []fileDiff
	read := false
	for i := range out {
		if out[i].Kind != provider.EvFilesModified {
			continue
		}
		if !read {
			diffs, _ = m.diff(root)
			read = true
		}
		for j := range out[i].Files {
			fc := &out[i].Files[j]
			for _, d := range diffs {
				if m.rel(d.File) == fc.Path {
					fc.Additions, fc.Deletions = d.Additions, d.Deletions
					if d.Status != "" {
						fc.Status = d.Status
					}
					break
				}
			}
		}
	}
	return out
}

// rel is path relative to the session's folder when it is inside it.
func (m *mapper) rel(path string) string { return provider.RelPath(m.cwd, path) }
