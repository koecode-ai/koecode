// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/codex/protocol"
)

// session is one engine session: its app-server and the thread it drives.
type session struct {
	// ServerSession gives Events, Done and AgentSessionID (the thread's
	// id).
	*agentkit.ServerSession

	srv *server
	log *slog.Logger

	// mu guards model, the thread's model, and policy, the thread's.
	mu     sync.Mutex
	model  string
	policy threadPolicy

	// mapper translates the server's notifications.
	mapper *mapper
	// stall bounds a turn whose model cannot be reached.
	stall stall
}

var (
	_ provider.Session = (*session)(nil)
	_ jsonrpc.Handler  = (*session)(nil)
)

// errNotSignedIn: the app-server has no account and needs one
// (account/read), so no turn could run.
var errNotSignedIn = errors.New("codex: not signed in")

// checkSignedIn asks the app-server for its account before a thread
// starts: none, when it needs OpenAI's sign-in, is errNotSignedIn. The
// app-server never signs in by itself; the user does with `codex login`.
func (s *session) checkSignedIn(ctx context.Context) error {
	refresh := false
	var res protocol.GetAccountResponse
	if err := s.srv.Conn.Call(ctx, protocol.MethodAccountRead, protocol.GetAccountParams{RefreshToken: &refresh}, &res); err != nil {
		return err
	}
	if res.Account.Type == "" && res.RequiresOpenaiAuth {
		return errNotSignedIn
	}
	return nil
}

func newSession(cfg provider.SessionConfig, host provider.Host, srv *server, prompts *agentkit.PromptIDs, modelRetries int, log *slog.Logger) *session {
	s := &session{
		ServerSession: agentkit.NewServerSession(cfg, host, prompts),
		srv:           srv,
		log:           log.With("session", cfg.SessionID),
	}
	s.mapper = newMapper(cfg.Cwd, prompts)
	s.mapper.log = s.log
	s.stall.limit = modelRetries
	return s
}

// open initializes the server (without the experimental API) and starts
// a thread, or resumes the saved one, and reports it (EvStarted). A saved
// thread the server does not have (threadNotFound) gives a new one, with a
// status line that says so (agentkit.OpenConversation); any other error of
// thread/resume fails the open. A session opened only to read its history
// (HistoryOnly) starts and resumes nothing.
func (s *session) open(ctx context.Context) error {
	c := s.srv.Conn
	off := false
	title := agentkit.ClientTitle
	var init protocol.InitializeResponse
	err := c.Call(ctx, protocol.MethodInitialize, protocol.InitializeParams{
		ClientInfo:   protocol.ClientInfo{Name: agentkit.ClientName, Title: &title, Version: agentkit.ClientVersion()},
		Capabilities: &protocol.InitializeCapabilities{ExperimentalAPI: &off},
	}, &init)
	if err != nil {
		return err
	}
	if err := c.Notify(protocol.MethodInitialized, nil); err != nil {
		return err
	}
	if s.Cfg.HistoryOnly {
		return nil
	}
	if err := s.checkSignedIn(ctx); err != nil {
		return err
	}
	s.setSkillRoots(ctx)
	s.readRateLimits(ctx)
	settings := settingsOf(s.Cfg, s.mcpServers())
	opened, err := agentkit.OpenConversation(ctx, agentkit.Conversation[openedThread]{
		Agent:    "Codex",
		ID:       s.Cfg.AgentSessionID,
		NotFound: threadNotFound,
		Reopen: func(ctx context.Context, id string) (openedThread, error) {
			params := settings.resume(id)
			exclude := true
			params.ExcludeTurns = &exclude
			var res protocol.ThreadResumeResponse
			if err := c.Call(ctx, protocol.MethodThreadResume, params, &res); err != nil {
				return openedThread{}, err
			}
			s.checkPolicy(settings, protocol.MethodThreadResume, res.ApprovalPolicy, res.ApprovalsReviewer, res.Sandbox)
			return openedThread{res.Thread, res.Model}, nil
		},
		New: func(ctx context.Context) (openedThread, error) {
			var res protocol.ThreadStartResponse
			if err := c.Call(ctx, protocol.MethodThreadStart, settings.start(protocol.ThreadStartSourceStartup), &res); err != nil {
				return openedThread{}, err
			}
			s.checkPolicy(settings, protocol.MethodThreadStart, res.ApprovalPolicy, res.ApprovalsReviewer, res.Sandbox)
			s.nameThread(ctx, res.Thread.ID)
			return openedThread{res.Thread, res.Model}, nil
		},
	})
	if err != nil {
		return err
	}
	thread := opened.Conv.thread
	if thread.ID == "" {
		return errors.New("codex: the server gave no thread id")
	}
	s.follow(thread.ID, opened.Conv.model)
	s.Emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: thread.ID, Source: opened.Source, Model: s.startedModel()})
	opened.Announce(s.ServerSession)
	return nil
}

// openedThread is what thread/start or thread/resume answered.
type openedThread struct {
	thread protocol.Thread
	model  string
}

// noRolloutFound is the start of the message of Codex's answer to
// thread/resume for a thread it does not have: JSON-RPC -32600 «no rollout
// found for thread id <id>» (the real app-server 0.167.2 in
// testutil/fakecodex/recordings/steer_interrupt_reopen.jsonl, pinned by
// TestThreadNotFoundRecorded; the TUI of 0.171.0 shows the same).
const noRolloutFound = "no rollout found for thread id"

// threadNotFound tells whether err is Codex's not-found answer to
// thread/resume. Codex answers -32600 for other refusals too (a config
// that fails to load, a thread that already has an active writer), so the
// code alone does not tell: the code and the message's start both must
// match, and every other error is the open's.
func threadNotFound(err error) bool {
	var rpcErr *jsonrpc.Error
	return errors.As(err, &rpcErr) && rpcErr.Code == codeInvalidRequest && strings.HasPrefix(rpcErr.Message, noRolloutFound)
}

// codeInvalidRequest is JSON-RPC's «invalid request», the code of Codex's
// refusals of a request it cannot serve.
const codeInvalidRequest = -32600

// checkPolicy compares the policy in effect on a thread (the response of
// method) with what settings asked, and leaves a warning with both when
// they differ: Codex may not apply a mode (a managed configuration, an
// older server without the reviewer). The policy in effect is the one the
// engine's turns send again (turnPolicy).
func (s *session) checkPolicy(settings threadSettings, method string, approval protocol.AskForApproval, reviewer protocol.ApprovalsReviewer, sandbox protocol.SandboxPolicy) {
	if diff := settings.mismatch(approval, reviewer, sandbox); len(diff) > 0 {
		s.log.Warn("codex: the thread's policy is not the one asked", append([]any{"method", method, "mode", string(s.PermissionMode())}, diff...)...)
	}
	s.mu.Lock()
	s.policy = threadPolicy{approval: approval, reviewer: reviewer, sandbox: sandbox}
	s.mu.Unlock()
}

// nameThread gives the session's name to a new thread (thread/name/set);
// a failure is only logged.
func (s *session) nameThread(ctx context.Context, threadID string) {
	if s.Cfg.Name == "" {
		return
	}
	err := s.srv.Conn.Call(ctx, protocol.MethodThreadNameSet, protocol.ThreadSetNameParams{ThreadID: threadID, Name: s.Cfg.Name}, nil)
	if err != nil {
		s.log.Debug("codex: thread/name/set failed", "err", err)
	}
}

// follow makes threadID the session's thread.
func (s *session) follow(threadID, model string) {
	s.SetAgentSessionID(threadID)
	if model == "" {
		model = s.Cfg.Model
	}
	s.mu.Lock()
	s.model = model
	s.mu.Unlock()
	s.mapper.reset(threadID, model)
}

// startedModel is the model EvStarted reports: the thread's, else the
// session's.
func (s *session) startedModel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.model != "" {
		return s.model
	}
	return s.Cfg.Model
}

// Notification implements jsonrpc.Handler: the server's notifications,
// in order, translated. A retry too many of a turn whose model cannot be
// reached stops it, after the notice of that retry: its turn/interrupt is
// a handler-side call (ctx), answered while the handler waits.
func (s *session) Notification(ctx context.Context, method string, params json.RawMessage) {
	thread, turn := s.mapper.activeTurn()
	stop, cause := s.stall.observe(thread, turn, method, params)
	s.deliver(s.mapper.handle(method, params))
	if stop.Code != "" {
		s.stopStalled(ctx, turn, stop, cause)
	}
	if turn := s.mapper.takeStop(); turn != "" {
		// A Cancel asked to stop this turn before it was known. A
		// handler-side call (jsonrpc.Handler): its answer is not queued
		// behind this notification.
		if err := s.interrupt(ctx, s.AgentSessionID(), turn); err != nil {
			s.log.Debug("codex: turn/interrupt of a cancelled turn failed", "err", err)
		}
	}
}

// Request implements jsonrpc.Handler: the server's own requests, always
// answered.
func (s *session) Request(_ context.Context, req *jsonrpc.Request) {
	s.serverRequest(req)
}

// deliver hands mapped events to the engine; a prompt the engine did not
// send gets the engine's provenance.
func (s *session) deliver(evs []mapped) {
	for _, ev := range evs {
		if ev.Kind == provider.EvPromptSubmitted && !ev.ours {
			// The mapper resolved the prompts of the engine it saw sent.
			s.ResolvePromptID(&ev.Event, "")
		}
		s.Emit(ev.Event)
	}
}

// watchServer ends the session when its server is gone
// (agentkit.ServerSession.WatchServer): its process ended by itself, or
// the connection to it on the loopback was lost while it runs (the server
// is then killed, and its exit status tells which). The turn ends
// through the one end of a turn (mapper.serverEnded).
func (s *session) watchServer() {
	s.WatchServer(agentkit.ServerWatch{
		Agent:  "Codex",
		Proc:   s.srv.Proc,
		Lost:   s.srv.Conn.Served(),
		End:    s.mapper.serverEnded,
		Stderr: s.srv.stderrTail,
		Log:    s.log,
	})
}

// Launch implements provider.Session: the TUI on demand (attach.go).
func (s *session) Launch() provider.Launch { return s.launch() }

// Attach implements provider.Session: the TUI is not driven.
func (s *session) Attach(provider.PTY) {}

// mcpServers are the MCP servers the thread gets: none Codex cannot take,
// shown in the chat once.
func (s *session) mcpServers() []provider.SessionMCPServer {
	return s.MCPServers(Name, takesTransport, s.log)
}

func (s *session) ImageInput() bool { return true }
