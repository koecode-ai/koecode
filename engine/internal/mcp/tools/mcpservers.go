// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"sort"
	"strings"

	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's tools on the MCP servers: the same methods of the domain as
// mcp_config.* (MCPConfig, the engine's mcpconfig.Service), with no rule of
// their own but what Koe may touch. Of a project, Koe lists what its
// sessions get, creates and changes its own servers (origin engine), also
// under the name of a global, repository or Claude Code local server, which
// the project's own then covers in that project alone, removes them and
// Claude Code's local copies, and turns any server on or off in the
// project. The global servers (the user's, in ~/.claude.json) it lists,
// creates, changes and removes for every project. A repository server
// (.mcp.json) it only turns on or off. No value of an env or a header ever
// reaches Koe: every list is masked as for a device (mcpconfig.Masked) and
// shows the keys alone. Each write names the open sessions to restart,
// since a session gets its servers when it starts.

// MCPConfig is what the MCP server tools use of the engine's MCP
// configuration (*mcpconfig.Service).
type MCPConfig interface {
	State(projectID string) (koewire.McpConfigGetResult, error)
	UserServers() []koewire.McpServer
	DefineOwn(ctx context.Context, projectID, name string, p mcpconfig.ServerPatch) (mcpconfig.Defined, error)
	DefineUser(ctx context.Context, name string, p mcpconfig.ServerPatch) (mcpconfig.Defined, error)
	Remove(ctx context.Context, p koewire.McpConfigRemoveParams) error
	SetEnabled(projectID, name string, enabled bool) error
}

// The group each origin shows under, as the project's MCP tab names them.
const (
	mcpGroupProject    = "project"
	mcpGroupRepository = "repository"
	mcpGroupGlobal     = "global"
	mcpGroupBuiltin    = "builtin"
)

func (t *Tools) addMCPServerTools() {
	unavailable := unless("MCP configuration is not available", func() bool { return t.deps.MCPConfig != nil && t.deps.Sessions != nil })
	for name, fn := range map[string]func(Call, koewire.Project, Args) (map[string]any, error){
		"list_mcp_servers":       t.listMCPServers,
		"define_mcp_server":      t.defineMCPServer,
		"remove_mcp_server":      t.removeMCPServer,
		"set_mcp_server_enabled": t.setMCPServerEnabled,
	} {
		required := []string{"project"}
		if name != "list_mcp_servers" {
			required = append(required, "name")
		}
		t.funcs[name] = jsonTool(name, required, unavailable, func(c Call, args Args) (map[string]any, error) {
			project, failure := t.resolveProject(c.Session, args.str("project"))
			if failure != "" {
				return nil, toolFailure(failure)
			}
			return fn(c, project, args)
		})
	}
	t.funcs["list_global_mcp_servers"] = jsonTool("list_global_mcp_servers", nil, unavailable, t.listGlobalMCPServers)
	t.funcs["define_global_mcp_server"] = jsonTool("define_global_mcp_server", []string{"name"}, unavailable, t.defineGlobalMCPServer)
	t.funcs["remove_global_mcp_server"] = jsonTool("remove_global_mcp_server", []string{"name"}, unavailable, t.removeGlobalMCPServer)
}

// mcpServerView is a server as Koe sees it: no value of its env, headers,
// arguments or extra keys, its URL's host alone.
func mcpServerView(srv koewire.McpServer) map[string]any {
	srv = mcpconfig.Masked([]koewire.McpServer{srv})[0]
	def := srv.Definition
	view := map[string]any{
		"name":      srv.Name,
		"group":     mcpGroup(srv.Origin),
		"transport": string(def.Type),
		"enabled":   srv.Enabled,
	}
	switch {
	case srv.Origin == koewire.McpServerOriginLocal:
		// Claude Code's own local server of the folder: the project's group
		// in the MCP tab, kept in Claude Code's configuration; remove_mcp_server
		// removes it, and what it covers applies again.
		view["in_claude_code_local_config"] = true
		if srv.Overrides {
			view["covers_global_or_repository_server"] = true
		}
	case srv.LocalCopy != nil && *srv.LocalCopy:
		view["claude_code_local_copy_left"] = true
	}
	if srv.Approval != nil && *srv.Approval != koewire.McpApprovalApproved {
		view["approval"] = string(*srv.Approval)
	}
	if def.Command != nil {
		view["command"] = *def.Command
	}
	if def.URL != nil {
		if u, err := url.Parse(*def.URL); err == nil && u.Host != "" {
			view["url_host"] = u.Host
		}
	}
	if keys := sortedKeys(def.Env); len(keys) > 0 {
		view["env"] = keys
	}
	if keys := sortedKeys(def.Headers); len(keys) > 0 {
		view["headers"] = keys
	}
	if len(srv.MissingValues) > 0 {
		view["missing_values"] = srv.MissingValues
	}
	if len(srv.AgentsSkipping) > 0 {
		view["agents_skipping"] = srv.AgentsSkipping
	}
	return view
}

// mcpGroup is the group of origin: the project's own and Claude Code's
// local servers are the project's, .mcp.json's the repository's, the
// user's the global ones.
func mcpGroup(origin koewire.McpServerOrigin) string {
	switch origin {
	case koewire.McpServerOriginEngine, koewire.McpServerOriginLocal:
		return mcpGroupProject
	case koewire.McpServerOriginProject:
		return mcpGroupRepository
	case koewire.McpServerOriginUser:
		return mcpGroupGlobal
	}
	return string(origin)
}

func sortedKeys(m map[string]string) []string {
	keys := slices.Collect(maps.Keys(m))
	sort.Strings(keys)
	return keys
}

// mcpServer is the server called name in effect in project, if any.
func mcpServer(state koewire.McpConfigGetResult, name string) (koewire.McpServer, bool) {
	for _, s := range state.Servers {
		if s.Name == name {
			return s, true
		}
	}
	return koewire.McpServer{}, false
}

func (t *Tools) listMCPServers(_ Call, project koewire.Project, _ Args) (map[string]any, error) {
	state, err := t.deps.MCPConfig.State(project.ID)
	if err != nil {
		return nil, err
	}
	servers := []map[string]any{}
	for _, s := range state.Servers {
		servers = append(servers, mcpServerView(s))
	}
	servers = append(servers, map[string]any{
		"name": provider.KoeCodeMCPName, "group": mcpGroupBuiltin, "enabled": true,
	})
	return map[string]any{"project": project.Name, "servers": servers}, nil
}

// notRemovable is why Koe does not remove server name of origin, a global
// or repository one, from a project.
func notRemovable(name string, origin koewire.McpServerOrigin) toolFailure {
	what := "the repository's, defined in its .mcp.json: it is not removed here"
	if origin == koewire.McpServerOriginUser {
		what = "a global server, of every project: remove it with remove_global_mcp_server, or give this project its own with define_mcp_server"
	}
	return toolFailure("MCP server '" + name + "' is " + what + ". Turn it on or off in this project with set_mcp_server_enabled")
}

// coveredGroup is how Koe names the scope a project's new server covers.
func coveredGroup(origin koewire.McpServerOrigin) string {
	if origin == koewire.McpServerOriginLocal {
		return "claude_code_local_config"
	}
	return mcpGroup(origin)
}

// serverPatch is the change Koe's arguments ask of a server.
func serverPatch(args Args) mcpconfig.ServerPatch {
	var p mcpconfig.ServerPatch
	if v, ok := args.strOK("transport"); ok {
		transport := koewire.McpTransport(v)
		p.Transport = &transport
	}
	if v, ok := args.strOK("command"); ok {
		p.Command = &v
	}
	if _, ok := args["args"]; ok {
		list := args.strs("args")
		p.Args = &list
	}
	if v, ok := args.strOK("url"); ok {
		p.URL = &v
	}
	p.Env = stringMap(args["env"])
	p.Headers = stringMap(args["headers"])
	if v, ok := args.boolOK("enabled"); ok {
		p.Enabled = &v
	}
	return p
}

// defineMCPServer is mcpconfig.Service.DefineOwn with Koe's arguments: the
// rules (which fields change, the values kept, a server that lacks a value
// saved off, a name of another scope covered, its local copies removed)
// are the domain's.
func (t *Tools) defineMCPServer(c Call, project koewire.Project, args Args) (map[string]any, error) {
	defined, err := t.deps.MCPConfig.DefineOwn(c.Ctx, project.ID, strings.TrimSpace(args.str("name")), serverPatch(args))
	if err != nil {
		return nil, err
	}
	saved := defined.Server
	res := t.mcpWritten(&project, map[string]any{"success": true, "created": defined.Created, "server": mcpServerView(saved)})
	if defined.Covered != "" {
		res["covers"] = coveredGroup(defined.Covered)
		res["covers_note"] = "the project's own server now covers the " + coveredGroup(defined.Covered) +
			" one of the same name in this project only, starting from its definition and values; other projects keep theirs"
	}
	if defined.LocalCopiesRemoved {
		res["claude_code_local_copies_removed"] = true
	}
	if len(saved.MissingValues) > 0 {
		res["note"] = "saved turned off: " + strings.Join(saved.MissingValues, ", ") +
			" still without a value. Ask the user to fill it in the project's MCP tab, never in the chat; then turn it on with set_mcp_server_enabled"
	}
	return res, nil
}

// stringMap is an object argument as text values (others are empty: a
// value to keep or give); nil when it is not an object.
func stringMap(v any) *map[string]string {
	obj, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	m := make(map[string]string, len(obj))
	for k, x := range obj {
		s, _ := x.(string)
		m[k] = s
	}
	return &m
}

// savedMCPServer is the server name in effect in project id after a write.
func (t *Tools) savedMCPServer(id, name string) (koewire.McpServer, error) {
	state, err := t.deps.MCPConfig.State(id)
	if err != nil {
		return koewire.McpServer{}, err
	}
	srv, ok := mcpServer(state, name)
	if !ok {
		return koewire.McpServer{}, toolFailure("MCP server '" + name + "' is not in the project after saving it")
	}
	return srv, nil
}

// removeMCPServer removes the server of the project's group in effect: one
// of the project's own (from its store) or Claude Code's local copies of it
// (from every folder of the project), and says what is in effect then.
func (t *Tools) removeMCPServer(c Call, project koewire.Project, args Args) (map[string]any, error) {
	svc := t.deps.MCPConfig
	name := strings.TrimSpace(args.str("name"))
	state, err := svc.State(project.ID)
	if err != nil {
		return nil, err
	}
	existing, found := mcpServer(state, name)
	if !found {
		return nil, toolFailure("MCP server '" + name + "' not found in project '" + project.Name + "' (see list_mcp_servers)")
	}
	switch existing.Origin {
	case koewire.McpServerOriginEngine, koewire.McpServerOriginLocal:
	default:
		return nil, notRemovable(existing.Name, existing.Origin)
	}
	projectID := project.ID
	if err := svc.Remove(c.Ctx, koewire.McpConfigRemoveParams{Scope: existing.Origin, ProjectID: &projectID, Name: name}); err != nil {
		return nil, err
	}
	res := t.mcpWritten(&project, map[string]any{"success": true, "removed": name})
	if existing.Origin == koewire.McpServerOriginLocal {
		res["removed_from"] = "claude_code_local_config"
	}
	if after, err := svc.State(project.ID); err == nil {
		if under, ok := mcpServer(after, name); ok {
			res["now_in_effect"] = mcpServerView(under)
		}
	}
	return res, nil
}

func (t *Tools) setMCPServerEnabled(_ Call, project koewire.Project, args Args) (map[string]any, error) {
	svc := t.deps.MCPConfig
	name := strings.TrimSpace(args.str("name"))
	enabled := args.flag("enabled")
	if name == provider.KoeCodeMCPName {
		return nil, toolFailure("the built-in koecode server is always on")
	}
	state, err := svc.State(project.ID)
	if err != nil {
		return nil, err
	}
	if _, found := mcpServer(state, name); !found {
		return nil, toolFailure("MCP server '" + name + "' not found in project '" + project.Name + "' (see list_mcp_servers)")
	}
	// A server that lacks a value is refused by the service, as for every client.
	if err := svc.SetEnabled(project.ID, name, enabled); err != nil {
		return nil, err
	}
	saved, err := t.savedMCPServer(project.ID, name)
	if err != nil {
		return nil, err
	}
	return t.mcpWritten(&project, map[string]any{"success": true, "server": mcpServerView(saved)}), nil
}

// globalView is a global server as Koe sees it: mcpServerView without the
// switch, which a global server has only in each project.
func globalView(srv koewire.McpServer) map[string]any {
	view := mcpServerView(srv)
	delete(view, "enabled")
	return view
}

func (t *Tools) listGlobalMCPServers(Call, Args) (map[string]any, error) {
	servers := []map[string]any{}
	for _, s := range t.deps.MCPConfig.UserServers() {
		servers = append(servers, globalView(s))
	}
	return map[string]any{"servers": servers}, nil
}

// defineGlobalMCPServer is mcpconfig.Service.DefineUser with Koe's
// arguments, the same rules as a project's own server but the switch.
func (t *Tools) defineGlobalMCPServer(c Call, args Args) (map[string]any, error) {
	defined, err := t.deps.MCPConfig.DefineUser(c.Ctx, strings.TrimSpace(args.str("name")), serverPatch(args))
	if err != nil {
		return nil, err
	}
	saved := defined.Server
	res := t.mcpWritten(nil, map[string]any{"success": true, "created": defined.Created, "server": globalView(saved)})
	if len(saved.MissingValues) > 0 {
		res["note"] = strings.Join(saved.MissingValues, ", ") + " still without a value: sessions get the server with it empty. " +
			"Ask the user to fill it in Settings › Agents › MCP servers, never in the chat"
	}
	return res, nil
}

func (t *Tools) removeGlobalMCPServer(c Call, args Args) (map[string]any, error) {
	name := strings.TrimSpace(args.str("name"))
	if err := t.deps.MCPConfig.Remove(c.Ctx, koewire.McpConfigRemoveParams{Scope: koewire.McpServerOriginUser, Name: name}); err != nil {
		return nil, err
	}
	return t.mcpWritten(nil, map[string]any{"success": true, "removed": name}), nil
}

// mcpWritten is res with the open sessions that get the change only once
// restarted: every running agent session but Koe's, whatever its agent, of
// project, or of every project for a global change (project nil).
func (t *Tools) mcpWritten(project *koewire.Project, res map[string]any) map[string]any {
	restart := []map[string]any{}
	for _, s := range t.deps.Sessions.Sessions() {
		if s.Kind != koewire.SessionKindAgent || s.IsOrchestrator || s.Status == koewire.SessionStatusStopped ||
			project != nil && (s.ProjectID == nil || *s.ProjectID != project.ID) {
			continue
		}
		restart = append(restart, map[string]any{"session": s.Name, "id": s.ID})
	}
	if project != nil {
		res["project"] = project.Name
	}
	res["sessions_to_restart"] = restart
	if len(restart) > 0 {
		res["restart_note"] = "these open sessions get the change when they restart: offer the user stop_session and open_session"
	}
	return res
}
