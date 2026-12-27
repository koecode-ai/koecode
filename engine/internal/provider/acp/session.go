// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// codeAuthRequired is the ACP error an agent answers when the user must
// sign in first.
const codeAuthRequired = -32000

// session is one engine session: its agent process and the ACP session it
// drives.
type session struct {
	// ServerSession gives Events, Done and AgentSessionID (the ACP
	// sessionId).
	*agentkit.ServerSession

	p     *Provider
	agent Agent
	log   *slog.Logger

	// serving is held for reading while a message of the agent is handled
	// (serverHandler), and for writing while its server is retired: once
	// retire returns, nothing the retired server sent reaches the session.
	// It is taken before mu.
	serving sync.RWMutex
	// mu guards srv, servers, retired, caps, system, reader and opened.
	mu sync.Mutex
	// srv is the agent's server (nil for a session opened only to read a
	// history it has none of): read through agentServer, since a restart
	// replaces it (use).
	srv *agentkit.Server
	// servers counts the agent servers the session used (use): the
	// current one's number.
	servers uint64
	// retired is closed when srv is retired (a restart stops it to start
	// another): its watcher then reports nothing (agentkit.WatchServer),
	// and its messages are dropped (serverHandler).
	retired chan struct{}
	// convMu makes the changes of the conversation the session follows go
	// one at a time: /clear and a restart, which reopens the conversation
	// the session follows once a /clear under way opened it.
	convMu sync.Mutex
	caps   agentCaps
	// opened is the conversation's answer to session/new (or load, or
	// resume): its id and the agent's modes (SetPermissionMode).
	opened sessionOpened
	// commands are the commands ("/name") of the agent's last
	// available_commands_update; nil until it sends one.
	commands []string
	// system is the engine's system prompt still to send with the first
	// prompt of the conversation ("" once sent, or when it went in
	// session/new's systemPrompt).
	system string

	mapper *mapper
	// terms are the commands the agent runs (terminal/*).
	terms terminals
	// reader reads the replay of a session opened only to read its
	// history, while History waits for session/load (mu).
	reader *historyReader
}

// agentCaps is what the agent announced in initialize.
type agentCaps struct {
	images                                   bool
	load, resume, closeSession, systemPrompt bool
	// mcpHTTP and mcpSSE: the agent takes MCP servers over HTTP and SSE
	// (mcpCapabilities); every agent takes stdio.
	mcpHTTP, mcpSSE bool
}

var (
	_ provider.Session            = (*session)(nil)
	_ provider.OpenedCapabilities = (*session)(nil)
)

// newSession is the session of agent a; srv, when not nil, is its server
// (use).
func newSession(p *Provider, cfg provider.SessionConfig, host provider.Host, a Agent, srv *agentkit.Server) *session {
	s := &session{
		ServerSession: agentkit.NewServerSession(cfg, host, &p.Prompts),
		p:             p,
		agent:         a,
		log:           p.log.With("session", cfg.SessionID, "agent", a.ID),
	}
	s.mapper = newMapper(cfg.Cwd)
	s.mapper.terms = &s.terms
	if srv != nil {
		s.use(srv)
	}
	return s
}

// agentServer is the session's agent server, nil for none.
func (s *session) agentServer() *agentkit.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.srv
}

// initialize asks for protocol version 1, offering files and terminals,
// and reads what the agent announces. Another version is a start error
// that names both, kept as the agent's last error.
func initialize(ctx context.Context, c *jsonrpc.Conn, a Agent, p *Provider) (agentCaps, error) {
	on := true
	title := agentkit.ClientTitle
	var res protocol.InitializeResponse
	err := c.Call(ctx, protocol.MethodInitialize, protocol.InitializeRequest{
		ProtocolVersion: protocol.ProtocolV1,
		ClientInfo:      &protocol.Implementation{Name: agentkit.ClientName, Title: &title, Version: agentkit.ClientVersion()},
		ClientCapabilities: &protocol.ClientCapabilities{
			Fs:       &protocol.FileSystemCapabilities{ReadTextFile: &on, WriteTextFile: &on},
			Terminal: &on,
		},
	}, &res)
	if err != nil {
		return agentCaps{}, err
	}
	if res.ProtocolVersion != protocol.ProtocolV1 {
		msg := ProtocolVersionText(a.Name, res.ProtocolVersion)
		p.report(a.ID, provider.AgentLoginUnknown, msg)
		return agentCaps{}, &provider.StartError{Message: msg, Err: errors.New("acp: another protocol version")}
	}
	var caps agentCaps
	if ac := res.AgentCapabilities; ac != nil {
		if pc := ac.PromptCapabilities; pc != nil {
			caps.images = pc.Image != nil && *pc.Image
		}
		caps.load = ac.LoadSession != nil && *ac.LoadSession
		if mc := ac.McpCapabilities; mc != nil {
			caps.mcpHTTP = mc.HTTP != nil && *mc.HTTP
			caps.mcpSSE = mc.Sse != nil && *mc.Sse
		}
		if sc := ac.SessionCapabilities; sc != nil {
			caps.resume = sc.Resume != nil
			caps.closeSession = sc.Close != nil
			caps.systemPrompt = sc.SystemPrompt != nil
		}
	}
	return caps, nil
}

// open initializes the agent within start, the start's bound, and then
// opens the session's conversation within ctx, and reports it (EvStarted).
// The bound ends with initialize: reopening a conversation may replay it
// whole (session/load), which takes as long as the conversation is, and
// fails only when the agent sends nothing for the connection's limit
// (CallTimeout). A session opened only to read its history (HistoryOnly)
// opens nothing.
func (s *session) open(start, ctx context.Context) error {
	if err := s.initializeAgent(start); err != nil {
		return err
	}
	if s.Cfg.HistoryOnly {
		return nil
	}
	return s.openConversation(ctx, s.Cfg.AgentSessionID, false)
}

// initializeAgent is initialize on the session's server: what the agent
// announces is the session's.
func (s *session) initializeAgent(ctx context.Context) error {
	caps, err := initialize(ctx, s.agentServer().Conn, s.agent, s.p)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.caps = caps
	s.mu.Unlock()
	return nil
}

// openConversation opens conversation id ("" for none) on the session's
// server once it answered initialize: reopened (session/resume, else
// session/load) when the agent can, else a new one; then the session's
// mode, effort and model. The conversation is reported (EvStarted, and
// the model's status line), but for the same one reopened after a
// restart (restarted): it did not change. A saved conversation the agent
// cannot reopen gets a status line saying a new one started: an agent
// without session/resume and session/load (acp_no_resume), or one that
// answers it does not have it (conversationUnknown, through
// agentkit.OpenConversation); any other refusal fails the open.
func (s *session) openConversation(ctx context.Context, id string, restarted bool) error {
	s.mu.Lock()
	caps := s.caps
	s.mu.Unlock()
	conv := agentkit.Conversation[sessionOpened]{
		Agent:    s.agent.Name,
		NotFound: conversationUnknown,
		Reopen: func(ctx context.Context, id string) (sessionOpened, error) {
			return s.reopen(ctx, id, caps)
		},
		New: s.newConversation,
	}
	reopenable := id != "" && (caps.resume || caps.load)
	if reopenable {
		conv.ID = id
	}
	opened, err := agentkit.OpenConversation(ctx, conv)
	if err != nil {
		return s.openError(err)
	}
	s.p.report(s.agent.ID, provider.AgentLoginOK, koewire.Text{})
	same := restarted && opened.Source == provider.SourceResume
	if !same {
		s.follow(opened.Conv.id)
	}
	if err := s.applyMode(ctx, opened.Conv, opened.Source == provider.SourceResume); err != nil {
		return err
	}
	s.applyEffort(ctx, opened.Conv)
	model, line := s.applyModel(ctx, opened.Conv)
	if !same {
		s.Emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: opened.Conv.id, Source: opened.Source, Model: model})
		if line != nil {
			s.StatusLine(*line)
		}
	}
	opened.Announce(s.ServerSession)
	if id != "" && !reopenable {
		// The saved conversation cannot be reopened: a new one started.
		s.StatusLine(NoResumeText(s.agent.Name))
	}
	return nil
}

// sessionOpened is what session/new, session/load or session/resume
// answered.
type sessionOpened struct {
	bypassRejected bool
	id             string
	options        []protocol.SessionConfigOption
	modes          *protocol.SessionModeState
}

// openError is the start error of a session/new (or load, or resume) the
// agent refused: one that wants the user to sign in names the agent's CLI
// and marks the agent's login as required.
func (s *session) openError(err error) error {
	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) && rpcErr.Code == codeAuthRequired {
		msg := provider.LoginRequiredText(s.agent.ID, s.agent.Name)
		s.p.report(s.agent.ID, provider.AgentLoginRequired, msg)
		return &provider.StartError{Message: msg, Err: errors.Join(provider.ErrAgentNotSignedIn, err)}
	}
	return err
}

// mcpServers are the MCP servers of the session: the session's it takes
// (stdio always, http and sse when the agent announces them) and KoeCode's,
// when the engine gives one.
func (s *session) mcpServers() []protocol.McpServer {
	out := []protocol.McpServer{}
	s.mu.Lock()
	caps := s.caps
	s.mu.Unlock()
	takes := func(t string) bool {
		return provider.TakesMCPTransport(provider.MCPAgentACP, t) &&
			(t == provider.MCPStdio || t == provider.MCPHTTP && caps.mcpHTTP || t == provider.MCPSSE && caps.mcpSSE)
	}
	for _, u := range s.MCPServers(s.agent.Name, takes, s.log) {
		if u.Transport == provider.MCPStdio {
			out = append(out, stdioServer(u.Name, u.Command, u.Args, u.Env))
			continue
		}
		headers := []httpHeader{}
		for _, k := range sortedKeys(u.Headers) {
			headers = append(headers, httpHeader{Name: k, Value: u.Headers[k]})
		}
		out = append(out, protocol.NewMcpServer(remoteServer{Type: u.Transport, Name: u.Name, URL: u.URL, Headers: headers}))
	}
	if m := s.Cfg.KoeCodeMCP; m != nil {
		out = append(out, stdioServer(provider.KoeCodeMCPName, m.Command, m.Args, m.Env))
	}
	return out
}

// stdioServer is an MCP server over stdio as session/new takes it.
func stdioServer(name, command string, args []string, envMap map[string]string) protocol.McpServer {
	env := []protocol.EnvVariable{}
	for _, k := range sortedKeys(envMap) {
		env = append(env, protocol.EnvVariable{Name: k, Value: envMap[k]})
	}
	if args == nil {
		args = []string{}
	}
	return protocol.NewMcpServer(protocol.McpServerStdio{Name: name, Command: command, Args: args, Env: env})
}

// remoteServer is an MCP server over HTTP or SSE as session/new takes it
// (McpServerHttp, McpServerSse: type, name, url, headers).
type remoteServer struct {
	Type    string       `json:"type"`
	Name    string       `json:"name"`
	URL     string       `json:"url"`
	Headers []httpHeader `json:"headers"`
}

type httpHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// systemPrompt is the engine's system prompt, with its blocks.
func (s *session) systemPromptText() string {
	return agenttext.Generic.Compose(s.Cfg.SystemPrompt, s.Cfg.DisableCommitAttribution, s.Cfg.PromptBlocks)
}

// sessionSystemPrompt is session/new's systemPrompt when the agent
// announces it (nil otherwise: the first prompt carries it).
func (s *session) sessionSystemPrompt() *protocol.SystemPrompt {
	s.mu.Lock()
	ok := s.caps.systemPrompt
	s.mu.Unlock()
	if !ok {
		return nil
	}
	text := s.systemPromptText()
	return &protocol.SystemPrompt{
		Content: []protocol.ContentBlock{protocol.ContentBlockText{Text: text, Type: "text"}.ContentBlock()},
		Mode:    protocol.NewSystemPromptMode(protocol.SystemPromptModeAppend),
	}
}

// Grok reads approval flags separately from ACP task modes. Reset both
// on every open, including saved conversations and plan workers.
func (s *session) permissionMeta() map[string]any {
	if s.agent.ID != "grok" {
		return nil
	}
	return map[string]any{"autoMode": false, "yoloMode": false}
}

// newConversation is session/new in the session's folder with KoeCode's
// MCP server; an agent without systemPrompt gets the system prompt with
// the first prompt.
func (s *session) newConversation(ctx context.Context) (sessionOpened, error) {
	sp := s.sessionSystemPrompt()
	var res struct {
		protocol.NewSessionResponse
		modelAnnouncement
	}
	err := s.agentServer().Conn.Call(ctx, protocol.MethodSessionNew, protocol.NewSessionRequest{
		Cwd: s.Cfg.Cwd, McpServers: s.mcpServers(), SystemPrompt: sp, Meta: s.permissionMeta(),
	}, &res)
	if err != nil {
		return sessionOpened{}, err
	}
	if res.SessionID == "" {
		return sessionOpened{}, errors.New("acp: the agent gave no session id")
	}
	s.mu.Lock()
	s.system = ""
	if sp == nil {
		s.system = s.systemPromptText()
	}
	s.mu.Unlock()
	s.reportModels(res.ConfigOptions, res.Models)
	return sessionOpened{id: string(res.SessionID), options: res.ConfigOptions, modes: res.Modes}, nil
}

// reopen opens saved conversation id: session/resume when the agent
// announces it, else session/load, whose replay of the conversation is
// counted (so the replies' ids go on from it) and not shown.
func (s *session) reopen(ctx context.Context, id string, caps agentCaps) (sessionOpened, error) {
	sp := s.sessionSystemPrompt()
	if caps.resume {
		var res struct {
			protocol.ResumeSessionResponse
			modelAnnouncement
		}
		err := s.agentServer().Conn.Call(ctx, protocol.MethodSessionResume, protocol.ResumeSessionRequest{
			SessionID: protocol.SessionId(id), Cwd: s.Cfg.Cwd, McpServers: s.mcpServers(), SystemPrompt: sp, Meta: s.permissionMeta(),
		}, &res)
		if err == nil {
			s.reportModels(res.ConfigOptions, res.Models)
		}
		return sessionOpened{id: id, options: res.ConfigOptions, modes: res.Modes}, err
	}
	s.mapper.startReplay(id)
	var res struct {
		protocol.LoadSessionResponse
		modelAnnouncement
	}
	err := s.agentServer().Conn.Call(ctx, protocol.MethodSessionLoad, protocol.LoadSessionRequest{
		SessionID: protocol.SessionId(id), Cwd: s.Cfg.Cwd, McpServers: s.mcpServers(), SystemPrompt: sp, Meta: s.permissionMeta(),
	}, &res)
	if err == nil {
		s.reportModels(res.ConfigOptions, res.Models)
	}
	// The answer comes after the replay (jsonrpc.Conn hands it in order):
	// every replayed update was counted.
	s.mapper.endReplay()
	return sessionOpened{id: id, options: res.ConfigOptions, modes: res.Modes}, err
}

// applyMode selects the agent's own mode for the session's mode in force
// (selections; one switched while open outlives /clear), and reports the modes the agent announced to the catalogue
// (announcedModes; the ids KoeCode does not know are logged):
//   - a plan agent runs in the agent's bypassPermissions mode (nobody
//     watches it; its rule still answers what the agent asks); one with
//     no such mode (byRuleAgent) stays in its own, and the rule answers
//     all it asks;
//   - autoMode is the agent's own Auto: one launched with its Auto
//     options is in it already;
//   - no mode is default.
//
// A required option must be confirmed. Legacy agents without a permission
// option keep their native behavior.
func (s *session) applyMode(ctx context.Context, opened sessionOpened, resumed bool) error {
	s.mu.Lock()
	s.opened = opened
	s.mu.Unlock()
	worker := workerMode(s.agent.ModeIDs)
	if opened.modes != nil || worker.ID != "" || slices.ContainsFunc(s.agent.ModeIDs, func(m ModeID) bool { return m.ConfigID != "" }) {
		modes, unknown := s.agent.offeredModes(opened)
		if len(unknown) > 0 {
			s.log.Info("acp: modes KoeCode does not know, not offered", "modes", unknown)
		}
		s.p.reportModes(s.agent.ID, modes)
	}
	mode := s.PermissionMode()
	if s.Cfg.PlanAgent != nil {
		mode = koewire.PermissionModeBypassPermissions
	}
	if provider.IsAuto(mode) && len(s.agent.Auto.Args) > 0 {
		s.log.Info("acp: the agent's own Auto mode, by its launch options", "kind", s.agent.Auto.Kind)
		return nil
	}
	// Do not trust a restored default to have revoked worker permissions.
	reassert := resumed && worker.ID != ""
	if id := s.selectMode(ctx, opened, mode, reassert); id == "" {
		if worker.ID != "" && s.Cfg.PlanAgent != nil {
			s.rejectBypass(opened)
			return &provider.StartError{Message: texts.AgentSettingsModeNotOffered(s.agent.Name, string(worker.ID)), Err: provider.ErrCannotRun}
		}
		if s.agent.ID == "antigravity" && provider.IsAuto(mode) || reassert || worker.ID != "" && opened.modes != nil && opened.modes.CurrentModeID == worker.ID {
			return &provider.StartError{Message: texts.AgentSettingsModeNotOffered(s.agent.Name, string(mode)), Err: provider.ErrModeUnavailable}
		}
		for _, m := range s.agent.selections(mode) {
			if _, present := m.option(opened.options); m.ConfigID != "" && (!m.Optional || present) {
				return fmt.Errorf("acp: %s did not confirm %s=%s for %s", s.agent.Name, m.ConfigID, m.Value, mode)
			}
		}
		s.log.Info("acp: the agent has no mode for the session's", "mode", mode)
	} else {
		s.log.Debug("acp: the agent's mode", "mode", mode, "id", id)
	}
	return nil
}

// selectMode applies both parts of the mapping on open, resume and live
// switches. Never infer permissions from the base mode alone.
func (s *session) selectMode(ctx context.Context, opened sessionOpened, mode koewire.PermissionMode, reassert bool) protocol.SessionModeId {
	if opened.modes == nil {
		return ""
	}
	for _, entry := range s.agent.selections(mode) {
		if entry.PlanOnly && s.Cfg.PlanAgent == nil {
			continue
		}
		id := entry.ID
		if !entry.available(opened.options) || !slices.ContainsFunc(opened.modes.AvailableModes, func(m protocol.SessionMode) bool { return m.ID == id }) {
			continue
		}
		_, present := entry.option(opened.options)
		configure := entry.ConfigID != "" && present
		// Revoke unrestricted access before changing the base mode. Grant
		// it only once the intended base mode is active.
		if configure && entry.Optional && !s.setModeOption(ctx, opened, entry) {
			return ""
		}
		if reassert || opened.modes.CurrentModeID != id {
			err := s.agentServer().Conn.Call(ctx, protocol.MethodSessionSetMode, protocol.SetSessionModeRequest{SessionID: protocol.SessionId(opened.id), ModeID: id}, nil)
			if err != nil {
				s.log.Warn("acp: agent rejected session mode", "mode", id, "err", err)
				return ""
			}
			s.setCurrentMode(opened.id, id)
		}
		if configure && !entry.Optional && !s.setModeOption(ctx, opened, entry) {
			return ""
		}
		return id
	}
	return ""
}

func (s *session) rejectBypass(opened sessionOpened) {
	s.mu.Lock()
	if s.opened.id == opened.id {
		s.opened.bypassRejected = true
		opened = s.opened
	}
	s.mu.Unlock()
	modes, _ := s.agent.offeredModes(opened)
	s.p.reportModes(s.agent.ID, modes)
}

func (s *session) setModeOption(ctx context.Context, opened sessionOpened, entry ModeID) bool {
	var res protocol.SetSessionConfigOptionResponse
	req := protocol.NewSetSessionConfigOptionRequest(map[string]any{"sessionId": opened.id, "configId": entry.ConfigID, "value": entry.Value})
	err := s.agentServer().Conn.Call(ctx, protocol.MethodSessionSetConfigOption, req, &res)
	opt, ok := entry.option(res.ConfigOptions)
	if err == nil && (!ok || opt.current != entry.Value) {
		err = errors.New("agent did not confirm requested value")
	}
	if err != nil {
		s.log.Warn("acp: agent rejected session option", "option", entry.ConfigID, "value", entry.Value, "err", err)
		if entry.Mode == koewire.PermissionModeBypassPermissions {
			s.rejectBypass(opened)
		}
		return false
	}
	s.mu.Lock()
	if s.opened.id == opened.id {
		s.opened.options = res.ConfigOptions
	}
	s.mu.Unlock()
	return true
}

// follow makes id the session's conversation.
func (s *session) follow(id string) {
	s.SetAgentSessionID(id)
	s.mapper.reset(id)
}

// OpenedCapabilities implements provider.OpenedCapabilities: the
// static ones (staticCapabilities), and resume when the agent reopens a
// conversation (session/resume or session/load), in the schema's order.
func (s *session) OpenedCapabilities() []koewire.ProviderCapability {
	s.mu.Lock()
	defer s.mu.Unlock()
	caps := staticCapabilities()
	if s.caps.resume || s.caps.load {
		// Resume goes after cross_session_messaging, as the schema orders them.
		caps = slices.Insert(caps, 1, koewire.ProviderCapabilityResume)
	}
	return caps
}

// Notification serves the agent's notifications (serverHandler):
// session/update, in order, translated; the rest is ignored.
func (s *session) Notification(ctx context.Context, method string, params json.RawMessage) {
	if method != protocol.MethodSessionUpdate {
		s.log.Debug("acp: notification ignored", "method", method)
		return
	}
	s.mu.Lock()
	r := s.reader
	s.mu.Unlock()
	if r != nil {
		r.Notification(ctx, method, params)
		return
	}
	var n protocol.SessionNotification
	if err := json.Unmarshal(params, &n); err != nil {
		s.log.Debug("acp: session/update not read", "err", err)
		return
	}
	if u, ok := n.Update.AsSessionUpdateAvailableCommandsUpdate(); ok {
		names := make([]string, 0, len(u.AvailableCommands))
		for _, c := range u.AvailableCommands {
			names = append(names, "/"+strings.TrimPrefix(c.Name, "/"))
		}
		s.mu.Lock()
		s.commands = names
		s.mu.Unlock()
	}
	for _, ev := range s.mapper.update(string(n.SessionID), n.Update) {
		s.Emit(ev)
	}
}

// commandOffered tells whether the agent announced the command cmd
// ("/foo") in its last available_commands_update; true when it announced no
// list (the text goes as a prompt).
func (s *session) commandOffered(cmd string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commands == nil || slices.Contains(s.commands, cmd)
}

// request serves the agent's requests (serverHandler: server is the
// number of the server that sent req), always answered; what the engine
// does not serve is -32601 at once, logged.
func (s *session) request(req *jsonrpc.Request, server uint64) {
	switch req.Method {
	case protocol.MethodSessionRequestPermission:
		s.requestPermission(req, server)
	case protocol.MethodFsReadTextFile:
		s.readTextFile(req)
	case protocol.MethodFsWriteTextFile:
		s.writeTextFile(req)
	case protocol.MethodTerminalCreate, protocol.MethodTerminalOutput, protocol.MethodTerminalWaitForExit,
		protocol.MethodTerminalKill, protocol.MethodTerminalRelease:
		s.terminalRequest(req)
	default:
		s.log.Info("acp: request not served", "method", req.Method)
		_ = req.Fail(jsonrpc.CodeMethodNotFound, "Method not found: "+req.Method)
	}
}

// watchServer ends the session when its agent is gone
// (agentkit.ServerSession.WatchServer): its process ended by itself, or the
// connection to it ended while it runs (lost: the agent is stopped). The
// connection is the agent's stdio: an exit seen first waits until what it
// wrote last was handled (Served). The turn ends through the one end of a
// turn (serverEnded). It watches the
// server in place when it is called, and ends without a report once that
// server is retired.
func (s *session) watchServer() {
	s.mu.Lock()
	srv, retired := s.srv, s.retired
	s.mu.Unlock()
	s.WatchServer(agentkit.ServerWatch{
		Agent:   s.agent.Name,
		Proc:    srv.Proc,
		Lost:    srv.Conn.Served(),
		Served:  srv.Conn.Served(),
		Retired: retired,
		End:     s.serverEnded,
		Stderr:  srv.StderrTail,
		Log:     s.log,
	})
}

// serverEnded ends the turn when the agent is gone (agentkit.ServerWatch.End),
// through the one end of a turn: the replies still open, with what came,
// then the permission requests still open, reported resolved (nobody can
// answer them any more), then failure, then the tool calls left open
// failed and the turn's end.
//
// The watch acts once everything the agent wrote was handled
// (ServerWatch.Served): the answer to the last session/prompt, if it came,
// was handed to its call, and every call still waiting failed. That call's
// turn is handled first (runTurn: its answer ends the turn), so an agent
// that answered and exited at once ended its turn as it said, and the
// exit is reported after it, with no turn left to fail.
func (s *session) serverEnded(failure provider.Event) []provider.Event {
	m := s.mapper
	if call := m.lastCall(); call != nil {
		<-call.handled
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var closing []provider.Event
	for _, e := range m.perms.Entries() {
		closing = append(closing, provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: e.Key, Resolution: provider.PermissionClosed})
	}
	m.perms.Clear()
	return m.turn.ServerEnded(closing, failure, provider.Event{Kind: provider.EvProcessingFinished, AgentSessionID: s.AgentSessionID()})
}

// Launch implements provider.Session: no agent terminal.
func (s *session) Launch() provider.Launch { return provider.Launch{Terminal: provider.TerminalNever} }

// Attach implements provider.Session: never called (TerminalNever).
func (s *session) Attach(provider.PTY) {}
