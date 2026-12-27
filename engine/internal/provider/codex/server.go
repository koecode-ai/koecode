// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"fmt"
	"log/slog"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// ServerSlot is the session's process slot the app-server runs in. The
// engine owns "agent" and "shell".
const ServerSlot = agentkit.ServerSlot

// server is a running `codex app-server` of one session.
type server struct {
	*agentkit.Server
	exe string
	// ep is where the server listens (endpoint.go).
	ep *endpoint
}

// StartError is a server that did not start or a thread that did not
// open: Output is the end of what the server wrote on stderr.
type StartError = provider.StartError

// startServer runs `codex app-server` in the session's server slot
// (agentkit.StartServer: the login shell's environment, the session's
// slot), listening on the loopback with the session's token.
func (p *Provider) startServer(ctx context.Context, cfg provider.SessionConfig, exe string) (*server, error) {
	spec := term.Spec{Path: exe, Args: []string{"app-server"}, Label: "codex app-server"}
	opts := p.Opts
	ep, err := newEndpoint()
	if err != nil {
		return nil, &StartError{Message: texts.AgentStartFailed("Codex", err.Error()), Err: err}
	}
	spec.Args = append(spec.Args, ep.args()...)
	opts.OwnTransport = true
	opts.Listening, opts.ListenOn = listening, agentkit.Stderr
	srv, err := agentkit.StartServer(ctx, cfg, opts, spec, "Codex", p.log)
	if err != nil {
		return nil, err
	}
	return &server{Server: srv, exe: exe, ep: ep}, nil
}

// connect starts the JSON-RPC connection, h getting what the server sends
// on its own: over the loopback once the server printed its listening
// line (agentkit.Server.Listening; ctx bounds the wait and the handshake,
// the connection then lives until life ends).
func (s *server) connect(ctx, life context.Context, h jsonrpc.Handler, log *slog.Logger) error {
	opts := jsonrpc.Options{Handler: h, Logger: log, Name: "codex"}
	url, err := s.Listening(ctx)
	if err != nil {
		return fmt.Errorf("the Codex server did not say where it listens: %w", err)
	}
	s.ep.url = url
	c, err := s.ep.dial(ctx)
	if err != nil {
		return err
	}
	ws := jsonrpc.NewWSStream(life, c)
	s.Transport = ws
	s.ConnectStream(ws, ws, opts)
	return nil
}

// stderrTail is the end of what the server wrote on stderr
// (agentkit.Server.StderrTail).
func (s *server) stderrTail() string { return s.StderrTail() }
