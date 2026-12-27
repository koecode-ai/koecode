// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package catalog

import "slices"

// Role is who calls the MCP server, which decides the tools it sees and may
// call. The engine resolves it
// by ancestry on every call; KOECODE_SESSION_ROLE only filters what
// `koecode mcp` lists and gives no authority.
type Role string

const (
	// RoleStandard is a session of the user's: the default.
	RoleStandard Role = "standard"
	// RoleOrchestrator is Koe, the orchestrator session.
	RoleOrchestrator Role = "orchestrator"
	// RoleWorker is a plan agent doing a step of a plan made of steps.
	RoleWorker Role = "worker"
	// RoleReviewer is a plan agent judging, in a review step of a plan made
	// of steps, the work of the steps before it.
	RoleReviewer Role = "reviewer"
	// RoleContractWriter is what the agent of a contract step of a plan made
	// of steps lists: a worker's tools without add_steps, since it writes a
	// contract and adds no steps. It is a role of the listing alone
	// (RoleEnv): its job is a worker's, and a call of add_steps from it is
	// refused by the plan, which knows its step.
	RoleContractWriter Role = "contract_writer"
)

// RoleEnv is the variable the engine sets in the `--mcp-config` env of Koe
// and of the plan agents, and `koecode mcp` reads.
const RoleEnv = "KOECODE_SESSION_ROLE"

// ParseRole is the role of KOECODE_SESSION_ROLE's value: empty is standard.
// Any other value is returned as it is, and ForRole gives it nothing.
func ParseRole(s string) Role {
	if s == "" {
		return RoleStandard
	}
	return Role(s)
}

// The names of each set of tools; one the catalogue does not have is not
// listed.
var (
	orchestratorToolNames = set(
		"update_session", "list_projects", "create_project", "update_project", "delete_project",
		"get_sessions_overview", "get_session_history",
		"delete_plan",
		"supervise_session", "release_session",
		// The decision inbox's tools.
		"post_decision", "post_user_action", "list_decisions", "withdraw_decision", "record_user_answer",
		"answer_question", "pass_question", "pause_koe",
		// Koe's informative message to the user. Sessions do not alert the
		// user themselves: the engine decides every alert from their state.
		"inform_user",
		// Each project's MCP servers and the global ones, which Koe keeps
		// for the user; a session's are its project's MCP tab.
		"list_mcp_servers", "define_mcp_server", "remove_mcp_server", "set_mcp_server_enabled",
		"list_global_mcp_servers", "define_global_mcp_server", "remove_global_mcp_server",
	)
	// Review agents judge with fresh eyes, without get_plan.
	// Contract writers cannot add steps.
	planRoles = map[Role]struct {
		delivery string
		extra    map[string]bool
	}{
		RoleWorker:         {finishStep, set("get_plan", "add_steps", "plan_templates")},
		RoleContractWriter: {finishStep, set("get_plan", "plan_templates")},
		RoleReviewer:       {finishStep, nil},
	}
	agentOnlyToolNames = func() map[string]bool {
		names := set()
		for _, role := range planRoles {
			names[role.delivery] = true
		}
		return names
	}()
	// standardOnlyToolNames are a session's own: project_context is about
	// the caller's project, which Koe changes with update_project.
	standardOnlyToolNames = set("project_context")
)

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

const finishStep = "finish_step"

// DeliveryTool returns the one report a plan agent submits, or "" for other roles.
func (r Role) DeliveryTool() string { return planRoles[r].delivery }

// Allows reports whether role sees and may call the tool called name. An
// unknown role is allowed nothing.
func (r Role) Allows(name string) bool {
	switch r {
	case RoleOrchestrator:
		return !agentOnlyToolNames[name] && !standardOnlyToolNames[name]
	case RoleStandard, "":
		return !orchestratorToolNames[name] && !agentOnlyToolNames[name]
	}
	role, ok := planRoles[r]
	return ok && (name == role.delivery || role.extra[name])
}

// Lists reports whether role lists the tool called name (tools/list): the
// tools of the catalogue it may call.
func (r Role) Lists(name string) bool {
	_, ok := byName[name]
	return ok && r.Allows(name)
}

// Known reports whether r is one of the roles.
func (r Role) Known() bool {
	_, agent := planRoles[r]
	return agent || r == RoleStandard || r == RoleOrchestrator
}

// AskUserTool is the engine's own question tool, which the app never had:
// a session whose agent has no questions of its own (Codex, ACP agents)
// asks the user with it. Only the standard and orchestrator roles may call
// it, and `koecode mcp` lists it only when the engine put AskUserEnv in its
// environment; the engine checks the caller again by ancestry.
const AskUserTool = "ask_user"

// AskUserEnv is the variable the engine sets ("1") in the environment of
// the `koecode mcp` of a session whose agent asks through AskUserTool.
const AskUserEnv = "KOECODE_ASK_USER"

// ForRole is the catalogue a caller with the role sees, in its order and only
// what the engine lists (Lists). A role it does not know sees nothing.
// AskUserTool is not in it: ForCaller adds it.
func ForRole(r Role) []Tool {
	return ForCaller(r, false)
}

// ForCaller is ForRole with AskUserTool too when askUser and the role may
// call it. A tool whose `always_load` names the role carries AlwaysLoadMeta.
func ForCaller(r Role, askUser bool) []Tool {
	var out []Tool
	for _, t := range tools {
		if t.Name == AskUserTool && !askUser {
			continue
		}
		if r.Lists(t.Name) {
			if t.AlwaysLoadFor(r) {
				t.Meta = AlwaysLoadMeta
			}
			out = append(out, t)
		}
	}
	return out
}

// AlwaysLoadFor reports whether the role gets the tool loaded up front.
func (t *Tool) AlwaysLoadFor(r Role) bool {
	if r == "" {
		r = RoleStandard
	}
	return slices.Contains(t.alwaysLoad, r)
}

// LookupForRole is the tool called name when the role may call it (tools/call).
func LookupForRole(r Role, name string) (*Tool, bool) {
	t, ok := byName[name]
	if !ok || !r.Allows(name) {
		return nil, false
	}
	return t, true
}
