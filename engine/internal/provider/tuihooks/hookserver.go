// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
)

// hookPathPrefix is the route of every session's hooks: /hook/<secret>.
const hookPathPrefix = "/hook/"

// maxHookBody bounds a hook body: PostToolUse carries whole files and
// images, so it is generous.
const maxHookBody = 64 << 20

// HookServer receives the hooks of every session of the engine on
// 127.0.0.1 at a random port. Each session has its own secret path; a POST
// to an unknown secret gets 404, and a hook whose session_id is not the
// owner's conversation is dropped.
type HookServer struct {
	ln  net.Listener
	srv *http.Server

	mu     sync.Mutex
	routes map[string]*HookRoute
	done   chan struct{}
}

// HookSink receives the accepted hooks of one session, in arrival order. It
// is called on the HTTP handler, before the hook is answered: it must not
// block.
type HookSink func(HookEvent)

// SideHandler takes a POST to one of a route's side paths
// (/hook/<secret>/<name>), data the agent sends besides its hooks. It is
// given the conversation the route accepts now, to drop another
// conversation's data as hooks are; an error answers 400. Like a HookSink,
// it runs on the HTTP handler and must not block.
type SideHandler func(conversation string, body []byte) error

// HookRoute is one session's registration on the server.
type HookRoute struct {
	server    *HookServer
	secret    string
	sessionID string
	host      provider.Host
	answers   Answers
	sink      HookSink
	side      map[string]SideHandler
	inTurn    func(HookEvent) string
	queued    func(HookEvent) bool
	filter    *sessionFilter

	// mu serialises the hooks of the session: filter, sink and answer.
	mu sync.Mutex
}

// StartHookServer listens on 127.0.0.1 at a port the system picks.
func StartHookServer() (*HookServer, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &HookServer{ln: ln, routes: make(map[string]*HookRoute), done: make(chan struct{})}
	s.srv = &http.Server{
		Handler:           http.HandlerFunc(s.serveHTTP),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		defer close(s.done)
		_ = s.srv.Serve(ln)
	}()
	return s, nil
}

// Port is the port the server listens on.
func (s *HookServer) Port() int { return s.ln.Addr().(*net.TCPAddr).Port }

// Close stops the server; routes stop receiving.
func (s *HookServer) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := s.srv.Shutdown(ctx)
	if err != nil {
		err = s.srv.Close()
	}
	<-s.done
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// HookRouteConfig registers a session on the server.
type HookRouteConfig struct {
	// SessionID is the engine's session id, passed to the Host.
	SessionID string
	// AgentSessionID is the conversation the session owns (the id the
	// agent was started with), "" to take the first SessionStart's.
	AgentSessionID string
	// Cwd is the session's working directory, for in-place restarts.
	Cwd string
	// Restarts is the agent's in-place restart rule; none adopts no
	// restart.
	Restarts Restarts
	// Host answers UserPromptSubmit and PreToolUse; nil is provider.AllowAll.
	Host provider.Host
	// Answers is how the agent's hooks read for the host's answers.
	Answers Answers
	// Sink receives the accepted hooks; nil drops them.
	Sink HookSink
	// Side names the route's side paths and their handlers; a POST to a
	// side path not named gets 404.
	Side map[string]SideHandler
	// InTurn, when set, is asked after Sink for each accepted hook with no
	// answer of its own: the additionalContext of a message of the
	// engine's for the running turn, "" for none. It must not block.
	InTurn func(HookEvent) string
	// Queued, when set, is asked for each accepted UserPromptSubmit before
	// its answer: true for a prompt the agent only queues for a turn of its
	// own to come (PromptTurns.Queued). The hook then gets no answer and
	// takes no record of the engine's, so the hook of that turn finds it;
	// it goes to Sink marked (HookEvent.Queued). It must not block.
	Queued func(HookEvent) bool
}

// Register adds a session with a fresh secret path.
func (s *HookServer) Register(cfg HookRouteConfig) (*HookRoute, error) {
	// 256 random bits: whoever knows the path can post the session's hooks.
	secret := ids.Token(32)
	host := cfg.Host
	if host == nil {
		host = provider.AllowAll{}
	}
	r := &HookRoute{
		server:    s,
		secret:    secret,
		sessionID: cfg.SessionID,
		host:      host,
		answers:   cfg.Answers,
		sink:      cfg.Sink,
		side:      cfg.Side,
		inTurn:    cfg.InTurn,
		queued:    cfg.Queued,
		filter:    newSessionFilter(cfg.AgentSessionID, cfg.Cwd, cfg.Restarts),
	}
	s.mu.Lock()
	s.routes[secret] = r
	s.mu.Unlock()
	return r, nil
}

// URL is the address the session's hooks POST to; a side path is URL
// followed by "/" and its name.
func (r *HookRoute) URL() string {
	return "http://127.0.0.1:" + strconv.Itoa(r.server.Port()) + hookPathPrefix + r.secret
}

// AgentSessionID is the conversation the route accepts now (it changes on
// an in-place restart).
func (r *HookRoute) AgentSessionID() string { return r.filter.current() }

// Unregister removes the route: its secret gets 404 from then on.
func (r *HookRoute) Unregister() {
	r.server.mu.Lock()
	delete(r.server.routes, r.secret)
	r.server.mu.Unlock()
}

// errNoSide is a side path the route does not have.
var errNoSide = errors.New("tuihooks: no such side path")

// Side hands body to the side handler name, with the conversation the
// route accepts now, as a POST to that side path does.
func (r *HookRoute) Side(name string, body []byte) error {
	h := r.side[name]
	if h == nil {
		return errNoSide
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return h(r.filter.current(), body)
}

func (s *HookServer) serveHTTP(w http.ResponseWriter, req *http.Request) {
	secret, ok := strings.CutPrefix(req.URL.Path, hookPathPrefix)
	secret, side, isSide := strings.Cut(secret, "/")
	if !ok || secret == "" {
		http.NotFound(w, req)
		return
	}
	s.mu.Lock()
	route := s.routes[secret]
	s.mu.Unlock()
	if route == nil || (isSide && route.side[side] == nil) {
		http.NotFound(w, req)
		return
	}
	if req.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, maxHookBody+1))
	if err != nil || len(body) > maxHookBody {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	if isSide {
		if err := route.Side(side, body); err != nil {
			http.Error(w, "bad "+side, http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	answer, err := route.handle(body)
	if err != nil {
		http.Error(w, "bad hook", http.StatusBadRequest)
		return
	}
	if answer == nil {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(answer)
}

// handle filters, delivers and answers one hook body. A hook of another
// conversation is answered with an empty 200 (so the CLI does not report a
// hook error) and goes nowhere.
func (r *HookRoute) handle(body []byte) ([]byte, error) {
	decode := r.answers.Decode
	if decode == nil {
		decode = ParseHookEvent
	}
	ev, err := decode(body)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.filter.accept(ev) {
		return nil, nil
	}
	if r.answers.ToolName != nil {
		ev.ToolName = r.answers.ToolName(ev.ToolName)
	}
	if ev.HookEventName == "UserPromptSubmit" && r.queued != nil && r.queued(ev) {
		// A prompt the agent only queues: its own turn's hook answers it.
		ev.Queued = true
		if r.sink != nil {
			r.sink(ev)
		}
		return nil, nil
	}
	// The answer is worked out first: for a prompt, it is where the engine
	// says which message of its own the prompt is (MessageID), which the
	// sink's events carry. Every part goes into one answer.
	out, pc := hookResponse(r.host, r.sessionID, ev, r.answers)
	ev.MessageID = pc.MessageID
	if r.sink != nil {
		r.sink(ev)
	}
	if out.AdditionalContext == "" && r.inTurn != nil {
		// After the sink: the hook's own events come before the message's.
		out.AdditionalContext = r.inTurn(ev)
	}
	if encode := r.answers.Encode; encode != nil {
		return encode(ev, out.AdditionalContext, out.PermissionDecision, out.PermissionDecisionReason)
	}
	return out.body(), nil
}
