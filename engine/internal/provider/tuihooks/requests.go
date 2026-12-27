// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
)

// Requests are a session's open tool calls and the agent's open permission
// requests about them. A request finds the call it is about by one of two
// pairings, which the agent's provider chooses (RequestsConfig.Pairing):
//
//   - By content: the request names no call (a PermissionRequest hook with
//     no tool_use_id: the hooks reference says «like PreToolUse hooks, but
//     without tool_use_id»), so it pairs with the oldest call PreToolUse
//     started that has not ended, has no request yet, and has the hook's
//     subagent, tool and input, compared as JSON values. The agent asks for
//     parallel calls in the order it started them, so identical calls pair
//     in that order too (Asked).
//   - By id: the agent names the call of a request on a channel of its
//     own, by the id its tool hooks carry as tool_call_id (AskedByID); a
//     PermissionRequest hook then opens nothing. A call is known by that
//     id from its start to its end.
//
// The hooks and the agent's other channels (a transcript, a stream) come
// on different goroutines: mu guards everything.
type Requests struct {
	cfg RequestsConfig

	mu sync.Mutex
	// calls are the open tool calls, in PreToolUse order.
	calls []*toolCall
	// open are the open requests, oldest first, by the id the session
	// knows them by: the agent shows the oldest, and keys answer it.
	open agentkit.Queue[Request]
	// unpaired counts the requests no open call matched, for their ids.
	unpaired int
	// answeredShown: the engine typed an answer since the agent last
	// reported it blocked (Typing, Shown). The agent going on is that
	// answer, also once the answer closed its request: the next request
	// open, behind it, is not on the screen yet, and only a blocked report
	// shows it.
	answeredShown bool
}

// RequestsConfig is what differs between the agents that use Requests.
type RequestsConfig struct {
	// Log gets the warning of a request no open call matched; nil logs
	// nothing.
	Log *slog.Logger
	// UnpairedPrefix starts the id of a request no open call matched,
	// followed by its count in the session.
	UnpairedPrefix string
	// Pairing is how a request finds its call.
	Pairing Pairing
	// QuestionTool is the agent's own question tool, whose requests are
	// questions to the person (Answers.QuestionTool); "" for none.
	QuestionTool string
}

// Pairing is how a request finds the call it is about.
type Pairing int

const (
	// PairByContent: the request names no call, and a call is known by
	// its tool_use_id (Asked).
	PairByContent Pairing = iota
	// PairByCallID: the agent names the call of a request, on a channel of
	// its own, by the id the model gave it, which its tool hooks carry as
	// tool_call_id; a call is known by that id (AskedByID).
	PairByCallID
)

// CallID is the id a call is known by, as tool hook ev names it ("" when
// it names none).
func (p Pairing) CallID(ev HookEvent) string {
	if p == PairByCallID {
		return ev.ToolCallID
	}
	return ev.ToolUseID
}

// BatchCallID is CallID of a call of a PostToolBatch.
func (p Pairing) BatchCallID(c BatchCall) string {
	if p == PairByCallID {
		return c.ToolCallID
	}
	return c.ToolUseID
}

// NewRequests are the requests of a session, none open yet.
func NewRequests(cfg RequestsConfig) *Requests {
	return &Requests{cfg: cfg}
}

// toolCall is a call PreToolUse started.
type toolCall struct {
	id, tool, agentID string
	// input is the call's input decoded (jsonValue); raw is as it came.
	input any
	raw   json.RawMessage
	// paired: a permission request about it came.
	paired bool
	// reported: the request was opened from the agent's blocked report
	// (QuestionShown), and its PermissionRequest has not come.
	reported bool
	// settled: it started before the agent was last at rest (Settle).
	settled bool
}

// Request is an open permission request: what the answer to it depends
// on.
type Request struct {
	// AgentID is the subagent that asked, "" for the main thread: a
	// background subagent's request outlives the main thread's turn.
	AgentID string
	// Question: it is a question to the user (RequestsConfig.QuestionTool).
	Question bool
	// Suggested: it came with permission suggestions (HasSuggestions), so
	// «always» is offered.
	Suggested bool
	// Ref is the agent's own id of a request paired by id, which an
	// answer sent to the agent names; "" when paired by content.
	Ref string
	// Typed: the engine typed an answer to it (Typing): the agent going on
	// is that answer, which the engine closes, not its auto mode.
	Typed bool
}

// jsonValue is raw decoded, so two inputs compare as values, not bytes;
// an input that is not JSON compares as its bytes.
func jsonValue(raw json.RawMessage) any {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	return v
}

// ToolName is the tool a hook names, "unknown" when it names none.
func ToolName(ev HookEvent) string {
	if ev.ToolName == "" {
		return "unknown"
	}
	return ev.ToolName
}

// HasSuggestions reports whether raw is a non-empty array or object of
// permission suggestions.
func HasSuggestions(raw []byte) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null" && s != "[]" && s != "{}"
}

// Started records the call of a PreToolUse.
func (r *Requests) Started(ev HookEvent) {
	id := r.cfg.Pairing.CallID(ev)
	if id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, &toolCall{id: id, tool: ToolName(ev), agentID: ev.AgentID, input: jsonValue(ev.ToolInput), raw: ev.ToolInput})
}

// AskedRequest is the request a permission request opened: its id, the
// call it is about ("" when none matched) and the subagent that asked.
// Known: the hook reports nothing new, because the agent's report opened
// the request already (QuestionShown), or because the agent names its
// requests on another channel (PairByCallID).
type AskedRequest struct {
	ID, Call, AgentID string
	Known             bool
}

// Prompting reports whether a tool's prompt is, or may be, on the agent's
// screen: a request is open, or a call that has not asked yet started
// since the agent was last at rest. A prompt can appear between PreToolUse
// and PermissionRequest.
func (r *Requests) Prompting() bool {
	return r.prompting(false)
}

// ExplainsBlocked also counts answered calls until they end or the agent
// returns to rest. A terminal report can lag behind the hook and its
// answer even though the prompt no longer blocks typing.
func (r *Requests) ExplainsBlocked() bool {
	return r.prompting(true)
}

func (r *Requests) prompting(includeAnswered bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.open.Len() > 0 {
		return true
	}
	for _, c := range r.calls {
		if !c.settled && (includeAnswered || !c.paired) {
			return true
		}
	}
	return false
}

// Open reports whether a request is open.
func (r *Requests) Open() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.open.Len() > 0
}

// Settle records that the agent is at rest (it reported idle or done): the
// calls still open, a background subagent's, asked nothing so far, and a
// prompt of the agent's from now on is not theirs.
func (r *Requests) Settle() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		c.settled = true
	}
}

// Asked opens the request of a PermissionRequest hook, paired by content.
// It goes by its call's id: a call asks once (its PermissionRequest pairs
// it, so the next request of the same tool and input pairs with another
// call). A request no open call of its subagent matches should not
// happen, since the engine installs PreToolUse for every tool; the agent
// waits on it all the same, so it is opened with an id of the provider's,
// unique in the session, and logged. A turn's end or an answer closes it.
func (r *Requests) Asked(ev HookEvent) AskedRequest {
	if r.cfg.Pairing == PairByCallID {
		// The agent's own request, named by id, opens it (AskedByID).
		return AskedRequest{Known: true}
	}
	tool, input := ToolName(ev), jsonValue(ev.ToolInput)
	r.mu.Lock()
	defer r.mu.Unlock()
	// The question the agent's report opened is the one it shows, so it
	// pairs first; then the oldest call that has not asked.
	var call *toolCall
	for _, reported := range []bool{true, false} {
		for _, c := range r.calls {
			if c.paired == reported && c.reported == reported && c.agentID == ev.AgentID && c.tool == tool && reflect.DeepEqual(c.input, input) {
				call = c
				break
			}
		}
		if call != nil {
			break
		}
	}
	a := AskedRequest{AgentID: ev.AgentID}
	if call != nil && call.reported {
		// The question the agent's report opened: it is the same request.
		call.reported = false
		a.ID, a.Call, a.Known = call.id, call.id, true
		return a
	}
	if call != nil {
		call.paired = true
		a.ID, a.Call = call.id, call.id
	} else {
		a.ID = r.unpairedLocked("tool", tool)
	}
	r.open.Ask(a.ID, Request{AgentID: ev.AgentID, Question: r.isQuestion(tool), Suggested: HasSuggestions(ev.PermissionSuggestions)})
	return a
}

// AskedByID opens the request the agent names by call, paired by id:
// callID is the id its request gives the call (CallID of the call's
// PreToolUse), ref the agent's own id of the request, and suggested
// whether it came with permission suggestions. The request is the call's,
// known by the call's id, with the call's tool and subagent. A call asks
// once: a second request about it, or one about no open call, should not
// happen; the agent waits on it all the same, so it is opened with an id
// of the provider's, unique in the session, and logged.
func (r *Requests) AskedByID(callID, ref string, suggested bool) AskedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	var call *toolCall
	for _, c := range r.calls {
		if c.id == callID && !c.paired {
			call = c
			break
		}
	}
	var a AskedRequest
	question := false
	if call != nil {
		call.paired = true
		question = r.isQuestion(call.tool)
		a = AskedRequest{ID: call.id, Call: call.id, AgentID: call.agentID}
	} else {
		a.ID = r.unpairedLocked("call", callID)
	}
	r.open.Ask(a.ID, Request{AgentID: a.AgentID, Question: question, Suggested: suggested, Ref: ref})
	return a
}

// Call is the tool and the input of open call id, as its PreToolUse gave
// them; "" and nil when no such call is open.
func (r *Requests) Call(id string) (tool string, input json.RawMessage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		if c.id == id {
			return c.tool, c.raw
		}
	}
	return "", nil
}

// isQuestion reports whether tool is the agent's own question tool.
func (r *Requests) isQuestion(tool string) bool {
	return r.cfg.QuestionTool != "" && tool == r.cfg.QuestionTool
}

// unpairedLocked is the id of a request that no open call matched, logged
// with what it named (key, value); r.mu is held.
func (r *Requests) unpairedLocked(key, value string) string {
	r.unpaired++
	id := fmt.Sprintf("%s%d", r.cfg.UnpairedPrefix, r.unpaired)
	if r.cfg.Log != nil {
		r.cfg.Log.Warn("tuihooks: permission request with no open tool call to pair it with", key, value, "id", id)
	}
	return id
}

// Ended closes call id (PostToolUse, PostToolUseFailure, PermissionDenied,
// or its rejection seen on another channel) and its request if one is
// open: it returns that request's id, nil when none was.
func (r *Requests) Ended(id string) []string {
	if id == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, c := range r.calls {
		if c.id == id {
			r.calls = append(r.calls[:i:i], r.calls[i+1:]...)
			break
		}
	}
	if e, _ := r.open.Remove(id); e != nil {
		return []string{id}
	}
	return nil
}

// CloseAll closes the main thread's open requests, which the agent no
// longer shows (its turn ended, a prompt started a new one, the
// conversation started or ended): it returns their ids. The main thread's
// calls end with it. A background subagent's calls and requests go on
// (its work does not end with the main turn) until that subagent ends
// (AgentEnded), unless allCalls (the conversation ended), which closes
// everything.
func (r *Requests) CloseAll(allCalls bool) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closeAllLocked(allCalls)
}

// Interrupted closes the main thread's open requests when its turn was
// interrupted (CloseAll). refused: a request the agent showed was refused.
// When the engine typed that refusal (answeredShown) the request is
// closed already; otherwise the user refused it in the terminal, and it
// is the oldest open one, which is denied. The agent no longer shows the
// others, whose outcome is not known (closed).
func (r *Requests) Interrupted(refused bool) (denied, closed []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	shown := ""
	if h := r.open.Head(); refused && !r.answeredShown && h != nil && h.Value.AgentID == "" {
		shown = h.Key
	}
	for _, id := range r.closeAllLocked(false) {
		if id == shown {
			denied = append(denied, id)
		} else {
			closed = append(closed, id)
		}
	}
	return denied, closed
}

// closeAllLocked is CloseAll; r.mu is held.
func (r *Requests) closeAllLocked(allCalls bool) []string {
	kept := r.calls[:0]
	for _, c := range r.calls {
		if !allCalls && c.agentID != "" {
			kept = append(kept, c)
		}
	}
	clear(r.calls[len(kept):])
	r.calls = kept
	var ids []string
	for _, e := range r.open.Entries() {
		if !allCalls && e.Value.AgentID != "" {
			continue
		}
		r.open.Remove(e.Key)
		ids = append(ids, e.Key)
	}
	return ids
}

// AgentEnded closes subagent agentID's open calls and requests, which the
// agent no longer shows once that subagent stopped (its SubagentStop, or
// another channel's end of its task): it returns the requests' ids. The
// main thread's and the other subagents' go on.
func (r *Requests) AgentEnded(agentID string) []string {
	if agentID == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = slices.DeleteFunc(r.calls, func(c *toolCall) bool { return c.agentID == agentID })
	var ids []string
	for _, e := range r.open.Entries() {
		if e.Value.AgentID == agentID {
			r.open.Remove(e.Key)
			ids = append(ids, e.Key)
		}
	}
	return ids
}

// Answering is the request an answer naming id is for. The agent shows
// one request at a time, its oldest, and keys answer that one: an answer
// that names none is for it, and one that names another open request
// cannot be typed (provider.ErrNotPending), nor one with none open.
func (r *Requests) Answering(id string) (key string, req Request, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	head := r.open.Head()
	if head == nil {
		return "", Request{}, fmt.Errorf("tuihooks: no request open: %w", provider.ErrNotPending)
	}
	if id != "" && id != head.Key {
		return "", Request{}, fmt.Errorf("tuihooks: request %q is not the one the agent shows (%q): %w", id, head.Key, provider.ErrNotPending)
	}
	return head.Key, head.Value, nil
}

// Claim is the open request an answer naming id is for, when the agent
// takes the answer to any of its open requests by the request's own id
// (Request.Ref, an agent that pairs by id) rather than keys for the one
// it shows: id names it, "" the only one open (with several, an answer
// naming none cannot tell which it is for). A request not open, already
// being answered, or with no id of the agent's cannot be answered so
// (provider.ErrNotPending). The request is then the engine's to answer
// (Typing): Answered closes it once the answer went, Unclaim gives it back
// if it could not go. One request is claimed by its own key alone, so an
// answer never reaches another.
func (r *Requests) Claim(id string) (key string, req Request, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.open.Head()
	if id != "" {
		e = r.open.Find(func(e *agentkit.Entry[Request]) bool { return e.Key == id })
	}
	switch {
	case id == "" && r.open.Len() > 1:
		return "", Request{}, fmt.Errorf("tuihooks: an answer naming no request, %d open: %w", r.open.Len(), provider.ErrNotPending)
	case e == nil:
		return "", Request{}, fmt.Errorf("tuihooks: request %q is not open: %w", id, provider.ErrNotPending)
	case e.Value.Typed:
		return "", Request{}, fmt.Errorf("tuihooks: request %q is being answered: %w", e.Key, provider.ErrNotPending)
	case e.Value.Ref == "":
		return "", Request{}, fmt.Errorf("tuihooks: request %q has no id of the agent's: %w", e.Key, provider.ErrNotPending)
	}
	e.Value.Typed = true
	r.answeredShown = true
	return e.Key, e.Value, nil
}

// Unclaim gives back request key, claimed (Claim) by an answer that could
// not be sent.
func (r *Requests) Unclaim(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.open.Find(func(e *agentkit.Entry[Request]) bool { return e.Key == key }); e != nil {
		e.Value.Typed = false
	}
}

// Responded closes the open request the agent's own id ref names
// (Request.Ref, an agent that pairs by id), when the agent reports it was
// answered: in its terminal, or by an answer the engine sent. It returns
// the request's key and what it was, and false when no open request has
// that id (the engine's answer closed it already, or none was). The call
// stays open until its own end.
func (r *Requests) Responded(ref string) (key string, req Request, ok bool) {
	if ref == "" {
		return "", Request{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.open.Find(func(e *agentkit.Entry[Request]) bool { return e.Value.Ref == ref })
	if e == nil {
		return "", Request{}, false
	}
	key, req = e.Key, e.Value
	r.open.Remove(key)
	return key, req, true
}

// QuestionShown opens the request of a question the agent shows (its
// blocked report of kind question) when no PermissionRequest opened one:
// an agent may ask some questions with no such hook, in the permission
// modes that skip its permission prompts. The question is the oldest call
// of the agent's question tool that started since the agent was last at rest
// and asked nothing; with none, nothing opens. Its PermissionRequest, if
// it comes later, opens nothing more (Asked). It closes as the others do:
// by an answer, its call's end, or the main thread's.
func (r *Requests) QuestionShown() (AskedRequest, json.RawMessage, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		if c.paired || c.settled || !r.isQuestion(c.tool) {
			continue
		}
		c.paired, c.reported = true, true
		r.open.Ask(c.id, Request{AgentID: c.agentID, Question: true})
		return AskedRequest{ID: c.id, Call: c.id, AgentID: c.agentID}, c.raw, true
	}
	return AskedRequest{}, nil, false
}

// WentOn closes the request the agent showed when it reports it goes on
// (working after blocked) and the engine typed no answer to it: its auto
// mode allowed the call, or the user answered in the terminal. It is the
// oldest open request, the one the agent shows, if it is the main
// thread's; a subagent's waits for its call's end. After the engine
// answered what the agent showed, nothing closes: the request behind it,
// two parallel calls of the main thread, is not the one that went on. It
// returns its id, nil when none closed.
func (r *Requests) WentOn() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.answeredShown {
		return nil
	}
	head := r.open.Head()
	if head == nil || head.Value.AgentID != "" || head.Value.Typed {
		return nil
	}
	r.open.Remove(head.Key)
	return []string{head.Key}
}

// Typing records that the engine types the answer to request key, before
// the keys go: the agent may report it goes on before the answer returns.
func (r *Requests) Typing(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answeredShown = true
	if e := r.open.Find(func(e *agentkit.Entry[Request]) bool { return e.Key == key }); e != nil {
		e.Value.Typed = true
	}
}

// Shown records that the agent reports it blocked: what it shows now was
// not answered by the engine (answeredShown).
func (r *Requests) Shown() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answeredShown = false
}

// Answered closes request key, answered: the session closed it already,
// so nothing reports it.
func (r *Requests) Answered(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open.Remove(key)
}
