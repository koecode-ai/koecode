// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"bytes"
	"encoding/json"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// Policy is the approval policy and the sandbox of an engine permission
// mode, Codex's own presets: `plan` is
// Read only (`never` + `read-only`: it cannot ask for a wider sandbox);
// `bypassPermissions` is Full access (`never` + `danger-full-access`);
// every other mode is the Auto preset, `on-request` + `workspace-write`:
// Codex works in the folder without asking and what would leave the
// sandbox is asked, of the person (`default`, no mode, and `acceptEdits`
// of the sessions saved with it) or of Codex's reviewer agent
// (`autoMode`, Reviewer). Measured with 0.167.2: what a thread asks wins
// over the user's config.toml.
func Policy(mode koewire.PermissionMode) (approval string, sandbox protocol.SandboxMode) {
	switch mode {
	case koewire.PermissionModePlan:
		return protocol.AskForApprovalNever, protocol.SandboxModeReadOnly
	case koewire.PermissionModeBypassPermissions:
		return protocol.AskForApprovalNever, protocol.SandboxModeDangerFullAccess
	}
	return protocol.AskForApprovalOnRequest, protocol.SandboxModeWorkspaceWrite
}

// Reviewer is who reviews a mode's approvals: in `autoMode`, Codex's
// reviewer agent (`auto_review`, «Approve for me»), which approves or
// denies what would leave the sandbox; in `default`, the person (`user`),
// asked for by name because a thread that names nobody takes the user's
// config.toml, else Codex's default, which is the reviewer agent for some
// accounts. Nil otherwise: the thread keeps that choice of Codex's.
func Reviewer(mode koewire.PermissionMode) *protocol.ApprovalsReviewer {
	var r protocol.ApprovalsReviewer
	switch {
	case provider.IsAuto(mode):
		r = protocol.ApprovalsReviewerAutoReview
	case mode == koewire.PermissionModeDefault:
		r = protocol.ApprovalsReviewerUser
	default:
		return nil
	}
	return &r
}

// PermissionModes are the modes Codex offers, its presets: Read only
// (`plan`), Auto with the person reviewing (`default`), Auto with «Approve
// for me» (`autoMode`) and Full access (`bypassPermissions`). It still
// applies `acceptEdits` (Policy, as `default`) for the sessions saved
// with it.
func PermissionModes() []koewire.PermissionMode {
	return []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan, koewire.PermissionModeAutoMode, koewire.PermissionModeBypassPermissions}
}

// PlanAgentPolicy is the approval policy and the sandbox of a plan agent
// (provider.PlanPolicy, nobody watching): no sandbox
// (`danger-full-access`), the reach Claude Code's plan agents have (their
// Bash runs as the user), and `on-request`, so that every MCP call still
// asks and the session answers it by the role's rule (elicitation); what
// else Codex would still ask is declined at once (approve), with no
// reviewer agent between. A sandbox cannot run a build and its tests:
// macOS's Seatbelt forbids the user's caches, the process table,
// setpriority and FSEvents, with no setting to open them; Ubuntu's
// AppArmor keeps bwrap from starting at all; Windows's breaks taskkill
// (measured with 0.175.0 and 0.177.3). `never` is not used: it refuses
// every MCP call that needs an approval, the plan agent's KoeCode tools
// among them (measured with 0.167.2).
func PlanAgentPolicy() (approval string, sandbox protocol.SandboxMode, reviewer *protocol.ApprovalsReviewer) {
	return protocol.AskForApprovalOnRequest, protocol.SandboxModeDangerFullAccess, nil
}

// threadSettings are the parameters thread/start and thread/resume share:
// the folder, the model, the mode's policy and sandbox, the
// engine's system prompt and blocks as developer instructions, and the
// `koecode` MCP server as the only addition to the user's config.
type threadSettings struct {
	cwd          string
	model        string
	approval     protocol.AskForApproval
	sandbox      protocol.SandboxMode
	reviewer     *protocol.ApprovalsReviewer
	instructions string
	config       map[string]any
}

func settingsOf(cfg provider.SessionConfig, users []provider.SessionMCPServer) threadSettings {
	approval, sandbox := Policy(cfg.PermissionMode)
	reviewer := Reviewer(cfg.PermissionMode)
	if cfg.PlanAgent != nil {
		approval, sandbox, reviewer = PlanAgentPolicy()
	}
	return threadSettings{
		cwd:          cfg.Cwd,
		model:        cfg.Model,
		approval:     protocol.NewAskForApproval(approval),
		sandbox:      sandbox,
		reviewer:     reviewer,
		instructions: agenttext.Codex.Compose(cfg.SystemPrompt, cfg.DisableCommitAttribution, cfg.PromptBlocks),
		config:       withEffort(withoutMemoryFallback(ThreadConfig(cfg.KoeCodeMCP, users...), cfg.InjectedMemory), cfg.Effort),
	}
}

// withEffort is config with the thread's reasoning effort
// (model_reasoning_effort) when the session has one (SessionConfig.Effort).
func withEffort(config map[string]any, effort string) map[string]any {
	if effort == "" {
		return config
	}
	if config == nil {
		config = map[string]any{}
	}
	config["model_reasoning_effort"] = effort
	return config
}

// withoutMemoryFallback is config with Codex's fallback instruction files
// off (project_doc_fallback_filenames empty) when the engine injected a
// memory file in the instructions (SessionConfig.InjectedMemory): Codex
// reads AGENTS.md, and a CLAUDE.md only when the user's config.toml names
// it as a fallback, which would give the memory twice.
func withoutMemoryFallback(config map[string]any, injected string) map[string]any {
	if injected == "" {
		return config
	}
	if config == nil {
		config = map[string]any{}
	}
	config["project_doc_fallback_filenames"] = []string{}
	return config
}

// KoeCodeToolTimeoutSec is the limit Codex puts on a call to a koecode
// tool: a day, so a question (ask_user) waits for the user.
const KoeCodeToolTimeoutSec = 86400

// ThreadConfig is the `config` of a thread: the `koecode` MCP server over
// stdio (mcp_servers.koecode) and the session's MCP servers Codex gets
// (stdio and streamable HTTP: Codex takes no SSE), nil when there are none.
// Codex merges the thread's config over the user's config.toml, table by
// table: its own servers stay, and one of the same name is KoeCode's for
// the thread (listed once). Nothing else of the user's configuration is
// touched, nor the file. The config travels over the app-server's stdin,
// never in its arguments; the engine does not log it.
func ThreadConfig(m *provider.MCPServer, users ...provider.SessionMCPServer) map[string]any {
	servers := map[string]any{}
	for _, u := range users {
		server := map[string]any{}
		switch u.Transport {
		case provider.MCPHTTP:
			server["url"] = u.URL
			if len(u.Headers) > 0 {
				server["http_headers"] = u.Headers
			}
		default:
			server["command"] = u.Command
			if len(u.Args) > 0 {
				server["args"] = u.Args
			}
			if len(u.Env) > 0 {
				server["env"] = u.Env
			}
		}
		servers[u.Name] = server
	}
	if m != nil {
		server := map[string]any{"command": m.Command}
		if len(m.Args) > 0 {
			server["args"] = m.Args
		}
		if len(m.Env) > 0 {
			server["env"] = m.Env
		}
		// ask_user waits for the user: Codex's default limit on a tool
		// call (60 s) would cut a question short.
		server["tool_timeout_sec"] = KoeCodeToolTimeoutSec
		servers[provider.KoeCodeMCPName] = server
	}
	if len(servers) == 0 {
		return nil
	}
	return map[string]any{"mcp_servers": servers}
}

// takesTransport tells whether Codex takes an MCP server's transport.
func takesTransport(t string) bool { return provider.TakesMCPTransport(provider.MCPAgentCodex, t) }

func (t threadSettings) start(source protocol.ThreadStartSource) protocol.ThreadStartParams {
	sandbox := t.sandbox
	return protocol.ThreadStartParams{
		ApprovalPolicy:        t.approval,
		ApprovalsReviewer:     t.reviewer,
		Sandbox:               &sandbox,
		Cwd:                   koewire.OptString(t.cwd),
		Model:                 koewire.OptString(t.model),
		DeveloperInstructions: koewire.OptString(t.instructions),
		Config:                t.config,
		SessionStartSource:    &source,
	}
}

func (t threadSettings) resume(threadID string) protocol.ThreadResumeParams {
	sandbox := t.sandbox
	return protocol.ThreadResumeParams{
		ThreadID:              threadID,
		ApprovalPolicy:        t.approval,
		ApprovalsReviewer:     t.reviewer,
		Sandbox:               &sandbox,
		Cwd:                   koewire.OptString(t.cwd),
		Model:                 koewire.OptString(t.model),
		DeveloperInstructions: koewire.OptString(t.instructions),
		Config:                t.config,
	}
}

// sandboxTypes are the sandbox policy types (thread/start's and
// thread/resume's responses) of the sandbox modes a thread asks for.
var sandboxTypes = map[protocol.SandboxMode]string{
	protocol.SandboxModeReadOnly:         protocol.SandboxPolicyTypeReadOnly,
	protocol.SandboxModeWorkspaceWrite:   protocol.SandboxPolicyTypeWorkspaceWrite,
	protocol.SandboxModeDangerFullAccess: protocol.SandboxPolicyTypeDangerFullAccess,
}

// mismatch is what of the effective policy of a thread (thread/start's or
// thread/resume's response) differs from what t asked: pairs of what was
// asked and what is in effect, logged as a warning; nil when it all
// matches. The reviewer is compared only when t asked for one.
func (t threadSettings) mismatch(approval protocol.AskForApproval, reviewer protocol.ApprovalsReviewer, sandbox protocol.SandboxPolicy) []any {
	var out []any
	if asked, got := compactJSON(t.approval.RawMessage), compactJSON(approval.RawMessage); asked != got {
		out = append(out, "asked_approval", asked, "effective_approval", got)
	}
	if want := sandboxTypes[t.sandbox]; want != sandbox.Type {
		out = append(out, "asked_sandbox", string(t.sandbox), "effective_sandbox", sandbox.Type)
	}
	if t.reviewer != nil && *t.reviewer != reviewer {
		out = append(out, "asked_reviewer", string(*t.reviewer), "effective_reviewer", string(reviewer))
	}
	return out
}

// compactJSON is raw without spaces, "" when it is not JSON.
func compactJSON(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return ""
	}
	return b.String()
}
