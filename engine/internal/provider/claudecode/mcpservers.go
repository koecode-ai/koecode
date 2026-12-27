// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"koecode.ai/engine/internal/provider"
)

// Claude Code reads every MCP server of the user's, of the folder's local
// scope and of its .mcp.json files itself. Of the session's servers
// (provider.SessionConfig.MCPServers) it is only given what it does not
// read: the project's own, in a session file named by --mcp-config beside
// the inline `koecode` one; and told not to load what the project or the
// folder turned off, by deniedMcpServers of its --settings file. Never
// --strict-mcp-config, which would also take away the connectors of the
// user's claude.ai account and the plugins' servers.

// MCPConfigPath is the session's file of the project's own MCP servers,
// beside its --settings file (SettingsPath).
func MCPConfigPath(stateDir, sessionID string) string {
	return filepath.Join(hookInstall.Folder(stateDir, sessionID), sessionID+".mcp.json")
}

// takesTransport: the transports Claude Code takes.
func takesTransport(t string) bool {
	return provider.TakesMCPTransport(provider.MCPAgentClaudeCode, t)
}

// ownMCPServers are the session's servers Claude Code does not read itself
// (the project's own) that are on and it takes, and the ones it skips (for
// the chat's status line), the skipped ones logged to log (nil: not
// logged).
func ownMCPServers(cfg provider.SessionConfig, log *slog.Logger) (use, skipped []provider.SessionMCPServer) {
	var own []provider.SessionMCPServer
	for _, s := range cfg.MCPServers {
		if !s.ReadsItself {
			own = append(own, s)
		}
	}
	return provider.UsableMCPServers(own, takesTransport, log)
}

// deniedMCPServers are the names of the session's servers the project or
// the folder turned off, sorted, for deniedMcpServers: Claude Code would
// load them from its own files otherwise. A .mcp.json server only waiting
// for approval is not among them (Claude Code asks about it itself), nor
// is the engine's own name.
func deniedMCPServers(cfg provider.SessionConfig) []string {
	var names []string
	for _, s := range cfg.MCPServers {
		if s.Disabled && s.Name != provider.KoeCodeMCPName && !slices.Contains(names, s.Name) {
			names = append(names, s.Name)
		}
	}
	slices.Sort(names)
	return names
}

// writeMCPConfig writes the session's file of the project's own servers
// (MCPConfigPath) and returns its path; "" when there is none, and a file
// of an earlier launch goes. It is {"mcpServers": {…}} as ~/.claude.json
// keeps a server, in a private file (provider.WriteMCPConfigFile); it is
// removed when the session closes.
func writeMCPConfig(cfg provider.SessionConfig) (string, error) {
	path := MCPConfigPath(cfg.StateDir, cfg.SessionID)
	use, _ := ownMCPServers(cfg, slog.Default())
	if len(use) == 0 {
		return "", removeMCPConfig(cfg)
	}
	servers := map[string]any{}
	for _, s := range use {
		servers[s.Name] = claudeServer(s)
	}
	if err := provider.WriteMCPConfigFile(path, servers); err != nil {
		return "", err
	}
	return path, nil
}

// removeMCPConfig removes the session's file of the project's servers, if
// it has one.
func removeMCPConfig(cfg provider.SessionConfig) error {
	if cfg.StateDir == "" || cfg.SessionID == "" {
		return nil
	}
	return RemoveMCPConfig(cfg.StateDir, cfg.SessionID)
}

// RemoveMCPConfig removes session sessionID's file of the project's
// servers (MCPConfigPath), if it has one: the session was deleted.
func RemoveMCPConfig(stateDir, sessionID string) error {
	if sessionID == "" || sessionID != filepath.Base(sessionID) || strings.HasPrefix(sessionID, ".") {
		return fmt.Errorf("claudecode: invalid session id %q", sessionID)
	}
	err := os.Remove(MCPConfigPath(stateDir, sessionID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// mcpConfigSuffix ends the name of every session's file of the project's
// servers (MCPConfigPath).
const mcpConfigSuffix = ".mcp.json"

// SweepMCPConfigs removes the files of the project's servers of every
// session running says does not run, and the temporary files their writes
// left (platform.WriteFileAtomic's .<id>.mcp.json.tmp-*): what an engine
// that stopped without closing its sessions left, credentials included. It
// returns the names of the files removed.
func SweepMCPConfigs(stateDir string, running func(sessionID string) bool) []string {
	dir := hookInstall.Folder(stateDir, "")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var gone []string
	for _, e := range entries {
		name := e.Name()
		id, ok := strings.CutSuffix(name, mcpConfigSuffix)
		if !ok {
			// A temporary file: .<id>.mcp.json.tmp-<random>.
			before, _, temp := strings.Cut(name, mcpConfigSuffix+".tmp-")
			id, ok = strings.CutPrefix(before, ".")
			ok = ok && temp
		}
		if !ok || id == "" || !e.Type().IsRegular() || running(id) {
			continue
		}
		if os.Remove(filepath.Join(dir, name)) == nil {
			gone = append(gone, name)
		}
	}
	return gone
}

// claudeServer is s as ~/.claude.json keeps a server: type, command, args
// and env for stdio; type, url and headers for http and sse.
func claudeServer(s provider.SessionMCPServer) map[string]any {
	out := map[string]any{"type": s.Transport}
	switch s.Transport {
	case provider.MCPHTTP, provider.MCPSSE:
		out["url"] = s.URL
		if len(s.Headers) > 0 {
			out["headers"] = s.Headers
		}
	default:
		out["command"] = s.Command
		args := s.Args
		if args == nil {
			args = []string{}
		}
		out["args"] = args
		if len(s.Env) > 0 {
			out["env"] = s.Env
		}
	}
	return out
}
