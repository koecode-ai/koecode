// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// ToolPermissions is the tool of an approval of wider permissions
// (item/permissions/requestApproval): it has no item of its own.
const ToolPermissions = "requestPermissions"

// Decisions of an approval of a command or a file change.
const (
	decisionAccept           = "accept"
	decisionAcceptForSession = "acceptForSession"
	decisionDecline          = "decline"
)

// approvalKind is what an approval asks for.
type approvalKind int

const (
	approveCommand approvalKind = iota + 1
	approveFile
	approvePermissions
	// approveTool is a KoeCode tool call that asks (an MCP elicitation).
	approveTool
)

// approval is an open approval request of the server: reported when the
// server asks it, open until the server resolves it
// (serverRequest/resolved) or the session closes it (closeApprovals).
type approval struct {
	req  *jsonrpc.Request
	kind approvalKind
	// toolUseID names the request in the engine (provider.Event's and
	// PermissionAnswer's ToolUseID), never reused in the session: its
	// item's id and its JSON-RPC request id.
	toolUseID string
	// profile is the permissions asked (approvePermissions).
	profile json.RawMessage
	// amendment is the rule Codex proposes for a command's «always»
	// (proposedExecpolicyAmendment): accepted with it, Codex itself runs
	// the matching commands without asking again.
	amendment []string
	// tool is the KoeCode tool of an approveTool, and input its arguments
	// as Codex gives them (nil when it does not).
	tool  string
	input json.RawMessage
	// how is set when the engine approves it on its own, without a card.
	how provider.Approval
	// answered: the engine answered it (its close is the engine's, not
	// reported).
	answered bool
}

// response is the approval's answer to the server: decision is accept,
// acceptForSession or decline. A command's «always» (acceptForSession) is
// Codex's own acceptWithExecpolicyAmendment when Codex proposed a rule.
// Wider permissions are granted for the turn
// (accept) or the session (acceptForSession), or none (decline: an empty
// profile).
func (a *approval) response(decision string) any {
	switch a.kind {
	case approveTool:
		if decision == decisionDecline {
			return protocol.McpServerElicitationRequestResponse{Action: protocol.McpServerElicitationActionDecline}
		}
		return protocol.McpServerElicitationRequestResponse{Action: protocol.McpServerElicitationActionAccept, Content: json.RawMessage("{}")}
	case approvePermissions:
	default:
		if decision == decisionAcceptForSession && len(a.amendment) > 0 {
			return map[string]any{"decision": map[string]any{
				"acceptWithExecpolicyAmendment": map[string]any{"execpolicy_amendment": a.amendment},
			}}
		}
		return map[string]string{"decision": decision}
	}
	switch decision {
	case decisionAccept:
		return map[string]any{"permissions": a.profile, "scope": protocol.PermissionGrantScopeTurn}
	case decisionAcceptForSession:
		return map[string]any{"permissions": a.profile, "scope": protocol.PermissionGrantScopeSession}
	}
	return map[string]any{"permissions": map[string]any{}}
}

// requestKey is a JSON-RPC id as text, the same for the request and for
// the requestId of serverRequest/resolved.
func requestKey(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if u, err := strconv.Unquote(s); err == nil {
		return "s:" + u
	}
	return "n:" + s
}

// serverRequest answers the server's own requests. Approvals of
// commands, file changes and wider permissions of the session's thread
// are reported as permissions when they come; in plan mode they are declined
// at once without showing them (plan never opens a way to write). An
// approval of a tool call of the engine's
// own MCP server (an elicitation) is accepted or shown as Claude Code's
// settings do (elicitation). Every other request is answered at once with
// the refusal its schema has, or a JSON-RPC error, and logged: the turn
// never waits for it.
func (s *session) serverRequest(req *jsonrpc.Request) {
	switch req.Method {
	case protocol.MethodItemCommandExecutionRequestApproval:
		var p protocol.CommandExecutionRequestApprovalParams
		if s.badParams(req, &p) {
			return
		}
		a := &approval{kind: approveCommand, amendment: p.ProposedExecpolicyAmendment}
		s.approve(req, a, ToolCommand, p.ThreadID, p.ItemID, commandMessage(p))
	case protocol.MethodItemFileChangeRequestApproval:
		var p protocol.FileChangeRequestApprovalParams
		if s.badParams(req, &p) {
			return
		}
		s.approve(req, &approval{kind: approveFile}, ToolFileChange, p.ThreadID, p.ItemID, s.mapper.fileMessage(p))
	case protocol.MethodItemPermissionsRequestApproval:
		var p struct {
			protocol.PermissionsRequestApprovalParams
			Permissions json.RawMessage `json:"permissions"`
		}
		if s.badParams(req, &p) {
			return
		}
		var profile protocol.RequestPermissionProfile
		_ = json.Unmarshal(p.Permissions, &profile)
		if len(p.Permissions) == 0 || string(p.Permissions) == "null" {
			p.Permissions = json.RawMessage("{}")
		}
		s.approve(req, &approval{kind: approvePermissions, profile: p.Permissions}, ToolPermissions, p.ThreadID, p.ItemID, permissionsMessage(p.Reason, profile))
	case protocol.MethodMcpServerElicitationRequest:
		s.elicitation(req)
	case protocol.MethodItemToolCall:
		// The engine registers no dynamic tools.
		s.turnDown(req, protocol.NewDynamicToolCallResponse(protocol.DynamicToolCallContentItems{ContentItems: []protocol.DynamicToolCallOutputContentItem{}, Success: false}))
	case protocol.MethodExecCommandApproval, protocol.MethodApplyPatchApproval:
		// The old approvals (before the v2 API): denied.
		denied := protocol.NewReviewDecision(map[string]any{"denied": map[string]string{"rejection": "koecode answers the v2 approvals only"}})
		s.turnDown(req, map[string]any{"decision": denied})
	default:
		// item/tool/requestUserInput (experimental, off), the account's
		// tokens, attestation and anything unknown.
		s.log.Info("codex: server request turned down", "method", req.Method)
		_ = req.Fail(jsonrpc.CodeMethodNotFound, "koecode does not handle "+req.Method)
	}
}

// badParams answers a request whose params do not decode with an error.
func (s *session) badParams(req *jsonrpc.Request, v any) bool {
	if err := json.Unmarshal(req.Params, v); err != nil {
		s.log.Warn("codex: server request with bad params", "method", req.Method, "err", err)
		_ = req.Fail(jsonrpc.CodeInvalidParams, err.Error())
		return true
	}
	return false
}

// turnDown answers req with result, a refusal, and logs it.
func (s *session) turnDown(req *jsonrpc.Request, result any) {
	s.log.Info("codex: server request turned down", "method", req.Method)
	_ = req.Reply(result)
}

// approve shows approval a (its kind and fields set) of tool by thread,
// about item's tool call ("" for none), or answers it at once: declined
// for a thread that is not the session's; accepted when the engine
// approves it on its own (a.how, marked on item's tool call, the only kind
// plan mode accepts); else declined in plan mode or for a plan agent.
func (s *session) approve(req *jsonrpc.Request, a *approval, tool, thread, item, message string) {
	key := requestKey(req.ID)
	a.req, a.toolUseID = req, approvalRequestID(item, key)
	// Whatever the answer, it is the engine's: the item's "declined" end is
	// that answer, not a block of the reviewer.
	s.mapper.reached(item)
	sub, ours := s.mapper.owns(thread)
	switch {
	case !ours:
		s.log.Info("codex: approval of another thread declined", "method", req.Method, "thread", thread)
		_ = req.Reply(a.response(decisionDecline))
		return
	case a.how != "":
		s.log.Info("codex: approval accepted by the engine", "method", req.Method, "tool", tool, "approval", string(a.how))
		s.mapper.approved(item, a.tool, a.how)
		_ = req.Reply(a.response(decisionAccept))
		return
	case s.PermissionMode() == koewire.PermissionModePlan:
		s.log.Info("codex: approval declined in plan mode", "method", req.Method)
		_ = req.Reply(a.response(decisionDecline))
		return
	case s.Cfg.PlanAgent != nil:
		// A plan agent runs with no sandbox (PlanAgentPolicy): whatever
		// Codex still asks is refused at once (nobody watches).
		s.log.Info("codex: plan agent's approval declined", "method", req.Method, "tool", tool)
		_ = req.Reply(a.response(decisionDecline))
		return
	}
	raw := append(json.RawMessage(nil), req.Params...)
	ev := provider.Event{
		Kind:       provider.EvPermissionRequested,
		Signal:     provider.SignalProtocol,
		Tool:       tool,
		ToolUseID:  a.toolUseID,
		ToolCallID: item,
		Input:      a.input,
		Permission: texts.PermissionMessage(message),
		// The session layer withholds it for the role's
		// provider.AlwaysAskedTools.
		AllowAlways: true,
		SubagentID:  sub,
		Raw:         raw,
	}
	s.deliver(s.mapper.ask(key, a, ev))
}

// elicitation answers an MCP server's elicitation. An approval of
// a tool call of the engine's own server (codex_approval_kind
// mcp_tool_call) follows the same list as Claude Code's settings, by the
// tool's name (Codex has no way to pre-allow an MCP tool): one of
// provider.KoeCodeReadOnlyTools is accepted in every mode, plan too; one
// of provider.KoeCodeToolAllowed for the session's role (Koe's lacks the
// tools with effect), or a tool the person allowed «always» in the
// session, is accepted but in plan mode; any other
// (delete_session, start_process…) is shown as a permission, and declined
// in plan mode. Codex asks
// few in plan: with approval policy never it refuses every MCP call that
// needs approval (measured with 0.167.2). The engine's acceptances are
// marked on the call. Anything else is declined.
func (s *session) elicitation(req *jsonrpc.Request) {
	var p struct {
		ThreadID   string `json:"threadId"`
		ServerName string `json:"serverName"`
		Message    string `json:"message"`
		Meta       struct {
			Kind   string          `json:"codex_approval_kind"`
			Tool   string          `json:"tool_name"`
			Params json.RawMessage `json:"tool_params"`
		} `json:"_meta"`
	}
	_ = json.Unmarshal(req.Params, &p)
	if p.ServerName != provider.KoeCodeMCPName || p.Meta.Kind != "mcp_tool_call" || p.Meta.Tool == "" {
		s.otherElicitation(req, p.ThreadID, p.ServerName, p.Meta.Tool, p.Message, p.Meta.Params)
		return
	}
	tool := mcpTool(provider.KoeCodeMCPName, p.Meta.Tool)
	if s.Cfg.PlanAgent != nil {
		// A plan agent runs its role's KoeCode tools and no other, at once.
		action := protocol.McpServerElicitationActionDecline
		var content json.RawMessage
		if s.Cfg.PlanAgent.Allow(tool, p.Meta.Params) {
			action, content = protocol.McpServerElicitationActionAccept, json.RawMessage("{}")
		}
		_ = req.Reply(protocol.McpServerElicitationRequestResponse{Action: action, Content: content})
		return
	}
	a := &approval{kind: approveTool, tool: tool, input: p.Meta.Params}
	plan := s.PermissionMode() == koewire.PermissionModePlan
	switch {
	case slices.Contains(provider.KoeCodeReadOnlyTools, tool),
		!plan && provider.KoeCodeToolAllowed(tool, s.Cfg.Orchestrator):
		a.how = provider.ApprovalAuto
	case !plan && s.mapper.allowedAlways(tool):
		a.how = provider.ApprovalAlways
	}
	message := p.Message
	if len(p.Meta.Params) > 0 && string(p.Meta.Params) != "null" {
		message = string(p.Meta.Params)
	}
	s.approve(req, a, tool, p.ThreadID, "", message)
}

// otherElicitation answers the elicitation of an MCP server that is not
// the engine's (the user's servers, Codex's own config.toml ones): the
// person sees it as a permission of the server's tool (mcp__server__tool,
// or mcp__server__elicitation when it names none) and accepts or declines
// it; «always» is remembered for the session as for KoeCode's tools.
// Plan mode declines it (approve), and a plan agent too: nobody watches
// it, and it runs its role's tools only.
func (s *session) otherElicitation(req *jsonrpc.Request, thread, server, toolName, message string, params json.RawMessage) {
	if s.Cfg.PlanAgent != nil || server == "" || server == provider.KoeCodeMCPName {
		s.log.Info("codex: server request turned down", "method", req.Method, "server", server)
		_ = req.Reply(protocol.McpServerElicitationRequestResponse{Action: protocol.McpServerElicitationActionDecline})
		return
	}
	if toolName == "" {
		toolName = "elicitation"
	}
	tool := mcpTool(server, toolName)
	a := &approval{kind: approveTool, tool: tool}
	if s.PermissionMode() != koewire.PermissionModePlan && s.mapper.allowedAlways(tool) {
		a.how = provider.ApprovalAlways
	}
	if len(params) > 0 && string(params) != "null" {
		message = string(params)
	}
	s.log.Info("codex: MCP server request shown", "method", req.Method, "server", server, "tool", tool)
	s.approve(req, a, tool, thread, "", message)
}

// AnswerPermission implements provider.Session: the open approval the
// answer names, any of them, gets accept (allow), acceptForSession
// (always; a command with a rule Codex proposed takes the rule, a KoeCode
// tool is remembered by the engine and accepted) or decline (deny) as its
// response. A per-option answer (Claude Code's) is ErrInvalidAnswer and
// sends nothing. An answer that names no open approval (no ToolUseID, or
// one the server resolved or that was answered already, from another
// device) is ErrNotPending and sends nothing: an approval is only ever
// granted by an answer to it.
func (s *session) AnswerPermission(_ context.Context, a provider.PermissionAnswer) error {
	if a.Option != nil {
		return fmt.Errorf("codex: permission answered with option %d: %w", *a.Option, provider.ErrInvalidAnswer)
	}
	ap := s.mapper.answer(a.ToolUseID)
	if ap == nil {
		return fmt.Errorf("codex: no approval %q open: %w", a.ToolUseID, provider.ErrNotPending)
	}
	decision := decisionDecline
	switch {
	case a.Granted && a.Always && ap.kind == approveTool:
		// Codex keeps no «always» of an MCP tool's: the engine remembers
		// it for the session (the session layer never passes one of
		// provider.AlwaysAskedTools on).
		s.mapper.allowAlways(ap.tool)
		decision = decisionAccept
	case a.Granted && a.Always:
		decision = decisionAcceptForSession
	case a.Granted:
		decision = decisionAccept
	}
	return ap.req.Reply(ap.response(decision))
}

// closeApprovals closes every open approval (/clear, /compact): one not
// answered yet is declined and reported resolved, denied; a later answer
// is ErrNotPending and sends nothing.
func (s *session) closeApprovals() {
	open, evs := s.mapper.closeApprovals(provider.PermissionDenied)
	for _, a := range open {
		_ = a.req.Reply(a.response(decisionDecline))
	}
	s.deliver(evs)
}

// approvalRequestID is the id of the approval of request key about item:
// the server's JSON-RPC ids are not reused while it runs, so an item that
// asks twice (an approval per callback) asks with two ids. One without an
// item goes by its request alone.
func approvalRequestID(item, key string) string {
	if item == "" {
		return "approval/" + key
	}
	return item + "/" + key
}

// commandMessage is what a command approval shows: the command as the
// agent wrote it (its parsed action when there is a single one), else the
// host of a network approval, else the reason.
func commandMessage(p protocol.CommandExecutionRequestApprovalParams) string {
	if len(p.CommandActions) == 1 {
		var a struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(p.CommandActions[0].Raw, &a) == nil && a.Command != "" {
			return a.Command
		}
	}
	switch {
	case p.Command != nil && *p.Command != "":
		return *p.Command
	case p.NetworkApprovalContext != nil && p.NetworkApprovalContext.Host != "":
		return p.NetworkApprovalContext.Host
	case p.Reason != nil:
		return *p.Reason
	}
	return ""
}

// permissionsMessage is what an approval of wider permissions shows: its
// reason and what it asks for (network, paths to read and write).
func permissionsMessage(reason *string, p protocol.RequestPermissionProfile) string {
	var asked []string
	if p.Network != nil && p.Network.Enabled != nil && *p.Network.Enabled {
		asked = append(asked, "network")
	}
	if fs := p.FileSystem; fs != nil {
		paths := func(ps []protocol.LegacyAppPathString) string {
			out := make([]string, len(ps))
			for i, x := range ps {
				out[i] = string(x)
			}
			return strings.Join(out, ", ")
		}
		if len(fs.Read) > 0 {
			asked = append(asked, "read: "+paths(fs.Read))
		}
		if len(fs.Write) > 0 {
			asked = append(asked, "write: "+paths(fs.Write))
		}
		for _, e := range fs.Entries {
			var path struct {
				Path string `json:"path"`
			}
			_ = json.Unmarshal(e.Path.Raw, &path)
			if path.Path == "" {
				path.Path = e.Path.Type
			}
			asked = append(asked, string(e.Access)+": "+path.Path)
		}
	}
	msg := strings.Join(asked, "; ")
	switch {
	case reason == nil || *reason == "":
		return msg
	case msg == "":
		return *reason
	}
	return *reason + " (" + msg + ")"
}

// fileMessage is what a file change approval shows: the files of its item
// (relative to the session's folder), else its reason or the folder it
// asks to write in.
func (m *mapper) fileMessage(p protocol.FileChangeRequestApprovalParams) string {
	m.mu.Lock()
	var input json.RawMessage
	if tc := m.turn.Tool(p.ItemID); tc != nil {
		input = tc.Input
	}
	m.mu.Unlock()
	if input != nil {
		var in struct {
			Changes []struct {
				Path string `json:"path"`
			} `json:"changes"`
		}
		_ = json.Unmarshal(input, &in)
		var paths []string
		for _, c := range in.Changes {
			paths = append(paths, c.Path)
		}
		if len(paths) > 0 {
			return strings.Join(paths, ", ")
		}
	}
	switch {
	case p.Reason != nil && *p.Reason != "":
		return *p.Reason
	case p.GrantRoot != nil:
		return m.rel(*p.GrantRoot)
	}
	return ""
}

// allowAlways remembers the person's «always» for KoeCode tool in the
// session: its later calls are accepted without asking, while the engine
// runs (only in memory).
func (m *mapper) allowAlways(tool string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.always == nil {
		m.always = map[string]bool{}
	}
	m.always[tool] = true
}

// allowedAlways tells whether the person answered «always» to tool.
func (m *mapper) allowedAlways(tool string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.always[tool]
}

// owns tells whether thread is the session's, and the subagent's id when
// it is a child's.
func (m *mapper) owns(thread string) (subagent string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.owner(thread)
}

// ask opens approval a of request key: ev, its EvPermissionRequested, is
// reported at once, whatever other approvals are open.
func (m *mapper) ask(key string, a *approval, ev provider.Event) []mapped {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.approvals.Ask(key, a)
	return []mapped{{Event: ev}}
}

// answer is the open approval toolUseID, now answered, when it was not
// answered yet; nil otherwise (an empty toolUseID answers nothing).
func (m *mapper) answer(toolUseID string) *approval {
	m.mu.Lock()
	defer m.mu.Unlock()
	if toolUseID == "" {
		return nil
	}
	e := m.approvals.Find(func(e *agentkit.Entry[*approval]) bool { return e.Value.toolUseID == toolUseID })
	if e == nil || e.Value.answered {
		return nil
	}
	e.Value.answered = true
	return e.Value
}

// resolved closes the approval the server resolved
// (serverRequest/resolved): one the engine did not answer (answered in
// Codex's terminal, or closed by an interrupted turn) is reported
// resolved. The server does not say how it was answered, so it is
// reported closed, neither granted nor denied.
func (m *mapper) resolved(key string) []mapped {
	e, _ := m.approvals.Remove(key)
	if e == nil || e.Value.answered {
		return nil
	}
	return []mapped{resolvedEvent(e.Value, provider.PermissionClosed)}
}

// resolvedEvent is the report that approval a closed with outcome,
// without the engine's answer.
func resolvedEvent(a *approval, outcome provider.PermissionOutcome) mapped {
	return mapped{Event: provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: a.toolUseID, Resolution: outcome}}
}

// closeApprovals forgets every open approval: it returns the ones not
// answered yet, and their reports that they closed with outcome
// (resolvedEvent).
func (m *mapper) closeApprovals(outcome provider.PermissionOutcome) ([]*approval, []mapped) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dropApprovals(outcome)
}

// dropApprovals is closeApprovals under m.mu.
func (m *mapper) dropApprovals(outcome provider.PermissionOutcome) ([]*approval, []mapped) {
	var open []*approval
	var out []mapped
	for _, e := range m.approvals.Entries() {
		if e.Value.answered {
			continue
		}
		open = append(open, e.Value)
		out = append(out, resolvedEvent(e.Value, outcome))
	}
	m.approvals.Clear()
	return open, out
}
