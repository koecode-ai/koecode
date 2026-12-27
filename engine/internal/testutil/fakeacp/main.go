// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command fakeacp is the scripted test double of an ACP agent (Agent
// Client Protocol v1, the protocol of Gemini CLI and the agents of the
// catalogue): it speaks JSON-RPC 2.0 over stdio, one message a line, and
// logs every message it reads to $FAKEACP_LOG (JSON lines, see
// script.Received), so tests check what the provider sent. It replays a
// recording of a real agent against the scripted model
// ($FAKEACP_RECORDING, fakeacp/recordings: see replay.go), or plays a
// script ($FAKEACP_SCRIPT, a JSON script.Script) for what no recording
// shows.
//
// It takes any arguments (the catalogue's `--acp`, `acp`, `agent stdio`)
// and ignores them.
//
// Without a script it is an agent of protocol version 1 that announces
// loadSession and session/resume, keeps its sessions in $FAKEACP_HOME
// (so a new process loads or resumes them), and answers every prompt
// with "echo: " and the prompt's first text block, in one
// agent_message_chunk. A script changes initialize's answer (another
// version, capabilities, no loadSession or resume, systemPrompt),
// answers or fails any method, requires authentication, and plays turns:
// chunks of a reply with or without messageId, thoughts, plans, tool
// calls and their updates (with diffs), lines on stdout that are not
// JSON-RPC, requests to the client that wait for their answer
// (session/request_permission, fs/*, terminal/*, elicitation/create or
// any method), the `koecode mcp` session/new handed over started and
// called, a wait for session/cancel, and an exit with a code. A turn ends
// "cancelled" once session/cancel comes, or when the client answers a
// permission "cancelled"; a script may ignore session/cancel instead (an
// agent that does not stop). Each log line names the process that wrote
// it, and the answers to session/prompt are logged too, so a test tells
// which process answered a prompt.
//
// session/load replays the conversation kept: each prompt's text blocks
// as user_message_chunk and every update its turns sent.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/testguard"
	"koecode.ai/engine/internal/testutil/fakeacp/recordings"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/fakekit"
)

// Codes of ACP's errors.
const (
	codeAuthRequired     = -32000
	codeResourceNotFound = -32002
)

func main() {
	testguard.Fake()
	sc, err := fakekit.FromEnv(script.EnvScript, load)
	if err != nil {
		fakekit.Exit(1, "fakeacp:", err)
	}
	if sc.RejectOption != "" && slices.Contains(os.Args[1:], sc.RejectOption) {
		fmt.Fprintf(os.Stderr, "error: unknown option '%s'\n", sc.RejectOption)
		os.Exit(1)
	}
	if len(sc.KnownOptions) > 0 {
		for _, arg := range os.Args[1:] {
			name, _, _ := strings.Cut(arg, "=")
			if strings.HasPrefix(name, "-") && !slices.Contains(sc.KnownOptions, name) {
				fmt.Fprintf(os.Stderr, "Error: flags provided but not defined: -%s\n", strings.TrimLeft(name, "-"))
				os.Exit(1)
			}
		}
	}
	a := newAgent(sc)
	if name := os.Getenv(script.EnvRecording); name != "" {
		rec, err := recordings.Load(name)
		if err != nil {
			fakekit.Exit(1, "fakeacp:", err)
		}
		newReplay(a, rec).serve()
		return
	}
	for _, line := range sc.Banner {
		a.out.Write([]byte(line + "\n"))
	}
	a.serve()
}

// load reads the script at path.
func load(path string) (script.Script, error) {
	var sc script.Script
	b, err := os.ReadFile(path)
	if err != nil {
		return sc, err
	}
	err = json.Unmarshal(b, &sc)
	return sc, err
}

// lockedWriter writes whole lines to stdout, one at a time: the
// connection's messages and the script's raw lines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

type agent struct {
	sc      script.Script
	logPath string
	home    string
	out     *lockedWriter
	conn    *jsonrpc.Conn

	mu       sync.Mutex
	sessions map[string]*session
	played   []bool
	nextID   int
	// after is signalled by AfterMethod.
	after chan struct{}
}

// session is a session of the agent, kept in its home.
type session struct {
	ID         string            `json:"id"`
	Cwd        string            `json:"cwd"`
	Mode       string            `json:"mode,omitempty"`
	History    []json.RawMessage `json:"history"`
	mcpServers []json.RawMessage
	// cancel is closed by session/cancel during a turn.
	cancel chan struct{}
	// terminal is the terminalId the last terminal/create gave.
	terminal string
}

func newAgent(sc script.Script) *agent {
	return &agent{
		sc:       sc,
		logPath:  os.Getenv(script.EnvLog),
		home:     os.Getenv(script.EnvHome),
		out:      &lockedWriter{w: os.Stdout},
		sessions: map[string]*session{},
		played:   make([]bool, len(sc.Turns)),
		after:    make(chan struct{}, 1),
	}
}

// serve reads stdin until it ends, logging every line, and exits.
func (a *agent) serve() {
	pr, pw := io.Pipe()
	go func() {
		br := bufio.NewReaderSize(os.Stdin, 1<<20)
		for {
			line, err := br.ReadBytes('\n')
			if t := bytes.TrimSpace(line); len(t) > 0 {
				a.logMessage(t)
				_, _ = pw.Write(append(t, '\n'))
			}
			if err != nil {
				pw.Close()
				return
			}
		}
	}()
	a.conn = jsonrpc.New(pr, a.out, jsonrpc.Options{Handler: a, Name: "fakeacp", Version: "2.0", Timeout: time.Hour})
	<-a.conn.Done()
}

// log appends one line to $FAKEACP_LOG.
func (a *agent) log(r script.Received) {
	if a.logPath == "" {
		return
	}
	r.Time = time.Now().UnixNano()
	r.PID = os.Getpid()
	if err := fakekit.AppendJSON(a.logPath, r); err != nil {
		fmt.Fprintln(os.Stderr, "fakeacp: log:", err)
	}
}

func (a *agent) logMessage(raw []byte) {
	msg := json.RawMessage(append([]byte(nil), raw...))
	if !json.Valid(raw) {
		msg, _ = json.Marshal(string(raw))
	}
	a.log(script.Received{Message: msg})
}

// Notification handles session/cancel (unless the script ignores it) and
// AfterMethod; others are only logged.
func (a *agent) Notification(_ context.Context, method string, params json.RawMessage) {
	if method == script.AfterMethod {
		select {
		case a.after <- struct{}{}:
		default:
		}
		return
	}
	if method != "session/cancel" || a.sc.IgnoreCancel {
		return
	}
	var p struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(params, &p)
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.sessions[p.SessionID]; s != nil && s.cancel != nil {
		select {
		case <-s.cancel:
		default:
			close(s.cancel)
		}
	}
}

// Request answers a request of the client: as the script's Answers say,
// or in the fake's own way.
func (a *agent) Request(_ context.Context, req *jsonrpc.Request) {
	ans, ok := a.sc.Answers[req.Method]
	if req.Method == "session/set_config_option" && !ok {
		var option struct{ ConfigID, Value string }
		_ = json.Unmarshal(req.Params, &option)
		ans, ok = a.sc.Answers[req.Method+":"+option.ConfigID+"="+option.Value]
	}
	if ok {
		switch {
		case ans.Exit != nil:
			os.Exit(*ans.Exit)
		case ans.Error != nil:
			_ = req.Fail(ans.Error.Code, ans.Error.Message)
		case ans.Result != nil:
			_ = req.Reply(ans.Result)
		default:
			_ = req.Reply(struct{}{})
		}
		return
	}
	switch req.Method {
	case "initialize":
		_ = req.Reply(a.initialize())
	case "session/new":
		a.newSession(req)
	case "session/load", "session/resume":
		a.openSession(req)
	case "session/prompt":
		a.prompt(req)
	case "session/set_mode":
		a.setMode(req)
	default:
		_ = req.Fail(jsonrpc.CodeMethodNotFound, "Method not found: "+req.Method)
	}
}

func (a *agent) initialize() map[string]any {
	v := a.sc.ProtocolVersion
	if v == 0 {
		v = 1
	}
	res := map[string]any{
		"protocolVersion": v,
		"agentInfo":       map[string]any{"name": "fakeacp", "title": "Fake ACP agent", "version": "1.0.0"},
		"authMethods":     []any{},
	}
	if a.sc.AuthMethods != nil {
		res["authMethods"] = a.sc.AuthMethods
	}
	if a.sc.Capabilities != nil {
		res["agentCapabilities"] = a.sc.Capabilities
		return res
	}
	sessionCaps := map[string]any{}
	if !a.sc.NoResume {
		sessionCaps["resume"] = map[string]any{}
	}
	if a.sc.SystemPrompt {
		sessionCaps["systemPrompt"] = map[string]any{}
	}
	res["agentCapabilities"] = map[string]any{
		"loadSession":         !a.sc.NoLoad,
		"promptCapabilities":  map[string]any{"embeddedContext": true},
		"mcpCapabilities":     map[string]any{},
		"sessionCapabilities": sessionCaps,
	}
	return res
}

// sessionParams are the params of session/new, session/load and
// session/resume.
type sessionParams struct {
	SessionID  string            `json:"sessionId"`
	Cwd        string            `json:"cwd"`
	MCPServers []json.RawMessage `json:"mcpServers"`
}

func (a *agent) newSession(req *jsonrpc.Request) {
	if a.sc.AuthRequired {
		_ = req.Fail(codeAuthRequired, "Authentication required")
		return
	}
	var p sessionParams
	_ = json.Unmarshal(req.Params, &p)
	a.mu.Lock()
	a.nextID++
	s := &session{ID: fmt.Sprintf("fakeacp-%d-%d-%d", os.Getpid(), a.nextID, time.Now().UnixNano()%1e6), Cwd: p.Cwd, mcpServers: p.MCPServers, History: []json.RawMessage{}}
	s.Mode = a.currentMode()
	a.sessions[s.ID] = s
	a.save(s)
	a.mu.Unlock()
	res := map[string]any{"sessionId": s.ID}
	if a.sc.Modes != nil {
		res["modes"] = a.sc.Modes
	}
	if a.sc.ConfigOptions != nil {
		res["configOptions"] = a.sc.ConfigOptions
	}
	_ = req.Reply(res)
}

// currentMode is the script's currentModeId ("" without modes).
func (a *agent) currentMode() string {
	var m struct {
		CurrentModeID string `json:"currentModeId"`
	}
	_ = json.Unmarshal(a.sc.Modes, &m)
	return m.CurrentModeID
}

// openSession answers session/load (replaying the conversation) and
// session/resume.
func (a *agent) openSession(req *jsonrpc.Request) {
	load := req.Method == "session/load"
	if (load && a.sc.NoLoad) || (!load && a.sc.NoResume) {
		_ = req.Fail(jsonrpc.CodeMethodNotFound, "Method not found: "+req.Method)
		return
	}
	if a.sc.AuthRequired {
		_ = req.Fail(codeAuthRequired, "Authentication required")
		return
	}
	var p sessionParams
	_ = json.Unmarshal(req.Params, &p)
	a.mu.Lock()
	s := a.sessions[p.SessionID]
	if s == nil {
		s = a.restore(p.SessionID)
	}
	if s == nil {
		a.mu.Unlock()
		_ = req.Fail(codeResourceNotFound, "Resource not found: session "+p.SessionID)
		return
	}
	a.sessions[s.ID] = s
	if p.Cwd != "" {
		s.Cwd = p.Cwd
	}
	s.mcpServers = p.MCPServers
	history := append([]json.RawMessage(nil), s.History...)
	a.mu.Unlock()
	if load {
		pause, _ := time.ParseDuration(a.sc.ReplayPause)
		for _, u := range history {
			time.Sleep(pause)
			_ = a.conn.Notify("session/update", map[string]any{"sessionId": s.ID, "update": u})
		}
	}
	res := map[string]any{}
	if a.sc.Modes != nil {
		res["modes"] = a.sc.Modes
	}
	_ = req.Reply(res)
}

func (a *agent) setMode(req *jsonrpc.Request) {
	if a.sc.Modes == nil {
		_ = req.Fail(jsonrpc.CodeMethodNotFound, "Method not found: "+req.Method)
		return
	}
	var p struct {
		SessionID string `json:"sessionId"`
		ModeID    string `json:"modeId"`
	}
	_ = json.Unmarshal(req.Params, &p)
	a.mu.Lock()
	s := a.sessions[p.SessionID]
	if s != nil {
		s.Mode = p.ModeID
		a.save(s)
	}
	a.mu.Unlock()
	if s == nil {
		_ = req.Fail(codeResourceNotFound, "Resource not found: session "+p.SessionID)
		return
	}
	_ = req.Reply(struct{}{})
	_ = a.conn.Notify("session/update", map[string]any{"sessionId": s.ID, "update": map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": p.ModeID}})
}

// file is where session id is kept ("" without a home).
func (a *agent) file(id string) string {
	if a.home == "" || id == "" || strings.ContainsAny(id, `/\`) {
		return ""
	}
	return filepath.Join(a.home, id+".json")
}

// save keeps s in the home; a.mu is held.
func (a *agent) save(s *session) {
	f := a.file(s.ID)
	if f == "" {
		return
	}
	testguard.Write(f)
	if err := os.MkdirAll(a.home, 0o700); err != nil {
		return
	}
	b, _ := json.Marshal(s)
	_ = os.WriteFile(f, b, 0o600)
}

// restore reads session id from the home (nil when it is not there);
// a.mu is held.
func (a *agent) restore(id string) *session {
	f := a.file(id)
	if f == "" {
		return nil
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	var s session
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}
