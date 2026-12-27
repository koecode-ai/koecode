// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"errors"
	"os"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Authentication methods in a successful greeting are not an error.
// Never create a session or serve file and terminal requests during discovery.
func (c *Catalog) checkACP(parent context.Context, a Agent) error {
	p := New(Options{Shell: c.opts.Shell})
	ctx, cancel := context.WithTimeout(parent, p.Opts.StartTimeout)
	defer cancel()
	h := host.New(host.Config{Grace: 300 * time.Millisecond})
	owner := host.Owner{Kind: host.OwnerRun, ID: a.ID}
	if err := h.Open(owner); err != nil {
		return &provider.AgentError{Err: err, Text: texts.AgentStartFailed(a.Name, err.Error())}
	}
	cfg := provider.SessionConfig{Spawner: h.For(owner)}
	srv, err := p.start(ctx, cfg, a, agentkit.ServerSlot)
	if err == nil {
		conn := srv.Connect(jsonrpc.Options{Name: "acp check", Version: "2.0"})
		_, err = initialize(ctx, conn, a, p)
	}
	closeErr := h.CloseOwner(context.Background(), owner)
	if errors.Is(parent.Err(), context.Canceled) {
		return parent.Err()
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil {
		err = closeErr
	}
	if err == nil {
		return nil
	}
	msg := texts.AgentNotAcp(a.Name)
	var rpcErr *jsonrpc.Error
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		msg = texts.AgentCheckTimeout(a.Name)
	case errors.Is(err, provider.ErrAgentNotInstalled):
		msg = texts.AgentNotFound(a.Name, a.Command)
	case errors.As(err, &rpcErr) && rpcErr.Code == codeAuthRequired:
		msg = texts.AgentCheckLogin(a.Name)
	}
	return &provider.AgentError{Err: err, Text: msg}
}

type terminalAnnouncement struct {
	modes  []koewire.PermissionMode
	models []provider.AgentModel
}

// Use a separate process slot and an empty workspace. No project hooks,
// MCP servers, file handlers or prompts belong to the catalogue check.
func (p *Provider) terminalModes(a Agent, exe string, spawner provider.Spawner) (terminalAnnouncement, error) {
	ctx, cancel := context.WithTimeout(context.Background(), p.Opts.StartTimeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "koecode-modes-")
	if err != nil {
		return terminalAnnouncement{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	const slot = "acp-modes"
	cfg := provider.SessionConfig{Cwd: dir, Spawner: spawner}
	a.Command = exe
	srv, err := p.start(ctx, cfg, a, slot)
	if err != nil {
		return terminalAnnouncement{}, err
	}
	defer spawner.Close(slot)
	conn := srv.Connect(jsonrpc.Options{Name: "acp modes", Version: "2.0"})
	caps, err := initialize(ctx, conn, a, p)
	if err != nil {
		return terminalAnnouncement{}, err
	}
	var res struct {
		protocol.NewSessionResponse
		modelAnnouncement
	}
	if err = conn.Call(ctx, protocol.MethodSessionNew, protocol.NewSessionRequest{Cwd: dir, McpServers: []protocol.McpServer{}}, &res); err != nil {
		return terminalAnnouncement{}, err
	}
	if res.SessionID == "" {
		return terminalAnnouncement{}, errors.New("acp: missing mode check session id")
	}
	if caps.closeSession {
		_ = conn.Call(ctx, protocol.MethodSessionClose, protocol.CloseSessionRequest{SessionID: res.SessionID}, nil)
	}
	modes, _ := a.announcedModes(res.Modes, res.ConfigOptions)
	return terminalAnnouncement{modes, announcedModels(res.ConfigOptions, res.Models)}, nil
}
