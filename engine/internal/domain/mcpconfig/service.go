// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// Service reads a project's MCP servers and changes them: the project's own
// servers and its switch in Store; Claude Code's definitions through the CLI
// (CLI); approvals and deny rules, and taking a server out of
// disabledMcpServers, through Writer. The project's folders are its root plus
// its sessions' (ProjectFolders); the state is read at the root and each
// change to Claude Code's files goes to every folder (once per ~/.claude.json
// entry for what lives there).
//
// Writes go one at a time, each on a fresh read of the files. Errors are
// *rpc.Error: not_found, invalid_params, conflict, or unavailable with an
// English text that holds no value of a definition.
type Service struct {
	Files Files
	// Store keeps each project's own servers and its switch.
	Store    Store
	Projects Projects
	Writer   *Writer
	CLI      *CLI
	// Lister lists the tools (ListTools); keep one for the engine's life,
	// it holds the cache.
	Lister *Lister
	// Events, when set, tell FollowRemovals of the projects removed.
	Events Events
	// Log may be nil. Nothing of a definition is ever logged.
	Log *slog.Logger

	// mu keeps one write at a time, the removals of a project's file
	// (ForgetProject, sweep) too.
	mu sync.RWMutex
	// stopFollow ends FollowRemovals, follows its loop.
	stopFollow context.CancelFunc
	follows    sync.WaitGroup
}

// log is Log, or one that discards.
func (s *Service) log() *slog.Logger {
	if s.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.Log
}

// projectSnapshot is the configuration of project id's folders, the root
// first, with what the project keeps of its own; a project none of whose
// folders exists has none (needFolders). A project file that cannot be
// read is an error: nothing is written over it.
func (s *Service) projectSnapshot(id string) (Snapshot, error) {
	folders, ok := ProjectFolders(s.Projects, id)
	if !ok {
		return Snapshot{}, rpc.Errorf(koewire.RPCErrorCodeNotFound, "project %s not found", id)
	}
	own, err := s.loadOwn(id)
	if err != nil {
		return Snapshot{}, err
	}
	snap := s.Files.Snapshot(folders)
	snap.Own = own
	return snap, nil
}

// needFolders is the refusal of a change to Claude Code's files of a
// project none of whose folders exists: the project's own servers and its
// switch need none.
func needFolders(snap Snapshot, id string) error {
	if len(snap.Folders) == 0 {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "project %s has no folder that exists", id)
	}
	return nil
}

// loadOwn is what project id keeps of its own; unavailable when its file
// cannot be read.
func (s *Service) loadOwn(id string) (Own, error) {
	own, err := s.Store.Load(id)
	if err != nil {
		return Own{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%v; not changing it", err)
	}
	return own, nil
}

// State is mcp_config.get: the servers in effect in project id. An
// unreadable ~/.claude.json, or project file, reads as empty, as a
// session gets it (Resolver.ForSession).
func (s *Service) State(id string) (koewire.McpConfigGetResult, error) {
	folders, ok := ProjectFolders(s.Projects, id)
	if !ok {
		return koewire.McpConfigGetResult{}, rpc.Errorf(koewire.RPCErrorCodeNotFound, "project %s not found", id)
	}
	snap := s.Files.Snapshot(folders)
	snap.Own, _ = s.Store.Load(id)
	snap.Own.userOff, _ = s.Store.userDisabled()
	return snap.State(), nil
}

// UserServers is mcp_config.user_servers. An unreadable ~/.claude.json has
// none.
func (s *Service) UserServers() []koewire.McpServer {
	user, _ := s.Files.UserServers()
	off, _ := s.Store.userDisabled()
	return UserList(user, off...)
}

// effective is the server name in effect at the root of snap (with no
// folder, among the project's own and the user's).
func effective(snap Snapshot, name string) (Effective, error) {
	for _, e := range snap.root().Effective(snap.User, snap.Own) {
		if e.Name == name {
			return e, nil
		}
	}
	return Effective{}, rpc.Errorf(koewire.RPCErrorCodeNotFound, "MCP server %s not found in the project", name)
}

// keyFolders are the folders of snap, one per ~/.claude.json entry: two
// folders of one git repository share it, and the CLI would refuse the
// second add.
func keyFolders(snap Snapshot) []*FolderConfig {
	var out []*FolderConfig
	seen := map[string]bool{}
	for i := range snap.Folders {
		f := &snap.Folders[i]
		if !seen[f.Key] {
			seen[f.Key] = true
			out = append(out, f)
		}
	}
	return out
}

func folderPaths(snap Snapshot) []string {
	paths := make([]string, len(snap.Folders))
	for i, f := range snap.Folders {
		paths[i] = f.Folder
	}
	return paths
}

// beforeCLI is what every `claude mcp` command needs: a ~/.claude.json the
// CLI will not overwrite unread (an unreadable one is an error; an absent
// one the CLI creates, as from a terminal), and its backup.
func (s *Service) beforeCLI(configErr error) error {
	if configErr != nil {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "~/.claude.json cannot be read; not changing it: %v", configErr)
	}
	return s.Writer.BackUp()
}

// SetEnabled is mcp_config.set_enabled: name in or out of the project's own
// list of servers turned off (Store), whatever its scope. Turning it on
// also takes it out of disabledMcpServers of each entry of the project's
// folders that has it, first turning it off in the other projects that
// share such an entry (keepOffElsewhere), so nothing changes for them; and
// approves in every folder a project server some folder has not approved
// or the user rejected. A server that lacks a value (missingValues) is
// never turned on, whoever asks: the one rule of the MCP tab's switch on
// every client and of Koe's tool.
func (s *Service) SetEnabled(id, name string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.projectSnapshot(id)
	if err != nil {
		return err
	}
	server, err := effective(snap, name)
	if err != nil {
		return err
	}
	if missing := missingValues(server.Definition); enabled && len(missing) > 0 {
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams,
			"MCP server %s has no value yet for %s: fill it in the project's MCP tab, never in a chat, then turn it on", name, strings.Join(missing, ", "))
	}
	own := snap.Own
	if own.isDisabled(name) == enabled {
		if enabled {
			own.Disabled = without(own.Disabled, name)
		} else {
			own.Disabled = append(slices.Clone(own.Disabled), name)
		}
		if err := s.writeOwn(id, own); err != nil {
			return err
		}
	}
	if !enabled {
		return nil
	}
	var keys []string
	for i := range snap.Folders {
		if snap.Folders[i].isDisabled(name) {
			keys = append(keys, snap.Folders[i].Key)
		}
	}
	if len(keys) > 0 {
		if err := s.keepOffElsewhere(id, name, keys); err != nil {
			return err
		}
		if err := s.Writer.SetDisabled(name, false, keys); err != nil {
			return err
		}
	}
	if server.Origin != koewire.McpServerOriginProject {
		return nil
	}
	for i := range snap.Folders {
		if snap.Folders[i].Approval(name) != koewire.McpApprovalApproved {
			return s.Writer.ApproveProjectServer(name, folderPaths(snap))
		}
	}
	return nil
}

// keepOffElsewhere turns name off in every other project that has a
// folder of the ~/.claude.json entries keys, where it is off and is about
// to be turned on for project id: an entry may be shared (one folder in two
// projects), and turning a server on in one project must not turn it on in
// another. s.mu is held.
func (s *Service) keepOffElsewhere(id, name string, keys []string) error {
	for _, p := range s.Projects.Projects() {
		if p.ID == id || !s.sharesEntry(p.ID, keys) {
			continue
		}
		own, err := s.loadOwn(p.ID)
		if err != nil {
			return err
		}
		if own.isDisabled(name) {
			continue
		}
		own.Disabled = append(slices.Clone(own.Disabled), name)
		if err := s.writeOwn(p.ID, own); err != nil {
			return err
		}
	}
	return nil
}

// sharesEntry reports whether one of project id's folders has one of the
// ~/.claude.json entries keys.
func (s *Service) sharesEntry(id string, keys []string) bool {
	folders, _ := ProjectFolders(s.Projects, id)
	for _, f := range folders {
		if slices.Contains(keys, folderkey.ClaudeProject(f)) {
			return true
		}
	}
	return false
}

// writeOwn writes what project id keeps of its own; unavailable when it
// cannot.
func (s *Service) writeOwn(id string, own Own) error {
	if err := s.Store.Save(id, own); err != nil {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the project's MCP servers cannot be written: %v", err)
	}
	return nil
}

// Customize is mcp_config.customize: a local copy of the server in effect,
// with its name and definition, in every entry that has none. The
// project's own server is its own already.
func (s *Service) Customize(ctx context.Context, id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.projectSnapshot(id)
	if err != nil {
		return err
	}
	server, err := effective(snap, name)
	if err != nil {
		return err
	}
	if server.Origin == koewire.McpServerOriginEngine {
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "MCP server %s is the project's own already", name)
	}
	if err := needFolders(snap, id); err != nil {
		return err
	}
	if err := s.beforeCLI(snap.ConfigErr); err != nil {
		return err
	}
	for _, f := range keyFolders(snap) {
		if _, ok := f.Local[name]; ok {
			continue
		}
		if err := s.CLI.Add(ctx, name, server.Definition, koewire.McpServerOriginLocal, f.Folder); err != nil {
			return err
		}
	}
	return nil
}

// Revert is mcp_config.revert: the local copies of name go, so the user or
// project server applies again.
func (s *Service) Revert(ctx context.Context, id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revert(ctx, id, name)
}

func (s *Service) revert(ctx context.Context, id, name string) error {
	snap, err := s.projectSnapshot(id)
	if err != nil {
		return err
	}
	var withCopy []*FolderConfig
	for _, f := range keyFolders(snap) {
		if _, ok := f.Local[name]; ok {
			withCopy = append(withCopy, f)
		}
	}
	if len(withCopy) == 0 {
		return rpc.Errorf(koewire.RPCErrorCodeNotFound, "the project has no local MCP server %s", name)
	}
	if err := s.beforeCLI(snap.ConfigErr); err != nil {
		return err
	}
	for _, f := range withCopy {
		if _, err := s.CLI.Remove(ctx, name, koewire.McpServerOriginLocal, f.Folder); err != nil {
			return err
		}
	}
	return nil
}

// SaveToProject is mcp_config.save_to_project: the local server name
// becomes one of project id's own, with the definition in effect at the
// root and its switch, and then its local copies go from every folder, all
// under one lock. When name is the project's own already with a copy left
// under it (a call whose second part failed), only the copies go. The
// project's own wins over a local server, so the project's sessions get the
// same server all the while; a failure of the second part leaves it the
// project's own, with the copy State marks LocalCopy, and says so.
func (s *Service) SaveToProject(ctx context.Context, id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.projectSnapshot(id)
	if err != nil {
		return err
	}
	server, err := effective(snap, name)
	if err != nil {
		return err
	}
	switch {
	case server.Origin == koewire.McpServerOriginLocal:
		if err := s.saveOwn(id, name, name, server.Definition, nil); err != nil {
			return err
		}
	case server.Origin != koewire.McpServerOriginEngine || !snap.hasLocalCopy(name):
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "MCP server %s has no local copy in the project", name)
	}
	return s.dropLocalCopies(ctx, id, name)
}

// dropLocalCopies removes the local copies of name, one of project id's
// own servers now, from Claude Code's configuration of every folder of the
// project. A failure says the server is the project's own already and
// that the same change again removes the copy, which State marks
// (LocalCopy). s.mu is held.
func (s *Service) dropLocalCopies(ctx context.Context, id, name string) error {
	if err := s.revert(ctx, id, name); err != nil {
		var re *rpc.Error
		if !errors.As(err, &re) {
			return err
		}
		left := *re
		left.Message = fmt.Sprintf("MCP server %s is the project's own now, but its local copy is still in Claude Code's configuration (the same change again removes it): %s", name, re.Message)
		return &left
	}
	return nil
}

// checkScope checks the project_id a scope needs: one for engine, local and
// project, none for user.
func checkScope(scope koewire.McpServerOrigin, projectID *string) error {
	switch scope {
	case koewire.McpServerOriginUser:
		if projectID != nil {
			return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "scope user takes no project_id")
		}
	case koewire.McpServerOriginEngine, koewire.McpServerOriginLocal, koewire.McpServerOriginProject:
		if projectID == nil {
			return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "scope %s needs a project_id", scope)
		}
	default:
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "unknown scope %q", scope)
	}
	return nil
}

// withExtra is def with the Extra of old when def has none (mcp_config.save:
// absent keeps the keys of the server being changed).
func withExtra(def koewire.McpServerDefinition, old *koewire.McpServerDefinition) koewire.McpServerDefinition {
	if def.Extra == nil && old != nil {
		def.Extra = old.Extra
	}
	return def
}

// Save is mcp_config.save: name written with def in scope, over the server
// called originalName (name when nil) if there is one; the name of the
// built-in server is refused in every scope (checkName). Engine: among the
// project's own (Store). Local: in every entry of the project's folders.
// Project: in the .mcp.json that defines it (the root's for a new one),
// approved in every folder. User: the user's.
func (s *Service) Save(ctx context.Context, p koewire.McpConfigSaveParams) error {
	if err := checkName(strings.TrimSpace(p.Name)); err != nil {
		return err
	}
	if err := checkScope(p.Scope, p.ProjectID); err != nil {
		return err
	}
	if !p.Definition.Type.Known() {
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "unknown transport %q", p.Definition.Type)
	}
	if p.Scope == koewire.McpServerOriginUser {
		p.Name = strings.TrimSpace(p.Name)
	}
	original := p.Name
	if p.OriginalName != nil && *p.OriginalName != "" {
		original = *p.OriginalName
	}
	if p.Scope == koewire.McpServerOriginUser {
		d := p.Definition
		_, err := s.DefineUser(ctx, p.Name, ServerPatch{OriginalName: original, Transport: &d.Type, Command: d.Command, URL: d.URL, Args: &d.Args, Env: &d.Env, Headers: &d.Headers, Extra: d.Extra})
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch p.Scope {
	case koewire.McpServerOriginEngine:
		return s.saveOwn(*p.ProjectID, p.Name, original, p.Definition, nil)
	}
	snap, err := s.projectSnapshot(*p.ProjectID)
	if err != nil {
		return err
	}
	if err := needFolders(snap, *p.ProjectID); err != nil {
		return err
	}
	root := &snap.Folders[0]
	switch p.Scope {
	case koewire.McpServerOriginLocal:
		if _, taken := root.Local[p.Name]; taken && original != p.Name {
			return rpc.Errorf(koewire.RPCErrorCodeConflict, "a local MCP server %s already exists", p.Name)
		}
		if err := s.beforeCLI(snap.ConfigErr); err != nil {
			return err
		}
		for _, f := range keyFolders(snap) {
			var old *koewire.McpServerDefinition
			if d, ok := f.Local[original]; ok {
				old = &d
			}
			if err := s.CLI.Replace(ctx, p.Name, old, original, withExtra(p.Definition, old), koewire.McpServerOriginLocal, f.Folder); err != nil {
				return err
			}
		}
		return nil
	default: // project
		if _, taken := root.Project[p.Name]; taken && original != p.Name {
			return rpc.Errorf(koewire.RPCErrorCodeConflict, "a project MCP server %s already exists", p.Name)
		}
		folder := root.Folder
		var old *koewire.McpServerDefinition
		if existing, ok := root.Project[original]; ok {
			old = &existing.Definition
			folder = filepath.Dir(existing.File)
		}
		if err := s.beforeCLI(snap.ConfigErr); err != nil {
			return err
		}
		if err := s.CLI.Replace(ctx, p.Name, old, original, withExtra(p.Definition, old), koewire.McpServerOriginProject, folder); err != nil {
			return err
		}
		return s.Writer.ApproveProjectServer(p.Name, folderPaths(snap))
	}
}

// saveOwn saves name with def among project id's own servers, over the
// one called original if there is one (its Extra kept when def has none),
// with its switch in the same write: turned on or off as enabled says, and
// when enabled is nil as original was (a new one as name was). The project
// need not have a folder; the name is checked (checkName). s.mu is held.
func (s *Service) saveOwn(id, name, original string, def koewire.McpServerDefinition, enabled *bool) error {
	if _, ok := s.Projects.Project(id); !ok {
		return rpc.Errorf(koewire.RPCErrorCodeNotFound, "project %s not found", id)
	}
	own, err := s.loadOwn(id)
	if err != nil {
		return err
	}
	if _, taken := own.Servers[name]; taken && original != name {
		return rpc.Errorf(koewire.RPCErrorCodeConflict, "the project has an MCP server %s of its own already", name)
	}
	var old *koewire.McpServerDefinition
	if d, ok := own.Servers[original]; ok {
		old = &d
	}
	servers := maps.Clone(own.Servers)
	if servers == nil {
		servers = map[string]koewire.McpServerDefinition{}
	}
	delete(servers, original)
	servers[name] = withExtra(def, old)
	// The switch goes with the server: a rename keeps it off when it was.
	off := own.isDisabled(original)
	if enabled != nil {
		off = !*enabled
	}
	disabled := without(without(own.Disabled, original), name)
	if off {
		disabled = append(disabled, name)
	}
	return s.writeOwn(id, Own{Servers: servers, Disabled: disabled})
}

// removeOwn removes name from project id's own servers.
func (s *Service) removeOwn(id, name string) error {
	if _, ok := s.Projects.Project(id); !ok {
		return rpc.Errorf(koewire.RPCErrorCodeNotFound, "project %s not found", id)
	}
	own, err := s.loadOwn(id)
	if err != nil {
		return err
	}
	if _, ok := own.Servers[name]; !ok {
		return rpc.Errorf(koewire.RPCErrorCodeNotFound, "the project has no MCP server %s of its own", name)
	}
	servers := maps.Clone(own.Servers)
	delete(servers, name)
	own.Servers = servers
	return s.writeOwn(id, own)
}

// Remove is mcp_config.remove: one of the project's own servers from its
// store, a local server from every folder of the project (as Revert), a
// project server from the .mcp.json that defines it, a user server from
// the user's.
func (s *Service) Remove(ctx context.Context, p koewire.McpConfigRemoveParams) error {
	if err := checkScope(p.Scope, p.ProjectID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch p.Scope {
	case koewire.McpServerOriginEngine:
		return s.removeOwn(*p.ProjectID, p.Name)
	case koewire.McpServerOriginLocal:
		return s.revert(ctx, *p.ProjectID, p.Name)
	case koewire.McpServerOriginProject:
		snap, err := s.projectSnapshot(*p.ProjectID)
		if err != nil {
			return err
		}
		existing, ok := snap.root().Project[p.Name]
		if !ok {
			return rpc.Errorf(koewire.RPCErrorCodeNotFound, "the project has no project MCP server %s", p.Name)
		}
		if err := s.beforeCLI(snap.ConfigErr); err != nil {
			return err
		}
		return s.removeWith(ctx, p.Name, koewire.McpServerOriginProject, filepath.Dir(existing.File))
	default: // user
		user, configErr := s.Files.UserServers()
		if _, ok := user[p.Name]; !ok {
			return rpc.Errorf(koewire.RPCErrorCodeNotFound, "no user MCP server %s", p.Name)
		}
		if err := s.beforeCLI(configErr); err != nil {
			return err
		}
		if err := s.removeWith(ctx, p.Name, koewire.McpServerOriginUser, s.Files.Home); err != nil {
			return err
		}
		return s.moveSwitch(p.Name, "")
	}
}

func (s *Service) removeWith(ctx context.Context, name string, scope koewire.McpServerOrigin, folder string) error {
	removed, err := s.CLI.Remove(ctx, name, scope, folder)
	if err != nil {
		return err
	}
	if !removed {
		return rpc.Errorf(koewire.RPCErrorCodeNotFound, "no %s MCP server %s", scope, name)
	}
	return nil
}

// SetToolDenied is mcp_config.set_tool_denied: mcp__<server>__<tool> in or
// out of permissions.deny of the settings.local.json of the project's root
// and of its Claude Code sessions' folders (ClaudeCodeFolders), which only
// Claude Code reads: another agent's folder gets no file.
func (s *Service) SetToolDenied(id, server, tool string, denied bool) error {
	if server == "" || tool == "" {
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "server and tool must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.projectSnapshot(id)
	if err != nil {
		return err
	}
	if err := needFolders(snap, id); err != nil {
		return err
	}
	folders, _ := ClaudeCodeFolders(s.Projects, id)
	return s.Writer.SetDenied(RuleTool(server, tool), denied, folders)
}

// ListTools is mcp_config.list_tools. With a project, the server in effect
// at its root, started there, each tool marked denied when the root's
// permissions.deny has mcp__<server>__<tool>; without one, the user server
// of that name, started in the home folder. It does not wait for the
// writes: a listing takes up to ListTimeout.
func (s *Service) ListTools(ctx context.Context, p koewire.McpConfigListToolsParams) (koewire.McpConfigListToolsResult, error) {
	refresh := p.Refresh != nil && *p.Refresh
	if p.ProjectID == nil {
		user, _ := s.Files.UserServers()
		def, ok := user[p.Name]
		if !ok {
			return koewire.McpConfigListToolsResult{}, rpc.Errorf(koewire.RPCErrorCodeNotFound, "no user MCP server %s", p.Name)
		}
		return s.Lister.List(ctx, def, s.Files.Home, refresh), nil
	}
	snap, err := s.projectSnapshot(*p.ProjectID)
	if err != nil {
		return koewire.McpConfigListToolsResult{}, err
	}
	server, err := effective(snap, p.Name)
	if err != nil {
		return koewire.McpConfigListToolsResult{}, err
	}
	if err := needFolders(snap, *p.ProjectID); err != nil {
		return koewire.McpConfigListToolsResult{}, err
	}
	root := &snap.Folders[0]
	result := s.Lister.List(ctx, server.Definition, root.Folder, refresh)
	if len(result.Tools) > 0 {
		// A copy: the kept result is shared.
		marked := make([]koewire.McpTool, len(result.Tools))
		for i, t := range result.Tools {
			denied := root.Denied(RuleTool(p.Name, t.Name))
			t.Denied = &denied
			marked[i] = t
		}
		result.Tools = marked
	}
	return result, nil
}

func (s *Service) SetUserEnabled(name string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, err := s.Files.UserServers()
	if err != nil {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "cannot read user servers")
	}
	if _, ok := user[name]; !ok {
		return rpc.Errorf(koewire.RPCErrorCodeNotFound, "no such user server")
	}
	off, err := s.Store.userDisabled()
	if err != nil {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "cannot read user switches")
	}
	if slices.Contains(off, name) == enabled {
		if enabled {
			off = without(off, name)
		} else {
			off = append(off, name)
		}
		return s.writeSwitches(off)
	}
	return nil
}

// Called under mu after a successful rename or removal.
func (s *Service) moveSwitch(old, name string) error {
	off, err := s.Store.userDisabled()
	if err != nil {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "cannot read user switches")
	}
	if !slices.Contains(off, old) {
		return nil
	}
	off = without(off, old)
	if name != "" {
		off = append(off, name)
	}
	return s.writeSwitches(off)
}
func (s *Service) writeSwitches(off []string) error {
	if err := s.Store.saveDisabled(off); err != nil {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "cannot save user switches")
	}
	return nil
}
