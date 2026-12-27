// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"log/slog"
	"syscall"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// ServerProcess is what WatchServer sees of a server's process.
// *term.Piped is one; tests give their own.
type ServerProcess interface {
	// Exited is closed once the process ended and was reaped.
	Exited() <-chan struct{}
	// ExitCode is its exit status once Exited: the negative signal number
	// when a signal ended it.
	ExitCode() int
	// Closed tells whether the engine ended it (Close, Kill). The engine
	// marks it before its first signal, so a process that ends after the
	// mark ended as asked.
	Closed() bool
	// Kill ends it now: it is marked closed, then gets SIGKILL as its
	// first signal, so a process that still ran exits killed by SIGKILL
	// (ExitCode -SIGKILL) and one already exiting keeps its own status.
	Kill()
}

// ServerWatch is what WatchServer watches of a session's server, and how
// the session ends its turn when the server is gone.
type ServerWatch struct {
	// Agent is the agent's name, in the error.
	Agent string
	// Proc is the server's process.
	Proc ServerProcess
	// Lost is closed once the engine's connection to the server ended
	// and everything it read was handled (jsonrpc.Conn.Served, OpenCode's
	// event stream after its first event); nil for a server whose
	// connection ends only with its process (Codex over stdio).
	Lost <-chan struct{}
	// Served, set when the connection is the process's own stdio (ACP,
	// Codex over stdio), is closed once everything read from it was handled
	// (jsonrpc.Conn.Served). The process's exit can be seen while what it
	// wrote last (a prompt's answer, the reply's end) is still read and
	// handed: after the exit the watch waits for Served too, so it acts
	// only after all of it was handled. Its end follows the exit: the
	// pipes close once the process tree is gone (term.Piped ends the tree
	// at the leader's exit).
	Served <-chan struct{}
	// Retired, when not nil, is closed by a session that replaces its
	// server while it stays open (an ACP agent restarted): the watch then
	// ends without reporting anything or closing Done, also when the
	// server ends afterwards. The session retires a server only while
	// neither its process nor its connection ended (it reads both under
	// the lock it retires under), so either the watch reports an end or
	// the server was retired, never both.
	Retired <-chan struct{}
	// End ends the session's turn with failure, the error the server's end
	// is reported with, under the mapper's lock: Turn.ServerEnded, with the
	// provider's own closing events (the requests nobody can answer any
	// more) before failure. Its events are handed in their order.
	End func(failure provider.Event) []provider.Event
	// Stderr, when not nil, is the end of what the server wrote, for the
	// log.
	Stderr func() string
	// Log is the session's log; nil is slog's default.
	Log *slog.Logger
}

// WatchServer ends the session when its server is gone, the one outcome
// every provider with a server of its own shares. How it is gone is told
// by the process's exit (serverOutcome), never by how long one waited:
//
//   - the process ended by itself: the turn ends with an error item with
//     its exit status (ServerExited), then Done, as when a `claude` exits;
//   - the connection to it ended while the process runs (lost): the turn
//     ends with agent_server_disconnected, the server's slot is closed (the
//     session cannot reach it, so it is stopped), then Done. Nothing
//     reconnects, retries or reads the state back: reopening the session
//     starts a new server, which resumes the conversation;
//   - the engine closed it (the session's stop closes its owner's
//     processes before the provider session), or the session is closing:
//     no error.
//
// Either way the turn ends through w.End, so the replies are handed with
// what came, the error follows, and the tools left open, the subagents
// still running and the turn's end come after it. It returns once the
// server is gone, retired, or the session is closing.
func (s *ServerSession) WatchServer(w ServerWatch) {
	end, code := serverOutcome(w.Proc, w.Lost, w.Served, w.Retired, s.Closing())
	if end == serverRetired {
		return
	}
	select {
	case <-s.Closing():
		// Closing: what ended the server (or its connection) was the
		// session's own stop.
		s.Ended()
		return
	default:
	}
	select {
	case <-w.Retired:
		// Retired before it ended: the session stopped it to replace it.
		return
	default:
	}
	if end == serverClosed {
		s.Ended()
		return
	}
	log := w.Log
	if log == nil {
		log = slog.Default()
	}
	stderr := ""
	if w.Stderr != nil {
		stderr = w.Stderr()
	}
	var failure provider.Event
	if end == serverLost {
		log.Warn("the connection to the agent's server was lost; stopping it", "server", w.Agent, "stderr", stderr)
		failure = provider.Event{Kind: provider.EvFailed, Error: texts.AgentServerDisconnected(w.Agent), AgentSessionID: s.AgentSessionID()}
	} else {
		log.Warn("the agent's server ended", "server", w.Agent, "exit", code, "stderr", stderr)
		failure = s.ServerExited(w.Agent, code)
	}
	for _, ev := range w.End(failure) {
		s.Emit(ev)
	}
	if end == serverLost {
		_ = s.Cfg.Spawner.Close(ServerSlot)
	}
	s.Ended()
}

// serverEnd is how a session's server is gone (serverOutcome).
type serverEnd int

const (
	// serverRetired: the server was retired, or the session closes,
	// before it ended; nothing is reported.
	serverRetired serverEnd = iota
	// serverClosed: the engine ended it; no error.
	serverClosed
	// serverExited: the process ended by itself, with its exit status.
	serverExited
	// serverLost: the connection ended while the process ran; the process
	// was killed.
	serverLost
)

// killedStatus is the exit status of a process SIGKILL ended
// (ServerProcess.ExitCode).
const killedStatus = -int(syscall.SIGKILL)

// serverOutcome waits until the server is gone and tells how. This is the
// one place that tells a lost connection from a server that died.
//
// A process that dies closes its sockets during its exit, before it is
// reaped, so its connection's end can be read before its exit is seen,
// and no wait for the exit tells the two apart. What the process's exit
// tells for certain is what ended it:
//
//  1. its exit comes first: it ended by itself, with its status, unless
//     the engine had closed it (Closed);
//  2. the connection ends first and the engine had closed the process
//     (it marks it before its first signal), or the session is closing:
//     ended as asked;
//  3. the connection ends first otherwise: the process is killed now
//     (Kill, SIGKILL first) and its exit, which SIGKILL makes certain,
//     decides. Killed by SIGKILL, it still ran: the connection was lost.
//     Any other status is the one it was already exiting with: it ended
//     by itself. (An outside SIGKILL that lands between the connection's
//     end and the engine's is taken for a lost connection: either way the
//     server is gone.)
//
// A process the engine stopped is therefore never reported as ending by
// itself. A nil conn is a server whose connection ends only with its
// process: its exit alone counts.
//
// served (ServerWatch.Served), when not nil, is waited for once the exit
// is seen, whichever came first: the outcome is decided by the same rules,
// but only after everything the server wrote was handled.
func serverOutcome(p ServerProcess, conn, served, retired, closing <-chan struct{}) (serverEnd, int) {
	end, code := firstEnd(p, conn, retired, closing)
	if end == serverRetired || served == nil {
		return end, code
	}
	select {
	case <-served:
	case <-retired:
		return serverRetired, 0
	case <-closing:
		return serverRetired, 0
	}
	return end, code
}

// firstEnd is serverOutcome's rules: how the server is gone, told by what
// ended first and by its process's exit.
func firstEnd(p ServerProcess, conn, retired, closing <-chan struct{}) (serverEnd, int) {
	select {
	case <-p.Exited():
		if p.Closed() {
			return serverClosed, 0
		}
		return serverExited, p.ExitCode()
	case <-conn:
	case <-retired:
		return serverRetired, 0
	case <-closing:
		return serverRetired, 0
	}
	select {
	case <-closing:
		// The session's stop ended the connection; it closes the server.
		return serverClosed, 0
	default:
	}
	if p.Closed() {
		return serverClosed, 0
	}
	// Kill returns once the whole tree is gone; the exit, which comes
	// first, decides.
	go p.Kill()
	<-p.Exited()
	if code := p.ExitCode(); code != killedStatus {
		return serverExited, code
	}
	return serverLost, 0
}

// ServerEnded is the end of the turn when the session's server is gone
// (ServerWatch.End): the turn ends through End with closing's events and
// then failure in its closing slot, and end as its end. With no turn open,
// the replies still open (none, as a rule), closing's events and failure.
func (t *Turn[D]) ServerEnded(closing []provider.Event, failure, end provider.Event) []provider.Event {
	evs := append(closing, failure)
	if out := t.End(func() []provider.Event { return evs }, end); out != nil {
		return out
	}
	return append(append(t.Replies.CloseAll(), evs...), t.CloseChildrenAndTools()...)
}
