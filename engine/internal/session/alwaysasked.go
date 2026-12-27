// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The KoeCode tools a role is always asked about
// (provider.AlwaysAskedTools) run only with the user's yes to that very
// call. Most agents ask on their own, told by their settings, but an agent
// may decide by itself (the reviewer of Codex's automatic mode). So the
// engine checks each call as it arrives (Manager.ApproveCall): it runs when
// the user already said yes to the agent's card about it (a consent), and
// otherwise waits for a card of the engine's own (PendingEngineApproval).
//
// A consent is the engine's record of what the user did, never what the
// agent tells: an answer that came through the engine, or a key typed in
// the agent's terminal with the card on its screen. It is for one tool with
// the arguments the card had, for one call, and goes with its turn.

// engineApproval is a call that waits for the user.
type engineApproval struct {
	// allowed: the user said yes, set (under l.mu) just before the entry
	// closes.
	allowed bool
	done    chan struct{}
	// result is the outcome, set before done closes.
	result bool
}

// consent is an agent's card about a call of a tool that always asks.
type consent struct {
	toolUseID string
	// tool is the engine's name of the tool (mcp__koecode__<tool>), and
	// args the arguments the card had.
	tool string
	args map[string]any
	// yes: the user allowed it. used: its call came.
	yes, used bool
	// closed: the card is no longer open.
	closed bool
}

// ApproveCall reports whether session id may run a call of the KoeCode
// tool with args, waiting for the user when no yes of theirs covers it. In
// bypassPermissions, where nothing asks, the agent's own rules are the only
// ones. The call does not run when the user refuses, the turn is cancelled,
// the session ends or ctx does (the agent dropped it). Its error is for a
// call that cannot be asked about: ErrAskBusy, or the session not running.
func (m *Manager) ApproveCall(ctx context.Context, id, tool string, args map[string]any) (bool, error) {
	id = ids.Norm(id)
	l, err := m.running(ctx, id)
	if err != nil {
		return false, err
	}
	tool = provider.KoeCodeToolPrefix + tool
	if !l.alwaysAsked(tool) {
		return true, nil
	}
	if rec, ok := m.store.Session(id); ok && rec.Session.PermissionMode != nil && *rec.Session.PermissionMode == koewire.PermissionModeBypassPermissions {
		return true, nil
	}
	if l.takeConsent(tool, args) {
		return true, nil
	}
	shown, err := json.Marshal(args)
	if err != nil {
		return false, err
	}
	call := &engineApproval{done: make(chan struct{})}
	key := "koecode-call-" + ids.UUID()
	l.mu.Lock()
	if len(l.approvals) >= maxAskWaiting {
		l.mu.Unlock()
		return false, ErrAskBusy
	}
	if l.approvals == nil {
		l.approvals = make(map[string]*engineApproval)
	}
	l.approvals[key] = call
	l.mu.Unlock()
	if !l.callHeld(key, tool, string(shown)) {
		// The session is no longer active (it ended meanwhile).
		l.mu.Lock()
		delete(l.approvals, key)
		l.mu.Unlock()
		return false, ErrNotRunning
	}
	select {
	case <-call.done:
		return call.result, nil
	case <-l.stopped:
		return false, nil
	case <-ctx.Done():
	}
	// The agent dropped the call: its card goes, refused.
	l.answering.Lock()
	defer l.answering.Unlock()
	if _, ok := l.pending(key); ok {
		l.apply(PermissionResponded(key, false, false), nil)
	}
	return false, nil
}

// callHeld queues the card of the held call key, with the arguments it
// runs with. It reports whether the session took it.
func (l *liveSession) callHeld(key, tool, args string) bool {
	l.answerGate.RLock()
	defer l.answerGate.RUnlock()
	return l.permissionRequested(provider.Event{
		Kind:       provider.EvPermissionRequested,
		Signal:     provider.SignalProtocol,
		Tool:       tool,
		ToolUseID:  key,
		Permission: texts.PermissionMessage(args),
		Time:       l.m.cfg.Now(),
	}, PendingEngineApproval)
}

// approveCall records the user's yes to the held call key, which goes on as
// its entry closes.
func (l *liveSession) approveCall(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if call := l.approvals[key]; call != nil {
		call.allowed = true
	}
}

// closeApproval ends the held call whose entry c left the queue: it runs
// only when the user allowed it. l.mu held.
func (l *liveSession) closeApproval(c Closed) {
	call := l.approvals[c.ToolUseID]
	if call == nil {
		return
	}
	delete(l.approvals, c.ToolUseID)
	call.result = call.allowed
	close(call.done)
}

// noteCard keeps what an agent's card asks when it is about a tool that
// always asks. One whose arguments the agent does not give proves nothing
// about the call, and is not kept.
func (l *liveSession) noteCard(ev provider.Event) {
	tool, args, ok := alwaysAskedCall(ev.Tool, ev.Input, l.orchestrator)
	if !ok || ev.ToolUseID == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.ContainsFunc(l.consents, func(c *consent) bool { return c.toolUseID == ev.ToolUseID }) {
		l.consents = append(l.consents, &consent{toolUseID: ev.ToolUseID, tool: tool, args: args})
	}
}

// consentTo records the user's answer to the agent's card toolUseID.
func (l *liveSession) consentTo(toolUseID string, yes bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.consents {
		if c.toolUseID == toolUseID {
			c.yes = yes
		}
	}
}

// typedAnswer takes note of what a client typed in the agent's terminal:
// an accepting key answers the card the agent shows, the oldest open one
// whose call has not come. A refusal there needs no key of its own: the
// agent's report closes the card (closeCard).
func (l *liveSession) typedAnswer(data []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.consents) == 0 || !acceptingKey(data, l.terminalYesKeys()) {
		return
	}
	_, ctx := l.fsm.Snapshot()
	for _, p := range ctx.Pending {
		i := slices.IndexFunc(l.consents, func(c *consent) bool { return c.toolUseID == p.ToolUseID })
		if i >= 0 && l.consents[i].used {
			continue
		}
		if i >= 0 {
			l.consents[i].yes = true
		}
		return
	}
}

// acceptingKey reports whether data is a key that can allow a request in an
// agent's terminal: Enter, «y» or one of yesKeys (provider.TerminalYes),
// alone in what was typed, so that neither a paste nor a terminal's own
// reports count.
func acceptingKey(data []byte, yesKeys string) bool {
	key := strings.TrimSuffix(string(data), "\r")
	switch {
	case len(data) == 0 || len(key) > 1:
		return false
	case key == "":
		return true
	}
	return strings.Contains("yY"+yesKeys, key)
}

// terminalYesKeys are the numbers that allow a request in the agent's
// terminal: «1» unless its session names more.
func (l *liveSession) terminalYesKeys() string {
	if y, ok := l.ps.(provider.TerminalYes); ok {
		return y.TerminalYesKeys()
	}
	return "1"
}

// takeConsent uses up a yes of the user's to a call of tool with args.
func (l *liveSession) takeConsent(tool string, args map[string]any) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, c := range l.consents {
		if !c.yes || c.used || c.tool != tool || !sameArguments(c.args, args) {
			continue
		}
		c.used = true
		if c.closed {
			l.consents = slices.Delete(l.consents, i, i+1)
		}
		return true
	}
	return false
}

// closeCard follows the agent's card c out of the queue: a yes waits for
// its call, anything else goes. l.mu held.
func (l *liveSession) closeCard(c Closed) {
	allowed := c.Outcome == koewire.ChatPermissionOutcomeAllowed || c.Outcome == koewire.ChatPermissionOutcomeAllowedAlways
	l.consents = slices.DeleteFunc(l.consents, func(k *consent) bool {
		if k.toolUseID != c.ToolUseID {
			return false
		}
		k.closed = true
		return !allowed || !k.yes || k.used
	})
}

// forgetConsents drops every yes no call used (a cancel).
func (l *liveSession) forgetConsents() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.forgetConsentsLocked()
}

// forgetConsentsLocked is forgetConsents with l.mu held. The cards still
// open stay, unanswered.
func (l *liveSession) forgetConsentsLocked() {
	l.consents = slices.DeleteFunc(l.consents, func(c *consent) bool {
		c.yes = false
		return c.closed
	})
}

// sameArguments compares two calls' arguments as JSON values, so neither
// the order of the keys nor how a number travelled matters.
func sameArguments(a, b map[string]any) bool {
	na, okA := plainJSON(a)
	nb, okB := plainJSON(b)
	return okA && okB && reflect.DeepEqual(na, nb)
}

func plainJSON(v map[string]any) (out map[string]any, ok bool) {
	b, err := json.Marshal(v)
	if err != nil || json.Unmarshal(b, &out) != nil {
		return nil, false
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, true
}

// alwaysAskedCall is the call an agent's card is about, when it names
// without doubt one of the role's tools that always ask, as the agents
// name a tool of the koecode server, and gives its arguments.
func alwaysAskedCall(name string, input json.RawMessage, orchestrator bool) (tool string, args map[string]any, ok bool) {
	i := slices.IndexFunc(provider.AlwaysAskedTools(orchestrator), func(t string) bool { return namesTool(name, t) })
	if i < 0 || json.Unmarshal(input, &args) != nil || args == nil {
		return "", nil, false
	}
	// An agent that runs MCP tools through one of its own gives the call
	// inside: {"tool_name": …, "tool_input": {…}}.
	if inner, isMap := args["tool_input"].(map[string]any); isMap {
		if n, _ := args["tool_name"].(string); namesTool(n, provider.AlwaysAskedTools(orchestrator)[i]) {
			args = inner
		}
	}
	return provider.AlwaysAskedTools(orchestrator)[i], args, true
}

// namesTool reports whether name is how an agent calls tool
// (mcp__koecode__<tool>): that name, the server's and the tool's joined
// (koecode_x, koecode__x, koecode-x), or «x (koecode MCP Server)».
func namesTool(name, tool string) bool {
	short := strings.TrimPrefix(tool, provider.KoeCodeToolPrefix)
	const server = provider.KoeCodeMCPName
	return slices.Contains([]string{tool, server + "_" + short, server + "__" + short, server + "-" + short, short + " (" + server + " MCP Server)"}, name)
}
