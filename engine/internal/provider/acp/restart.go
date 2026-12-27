// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
)

// serverHandler is the handler of one agent server's connection: the
// session's until that server is retired (restart). From then on what it
// sends is dropped and its requests are refused: the process is being
// stopped, and nothing of it may reach the session.
type serverHandler struct {
	s       *session
	retired <-chan struct{}
	// server numbers the server among the session's (use): its JSON-RPC
	// ids start again at each restart, so a permission request's id
	// carries it (permissionID).
	server uint64
}

var _ jsonrpc.Handler = serverHandler{}

// live tells whether the server was not retired. The caller holds
// s.serving for reading, so retire waits for the message being handled.
func (h serverHandler) live() bool {
	select {
	case <-h.retired:
		return false
	default:
		return true
	}
}

// Notification implements jsonrpc.Handler: the session's, while the
// server is live.
func (h serverHandler) Notification(ctx context.Context, method string, params json.RawMessage) {
	h.s.serving.RLock()
	defer h.s.serving.RUnlock()
	if !h.live() {
		h.s.log.Debug("acp: a notification of a retired agent dropped", "method", method)
		return
	}
	h.s.Notification(ctx, method, params)
}

// Request implements jsonrpc.Handler: the session's, while the server is
// live.
func (h serverHandler) Request(ctx context.Context, req *jsonrpc.Request) {
	h.s.serving.RLock()
	defer h.s.serving.RUnlock()
	if !h.live() {
		h.s.log.Debug("acp: a request of a retired agent refused", "method", req.Method)
		_ = req.Fail(jsonrpc.CodeInternalError, "the agent was restarted")
		return
	}
	h.s.request(req, h.server)
}

// use connects srv and makes it the session's server: what it sends
// reaches the session until it is retired.
func (s *session) use(srv *agentkit.Server) {
	retired := make(chan struct{})
	s.mu.Lock()
	s.servers++
	n := s.servers
	s.mu.Unlock()
	srv.Connect(jsonrpc.Options{Handler: serverHandler{s: s, retired: retired, server: n}, Logger: s.log, Name: "acp", Version: "2.0", Timeout: s.p.opts.CallTimeout})
	s.mu.Lock()
	s.srv, s.retired = srv, retired
	s.mu.Unlock()
}

// retire retires srv, the session's server, unless it ended by itself or
// its connection ended: once it returns true nothing srv sends reaches the
// session and its watcher reports nothing. False when srv or its
// connection ended, or srv is not the session's server any more: its
// watcher reports the end. The end and the
// retirement are decided under one lock, so only one of them acts.
func (s *session) retire(srv *agentkit.Server) bool {
	s.serving.Lock()
	defer s.serving.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv != srv {
		return false
	}
	select {
	case <-srv.Proc.Exited():
		return false
	case <-srv.Conn.Done():
		// Its connection ended: the watch reports it, lost or exited.
		return false
	default:
	}
	close(s.retired)
	return true
}

// cancelBoundPassed ends a cancelled turn whose agent (srv) did not answer
// session/prompt within the cancel bound, and restarts the agent. In this
// order: srv is retired; the agent is marked restarting (SendPrompt is
// busy, Cancel finds no turn); the permission requests still open are
// closed, and the turn ends as cancelled through the one end of a turn
// (mapper.endTurn: the replies still open handed, the tool calls left
// open failed, EvProcessingFinished with Reason cancelled); then restart. An
// agent that ended by itself meanwhile is reported by its watcher, and
// nothing is restarted.
func (s *session) cancelBoundPassed(srv *agentkit.Server, id string) {
	if !s.retire(srv) {
		s.log.Info("acp: the agent ended while its cancelled turn was waited for")
		return
	}
	s.log.Warn("acp: the agent did not end the cancelled turn: it is restarted", "bound", s.p.cancelBound())
	s.mapper.setRestarting(true)
	s.closePermissions()
	for _, ev := range s.mapper.endTurn(nil, provider.Event{Kind: provider.EvProcessingFinished, AgentSessionID: id, Reason: string(protocol.StopReasonCancelled)}) {
		s.Emit(ev)
	}
	s.restart()
}

// restart stops the agent's retired process (its slot is closed, which
// returns once its process group is gone) and starts the agent again in
// the session's slot: initialize, then the conversation the session
// follows reopened as open reopens it (openConversation), so after a
// /clear it is the new one. Then the mark is cleared and a status line
// says the agent was restarted: whoever sees that line can send prompts.
//
// One start error, of the process or of the conversation's reopening,
// fails the session (restartFailed); it is not retried. A session closed
// meanwhile starts nothing, or stops what started.
func (s *session) restart() {
	s.convMu.Lock()
	defer s.convMu.Unlock()
	old := s.agentServer()
	_ = s.Cfg.Spawner.Close(agentkit.ServerSlot)
	old.Release()
	if s.Ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.Ctx, s.p.Opts.StartTimeout)
	defer cancel()
	srv, err := s.p.start(ctx, s.Cfg, s.agent, agentkit.ServerSlot)
	if err == nil {
		if s.Ctx.Err() != nil {
			// Closed while it started, maybe after Close closed the slot.
			_ = s.Cfg.Spawner.Close(agentkit.ServerSlot)
			return
		}
		s.use(srv)
		err = s.initializeAgent(ctx)
		if err == nil {
			// As open: the start's bound ends with initialize.
			err = s.openConversation(s.Ctx, s.AgentSessionID(), true)
		}
	}
	if err != nil {
		if s.Ctx.Err() != nil {
			// Closed: Close stopped what started, and reports nothing.
			return
		}
		s.restartFailed(ctx, err, srv)
		return
	}
	go s.watchServer()
	s.mapper.setRestarting(false)
	s.StatusLine(RestartedText(s.agent.Name))
}

// restartFailed ends the session whose agent could not be started again
// (err, within ctx, the start's bound; srv the process that started, nil
// for none): the process stops, then one error item with the start error,
// as for an agent that ended (ServerExited), then Done.
func (s *session) restartFailed(ctx context.Context, err error, srv *agentkit.Server) {
	msg := s.p.startFailedText(s.agent, err, ctx, s.Ctx)
	var se *provider.StartError
	if errors.As(err, &se) {
		msg = se.Message
	}
	var stderr string
	if srv != nil {
		_ = s.Cfg.Spawner.Close(agentkit.ServerSlot)
		stderr = srv.StderrTail()
	}
	s.log.Warn("acp: the agent did not restart", "err", err, "stderr", stderr)
	s.Emit(provider.Event{Kind: provider.EvFailed, Error: msg, AgentSessionID: s.AgentSessionID()})
	s.Ended()
}
