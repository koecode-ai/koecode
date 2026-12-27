// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"log/slog"
	"os"

	"koecode.ai/engine/internal/provider"
)

// Resolver decides which MCP servers a session gets: the one place that
// does, for every agent. The providers only deliver its list, each by its
// agent's mechanism for a session (provider.SessionConfig.MCPServers).
type Resolver struct {
	// Files are Claude Code's files the servers are read from.
	Files Files
	// Store keeps each project's own servers and its switch; with no Dir
	// a project has none.
	Store Store
	// Environ is the environment ${VAR} expands from, os.Environ's form;
	// nil: os.Environ.
	Environ func() []string
	// Log may be nil. Only a project's id and why its file could not be
	// read are logged.
	Log *slog.Logger
}

// ForSession are the MCP servers of a session of project projectID ("" for
// none) in folder, read at each call (no second copy), sorted by name: the
// resolution the project's MCP tab shows (FolderConfig.Effective), so that
// every agent gets the same. A name defined in several scopes takes, in
// order, the project's own server (Store), the folder's local server, an
// approved .mcp.json server, the user's. A server the project or the folder
// turned off (the project's list, disabledMcpServers) is listed off and
// Disabled; a .mcp.json server not approved there is listed off. Each
// definition has ${VAR} expanded as Claude Code does; a server whose type
// is unknown keeps it, and the agents skip it. Claude Code reads every one
// but the project's own itself (ReadsItself).
//
// Two projects that share a folder share Claude Code's servers of it, but
// not their own nor their switch. A project file that cannot be read counts
// as empty, logged. Without a folder only the project's and the user's
// servers count.
func (r Resolver) ForSession(projectID, folder string) []provider.SessionMCPServer {
	environ := r.Environ
	if environ == nil {
		environ = os.Environ
	}
	env := envMap(environ())
	own, err := r.Store.Load(projectID)
	if err != nil && r.Log != nil {
		r.Log.Warn("the project's MCP servers cannot be read; it gets none of its own", "project", projectID, "err", err)
	}
	own.userOff, _ = r.Store.userDisabled()
	var effective []Effective
	if folder == "" {
		user, _ := r.Files.UserServers()
		effective = (&FolderConfig{}).Effective(user, own)
	} else {
		snap := r.Files.Snapshot([]string{folder})
		effective = snap.Folders[0].Effective(snap.User, own)
	}
	out := make([]provider.SessionMCPServer, 0, len(effective))
	for _, e := range effective {
		out = append(out, sessionServer(e, env))
	}
	return out
}

// sessionServer is e as a session gets it, ${VAR} expanded from env.
func sessionServer(e Effective, env map[string]string) provider.SessionMCPServer {
	d := ExpandVariables(e.Definition, env)
	s := provider.SessionMCPServer{
		Name:        e.Name,
		Origin:      e.Origin,
		Enabled:     e.Enabled(),
		Disabled:    e.Disabled || e.UserOff,
		ReadsItself: e.ReadsItself(),
		Transport:   string(d.Type),
		Args:        d.Args,
		Env:         d.Env,
		Headers:     d.Headers,
	}
	if d.Command != nil {
		s.Command = *d.Command
	}
	if d.URL != nil {
		s.URL = *d.URL
	}
	return s
}
