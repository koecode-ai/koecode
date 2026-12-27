// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command fakecodex is the test double of `codex app-server` (the Codex
// version of its recordings): it speaks JSON-RPC 2.0 over stdio, one JSON
// message a line without the "jsonrpc" member, as the real server does,
// and logs every message it reads to $FAKECODEX_LOG (JSON lines, see
// script.Received), so tests check what the provider sent.
//
// It takes `app-server` alone (stdio) or `app-server --listen
// ws://127.0.0.1:0 --ws-auth capability-token --ws-token-sha256 HEX`: a
// WebSocket on the loopback that only a client with the token reaches, one
// JSON-RPC message a text frame, as the real server, for several clients
// at once (listen.go). A
// response goes to the client that asked; a notification or a request of
// the server goes to every client. Any client resumes a thread the server
// knows, with turns or not, as the real one (0.175.0) rejoins a running
// thread and writes a new one to disk at thread/start.
//
// `[-c key=value]… resume --remote URL --remote-auth-token-env VAR --
// THREAD` is its TUI (tui.go): it joins that server with the token in VAR, resumes THREAD, prints what it sees
// and sends each line typed as a turn ($FAKECODEX_TUI: script.TUICrash
// dies once it joined).
//
// `fakecodex --version` prints `codex-cli <version>`: $FAKECODEX_VERSION,
// or the recordings' version.
//
// $FAKECODEX_RECORDING names a recording of the real server (package
// recordings) to replay: see replay.go. $FAKECODEX_PACE (a Go duration)
// spaces its messages.
//
// Without a recording (or for what it does not play) it answers as the
// real server does in the simplest case: initialize, thread/start (a new
// thread, kept in $CODEX_HOME/fakecodex so a new server of the same
// CODEX_HOME resumes it and reads its history), thread/resume (the error
// of the real server for a thread it does not know), turn/start (a turn
// that answers "echo: " and the prompt, and
// completes), turn/steer (the turn in progress, kept with it; else "no
// active turn to steer"), turn/interrupt,
// thread/compact/start, thread/name/set, thread/inject_items and
// skills/extraRoots/set ({}), skills/list (no skills),
// thread/read and the paginated lists (from the kept turns), and "method
// not found" for anything else.
//
// The local MCP servers of a thread's config (mcp_servers.<name>.command,
// args and env) are started as its children, as the real server does
// with `koecode mcp`. With $FAKEKIT_TURN_CASES, a turn of its own whose
// prompt a case matches first plays that case (fakekit.PlayTurn): a plan
// agent that writes its files and calls its KoeCode tools.
//
// $FAKECODEX_RATE_LIMITS is a JSON object {"read": snapshot, "turns":
// [snapshot…]}: account/rateLimits/read answers {"rateLimits": read}
// (method not found without it), and each turn/start first sends the next
// of turns as account/rateLimits/updated; with "result", the read answers
// that whole result instead. $FAKECODEX_ACCOUNT, when set, is
// account/read's whole result.
//
// $FAKECODEX_MODE changes how it behaves (script.Mode*): "fail" exits 1
// at once, "die-on-turn" exits 3 on turn/start, "silent" answers nothing,
// "noise" writes a line that is not JSON-RPC to stdout and some log lines
// to stderr first, "late-answer" answers turn/start after the turn's
// turn/completed, "hold-turn" answers turn/start and plays the turn only
// once a script.MethodRelease request comes; "items-fail",
// "items-malformed" and "items-die" answer thread/items/list with -32603,
// with a result it cannot be read as, or by exiting; "resume-refused"
// answers thread/resume with -32600 and another message than «no rollout
// found»; "signed-out" answers account/read with no account (signed in
// with an API key otherwise).
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/testguard"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/fakekit"
)

func main() {
	testguard.Fake()
	if len(os.Args) >= 2 && (os.Args[1] == "--version" || os.Args[1] == "-V") {
		v := os.Getenv(script.EnvVersion)
		if v == "" {
			v = recordings.Version()
		}
		fmt.Printf("codex-cli %s\n", v)
		return
	}
	if url, tokenEnv, thread, ok := tuiArgs(os.Args[1:]); ok {
		runTUI(url, tokenEnv, thread, os.Args[1:])
		return
	}
	listen := ""
	switch {
	case len(os.Args) == 2 && os.Args[1] == "app-server":
	case len(os.Args) == 8 && os.Args[1] == "app-server" && os.Args[2] == "--listen" && os.Args[3] == "ws://127.0.0.1:0" &&
		os.Args[4] == "--ws-auth" && os.Args[5] == "capability-token" && os.Args[6] == "--ws-token-sha256" && os.Args[7] != "":
		listen = os.Args[7]
	default:
		fakekit.Exit(2, "fakecodex: only `app-server`, `app-server --listen ws://127.0.0.1:0 --ws-auth capability-token --ws-token-sha256 HEX`, `resume --remote URL --remote-auth-token-env VAR -- THREAD` and `--version` are supported")
	}
	mode := os.Getenv(script.EnvMode)
	switch mode {
	case script.ModeFail:
		fakekit.Exit(1, "Error: failed to start the app server")
	case script.ModeNoise:
		fmt.Fprintln(os.Stderr, "2026-11-12T10:00:00Z  INFO codex_app_server: starting")
		fmt.Println("this is not JSON-RPC")
		fmt.Fprintln(os.Stderr, "2026-11-12T10:00:00Z  WARN codex_core: a warning on stderr")
	case script.ModeDebugLog:
		if log := os.Getenv(script.EnvLog); log != "" {
			_ = os.WriteFile(log+script.ArgvSuffix, []byte(strings.Join(os.Args, "\n")+"\n"), 0o600)
		}
	}
	s := newServer(mode)
	rec, err := fakekit.FromEnv(script.EnvRecording, recordings.Load)
	if err != nil {
		fakekit.Exit(1, "fakecodex:", err)
	}
	if rec != nil {
		s.replay = newReplay(rec, s.newID)
	}
	if listen != "" {
		s.listen(listen)
		return
	}
	s.serve()
}

type server struct {
	mode    string
	logPath string
	home    string
	pace    time.Duration
	replay  *replay

	outMu sync.Mutex
	out   *bufio.Writer
	// peers are the clients of the listener (nil over stdio), cur the one
	// whose message is being handled, npeers how many joined so far.
	peers  map[*peer]bool
	cur    *peer
	npeers int
	// handleMu makes the clients' messages handled one at a time.
	handleMu sync.Mutex
	// turnMu is held while a turn of the fake's own plays.
	turnMu sync.Mutex

	mu      sync.Mutex
	thread  string // the thread of the last thread/start or thread/resume
	cwd     string
	mcp     map[string]fakekit.MCPServer
	nextID  int
	threads map[string]*storedThread
	// release lets a turn held by script.ModeHoldTurn play, one per
	// script.MethodRelease request.
	release chan struct{}
	// active is each thread's turn in progress (playEcho), which turn/steer
	// adds to.
	active map[string]*activeTurn
}

// activeTurn is a turn in progress: its id and the user messages steered
// into it, kept with the turn when it completes.
type activeTurn struct {
	id      string
	steered []any
}

// storedThread is a thread the fake made, kept in its CODEX_HOME.
type storedThread struct {
	ID    string            `json:"id"`
	Cwd   string            `json:"cwd"`
	Name  string            `json:"name,omitempty"`
	Turns []json.RawMessage `json:"turns"`
}

func newServer(mode string) *server {
	s := &server{
		mode:    mode,
		logPath: os.Getenv(script.EnvLog),
		home:    os.Getenv("CODEX_HOME"),
		out:     bufio.NewWriterSize(os.Stdout, 1<<16),
		mcp:     map[string]fakekit.MCPServer{},
		threads: map[string]*storedThread{},
		release: make(chan struct{}, 16),
	}
	s.pace, _ = time.ParseDuration(os.Getenv(script.EnvPace))
	s.cwd, _ = os.Getwd()
	if b, err := os.ReadFile(s.threadsFile()); err == nil {
		_ = json.Unmarshal(b, &s.threads)
	}
	return s
}

func (s *server) serve() {
	br := bufio.NewReaderSize(os.Stdin, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			s.process(line)
		}
		if err != nil {
			return
		}
	}
}

// process handles one message a client sent.
func (s *server) process(line []byte) {
	s.log(line)
	if s.mode == script.ModeDebugLog {
		fmt.Fprintf(os.Stderr, "2026-11-12T10:00:00Z DEBUG codex_app_server::message_processor: <- %s\n", line)
		// The thread's config alone too: a whole message may be
		// longer than the line the engine logs.
		var m struct {
			Params struct {
				Config json.RawMessage `json:"config"`
			} `json:"params"`
		}
		if json.Unmarshal(line, &m) == nil && len(m.Params.Config) > 0 {
			fmt.Fprintf(os.Stderr, "2026-11-12T10:00:00Z DEBUG codex_core::config: thread config %s\n", m.Params.Config)
		}
	}
	if s.mode != script.ModeSilent {
		s.handle(line)
	}
}

// handle answers one message the client sent.
func (s *server) handle(raw []byte) {
	if !json.Valid(raw) {
		fmt.Fprintf(os.Stderr, "fakecodex: not JSON: %.80s\n", raw)
		return
	}
	m := recordings.Decode(raw)
	if m.Method == "turn/start" && s.mode == script.ModeDieOnTurn {
		fakekit.Exit(3, "fakecodex: dying on turn/start")
	}
	if m.Method == "thread/resume" && s.mode == script.ModeResumeRefused {
		s.fail(m.ID, -32600, script.ResumeRefusedMessage)
		return
	}
	if m.Method == "thread/items/list" {
		switch s.mode {
		case script.ModeItemsFail:
			s.fail(m.ID, -32603, "internal error")
			return
		case script.ModeItemsMalformed:
			s.reply(m.ID, map[string]any{"data": "not a list"})
			return
		case script.ModeItemsDie:
			fakekit.Exit(3, "fakecodex: dying on thread/items/list")
		}
	}
	if m.Method == "thread/start" || m.Method == "thread/resume" {
		s.startMCP(m.Params)
	}
	if s.replay != nil {
		if s.replay.handle(s, m) {
			return
		}
	}
	if m.IsRequest() {
		s.answerDefault(m)
	}
}

// send writes one message to stdout.
func (s *server) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.sendRaw(b)
}

func (s *server) sendRaw(b []byte) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	if s.peers != nil {
		s.sendPeers(b)
		return
	}
	_, _ = s.out.Write(b)
	_ = s.out.WriteByte('\n')
	_ = s.out.Flush()
}

func (s *server) reply(id json.RawMessage, result any) {
	s.send(map[string]any{"id": id, "result": result})
}

func (s *server) fail(id json.RawMessage, code int, msg string) {
	s.send(map[string]any{"id": id, "error": map[string]any{"code": code, "message": msg}})
}

func (s *server) notify(method string, params any) {
	s.send(map[string]any{"method": method, "params": params})
}

// log appends a message read to $FAKECODEX_LOG.
func (s *server) log(raw []byte) {
	if s.logPath == "" {
		return
	}
	msg := json.RawMessage(raw)
	if !json.Valid(raw) {
		msg, _ = json.Marshal(string(raw))
	}
	_ = fakekit.AppendJSON(s.logPath, script.Received{Time: time.Now().UnixNano(), Message: msg})
}

// startMCP starts every local MCP server of the thread's config as a
// child (once per name), as the real server does.
func (s *server) startMCP(params json.RawMessage) {
	var p struct {
		Config struct {
			MCPServers map[string]struct {
				Command string            `json:"command"`
				Args    []string          `json:"args"`
				Env     map[string]string `json:"env"`
			} `json:"mcp_servers"`
		} `json:"config"`
	}
	_ = json.Unmarshal(params, &p)
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, def := range p.Config.MCPServers {
		if _, ok := s.mcp[name]; def.Command == "" || ok {
			continue
		}
		s.mcp[name] = fakekit.MCPServer{Command: def.Command, Args: def.Args, Env: def.Env}
		cmd := exec.Command(def.Command, def.Args...)
		cmd.Env = os.Environ()
		for k, v := range def.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		cmd.Stdin, _ = os.Open(os.DevNull)
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "fakecodex: mcp:", err)
			continue
		}
		go func() { _ = cmd.Wait() }()
	}
}

func (s *server) threadsFile() string {
	if s.home == "" {
		return ""
	}
	return filepath.Join(s.home, "fakecodex", "threads.json")
}

// saveThreads keeps the threads in CODEX_HOME; s.mu is held.
func (s *server) saveThreads() {
	f := s.threadsFile()
	if f == "" {
		return
	}
	testguard.Write(f)
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return
	}
	b, _ := json.Marshal(s.threads)
	_ = os.WriteFile(f, b, 0o600)
}

// newID is a fresh id that looks like Codex's (a UUID v7).
func (s *server) newID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	return fmt.Sprintf("01a1d1f0-%04x-7%03x-8000-%012x", os.Getpid()&0xffff, s.nextID, time.Now().UnixNano()&0xffffffffffff)
}

// newThread starts a thread of the fake's own and keeps it.
func (s *server) newThread(id, cwd string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cwd == "" {
		cwd = s.cwd
	}
	s.thread, s.cwd = id, cwd
	if _, ok := s.threads[id]; !ok {
		s.threads[id] = &storedThread{ID: id, Cwd: cwd}
		s.saveThreads()
	}
}

func (s *server) threadJSON(t *storedThread, turns bool) map[string]any {
	th := map[string]any{"id": t.ID, "sessionId": t.ID, "cwd": t.Cwd, "preview": "", "name": t.Name, "status": map[string]any{"type": "idle"}, "turns": []any{}}
	if turns {
		th["turns"] = t.Turns
	}
	return th
}

type params struct {
	ThreadID          string          `json:"threadId"`
	Cwd               string          `json:"cwd"`
	Model             string          `json:"model"`
	ApprovalPolicy    json.RawMessage `json:"approvalPolicy"`
	ApprovalsReviewer string          `json:"approvalsReviewer"`
	Sandbox           string          `json:"sandbox"`
	Name              string          `json:"name"`
	IncludeTurns      bool            `json:"includeTurns"`
	Input             []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"input"`
	ClientUserMessageID string `json:"clientUserMessageId"`
	ExpectedTurnID      string `json:"expectedTurnId"`
}

// sandboxTypes are the sandbox policy types of the sandbox modes.
var sandboxTypes = map[string]string{"read-only": "readOnly", "workspace-write": "workspaceWrite", "danger-full-access": "dangerFullAccess"}

// effective is res, a thread/start or thread/resume response, with the
// policy in effect: what p asked (Codex's default reviewer, user, when it
// asked none), or what script.EnvEffective says.
func effective(res map[string]any, p params) map[string]any {
	reviewer := p.ApprovalsReviewer
	if reviewer == "" {
		reviewer = "user"
	}
	res["approvalPolicy"], res["approvalsReviewer"] = p.ApprovalPolicy, reviewer
	res["sandbox"] = map[string]any{"type": sandboxTypes[p.Sandbox]}
	var over map[string]any
	if json.Unmarshal([]byte(os.Getenv(script.EnvEffective)), &over) == nil {
		for k, v := range over {
			res[k] = v
		}
	}
	return res
}

// answerDefault answers a request no recording played.
func (s *server) answerDefault(m recordings.Message) {
	var p params
	_ = json.Unmarshal(m.Params, &p)
	switch m.Method {
	case "initialize":
		s.reply(m.ID, map[string]any{"userAgent": "fakecodex/" + recordings.Version(), "codexHome": s.home, "platformFamily": "unix", "platformOs": runtime.GOOS})
	case "thread/start":
		id := s.newID()
		s.newThread(id, p.Cwd)
		s.mu.Lock()
		th := s.threadJSON(s.threads[id], false)
		s.mu.Unlock()
		s.reply(m.ID, effective(map[string]any{"thread": th, "model": p.Model, "cwd": p.Cwd}, p))
		s.notify("thread/started", map[string]any{"thread": th})
	case "thread/resume":
		s.mu.Lock()
		t, ok := s.threads[p.ThreadID]
		s.mu.Unlock()
		if !ok {
			s.fail(m.ID, -32600, "no rollout found for thread id "+p.ThreadID)
			return
		}
		s.newThread(t.ID, p.Cwd)
		s.mu.Lock()
		th := s.threadJSON(t, true)
		s.mu.Unlock()
		s.reply(m.ID, effective(map[string]any{"thread": th, "model": p.Model, "cwd": t.Cwd}, p))
	case "thread/read", "thread/turns/list", "thread/items/list":
		s.mu.Lock()
		t, ok := s.threads[p.ThreadID]
		var res any
		if ok {
			switch m.Method {
			case "thread/read":
				res = map[string]any{"thread": s.threadJSON(t, p.IncludeTurns)}
			case "thread/turns/list":
				res = map[string]any{"data": t.Turns, "nextCursor": nil}
			default:
				res = map[string]any{"data": itemsOf(t), "nextCursor": nil}
			}
		}
		s.mu.Unlock()
		switch {
		case !ok && m.Method == "thread/items/list":
			// As the real server answers (recordings/unknown_thread).
			s.fail(m.ID, -32601, "thread/items/list is not supported yet")
			return
		case !ok:
			s.fail(m.ID, -32600, "no rollout found for thread id "+p.ThreadID)
			return
		}
		s.reply(m.ID, res)
	case "turn/start":
		s.echoTurn(m.ID, p)
	case "turn/steer":
		s.steer(m.ID, p)
	case script.MethodRelease:
		s.release <- struct{}{}
		s.reply(m.ID, map[string]any{})
	case "thread/name/set":
		s.mu.Lock()
		if t, ok := s.threads[p.ThreadID]; ok {
			t.Name = p.Name
			s.saveThreads()
		}
		s.mu.Unlock()
		s.reply(m.ID, map[string]any{})
		s.notify("thread/name/updated", map[string]any{"threadId": p.ThreadID, "threadName": p.Name})
	case "turn/interrupt", "thread/compact/start", "thread/inject_items", "skills/extraRoots/set":
		s.reply(m.ID, map[string]any{})
	case "skills/list":
		s.reply(m.ID, map[string]any{"data": []any{}})
	case "account/read":
		if acct := os.Getenv(script.EnvAccount); acct != "" {
			s.reply(m.ID, json.RawMessage(acct))
			return
		}
		if s.mode == script.ModeSignedOut {
			s.reply(m.ID, map[string]any{"account": nil, "requiresOpenaiAuth": true})
			return
		}
		s.reply(m.ID, map[string]any{"account": map[string]any{"type": "apiKey"}, "requiresOpenaiAuth": true})
	case "account/rateLimits/read":
		rl := rateLimits()
		if rl.Result != nil {
			s.reply(m.ID, rl.Result)
			return
		}
		if rl.Read == nil {
			s.fail(m.ID, -32601, "method not found: "+m.Method)
			return
		}
		s.reply(m.ID, map[string]any{"rateLimits": rl.Read})
	default:
		s.fail(m.ID, -32601, "method not found: "+m.Method)
	}
}

// itemsOf is every item of t's turns, newest first, as thread/items/list
// gives them.
func itemsOf(t *storedThread) []any {
	var out []any
	for i := len(t.Turns) - 1; i >= 0; i-- {
		var turn struct {
			ID    string            `json:"id"`
			Items []json.RawMessage `json:"items"`
		}
		_ = json.Unmarshal(t.Turns[i], &turn)
		for j := len(turn.Items) - 1; j >= 0; j-- {
			out = append(out, map[string]any{"turnId": turn.ID, "item": turn.Items[j]})
		}
	}
	return out
}

// playCase plays the plan agent's case of the prompt (fakekit.PlayTurn)
// in the thread's folder, with the MCP servers of its config.
func (s *server) playCase(thread, prompt string) {
	s.mu.Lock()
	cwd := s.cwd
	if t, ok := s.threads[thread]; ok && t.Cwd != "" {
		cwd = t.Cwd
	}
	servers := make(map[string]fakekit.MCPServer, len(s.mcp))
	for k, v := range s.mcp {
		servers[k] = v
	}
	s.mu.Unlock()
	fakekit.PlayTurn("fakecodex", prompt, cwd, servers)
}

// echoTurn runs a turn of the fake's own: the user message, an answer and
// the end of the turn, kept with the thread.
func (s *server) echoTurn(id json.RawMessage, p params) {
	if snap := s.nextRateLimits(); snap != nil {
		s.notify("account/rateLimits/updated", map[string]any{"rateLimits": snap})
	}
	var text strings.Builder
	for _, in := range p.Input {
		if in.Type == "text" {
			text.WriteString(in.Text)
		}
	}
	answer := "echo: " + text.String()
	turnID, userID, msgID := s.newID(), s.newID(), "msg_"+strings.ReplaceAll(s.newID(), "-", "")
	thread := p.ThreadID
	user := map[string]any{"type": "userMessage", "id": userID, "clientId": p.ClientUserMessageID, "content": p.Input}
	if p.ClientUserMessageID == "" {
		delete(user, "clientId")
	}
	agent := map[string]any{"type": "agentMessage", "id": msgID, "text": answer, "phase": "final_answer"}
	turn := map[string]any{"id": turnID, "items": []any{}, "status": "inProgress", "error": nil}
	switch s.mode {
	case script.ModeLateAnswer:
		s.playEcho(thread, turnID, text.String(), user, agent)
		s.reply(id, map[string]any{"turn": turn})
	case script.ModeHoldTurn:
		s.reply(id, map[string]any{"turn": turn})
		go func() {
			<-s.release
			s.playEcho(thread, turnID, text.String(), user, agent)
		}()
	default:
		// The turn plays while the server goes on answering, as the real
		// one does: a turn/steer or turn/interrupt reaches a turn in
		// progress. Turns play one after another.
		s.reply(id, map[string]any{"turn": turn})
		s.turnMu.Lock()
		go func() {
			defer s.turnMu.Unlock()
			s.playEcho(thread, turnID, text.String(), user, agent)
		}()
	}
}

// steer is turn/steer as the real server answers it (recordings
// steer_interrupt): the turn in progress, when it is expectedTurnId, takes
// the input, kept with the turn as a user message, and the answer is its
// id; any other is an error.
func (s *server) steer(id json.RawMessage, p params) {
	userID := s.newID()
	s.mu.Lock()
	a := s.active[p.ThreadID]
	if a == nil || p.ExpectedTurnID == "" || a.id != p.ExpectedTurnID {
		s.mu.Unlock()
		s.fail(id, -32600, "no active turn to steer")
		return
	}
	user := map[string]any{"type": "userMessage", "id": userID, "content": p.Input}
	if p.ClientUserMessageID != "" {
		user["clientId"] = p.ClientUserMessageID
	}
	a.steered = append(a.steered, user)
	s.mu.Unlock()
	s.reply(id, map[string]any{"turnId": a.id})
}

// playEcho plays the turn turnID of echoTurn, from turn/started to
// turn/completed, and keeps it with the thread.
func (s *server) playEcho(thread, turnID, prompt string, user, agent map[string]any) {
	msgID := agent["id"]
	answer := agent["text"]
	turn := map[string]any{"id": turnID, "items": []any{}, "status": "inProgress", "error": nil}
	s.notify("thread/status/changed", map[string]any{"threadId": thread, "status": map[string]any{"type": "active", "activeFlags": []any{}}})
	s.notify("turn/started", map[string]any{"threadId": thread, "turn": turn})
	active := &activeTurn{id: turnID}
	s.mu.Lock()
	if s.active == nil {
		s.active = map[string]*activeTurn{}
	}
	s.active[thread] = active
	s.mu.Unlock()
	s.playCase(thread, prompt)
	for _, ev := range []struct {
		method string
		item   map[string]any
	}{{"item/started", user}, {"item/completed", user}, {"item/started", map[string]any{"type": "agentMessage", "id": msgID, "text": "", "phase": "final_answer"}}} {
		s.notify(ev.method, map[string]any{"threadId": thread, "turnId": turnID, "item": ev.item})
	}
	s.notify("item/agentMessage/delta", map[string]any{"threadId": thread, "turnId": turnID, "itemId": msgID, "delta": answer})
	s.notify("item/completed", map[string]any{"threadId": thread, "turnId": turnID, "item": agent})
	s.mu.Lock()
	delete(s.active, thread)
	items := append(append([]any{user}, active.steered...), agent)
	done := map[string]any{"id": turnID, "items": items, "status": "completed", "error": nil}
	if t, ok := s.threads[thread]; ok {
		b, _ := json.Marshal(done)
		t.Turns = append(t.Turns, b)
		s.saveThreads()
	}
	s.mu.Unlock()
	s.notify("thread/status/changed", map[string]any{"threadId": thread, "status": map[string]any{"type": "idle"}})
	s.notify("turn/completed", map[string]any{"threadId": thread, "turn": map[string]any{"id": turnID, "items": []any{}, "status": "completed", "error": nil}})
}

// rateLimitsScript is $FAKECODEX_RATE_LIMITS.
type rateLimitsScript struct {
	// Result, when set, is account/rateLimits/read's whole result (a
	// recorded one), Read left aside.
	Result json.RawMessage   `json:"result"`
	Read   json.RawMessage   `json:"read"`
	Turns  []json.RawMessage `json:"turns"`
}

func rateLimits() rateLimitsScript {
	var rl rateLimitsScript
	_ = json.Unmarshal([]byte(os.Getenv(script.EnvRateLimits)), &rl)
	return rl
}

// rateLimitTurns counts the turns that took a snapshot.
var rateLimitTurns struct {
	sync.Mutex
	n int
}

// nextRateLimits is the snapshot the next turn sends; nil for none.
func (s *server) nextRateLimits() json.RawMessage {
	rl := rateLimits()
	rateLimitTurns.Lock()
	defer rateLimitTurns.Unlock()
	if rateLimitTurns.n >= len(rl.Turns) {
		return nil
	}
	rateLimitTurns.n++
	return rl.Turns[rateLimitTurns.n-1]
}
