// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Server is a running agent server of one session, spoken to with
// JSON-RPC over its stdio (an ACP agent) or a connection of its own
// (ServerOptions.OwnTransport: Codex's socket).
type Server struct {
	Proc *term.Piped
	Conn *jsonrpc.Conn
	// Env is the environment the server runs with (ServerEnv), for the
	// programs the provider starts beside it (an agent terminal).
	Env []string
	// Transport, when set, is the connection of an OwnTransport server,
	// closed by Release.
	Transport io.Closer

	// stderr keeps the end of what the server wrote on stderr; logged is
	// closed once all of it was read.
	stderr Tail
	logged chan struct{}
	// listen is the wait for the listening line (ServerOptions.Listening),
	// nil without one.
	listen *listenLine
	// secrets masks the session's MCP servers' secrets in what is logged
	// or shown of its stderr (provider.MCPSecrets); nil for none.
	secrets  *strings.Replacer
	released sync.Once
}

// StartServer runs spec (its Env and Dir set here) in the session's server
// slot, with pipes (stdin for the engine's messages and stdout for the
// server's, unless opts.OwnTransport; stderr for its logs, read and logged
// from the start, so that a server that fails before it can be spoken to
// leaves its reason and never blocks on a full pipe). It runs with the
// user's login shell's environment (term.LoginEnv) plus opts.Env, and then
// opts.SetEnv, which replaces what it names and which the shell never
// sees, so the server and the commands it runs see the user's PATH and
// keys, as Claude Code's do through that shell. It never runs through the
// shell itself, whose profile could print over the output, read its stdin
// (the protocol: the first message would be swallowed) or exec tmux in
// its place. When the shell cannot tell its environment, the engine's is
// used. With opts.Listening, Server.Listening gives the address the server
// prints once it listens, matched on the stream as the stream is read:
// nothing is polled, and the caller bounds the wait (StartTimeout). The
// slot is the session's: the host records the process and ends it, and
// what it started, with the session. agent names the agent in the error.
func StartServer(ctx context.Context, cfg provider.SessionConfig, opts ServerOptions, spec term.Spec, agent string, log *slog.Logger) (*Server, error) {
	return StartServerIn(ctx, cfg, opts, spec, ServerSlot, agent, log)
}

// StartServerIn is StartServer in another slot of the session: a second
// server for a while (an ACP agent that reads a conversation's history
// while the session's own runs).
func StartServerIn(ctx context.Context, cfg provider.SessionConfig, opts ServerOptions, spec term.Spec, slot, agent string, log *slog.Logger) (*Server, error) {
	spec.Dir, spec.Env, spec.Stdin = cfg.Cwd, ServerEnv(ctx, cfg, opts, agent, log), !opts.OwnTransport
	proc, err := cfg.Spawner.StartPiped(slot, spec)
	if err != nil {
		// A binary not there, or that cannot be executed, is told apart
		// (provider.ExecError) from any other error of the start.
		return nil, &provider.StartError{Message: texts.AgentStartFailed(agent, err.Error()), Err: provider.ExecError(agent, spec.Dir, err)}
	}
	s := &Server{Proc: proc, Env: spec.Env, logged: make(chan struct{}), secrets: provider.MCPSecrets(cfg.MCPServers)}
	name := strings.ToLower(agent)
	if slot != ServerSlot {
		name += " " + slot
	}
	// Each stream's reader hands the listening line's stream, line by
	// line, to its wait, and tells it when the stream ended.
	var onStderr, onStdout func(string)
	if opts.Listening != nil {
		s.listen = newListenLine(opts.Listening)
		// The port it listens on is the engine's while it lives.
		s.listen.heardAt = func(addr string) { keepPort(loopback.EngineReserved, addr, proc.Exited()) }
		if opts.ListenOn == Stdout && opts.OwnTransport {
			onStdout = s.listen.line
		} else {
			onStderr = s.listen.line
		}
	}
	go func() {
		defer close(s.logged)
		if onStderr != nil {
			defer s.listen.end()
		}
		jsonrpc.LogLinesTo(io.TeeReader(proc.Stderr(), &s.stderr), log, name+" stderr", s.secrets, onStderr)
	}()
	if opts.OwnTransport {
		go func() {
			if onStdout != nil {
				defer s.listen.end()
			}
			jsonrpc.LogLinesTo(proc.Stdout(), log, name+" stdout", s.secrets, onStdout)
		}()
	}
	return s, nil
}

// ServerEnv is the environment a server of the session runs with (and the
// commands it asks the engine to run): the user's login shell's, in the
// session's folder, plus opts.Env; the engine's plus opts.Env when the
// shell cannot tell it (logged, naming agent). Then, unseen by the shell,
// the session's own cfg.Env and cfg.PathPrepend first in PATH (a plan
// agent's job), and last opts.SetEnv, the provider's, with what
// opts.SetEnvFor gives from the environment so far, each replacing the
// variables it names.
func ServerEnv(ctx context.Context, cfg provider.SessionConfig, opts ServerOptions, agent string, log *slog.Logger) []string {
	env := append(append([]string(nil), os.Environ()...), opts.Env...)
	lctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	login, err := term.LoginEnv(lctx, opts.Shell, cfg.Cwd, env)
	cancel()
	if err != nil {
		log.Warn("the login shell's environment could not be read, the engine's is used", "agent", agent, "err", err)
		login = env
	}
	login = platform.ReplaceEnv(login, cfg.Env...)
	if len(cfg.PathPrepend) > 0 {
		path := slices.Clone(cfg.PathPrepend)
		if p := platform.EnvValue(login, "PATH"); p != "" {
			path = append(path, p)
		}
		login = platform.ReplaceEnv(login, "PATH="+strings.Join(path, string(os.PathListSeparator)))
	}
	set := opts.SetEnv
	if opts.SetEnvFor != nil {
		set = append(slices.Clone(set), opts.SetEnvFor(login)...)
	}
	return platform.ReplaceEnv(login, set...)
}

// Connect starts the JSON-RPC connection over the server's stdio (opts:
// its Handler, Logger, Name and Version). Its stderr is logged from the
// start (StartServer), each line prefixed with the agent's name, the
// user's MCP secrets masked (a server's debug log may print the config it
// got).
func (s *Server) Connect(opts jsonrpc.Options) *jsonrpc.Conn {
	return s.ConnectStream(s.Proc.Stdout(), s.Proc.Stdin(), opts)
}

// ConnectStream is Connect over another stream than the server's stdio
// (r and w: one JSON-RPC message a line, such as Codex's socket through
// jsonrpc.WSStream).
func (s *Server) ConnectStream(r io.Reader, w io.Writer, opts jsonrpc.Options) *jsonrpc.Conn {
	s.Conn = jsonrpc.New(r, w, opts)
	return s.Conn
}

// Release closes the server's Transport, once; the process is the slot's,
// ended by the session (ServerSession.Close).
func (s *Server) Release() {
	if s == nil {
		return
	}
	s.released.Do(func() {
		if s.Transport != nil {
			_ = s.Transport.Close()
		}
	})
}

// stderrWait bounds the wait for the rest of a server's stderr once it
// ended or failed to open.
const stderrWait = 500 * time.Millisecond

// StderrTail is the end of what the server wrote on stderr, once the rest
// of it was read (a failed start's error and the log of a server that
// ended carry its last lines), or stderrWait passed (a child of the server
// may hold stderr open).
func (s *Server) StderrTail() string {
	if s.logged != nil {
		select {
		case <-s.logged:
		case <-time.After(stderrWait):
		}
	}
	return provider.Redact(s.secrets, s.stderr.String())
}
