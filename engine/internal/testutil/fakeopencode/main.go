// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command fakeopencode is the test double of OpenCode 2's `opencode serve`
// (the version of its recordings, which `--version` and GET /api/info
// report): it listens on 127.0.0.1 like the real server, prints its
// «listening on» line, asks for the password of OPENCODE_PASSWORD (user
// "opencode"), reads OPENCODE_CONFIG_CONTENT and starts the local MCP
// servers it names as its children. It serves the /api routes the provider
// uses and logs every request it gets to $FAKEOPENCODE_LOG (JSON lines,
// see script.Request), so tests check what the provider sent.
//
// $FAKEOPENCODE_VERSION replaces the version it reports (a CLI too old).
//
// $FAKEOPENCODE_MODE changes how it starts: "fail" prints an error and
// exits 1, "silent" never says where it listens, "session-error" answers
// GET /api/session/:id with 500.
//
// $FAKEOPENCODE_DETACHED names a file for the pid of a `sleep` it starts
// detached (its own process group and session), as OpenCode's shell tool
// starts commands.
//
// $FAKEOPENCODE_SLOW_MESSAGES (a Go duration) delays the answers of GET
// /api/session/:id/message.
//
// $FAKEOPENCODE_RECORDING names a recording of the real server (package
// recordings) to replay: see replay. $FAKEOPENCODE_PACE (a Go duration)
// spaces its events. GET /api/event sends server.connected, the replayed
// events and a heartbeat.
//
// Its sessions are kept in $XDG_DATA_HOME/fakeopencode/sessions.json, and
// the messages a replay gave a session in .../messages/<id>.json, so a new
// server of the same data folder resumes them with their history, as the
// real one does.
//
// `fakeopencode --server <url>` is the double of the terminal client
// (attach.go). With $FAKEKIT_TURN_CASES, a prompt a case matches plays it
// first (fakekit.PlayTurn: a plan agent that writes its files and calls its
// KoeCode tools), then ends as an echoed one. With
// $FAKEOPENCODE_ECHO_PROMPTS set, a prompt no recording plays gets the
// events of a delivered user message with its text and an execution that
// succeeds.
//
// POST script.CutEventsPath answers, then ends every /api/event stream (a
// dropped connection) and, with ?refuse=<duration>, answers /api/event
// with 503 for that long.
package main

import (
	"crypto/subtle"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testguard"
	"koecode.ai/engine/internal/testutil/fakekit"
	"koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

func main() {
	testguard.Fake()
	args := os.Args[1:]
	switch {
	case slices.Contains(args, "--version") || slices.Contains(args, "-v"):
		fmt.Printf("opencode v%s\n", version())
		return
	case slices.Contains(args, "--server"):
		runAttach(args)
		return
	case len(args) == 0 || args[0] != "serve":
		fakekit.Exit(2, "fakeopencode: only `serve`, `--server` and `--version` are supported")
	}
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	hostname := fs.String("hostname", "127.0.0.1", "")
	port := fs.Int("port", 0, "")
	_ = fs.Parse(args[1:])

	mode := os.Getenv(script.EnvMode)
	switch mode {
	case script.ModeFail:
		fmt.Fprintln(os.Stderr, "Error: Unexpected error, check log file for more details")
		fakekit.Exit(1, "SQLiteError: no such table: session")
	case script.ModeSilent:
		time.Sleep(time.Hour)
		os.Exit(1)
	}

	s := newServer(mode)
	rec, err := fakekit.FromEnv(script.EnvRecording, recordings.Load)
	if err != nil {
		fakekit.Exit(1, "fakeopencode:", err)
	}
	if rec != nil {
		s.replay = newReplay(rec, s.bus, s.storeMessages)
	}
	s.startMCP()
	startDetached(os.Getenv(script.EnvDetached))
	ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", *hostname, *port))
	if err != nil {
		fakekit.Exit(1, "fakeopencode:", err)
	}
	fmt.Printf("opencode server listening on http://%s\n", ln.Addr())
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(ln); err != nil {
		fakekit.Exit(1, "fakeopencode:", err)
	}
}

// version is the OpenCode version the fake reports: $FAKEOPENCODE_VERSION,
// else its recordings'.
func version() string {
	if v := os.Getenv(script.EnvVersion); v != "" {
		return v
	}
	return recordings.Version()
}

// user is the user of OpenCode 2's Basic auth.
const user = "opencode"

type server struct {
	mode     string
	password string
	config   map[string]any
	dataFile string
	logPath  string
	bus      *bus
	replay   *replay

	mu       sync.Mutex
	sessions map[string]script.Session
	nextID   int
	// refuseUntil: /api/event answers 503 until then (script.CutEventsPath).
	refuseUntil time.Time
}

func newServer(mode string) *server {
	s := &server{
		mode:     mode,
		password: os.Getenv("OPENCODE_PASSWORD"),
		config:   map[string]any{},
		logPath:  os.Getenv(script.EnvLog),
		sessions: map[string]script.Session{},
	}
	if s.password == "" {
		// OpenCode 1's name of it, which 2 still reads.
		s.password = os.Getenv("OPENCODE_SERVER_PASSWORD")
	}
	pace, _ := time.ParseDuration(os.Getenv(script.EnvPace))
	s.bus = newBus(pace)
	if c := os.Getenv("OPENCODE_CONFIG_CONTENT"); c != "" {
		if err := json.Unmarshal([]byte(c), &s.config); err != nil {
			fakekit.Exit(1, "fakeopencode: OPENCODE_CONFIG_CONTENT:", err)
		}
		if s.logPath != "" {
			// The last server's config, for the tests (script.ReadConfig).
			_ = os.WriteFile(script.ConfigPath(s.logPath), []byte(c), 0o600)
		}
	}
	if data := os.Getenv("XDG_DATA_HOME"); data != "" {
		s.dataFile = filepath.Join(data, "fakeopencode", "sessions.json")
		if b, err := os.ReadFile(s.dataFile); err == nil {
			_ = json.Unmarshal(b, &s.sessions)
		}
	}
	s.nextID = len(s.sessions) + 1
	return s
}

// mcpServers are the enabled local MCP servers of the config
// (mcp.servers), by name.
func (s *server) mcpServers() map[string]fakekit.MCPServer {
	out := map[string]fakekit.MCPServer{}
	mcp, _ := s.config["mcp"].(map[string]any)
	servers, _ := mcp["servers"].(map[string]any)
	for name, v := range servers {
		def, _ := v.(map[string]any)
		if def["type"] != "local" || def["disabled"] == true {
			continue
		}
		raw, _ := def["command"].([]any)
		var argv []string
		for _, a := range raw {
			if str, ok := a.(string); ok {
				argv = append(argv, str)
			}
		}
		if len(argv) == 0 {
			continue
		}
		srv := fakekit.MCPServer{Command: argv[0], Args: argv[1:], Env: map[string]string{}}
		if env, ok := def["environment"].(map[string]any); ok {
			for k, v := range env {
				srv.Env[k] = fmt.Sprint(v)
			}
		}
		out[name] = srv
	}
	return out
}

// startMCP starts every enabled local MCP server of the config as a child,
// as the real server does (the `koecode mcp` shim).
func (s *server) startMCP() {
	for _, srv := range s.mcpServers() {
		cmd := exec.Command(srv.Command, srv.Args...)
		cmd.Env = os.Environ()
		for k, v := range srv.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		cmd.Stdin, _ = os.Open(os.DevNull)
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "fakeopencode: mcp:", err)
			continue
		}
		// Reaped when it ends, as the real server does: no zombie stays
		// behind while the server runs.
		go func() { _ = cmd.Wait() }()
	}
}

// startDetached starts a long `sleep` in a process group and session of its
// own, as OpenCode's shell tool starts a command, and writes its pid to
// pidFile ("": none).
func startDetached(pidFile string) {
	if pidFile == "" {
		return
	}
	cmd := exec.Command("sleep", "300")
	if _, err := platform.StartTree(cmd, platform.TreeSpec{Outlive: true}, nil); err != nil {
		fmt.Fprintln(os.Stderr, "fakeopencode: detached:", err)
		return
	}
	_ = os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o600)
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if s.password != "" {
		u, p, ok := r.BasicAuth()
		if !ok || subtle.ConstantTimeCompare([]byte(u), []byte(user)) != 1 || subtle.ConstantTimeCompare([]byte(p), []byte(s.password)) != 1 {
			s.log(r, body, http.StatusUnauthorized)
			w.Header().Set("WWW-Authenticate", `Basic realm="opencode"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/event" {
		s.mu.Lock()
		refused := time.Now().Before(s.refuseUntil)
		s.mu.Unlock()
		if refused {
			s.log(r, body, http.StatusServiceUnavailable)
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		s.log(r, body, http.StatusOK)
		s.serveEvents(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == script.CutEventsPath {
		refuse, _ := time.ParseDuration(r.URL.Query().Get("refuse"))
		s.mu.Lock()
		s.refuseUntil = time.Now().Add(refuse)
		s.mu.Unlock()
		// The answer goes out before the streams end: the engine stops
		// the server as soon as its stream ends, which may be before a
		// later answer is written.
		s.log(r, body, http.StatusNoContent)
		w.WriteHeader(http.StatusNoContent)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		s.bus.cut()
		return
	}
	if _, rest, ok := sessionRoute(r.URL.Path); ok && r.Method == http.MethodGet && rest == "message" {
		if d, err := time.ParseDuration(os.Getenv(script.EnvSlowMessages)); err == nil {
			time.Sleep(d)
		}
	}
	status := s.route(w, r, body)
	s.log(r, body, status)
}

// sessionRoute splits /api/session/:id/<rest> ("" for the session itself).
func sessionRoute(path string) (id, rest string, ok bool) {
	tail, found := strings.CutPrefix(path, "/api/session/")
	if !found || tail == "" {
		return "", "", false
	}
	id, rest, _ = strings.Cut(tail, "/")
	return id, rest, true
}

// route answers one authenticated request and returns its status.
func (s *server) route(w http.ResponseWriter, r *http.Request, body []byte) int {
	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/api/info":
		return reply(w, map[string]any{"version": version()})
	case r.Method == http.MethodPost && path == "/api/session":
		var req struct {
			Title    string `json:"title"`
			ParentID string `json:"parentID"`
			Agent    string `json:"agent"`
			Location struct {
				Directory string `json:"directory"`
			} `json:"location"`
		}
		_ = json.Unmarshal(body, &req)
		sess := s.create(req.Title, req.ParentID, req.Agent, req.Location.Directory)
		status := reply(w, sessionInfo(sess))
		if s.replay != nil {
			s.replay.created(sess)
		} else {
			// As the real server, which a replay plays as recorded.
			s.publishCreated(sess)
		}
		return status
	}
	if s.replay != nil {
		if status, ok := s.replay.handle(w, r, body, s.directoryOf); ok {
			return status
		}
	}
	if id, rest, ok := sessionRoute(path); ok && r.Method == http.MethodPost && rest == "prompt" {
		return reply(w, s.echoPrompt(id, body))
	}
	if status, ok := s.storedMessages(w, r); ok {
		return status
	}
	if status, ok := defaultReply(w, r); ok {
		return status
	}
	if id, rest, ok := sessionRoute(path); ok && r.Method == http.MethodGet && rest == "" {
		if s.mode == script.ModeSessionError {
			http.Error(w, `{"_tag":"UnknownError"}`, http.StatusInternalServerError)
			return http.StatusInternalServerError
		}
		s.mu.Lock()
		sess, found := s.sessions[id]
		s.mu.Unlock()
		if !found {
			http.Error(w, `{"_tag":"SessionNotFoundError","sessionID":"`+id+`"}`, http.StatusNotFound)
			return http.StatusNotFound
		}
		return reply(w, sessionInfo(sess))
	}
	http.NotFound(w, r)
	return http.StatusNotFound
}

// publishCreated publishes session.created for sess, as OpenCode 2's
// server does for every session it creates.
func (s *server) publishCreated(sess script.Session) {
	data := map[string]any{"sessionID": sess.ID, "location": map[string]any{"directory": sess.Directory}}
	if sess.ParentID != "" {
		data["parentID"] = sess.ParentID
	}
	if sess.Agent != "" {
		data["agent"] = sess.Agent
	}
	b, _ := json.Marshal(map[string]any{"id": "evt_fakecreated" + sess.ID, "type": "session.created", "data": data})
	s.bus.publish(b)
}

// sessionInfo is a session as OpenCode 2's API gives it.
func sessionInfo(s script.Session) map[string]any {
	info := map[string]any{"id": s.ID, "title": s.Title, "location": map[string]any{"directory": s.Directory}}
	if s.ParentID != "" {
		info["parentID"] = s.ParentID
	}
	if s.Agent != "" {
		info["agent"] = s.Agent
	}
	return info
}

// messagesFile is where a session's messages are kept, "" without a data
// folder.
func (s *server) messagesFile(id string) string {
	if s.dataFile == "" || id == "" || strings.ContainsAny(id, "/.") {
		return ""
	}
	return filepath.Join(filepath.Dir(s.dataFile), "messages", id+".json")
}

// storeMessages keeps the messages a replay gave session id (a page of
// GET …/message), so a new server of the same data folder has the
// history, as the real one does.
func (s *server) storeMessages(id string, data []byte) {
	if f := s.messagesFile(id); f != "" {
		testguard.Write(f)
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err == nil {
			_ = os.WriteFile(f, data, 0o600)
		}
	}
}

// storedMessages answers GET /api/session/:id/message from the kept
// messages: the whole page on the first request, an empty one after (a
// cursor).
func (s *server) storedMessages(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, rest, ok := sessionRoute(r.URL.Path)
	if r.Method != http.MethodGet || !ok || rest != "message" {
		return 0, false
	}
	if r.URL.Query().Get("cursor") != "" {
		return reply(w, []any{}), true
	}
	data, err := os.ReadFile(s.messagesFile(id))
	if err != nil {
		return 0, false
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
	return http.StatusOK, true
}

// directoryOf is the folder of one of the fake's sessions, "" if unknown.
func (s *server) directoryOf(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id].Directory
}

func (s *server) create(title, parentID, agent, dir string) script.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if dir == "" {
		dir, _ = os.Getwd()
	}
	sess := script.Session{ID: fmt.Sprintf("ses_fake%04d%d", s.nextID, os.Getpid()), ParentID: parentID, Title: title, Agent: agent, Directory: dir}
	s.nextID++
	s.sessions[sess.ID] = sess
	if s.dataFile != "" {
		testguard.Write(s.dataFile)
		if err := os.MkdirAll(filepath.Dir(s.dataFile), 0o700); err == nil {
			b, _ := json.Marshal(s.sessions)
			_ = os.WriteFile(s.dataFile, b, 0o600)
		}
	}
	return sess
}

// reply answers v in OpenCode 2's envelope ({"data": v}; a list with an
// empty cursor).
func reply(w http.ResponseWriter, v any) int {
	w.Header().Set("Content-Type", "application/json")
	env := map[string]any{"data": v}
	if _, list := v.([]any); list {
		env["cursor"] = map[string]any{"previous": nil, "next": nil}
	}
	_ = json.NewEncoder(w).Encode(env)
	return http.StatusOK
}

// log appends the request to $FAKEOPENCODE_LOG.
func (s *server) log(r *http.Request, body []byte, status int) {
	if s.logPath == "" {
		return
	}
	req := script.Request{Method: r.Method, Host: r.Host, Path: r.URL.Path, Query: r.URL.RawQuery, Status: status, Time: time.Now().UnixNano()}
	if json.Valid(body) {
		req.Body = json.RawMessage(body)
	}
	_ = fakekit.AppendJSON(s.logPath, req)
}
