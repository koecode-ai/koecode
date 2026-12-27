// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// permission is an open session/request_permission: the request to
// answer and the options it offers.
type permission struct {
	req     *jsonrpc.Request
	options []protocol.PermissionOption
}

// option is the id of the offered option of kind; false when the request
// does not offer it.
func (p permission) option(kind protocol.PermissionOptionKind) (protocol.PermissionOptionId, bool) {
	for _, o := range p.options {
		if o.Kind == kind {
			return o.OptionID, true
		}
	}
	return "", false
}

// permissionID is the id of the permission request rpcID of the
// session's server number server about tool call toolCall: a server does
// not reuse its JSON-RPC ids while it runs and the session numbers its
// servers (a restart starts another, whose ids start again), so a tool
// call that asks twice asks with two ids, and a late answer to the first
// cannot reach the second. A string id and a number id of the same text
// differ.
func permissionID(toolCall string, server uint64, rpcID json.RawMessage) string {
	key := strings.TrimSpace(string(rpcID))
	if u, err := strconv.Unquote(key); err == nil {
		key = "s" + u
	} else {
		key = "n" + key
	}
	return toolCall + "/" + strconv.FormatUint(server, 10) + "/" + key
}

// requestPermission decides the agent's request (decide), from the
// session's server number server: a KoeCode tool the list allows is
// answered at once, anything else is kept open by the request's own id
// (permissionID) and reported at once, whatever other requests are open,
// with its tool call's id apart (ToolCallID) to pair it with the call. One
// that comes after the client cancelled the turn, or with no turn, is
// answered cancelled.
func (s *session) requestPermission(req *jsonrpc.Request, server uint64) {
	var r protocol.RequestPermissionRequest
	if err := json.Unmarshal(req.Params, &r); err != nil {
		_ = req.Fail(jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	id := string(r.ToolCall.ToolCallID)
	m := s.mapper
	m.mu.Lock()
	if m.cancelled || !m.turn.IsOpen() {
		m.mu.Unlock()
		answerCancelled(req)
		return
	}
	// What the request tells of the tool call, over what its updates did.
	t := agentkit.Tool[tool]{ID: id, Name: id}
	if known := m.turn.Tool(id); known != nil {
		t = *known
		t.Data.paths = slices.Clone(known.Data.paths)
	}
	learn(&t, r.ToolCall)
	input := r.ToolCall.RawInput
	if len(input) == 0 {
		input = t.Input
	}
	pc := permissionCase{
		mode: s.PermissionMode(), kind: t.Data.kind, paths: t.Data.paths,
		koecodeTool: koecodeCall(t.Data.kind, t.Name, t.Data.name), orchestrator: s.Cfg.Orchestrator, options: r.Options,
	}
	if s.Cfg.PlanAgent != nil {
		// A plan agent: nobody watches, so its rule answers at once; a
		// request without the option wanted is cancelled, never shown.
		m.mu.Unlock()
		d := planDecide(*s.Cfg.PlanAgent, pc)
		s.log.Info("acp: plan agent's permission answered", "tool", t.Name, "verdict", d.verdict, "option", d.option)
		if d.option == "" {
			answerCancelled(req)
			return
		}
		_ = req.Reply(selected(d.option))
		return
	}
	p := permission{req: req, options: r.Options}
	d := decide(pc)
	if d.verdict != verdictAsk {
		if d.approval != "" {
			m.approvals[id] = d.approval
			if open := m.turn.Tool(id); open != nil {
				open.Approval = d.approval
			}
		}
		m.mu.Unlock()
		s.log.Debug("acp: KoeCode tool allowed by its name", "tool", t.Name, "mode", pc.mode, "option", d.option, "approval", d.approval)
		_ = req.Reply(selected(d.option))
		return
	}
	_, always := p.option(protocol.PermissionOptionKindAllowAlways)
	key := permissionID(id, server, req.ID)
	m.perms.Ask(key, p)
	// The session ends the stretch of thinking open with the request: so
	// does the numbering, and the next update ends none.
	m.ids.endThought()
	m.mu.Unlock()
	s.Emit(provider.Event{
		Kind: provider.EvPermissionRequested, Signal: provider.SignalProtocol, Tool: t.Name, ToolUseID: key, ToolCallID: id, Input: input,
		Permission: texts.PermissionMessage(t.Name), AllowAlways: always, Options: permissionOptions(r.Options), Raw: req.Params,
	})
}

// permissionOptions are the agent's options as the session lists them:
// each with its id, its kind (one the engine does not know kept) and its
// name. The session bounds them.
func permissionOptions(opts []protocol.PermissionOption) []koewire.PermissionOption {
	out := make([]koewire.PermissionOption, 0, len(opts))
	for _, o := range opts {
		po := koewire.PermissionOption{OptionID: string(o.OptionID), Kind: koewire.PermissionOptionKind(o.Kind)}
		if o.Name != "" {
			po.Name = new(o.Name)
		}
		out = append(out, po)
	}
	return out
}

// selected is the answer that picks option.
func selected(option protocol.PermissionOptionId) protocol.RequestPermissionResponse {
	return protocol.RequestPermissionResponse{Outcome: protocol.RequestPermissionOutcomeSelected{OptionID: option, Outcome: "selected"}.RequestPermissionOutcome()}
}

// answerCancelled answers a permission request cancelled.
func answerCancelled(req *jsonrpc.Request) {
	_ = req.Reply(protocol.RequestPermissionResponse{Outcome: protocol.RequestPermissionOutcomeCancelled{Outcome: "cancelled"}.RequestPermissionOutcome()})
}

// AnswerPermission implements provider.Session: the answer to the open
// request it names, any of them (several may be open). An answer by
// OptionID picks that option of the request's own; otherwise (no OptionID,
// or one of the engine's own ids, when the session could use none of the
// agent's options) allow is allow_once, always allow_always, deny
// reject_once. An answer naming no open request is provider.ErrNotPending;
// an option the request does not offer, or an answer by option number, is
// provider.ErrInvalidAnswer. Nothing is sent then.
func (s *session) AnswerPermission(_ context.Context, a provider.PermissionAnswer) error {
	m := s.mapper
	m.mu.Lock()
	i := m.perms.Index(a.ToolUseID)
	if a.ToolUseID == "" || i < 0 {
		m.mu.Unlock()
		return provider.ErrNotPending
	}
	if a.Option != nil {
		m.mu.Unlock()
		return provider.ErrInvalidAnswer
	}
	p := m.perms.Entries()[i].Value
	opt, ok := p.answer(a)
	if !ok {
		m.mu.Unlock()
		return provider.ErrInvalidAnswer
	}
	m.perms.Remove(a.ToolUseID)
	m.mu.Unlock()
	return p.req.Reply(selected(opt))
}

// answer is the option answer a picks of the request: the one it names by
// id, else the one of the kind its decision gives; false when the request
// has none such.
func (p permission) answer(a provider.PermissionAnswer) (protocol.PermissionOptionId, bool) {
	if a.OptionID != "" {
		for _, o := range p.options {
			if string(o.OptionID) == a.OptionID {
				return o.OptionID, true
			}
		}
		switch a.OptionID {
		case provider.PermissionOptionAllowOnce, provider.PermissionOptionAllowAlways, provider.PermissionOptionRejectOnce:
		default:
			return "", false
		}
	}
	kind := protocol.PermissionOptionKindRejectOnce
	switch {
	case a.Granted && a.Always:
		kind = protocol.PermissionOptionKindAllowAlways
	case a.Granted:
		kind = protocol.PermissionOptionKindAllowOnce
	}
	return p.option(kind)
}

// closePermissions answers every open request cancelled, each reported
// resolved, closed: the turn was cancelled or ended, nobody answered it,
// and the agent takes no answer to it any more.
func (s *session) closePermissions() {
	m := s.mapper
	m.mu.Lock()
	open := m.perms.Entries()
	m.perms.Clear()
	m.mu.Unlock()
	for _, e := range open {
		answerCancelled(e.Value.req)
		s.Emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: e.Key, Resolution: provider.PermissionClosed})
	}
}
