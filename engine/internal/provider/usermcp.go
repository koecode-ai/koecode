// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"cmp"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

// MCP transports of a session's MCP server, as ~/.claude.json names them.
const (
	MCPStdio = "stdio"
	MCPHTTP  = "http"
	MCPSSE   = "sse"
)

// SessionMCPServer is one of the MCP servers a session gets, as the
// engine's single decision resolves them for its project and folder
// (mcpconfig.Resolver.ForSession): the project's own (engine), and Claude
// Code's servers of the folder (local, an approved .mcp.json, the
// user's), each with its origin and whether it is on. The providers only
// deliver the ones that are on, by their agent's own mechanism for a
// session (UsableMCPServers); Claude Code reads its own ones itself
// (ReadsItself), and gets the project's in a session file. Env and
// Headers may hold secrets: they go to the agent over its protocol, its
// environment or a session file of its own (0600), never in a process's
// arguments nor in the log.
type SessionMCPServer struct {
	Name string
	// Origin is the scope whose definition wins: engine (the project's
	// own), local, project (a .mcp.json) or user.
	Origin koewire.McpServerOrigin
	// Enabled is false for a server turned off (Disabled) or a .mcp.json
	// server not approved in the folder: the agent does not get it.
	Enabled bool
	// Disabled is set for a server the project or the folder turned off
	// (the project's own list, disabledMcpServers), which Claude Code must
	// be told not to load from its own files.
	Disabled bool
	// ReadsItself is set when Claude Code reads the server from its own
	// files (every origin but engine), so its provider does not pass it
	// again.
	ReadsItself bool
	// Transport is MCPStdio, MCPHTTP or MCPSSE.
	Transport string
	// Command, Args and Env: stdio.
	Command string
	Args    []string
	Env     map[string]string
	// URL and Headers: http and sse.
	URL     string
	Headers map[string]string
}

// mcpNamePattern is the server names every agent takes (Codex's rule).
var mcpNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func ValidMCPName(name string) bool { return mcpNamePattern.MatchString(name) }

// MCPAgent is one way an agent takes a session's MCP servers: a row of
// the transports table (mcpTransports).
type MCPAgent string

// The rows of the transports table.
const (
	MCPAgentClaudeCode MCPAgent = "claude_code"
	MCPAgentCodex      MCPAgent = "codex"
	MCPAgentOpenCode   MCPAgent = "opencode"
	// MCPAgentACP is an ACP agent: it takes http and sse only when it
	// announces them (mcpCapabilities), which is known once its session
	// starts.
	MCPAgentACP MCPAgent = "acp"
	// MCPAgentQwenTerminal is Qwen Code in its terminal, as KoeCode
	// launches it (--mcp-config): a provider of kind acp of its own.
	MCPAgentQwenTerminal MCPAgent = "qwen_terminal"
)

// mcpRow is a row of the transports table: the provider whose sessions
// take the servers that way, and the transports they may take.
type mcpRow struct {
	provider   koewire.AgentProvider
	transports []string
}

// mcpTransports are the transports of a session's MCP servers each agent
// may take: the one table the providers and the MCP tab
// (MCPAgentsSkipping) read.
var mcpTransports = map[MCPAgent]mcpRow{
	MCPAgentClaudeCode:   {koewire.AgentProviderClaudeCode, []string{MCPStdio, MCPHTTP, MCPSSE}},
	MCPAgentCodex:        {koewire.AgentProviderCodex, []string{MCPStdio, MCPHTTP}},
	MCPAgentOpenCode:     {koewire.AgentProviderOpencode, []string{MCPStdio, MCPHTTP, MCPSSE}},
	MCPAgentACP:          {koewire.AgentProviderAcp, []string{MCPStdio, MCPHTTP, MCPSSE}},
	MCPAgentQwenTerminal: {koewire.AgentProviderAcp, []string{MCPStdio, MCPHTTP, MCPSSE}},
}

// TakesMCPTransport reports whether agent may take an MCP server of
// transport (mcpTransports).
func TakesMCPTransport(agent MCPAgent, transport string) bool {
	return slices.Contains(mcpTransports[agent].transports, transport)
}

// MCPAgentsSkipping are the providers whose sessions are sure not to get a
// server named name of transport although it is on (UsableMCPServers):
// those all of whose rows of the table skip it, for a name no agent takes
// or a transport the row does not take. Claude Code never skips a server
// it reads itself from its own files (readsItself: every origin but the
// project's own), whatever its name. In koewire.AgentProvider's order; nil when
// every one takes it.
func MCPAgentsSkipping(name, transport string, readsItself bool) []koewire.AgentProvider {
	var out []koewire.AgentProvider
	for _, kind := range []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderOpencode, koewire.AgentProviderCodex, koewire.AgentProviderAcp} {
		if kind == koewire.AgentProviderClaudeCode && readsItself {
			continue
		}
		skips := true
		for agent, row := range mcpTransports {
			if row.provider == kind && mcpNamePattern.MatchString(name) && TakesMCPTransport(agent, transport) {
				skips = false
			}
		}
		if skips {
			out = append(out, kind)
		}
	}
	return out
}

// UsableMCPServers splits the servers of a session that are on into the
// ones its agent gets and the ones it skips: a server that is off
// (Enabled false) is left out without a word, as the agent never had it;
// a server named like the engine's own (KoeCodeMCPName) loses to it, with
// a log line and nothing for the chat; a server whose transport the agent
// does not take (takes false) or whose name it cannot take is skipped,
// logged and returned in skipped, for the session's status line. Only
// names and transports are logged.
func UsableMCPServers(servers []SessionMCPServer, takes func(transport string) bool, log *slog.Logger) (use, skipped []SessionMCPServer) {
	for _, s := range servers {
		switch {
		case !s.Enabled:
		case s.Name == KoeCodeMCPName:
			if log != nil {
				log.Info("MCP server named like the engine's: the engine's wins", "server", s.Name)
			}
		case !mcpNamePattern.MatchString(s.Name) || !takes(s.Transport):
			if log != nil {
				log.Info("MCP server skipped: the agent does not take it", "server", s.Name, "transport", s.Transport)
			}
			skipped = append(skipped, s)
		default:
			use = append(use, s)
		}
	}
	return use, skipped
}

// StatusLineSource is the Source of the EvNotification of a status line in
// the chat: an engine text (Error) shown as a line of the agent's, not a
// reply.
const StatusLineSource = "status_line"

// minSecret is the shortest env or header value MCPSecrets counts as a
// secret: shorter ones ("1", "true") are flags, and masking them would
// garble every line.
const minSecret = 6

// secretMask replaces a secret in a line the engine logs.
const secretMask = "[secret]"

// MCPSecrets is a replacer that masks the values of a session's MCP
// servers' env and headers (the secrets they may hold; the servers that
// are off too), for what an agent's server prints and the engine logs or
// shows: Codex with RUST_LOG=debug prints the thread/start it got, the
// session's servers included.
// Nil when there is none to mask.
func MCPSecrets(servers []SessionMCPServer) *strings.Replacer {
	var secrets []string
	for _, s := range servers {
		for _, m := range []map[string]string{s.Env, s.Headers} {
			for _, v := range m {
				if len(v) >= minSecret && !slices.Contains(secrets, v) {
					secrets = append(secrets, v)
				}
			}
		}
	}
	if len(secrets) == 0 {
		return nil
	}
	// The longest first: a secret that holds another is masked whole.
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	pairs := make([]string, 0, 2*len(secrets))
	for _, v := range secrets {
		pairs = append(pairs, v, secretMask)
	}
	return strings.NewReplacer(pairs...)
}

// Redact is r applied to text; text as it is when r is nil.
func Redact(r *strings.Replacer, text string) string {
	if r == nil {
		return text
	}
	return r.Replace(text)
}
