// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"slices"
	"sort"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// Effective is a server as a folder gets it once scopes are resolved.
type Effective struct {
	Name string
	// Origin is the scope that wins: the project's own (engine) over local
	// over an approved project server over user.
	Origin     koewire.McpServerOrigin
	Definition koewire.McpServerDefinition
	// Disabled: turned off for the project (Own.Disabled) or in
	// disabledMcpServers of the folder's entry.
	Disabled bool
	UserOff  bool
	// Approval of a name defined in a .mcp.json (nil for other names).
	Approval *koewire.McpApproval
	// User and Project are the definitions of the same name in those
	// scopes, nil when there is none.
	User    *koewire.McpServerDefinition
	Project *ProjectServer
}

// Enabled reports whether the server starts in the folder: not disabled
// and, for a project server, approved.
func (e *Effective) Enabled() bool {
	return !e.UserOff && !e.Disabled && (e.Origin != koewire.McpServerOriginProject || (e.Approval != nil && *e.Approval == koewire.McpApprovalApproved))
}

// ReadsItself reports whether Claude Code reads the server from its own
// files: every origin but the project's own, which the engine hands it.
func (e *Effective) ReadsItself() bool { return e.Origin != koewire.McpServerOriginEngine }

// Overrides reports whether a local server has a user or project server of
// the same name under it (a customization).
func (e *Effective) Overrides() bool {
	return e.Origin == koewire.McpServerOriginLocal && (e.User != nil || e.Project != nil)
}

// Effective are the servers in effect in the folder given the user's
// servers and what the project keeps of its own (own), sorted by name: the
// one resolution of the MCP tab and of every session.
func (c *FolderConfig) Effective(user map[string]koewire.McpServerDefinition, own Own) []Effective {
	names := map[string]bool{}
	for n := range own.Servers {
		names[n] = true
	}
	for n := range user {
		names[n] = true
	}
	for n := range c.Local {
		names[n] = true
	}
	for n := range c.Project {
		names[n] = true
	}
	var result []Effective
	for _, name := range sortedNames(names) {
		e := Effective{Name: name, Disabled: own.isDisabled(name) || c.isDisabled(name)}
		if u, ok := user[name]; ok {
			e.User = &u
		}
		if p, ok := c.Project[name]; ok {
			e.Project = &p
			a := c.Approval(name)
			e.Approval = &a
		}
		engine, isEngine := own.Servers[name]
		local, isLocal := c.Local[name]
		switch {
		case isEngine:
			e.Origin, e.Definition = koewire.McpServerOriginEngine, engine
		case isLocal:
			e.Origin, e.Definition = koewire.McpServerOriginLocal, local
		case e.Project != nil && *e.Approval == koewire.McpApprovalApproved:
			e.Origin, e.Definition = koewire.McpServerOriginProject, e.Project.Definition
		case e.User != nil:
			e.Origin, e.Definition = koewire.McpServerOriginUser, *e.User
			e.UserOff = slices.Contains(own.userOff, name)
		default:
			e.Origin, e.Definition = koewire.McpServerOriginProject, e.Project.Definition
		}
		result = append(result, e)
	}
	return result
}

// sortedNames sorts names case-insensitively, then byte-wise.
func sortedNames(set map[string]bool) []string {
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := strings.ToLower(names[i]), strings.ToLower(names[j])
		if a != b {
			return a < b
		}
		return names[i] < names[j]
	})
	return names
}

// root is the configuration of snap's first folder, the project's root:
// an empty one when snap has no folder, so only the project's own and the
// user's servers count, as for a session without a folder.
func (snap *Snapshot) root() *FolderConfig {
	if len(snap.Folders) == 0 {
		return &FolderConfig{}
	}
	return &snap.Folders[0]
}

// hasLocalCopy reports whether some folder of snap has a local server
// name in Claude Code's configuration.
func (snap *Snapshot) hasLocalCopy(name string) bool {
	for i := range snap.Folders {
		if _, ok := snap.Folders[i].Local[name]; ok {
			return true
		}
	}
	return false
}

// State is the state of a project whose folders snap holds, the root first
// (mcp_config.get): the servers in effect at the root, the tools denied
// there, the other folders where a server resolves differently from the
// root (another origin, definition or on/off), the values each one lacks
// the agents that skip it, and a local copy left under one of the
// project's own.
func (snap *Snapshot) State() koewire.McpConfigGetResult {
	res := koewire.McpConfigGetResult{Folders: []string{}, Servers: []koewire.McpServer{}}
	for _, f := range snap.Folders {
		res.Folders = append(res.Folders, f.Folder)
	}
	root := snap.root()
	effective := root.Effective(snap.User, snap.Own)
	differing := map[string][]string{}
	for i := 1; i < len(snap.Folders); i++ {
		other := &snap.Folders[i]
		theirs := map[string]Effective{}
		for _, e := range other.Effective(snap.User, snap.Own) {
			theirs[e.Name] = e
		}
		for _, e := range effective {
			t, ok := theirs[e.Name]
			if !ok || t.Origin != e.Origin || !sameDefinition(t.Definition, e.Definition) || t.Enabled() != e.Enabled() {
				differing[e.Name] = append(differing[e.Name], other.Folder)
			}
		}
	}
	denied := map[string]bool{}
	for r := range root.LocalDeny {
		denied[r] = true
	}
	for r := range root.OtherDeny {
		denied[r] = true
	}
	for _, e := range effective {
		s := koewire.McpServer{
			Name:             e.Name,
			Origin:           e.Origin,
			Definition:       e.Definition,
			Enabled:          e.Enabled(),
			Disabled:         e.Disabled,
			DisabledByUser:   offFlag(e.UserOff),
			Approval:         e.Approval,
			Overrides:        e.Overrides(),
			DeniedTools:      toolsInRules(e.Name, denied),
			DifferingFolders: differing[e.Name],
			MissingValues:    missingValues(e.Definition),
			AgentsSkipping:   provider.MCPAgentsSkipping(e.Name, string(e.Definition.Type), e.ReadsItself()),
		}
		if e.Origin == koewire.McpServerOriginEngine && snap.hasLocalCopy(e.Name) {
			copyLeft := true
			s.LocalCopy = &copyLeft
		}
		if e.Project != nil {
			file := e.Project.File
			s.ProjectFile = &file
		}
		res.Servers = append(res.Servers, s)
	}
	return res
}

// missingValues are the keys of def's env and headers whose value is
// empty, sorted: values the user has not given yet. Nil when none.
func missingValues(def koewire.McpServerDefinition) []string {
	var keys []string
	for _, m := range []map[string]string{def.Env, def.Headers} {
		for k, v := range m {
			if v == "" && !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// UserList is the user's servers as mcp_config.user_servers lists them:
// sorted by name, with the global switch and compatibility warnings.
func UserList(user map[string]koewire.McpServerDefinition, off ...string) []koewire.McpServer {
	names := map[string]bool{}
	for n := range user {
		names[n] = true
	}
	list := []koewire.McpServer{}
	for _, n := range sortedNames(names) {
		disabled := slices.Contains(off, n)
		list = append(list, koewire.McpServer{
			Name: n, Origin: koewire.McpServerOriginUser, Definition: user[n],
			Enabled: !disabled, DisabledByUser: offFlag(disabled),
			AgentsSkipping: provider.MCPAgentsSkipping(n, string(user[n].Type), true),
			MissingValues:  missingValues(user[n]),
		})
	}
	return list
}

func offFlag(off bool) *bool {
	if !off {
		return nil
	}
	return &off
}
