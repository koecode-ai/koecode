// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/wire/koewire"
)

// planAgent is OpenCode's read-only agent, the plan permission mode.
const planAgent = "plan"

// Effects of a permission rule.
const (
	permAllow = "allow"
	permAsk   = "ask"
	permDeny  = "deny"
)

// rule is one rule of OpenCode 2's ordered `permissions`: the last rule
// that matches an action and its resource wins.
type rule struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}

// anyResource is a rule for every resource of its action.
const anyResource = "*"

// askedActions are the permissions Claude Code's default mode asks for:
// edits, commands, the web and anything outside the project. Reads,
// searches, questions, skills and subagents run without asking, as in
// Claude Code. OpenCode 2 allows external_directory by default: the rule
// keeps it asked.
var askedActions = []string{"edit", "shell", "webfetch", "websearch", "external_directory"}

// PermissionModes are the modes OpenCode offers, its own: ask (`default`), its plan agent
// (`plan`) and allow everything (`bypassPermissions`).
func PermissionModes() []koewire.PermissionMode {
	return []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions}
}

// Switches tells whether a session launched in mode changes its mode
// while open: plan and default (and the modes OpenCode applies as
// default), whose servers share the permissions; bypassPermissions allows
// everything on its server, which no agent's rule narrows.
func Switches(mode koewire.PermissionMode) bool {
	return mode != koewire.PermissionModeBypassPermissions
}

// Permissions are OpenCode's `permissions` for an engine permission mode,
// OpenCode's own settings with no generated rule: `bypassPermissions`
// allows everything; `plan` denies edits (its plan agent's rule, see
// ServerConfig.JSON) and asks as default for the rest; every other mode
// (`default`, no mode, and the sessions saved with a mode OpenCode does
// not offer) asks before edits, commands, the web and anything outside the
// project.
//
// The KoeCode tools follow the same list as Claude Code's settings, by
// the tool's name: OpenCode allows an action no rule names, so outside
// bypassPermissions every KoeCode tool asks (`koecode_*`) but those
// provider.KoeCodeToolAllowed allows, named after the glob (the last rule
// that matches wins). In every mode, a session that is not Koe
// (orchestrator false) is still asked before provider.KoeCodeAskTools, and
// Koe before provider.KoeAskTools; outside bypassPermissions Koe is also
// asked before provider.KoeCodeEffectTools, as in Claude Code.
func Permissions(mode koewire.PermissionMode, orchestrator bool) []rule {
	if mode == koewire.PermissionModeBypassPermissions && orchestrator {
		rules := []rule{{"*", anyResource, permAllow}}
		for _, tool := range provider.KoeAskTools {
			rules = append(rules, rule{openCodeTool(tool), anyResource, permAsk})
		}
		return rules
	}
	var rules []rule
	if mode == koewire.PermissionModeBypassPermissions {
		rules = append(rules, rule{"*", anyResource, permAllow})
	} else {
		for _, a := range askedActions {
			rules = append(rules, rule{a, anyResource, permAsk})
		}
		if mode == koewire.PermissionModePlan {
			rules = append(rules, rule{"edit", anyResource, permDeny})
		}
		rules = append(rules, rule{provider.KoeCodeMCPName + "_*", anyResource, permAsk})
		for _, tool := range koecodeTools() {
			if provider.KoeCodeToolAllowed(tool, orchestrator) {
				rules = append(rules, rule{openCodeTool(tool), anyResource, permAllow})
			}
		}
	}
	asked := provider.KoeCodeAskTools
	if orchestrator {
		// Koe is asked about the tools with effect beyond its conversation.
		asked = provider.KoeCodeEffectTools
	}
	for _, tool := range asked {
		rules = append(rules, rule{openCodeTool(tool), anyResource, permAsk})
	}
	return rules
}

// koecodeTools are every KoeCode tool a list names (mcp__koecode__<tool>).
func koecodeTools() []string {
	return slices.Concat(provider.KoeCodeAllowedTools, provider.KoeCodeReadOnlyTools, provider.OrchestratorAllowedTools)
}

// PlanPermissions are OpenCode's `permissions` for a plan agent
// (provider.PlanPolicy): OpenCode asks for every edit, command, web access
// and folder outside the project, and the plan agent's runner answers at
// once by the rule (writes in the worktree, reads in the read folders).
// The KoeCode tools are settled here, by glob: every one is denied
// (`koecode_*`) but the role's, allowed after it.
func PlanPermissions(p *provider.PlanPolicy) []rule {
	var rules []rule
	for _, a := range askedActions {
		rules = append(rules, rule{a, anyResource, permAsk})
	}
	rules = append(rules, rule{provider.KoeCodeMCPName + "_*", anyResource, permDeny})
	for _, tool := range p.Tools {
		if strings.HasPrefix(tool, provider.KoeCodeToolPrefix) {
			rules = append(rules, rule{openCodeTool(tool), anyResource, permAllow})
		}
	}
	return rules
}

// openCodeTool is OpenCode's name of a KoeCode tool (mcp__koecode__<tool>):
// koecode_<tool>, the server's name and the tool's.
func openCodeTool(tool string) string {
	return provider.KoeCodeMCPName + "_" + strings.TrimPrefix(tool, provider.KoeCodeToolPrefix)
}

// engineModel is the model the engine asks for ("provider/model"), with
// the session's effort as its variant (OpenCode's models name their
// efforts as variants: low, high…; a model without that variant runs as
// it is). nil for no model: OpenCode's own choice, whose variant the
// engine does not know.
func engineModel(model, effort string) *modelRef {
	m := parseModel(model)
	if m != nil && effort != "" {
		m.Variant = effort
	}
	return m
}

// CodeModeEnv is the switch, off unless it is "1" in the environment a
// session's server gets (the engine's, the user's login shell's or the
// session's: agentkit.ServerEnv), that puts the KoeCode tools of an
// OpenCode session (not of a plan agent) behind OpenCode's Code Mode: the
// model no longer gets their definitions in every request, only a short
// catalog, and finds and calls them from a script of OpenCode's `execute`
// tool. Each call still passes its own permission rule (koecode_<tool>),
// but the chat shows the `execute` call, not each KoeCode tool. It is read
// when a session's server
// starts, so it takes effect for the sessions opened or restarted after it
// is set.
const CodeModeEnv = "KOECODE_OPENCODE_CODE_MODE"

// injected is the config the engine injects into a session's server: plain,
// and with the KoeCode tools behind Code Mode (nil for a plan agent).
type injected struct{ plain, codeMode []byte }

// For is the config for the server's environment env: the Code Mode one
// when env turns CodeModeEnv on and there is one.
func (i injected) For(env []string) []byte {
	if i.codeMode != nil && platform.EnvValue(env, CodeModeEnv) == "1" {
		return i.codeMode
	}
	return i.plain
}

// ServerConfig is what the engine injects into one session's server.
type ServerConfig struct {
	// PermissionMode is the engine's permission mode of the session.
	PermissionMode koewire.PermissionMode
	// Orchestrator is set for Koe, which runs its own KoeCode tools
	// without asking (Permissions).
	Orchestrator bool
	// Instructions is the path of the file with the system prompt.
	Instructions string
	// KoeCodeMCP is the `koecode` MCP server, nil for none.
	KoeCodeMCP *provider.MCPServer
	// UserMCP are the session's MCP servers OpenCode gets
	// (provider.UsableMCPServers): local (stdio) or remote (http, sse).
	UserMCP []provider.SessionMCPServer
	// Model is "provider/model", empty for OpenCode's own choice.
	Model string
	// PlanAgent is the rule of a plan agent, nil for a session: its
	// permissions are PlanPermissions', whatever the mode.
	PlanAgent *provider.PlanPolicy
	// EnvPlugin is the folder of the plugin that keeps the server's
	// credentials out of the commands OpenCode runs (envPlugin), "" for
	// none.
	EnvPlugin string
	// Skills are the knowledge base's skills folders that exist
	// (provider.SkillRoots): OpenCode adds them to the user's and the
	// project's skills when its server starts, without a file of theirs
	// being written. A procedure saved later becomes a skill only in the
	// next server (no reload).
	Skills []string
	// Effort is the session's effort (SessionConfig.Effort): the model's
	// variant (engineModel). "" sets nothing (the model's own).
	Effort string
	// CodeMode exposes the KoeCode tools through OpenCode's Code Mode
	// (codemode true) instead of one tool each (CodeModeEnv, injected).
	// Off by default.
	CodeMode bool
}

// JSON is the config as OPENCODE_CONFIG_CONTENT takes it, in OpenCode 2's
// own format: the permissions of the mode (plan also as the default
// agent), the system prompt as instructions, the `koecode` MCP server, the
// model, the credentials' plugin and the knowledge base's skills folders.
// Updates and sharing are off: the engine's servers do not replace the
// user's binary while a session runs, nor publish a conversation. OpenCode
// adds `plugins`, `instructions` and `skills` to the user's and the
// project's lists instead of replacing them.
func (c ServerConfig) JSON() ([]byte, error) {
	cfg := map[string]any{
		"$schema":     "https://opencode.ai/config.json",
		"permissions": Permissions(c.PermissionMode, c.Orchestrator),
		"update":      "disable",
		"share":       "disabled",
	}
	if c.PlanAgent != nil {
		cfg["permissions"] = PlanPermissions(c.PlanAgent)
	} else if Switches(c.PermissionMode) {
		// Plan and default share the permissions; plan's edit: deny is the
		// plan agent's own, so the mode changes by the session's agent
		// (plan or build) on the same server (SetPermissionMode). An
		// agent's rules come after the config's.
		cfg["permissions"] = Permissions(koewire.PermissionModeDefault, c.Orchestrator)
		cfg["agents"] = map[string]any{planAgent: map[string]any{"permissions": []rule{{"edit", anyResource, permDeny}}}}
	}
	if c.PermissionMode == koewire.PermissionModePlan {
		cfg["default_agent"] = planAgent
	}
	if c.Instructions != "" {
		cfg["instructions"] = []string{c.Instructions}
	}
	if m := engineModel(c.Model, c.Effort); m != nil {
		model := m.String()
		if m.Variant != "" {
			model += "#" + m.Variant
		}
		cfg["model"] = model
	}
	if c.EnvPlugin != "" {
		cfg["plugins"] = []any{map[string]string{"package": c.EnvPlugin}}
	}
	if len(c.Skills) > 0 {
		cfg["skills"] = c.Skills
	}
	servers := map[string]any{}
	for _, u := range c.UserMCP {
		// OpenCode merges this config over the user's and the project's,
		// key by key: a server of the same name is KoeCode's for the
		// session, and their files are not touched. It travels in the
		// server's environment (OPENCODE_CONFIG_CONTENT), never in its
		// arguments.
		if u.Transport == provider.MCPStdio {
			// Like the engine's, it would inherit the server's
			// credentials: they are emptied.
			env := credentialsEmptied()
			for k, v := range u.Env {
				env[k] = v
			}
			servers[u.Name] = map[string]any{
				"type":        "local",
				"command":     append([]string{u.Command}, u.Args...),
				"environment": env,
			}
			continue
		}
		server := map[string]any{"type": "remote", "url": u.URL}
		if len(u.Headers) > 0 {
			server["headers"] = u.Headers
		}
		servers[u.Name] = server
	}
	if m := c.KoeCodeMCP; m != nil {
		// The MCP server is the server's child and would inherit its
		// credentials: they are emptied (OpenCode runs it with its own
		// environment plus this one).
		env := credentialsEmptied()
		for k, v := range m.Env {
			env[k] = v
		}
		// codemode false (the default): each KoeCode tool is a call of
		// its own, shown in the chat and judged by its own permission
		// rule, never a script of OpenCode's execute tool (Code Mode, on
		// by default for an MCP server). CodeMode turns it on: the model
		// gets the tools from Code Mode's catalog and its search, not
		// their definitions in every request.
		servers[provider.KoeCodeMCPName] = map[string]any{
			"type":        "local",
			"command":     append([]string{m.Command}, m.Args...),
			"environment": env,
			"codemode":    c.CodeMode,
		}
	}
	if len(servers) > 0 {
		cfg["mcp"] = map[string]any{"servers": servers}
	}
	return json.Marshal(cfg)
}

// credentialsEmptied is the environment that empties the server's
// password and injected config for a process it starts.
func credentialsEmptied() map[string]string {
	env := map[string]string{}
	for _, k := range secretEnv {
		env[k] = ""
	}
	return env
}

// takesTransport tells whether OpenCode takes an MCP server's
// transport: all of them (remote tries streamable HTTP, then SSE).
func takesTransport(t string) bool {
	return provider.TakesMCPTransport(provider.MCPAgentOpenCode, t)
}

// sessionDir is the engine's folder for one OpenCode session's files.
func sessionDir(stateDir, sessionID string) string {
	return filepath.Join(stateDir, "opencode", sessionID)
}

// InstructionsPath is the file with the session's system prompt.
func InstructionsPath(stateDir, sessionID string) string {
	return filepath.Join(sessionDir(stateDir, sessionID), "instructions.md")
}

// EnvPluginPath is the session's plugin folder (envPlugin): OpenCode 2
// loads a local plugin from a folder, its index.js.
func EnvPluginPath(stateDir, sessionID string) string {
	return filepath.Join(sessionDir(stateDir, sessionID), "koecode-env")
}

// envPlugin is an OpenCode 2 plugin that empties the server's password and
// injected config in the environment of the commands OpenCode runs for the
// agent: the shell tool, the `!` shell command and the terminals (OpenCode
// adds what the shell's create.before hook sets over its own environment,
// measured with 2.5.1). Without it, an agent could read the password with
// `env` and approve its own permissions over HTTP, or read the user's MCP
// servers' headers in the config. What the hook does not cover (the user's
// MCP servers and plugins) still inherits them.
const envPlugin = `// Written by KoeCode for the opencode serve of one session: the commands
// OpenCode runs for the agent do not get the server's credentials.
export default {
  id: "koecode.server-env",
  async setup(ctx) {
    await ctx.shell.hook("create.before", (event) => {
      event.env.OPENCODE_PASSWORD = ""
      event.env.OPENCODE_SERVER_PASSWORD = ""
      event.env.OPENCODE_CONFIG_CONTENT = ""
    })
  },
}
`

// writeSessionFiles writes the session's system prompt and the
// credentials' plugin to its folder (0700 folders, 0600 files) and returns
// the prompt's path and the plugin's folder.
func writeSessionFiles(cfg provider.SessionConfig) (instructions, plugin string, err error) {
	instructions = InstructionsPath(cfg.StateDir, cfg.SessionID)
	plugin = EnvPluginPath(cfg.StateDir, cfg.SessionID)
	if err := platform.EnsureDir(plugin); err != nil {
		return "", "", err
	}
	for path, data := range map[string]string{
		instructions:                      agenttext.OpenCode.Compose(cfg.SystemPrompt, cfg.DisableCommitAttribution, cfg.PromptBlocks),
		filepath.Join(plugin, "index.js"): envPlugin,
	} {
		if err := platform.WriteFileAtomic(path, []byte(data)); err != nil {
			return "", "", err
		}
	}
	return instructions, plugin, nil
}
