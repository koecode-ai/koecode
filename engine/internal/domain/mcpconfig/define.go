// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// ServerPatch is a change of an MCP server (DefineOwn, DefineUser): each
// field that is set changes, the others keep what is saved.
type ServerPatch struct {
	OriginalName string
	Extra        map[string]any
	Transport    *koewire.McpTransport
	// Command and URL: "" clears them.
	Command, URL *string
	Args         *[]string
	// Env and Headers, when set, are the whole set of keys. An empty value,
	// or MaskedValue (what a masked list showed), keeps the value saved for
	// that key while the server's destination stays (destinationChanged);
	// a key with no value saved stays empty, a value still to give.
	Env, Headers *map[string]string
	// Enabled turns one of a project's own servers on or off in the
	// project; nil keeps it as it is (a new server on). A server that lacks
	// a value is saved off anyway. DefineUser leaves the global switch alone.
	Enabled *bool
}

// Defined is what DefineOwn or DefineUser saved: the server as it is now
// in effect (in the project, or among the user's), and whether it is new.
type Defined struct {
	Server  koewire.McpServer
	Created bool
	// Covered is the scope of the server of the same name the project's
	// new server now covers in the project, the one it was copied from
	// (user, project or local); empty when there was none. DefineOwn only.
	Covered koewire.McpServerOrigin
	// LocalCopiesRemoved: the copies of the name in Claude Code's local
	// configuration of the project's folders went. DefineOwn only.
	LocalCopiesRemoved bool
}

// apply is the definition p makes of old (nil for a new server called
// name): the fields p sets change; only those of its transport stay. When
// it changes the server's destination (its transport, a stdio server's
// command, a URL's host) the values saved for it are dropped, kept only
// those p gives, so a secret never reaches another destination; they
// become values still to give.
func (p ServerPatch) apply(name string, old *koewire.McpServerDefinition) (koewire.McpServerDefinition, error) {
	var prev, def koewire.McpServerDefinition
	if old != nil {
		prev = *old
		def = prev
	}
	if p.Extra != nil {
		def.Extra = p.Extra
	}
	if p.Transport != nil {
		def.Type = koewire.McpTransport(strings.TrimSpace(string(*p.Transport)))
	}
	switch {
	case def.Type == "":
		return def, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "missing `transport` (stdio, http or sse) to create MCP server %s", name)
	case !def.Type.Known():
		return def, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "unknown transport '%s' (stdio, http or sse)", def.Type)
	}
	if p.Command != nil {
		def.Command = nonEmpty(*p.Command)
	}
	if p.Args != nil {
		def.Args = slices.Clone(*p.Args)
	}
	if p.URL != nil {
		def.URL = nonEmpty(*p.URL)
	}
	if p.Env != nil {
		def.Env = keepValues(*p.Env, prev.Env)
	}
	if p.Headers != nil {
		def.Headers = keepValues(*p.Headers, prev.Headers)
	}
	// Only the fields of its transport stay.
	if def.Type == koewire.McpTransportStdio {
		def.URL, def.Headers = nil, nil
		if def.Command == nil {
			return def, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "a stdio MCP server needs `command`")
		}
	} else {
		def.Command, def.Args, def.Env = nil, nil, nil
		if def.URL == nil {
			return def, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "an %s MCP server needs `url`", def.Type)
		}
	}
	if old != nil && destinationChanged(prev, def) {
		def.Env = onlyGiven(def.Env, p.Env)
		def.Headers = onlyGiven(def.Headers, p.Headers)
		// The extra keys (oauth and the like) may hold secrets too.
		def.Extra = map[string]any{}
	}
	return def, nil
}

// checkName refuses an empty name and the built-in server's, which would
// never reach a session.
func checkName(name string) error {
	switch name {
	case "":
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "name is empty")
	case provider.KoeCodeMCPName:
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%s is the name of the engine's built-in MCP server", name)
	}
	return nil
}

// DefineOwn creates or changes project id's own server name with p
// (ServerPatch.apply), in one write of the project's file on a fresh read,
// one write at a time with every other (s.mu). A name in effect in the
// project from another scope (a global, a .mcp.json or a Claude Code local
// server) becomes one of the project's own, starting from the definition
// in effect: it covers that one in this project alone, as the project's
// own always wins (FolderConfig.Effective), and the other scopes keep
// theirs. A server that lacks a value (missingValues) is saved off. Then
// the copies of the name in Claude Code's local configuration of the
// project's folders go, as SaveToProject does: the project's own covers
// them, and their values would stay in ~/.claude.json. A project with no
// folder that exists is no error.
func (s *Service) DefineOwn(ctx context.Context, id, name string, p ServerPatch) (Defined, error) {
	name = strings.TrimSpace(name)
	if err := checkName(name); err != nil {
		return Defined{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.projectSnapshot(id)
	if err != nil {
		return Defined{}, err
	}
	var old *koewire.McpServerDefinition
	var covered koewire.McpServerOrigin
	if existing, err := effective(snap, name); err == nil {
		old = &existing.Definition
		if existing.Origin != koewire.McpServerOriginEngine {
			covered = existing.Origin
		}
	}
	def, err := p.apply(name, old)
	if err != nil {
		return Defined{}, err
	}
	enabled := !snap.Own.isDisabled(name)
	if p.Enabled != nil {
		enabled = *p.Enabled
	}
	if len(missingValues(def)) > 0 {
		enabled = false
	}
	if err := s.saveOwn(id, name, name, def, &enabled); err != nil {
		return Defined{}, err
	}
	defined := Defined{Created: old == nil || covered != "", Covered: covered}
	if snap.hasLocalCopy(name) {
		if err := s.dropLocalCopies(ctx, id, name); err != nil {
			return Defined{}, err
		}
		defined.LocalCopiesRemoved = true
	}
	state, err := s.State(id)
	if err != nil {
		return Defined{}, err
	}
	for _, srv := range state.Servers {
		if srv.Name == name {
			defined.Server = srv
			return defined, nil
		}
	}
	return Defined{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "MCP server %s is not in the project after saving it", name)
}

// DefineUser creates or changes the user's (global) server name with p
// (ServerPatch.apply), through the CLI as mcp_config.save does, one write
// at a time with every other (s.mu): every project gets it, but those with
// a server of their own of that name or that turned it off. A server that
// lacks a value is saved with it empty, for the user to fill in Settings;
// SetUserEnabled controls the global switch separately.
func (s *Service) DefineUser(ctx context.Context, name string, p ServerPatch) (Defined, error) {
	name = strings.TrimSpace(name)
	if err := checkName(name); err != nil {
		return Defined{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	original := p.OriginalName
	if original == "" {
		original = name
	}
	user, configErr := s.Files.UserServers()
	if _, exists := user[name]; !exists && !provider.ValidMCPName(name) {
		return Defined{}, rpc.Fail(koewire.RPCErrorCodeInvalidParams, "invalid MCP name", texts.McpInvalidName())
	}
	if _, taken := user[name]; taken && original != name {
		return Defined{}, rpc.Errorf(koewire.RPCErrorCodeConflict, "a user MCP server already exists")
	}
	if err := s.beforeCLI(configErr); err != nil {
		return Defined{}, err
	}
	var old *koewire.McpServerDefinition
	if d, ok := user[original]; ok {
		old = &d
	} else if original != name {
		return Defined{}, rpc.Errorf(koewire.RPCErrorCodeNotFound, "no such user MCP server")
	}
	def, err := p.apply(name, old)
	if err != nil {
		return Defined{}, err
	}
	if err := s.CLI.Replace(ctx, name, old, original, def, koewire.McpServerOriginUser, s.Files.Home); err != nil {
		return Defined{}, err
	}
	if original != name {
		if err := s.moveSwitch(original, name); err != nil {
			return Defined{}, err
		}
	}
	for _, srv := range s.UserServers() {
		if srv.Name == name {
			return Defined{Server: srv, Created: old == nil}, nil
		}
	}
	return Defined{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "MCP server %s is not among the user's after saving it", name)
}

// keepValues is the env or headers passed, the whole set of keys: an empty
// value, or MaskedValue, keeps the value old has for that key, or stays
// empty for the user to fill. Nil when none is passed.
func keepValues(passed, old map[string]string) map[string]string {
	if len(passed) == 0 {
		return nil
	}
	out := make(map[string]string, len(passed))
	for k, v := range passed {
		if given(v) {
			out[k] = v
		} else {
			out[k] = old[k]
		}
	}
	return out
}

// given reports whether v is a value passed for a key, not a request to
// keep the saved one.
func given(v string) bool { return v != "" && v != MaskedValue }

// onlyGiven is m with the values passed (given) alone: every other key is
// left empty, a value still to give.
func onlyGiven(m map[string]string, passed *map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := maps.Clone(m)
	for k := range out {
		if passed == nil || !given((*passed)[k]) {
			out[k] = ""
		}
	}
	return out
}

// destinationChanged reports whether new sends a server's values elsewhere
// than old did: another transport, another command for a stdio server,
// another URL host for the others.
func destinationChanged(old, new koewire.McpServerDefinition) bool {
	if old.Type != new.Type {
		return true
	}
	if new.Type == koewire.McpTransportStdio {
		return deref(old.Command) != deref(new.Command)
	}
	return urlHost(deref(old.URL)) != urlHost(deref(new.URL))
}

// urlHost is the host of raw, in lower case; raw itself when it has none.
func urlHost(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return strings.ToLower(u.Host)
	}
	return raw
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nonEmpty(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}
