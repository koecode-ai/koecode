// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"errors"
	"log/slog"
	"os"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// MaskedValue is what a device gets for each value of a definition's env
// and headers.
const MaskedValue = "••••"

// Deps is what Register needs from the engine.
type Deps struct {
	PendingSessions func() []string
	// Home is the user's home folder, where ~/.claude.json and
	// ~/.claude/settings.json are (os.UserHomeDir when empty).
	Home string
	// Dir is the package's folder: <data>/mcpconfig (DirName). The copies of
	// ~/.claude.json go to BackupDir(Dir), each project's own servers to
	// StoreDir(Dir).
	Dir string
	// Projects finds a project's root and its sessions' folders.
	Projects Projects
	// Claude is the CLI run for `claude mcp` (DefaultExecutable when empty).
	Claude string
	// Shell is the login shell the CLI is looked up in and stdio servers run
	// in (the user's when empty).
	Shell string
	// Log may be nil. Nothing of a definition is ever logged.
	Log *slog.Logger
	// Events, when set, are the session manager's events:
	// Service.FollowRemovals forgets a removed project's own servers.
	Events Events
	// Writer, when not nil, is the writer of the agents' files the engine
	// already made, shared with the others that write them (the folder
	// trust's grants), so one writer keeps their copies; its Files are the
	// same home's. Nil: one is made, its copies in BackupDir(Dir).
	Writer *Writer
}

// Register makes the Service of deps and registers the handlers of the
// mcp_config.* methods in reg, as every domain area does: the engine's one
// Service, which KoeWire, Koe's tools and the sessions (ForSession) use. The registry checks the role. Only user definitions are writable by a
// device. A device gets the env and headers values masked and no extra keys (Masked). Errors are rpc ones with English messages.
func Register(reg *rpc.Registry, deps Deps) (*Service, error) {
	if deps.Projects == nil {
		return nil, errors.New("mcpconfig: no Projects")
	}
	if deps.Dir == "" {
		return nil, errors.New("mcpconfig: no folder")
	}
	home := deps.Home
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		home = h
	}
	files := Files{Home: home}
	writer := deps.Writer
	if writer == nil {
		writer = &Writer{Files: files, BackupDir: BackupDir(deps.Dir), Log: deps.Log}
	}
	s := &Service{
		Files:    files,
		Store:    Store{Dir: StoreDir(deps.Dir)},
		Projects: deps.Projects,
		Writer:   writer,
		CLI:      &CLI{Executable: deps.Claude, Home: home, Shell: deps.Shell},
		Lister:   &Lister{Shell: deps.Shell, Log: deps.Log},
		Events:   deps.Events,
		Log:      deps.Log,
	}
	s.register(reg, deps.PendingSessions)
	return s, nil
}

func (s *Service) register(reg *rpc.Registry, pending func() []string) {
	rpc.Handle(reg, koewire.RPCMcpConfigParse, func(_ rpc.Call, p *koewire.McpConfigParseParams) (*koewire.McpConfigParseResult, error) {
		servers, err := parsePaste(p.Text)
		if err != nil {
			return nil, err
		}
		return &koewire.McpConfigParseResult{Servers: servers}, nil
	})
	rpc.Handle(reg, koewire.RPCMcpConfigGet, func(c rpc.Call, p *koewire.McpConfigGetParams) (*koewire.McpConfigGetResult, error) {
		res, err := s.State(p.ProjectID)
		if err != nil {
			return nil, err
		}
		res.Servers = forCaller(c, res.Servers)
		return &res, nil
	})
	rpc.Handle(reg, koewire.RPCMcpConfigUserServers, func(c rpc.Call, _ *koewire.McpConfigUserServersParams) (*koewire.McpConfigUserServersResult, error) {
		result := &koewire.McpConfigUserServersResult{Servers: forCaller(c, s.UserServers())}
		if pending != nil {
			result.PendingSessionIDs = pending()
		}
		return result, nil
	})
	rpc.Handle(reg, koewire.RPCMcpConfigListTools, func(c rpc.Call, p *koewire.McpConfigListToolsParams) (*koewire.McpConfigListToolsResult, error) {
		res, err := s.ListTools(c.Ctx, *p)
		if err != nil {
			return nil, err
		}
		return &res, nil
	})
	rpc.Handle(reg, koewire.RPCMcpConfigSetUserEnabled, func(_ rpc.Call, p *koewire.McpConfigSetUserEnabledParams) (*koewire.McpConfigSetUserEnabledResult, error) {
		return nil, s.SetUserEnabled(p.Name, p.Enabled)
	})
	rpc.Handle(reg, koewire.RPCMcpConfigSetEnabled, func(_ rpc.Call, p *koewire.McpConfigSetEnabledParams) (*koewire.McpConfigSetEnabledResult, error) {
		return nil, s.SetEnabled(p.ProjectID, p.Name, p.Enabled)
	})
	rpc.Handle(reg, koewire.RPCMcpConfigCustomize, func(c rpc.Call, p *koewire.McpConfigCustomizeParams) (*koewire.McpConfigCustomizeResult, error) {
		return nil, s.Customize(c.Ctx, p.ProjectID, p.Name)
	})
	rpc.Handle(reg, koewire.RPCMcpConfigRevert, func(c rpc.Call, p *koewire.McpConfigRevertParams) (*koewire.McpConfigRevertResult, error) {
		return nil, s.Revert(c.Ctx, p.ProjectID, p.Name)
	})
	rpc.Handle(reg, koewire.RPCMcpConfigSave, func(c rpc.Call, p *koewire.McpConfigSaveParams) (*koewire.McpConfigSaveResult, error) {
		if c.Principal != nil && c.Principal.Role == rpc.RoleDevice && p.Scope != koewire.McpServerOriginUser {
			return nil, rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "devices may only edit user servers")
		}
		return nil, writeError(c, s.Save(c.Ctx, *p))
	})
	rpc.Handle(reg, koewire.RPCMcpConfigSaveToProject, func(c rpc.Call, p *koewire.McpConfigSaveToProjectParams) (*koewire.McpConfigSaveToProjectResult, error) {
		return nil, s.SaveToProject(c.Ctx, p.ProjectID, p.Name)
	})
	rpc.Handle(reg, koewire.RPCMcpConfigRemove, func(c rpc.Call, p *koewire.McpConfigRemoveParams) (*koewire.McpConfigRemoveResult, error) {
		if c.Principal != nil && c.Principal.Role == rpc.RoleDevice && p.Scope != koewire.McpServerOriginUser {
			return nil, rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "devices may only edit user servers")
		}
		return nil, writeError(c, s.Remove(c.Ctx, *p))
	})
	rpc.Handle(reg, koewire.RPCMcpConfigSetToolDenied, func(_ rpc.Call, p *koewire.McpConfigSetToolDeniedParams) (*koewire.McpConfigSetToolDeniedResult, error) {
		return nil, s.SetToolDenied(p.ProjectID, p.Server, p.Tool, p.Denied)
	})
}

// forCaller is servers as the caller of c may see them: masked for a device,
// as they are for the Mac and the CLI.
func forCaller(c rpc.Call, servers []koewire.McpServer) []koewire.McpServer {
	if c.Principal != nil && c.Principal.Role == rpc.RoleDevice {
		return Masked(servers)
	}
	return servers
}

// Masked is servers with every value of env and headers replaced by
// MaskedValue and without the extra keys (oauth and the like may hold
// secrets too): what a device gets. The keys stay, so the device
// sees which variables and headers a server sets. servers is not changed.
func Masked(servers []koewire.McpServer) []koewire.McpServer {
	if servers == nil {
		return nil
	}
	out := make([]koewire.McpServer, len(servers))
	for i, srv := range servers {
		def := srv.Definition
		def.Env = maskValues(def.Env)
		def.Headers = maskValues(def.Headers)
		def.Extra = nil
		srv.Definition = def
		out[i] = srv
	}
	return out
}

func maskValues(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k := range m {
		out[k] = MaskedValue
	}
	return out
}

// Claude may echo the full definition on stderr. A device only gets the
// structured reason and never that output.
func writeError(c rpc.Call, err error) error {
	var e *rpc.Error
	if c.Principal != nil && c.Principal.Role == rpc.RoleDevice && errors.As(err, &e) && e.Code == koewire.RPCErrorCodeUnavailable {
		return &rpc.Error{Code: e.Code, Message: "MCP change failed", Detail: e.Detail}
	}
	return err
}
