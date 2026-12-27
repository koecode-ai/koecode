// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// ServerSlot is the session's process slot the server runs in. The engine
// owns "agent" (the on-demand terminal client) and "shell".
const ServerSlot = agentkit.ServerSlot

// Environment variables `opencode serve` reads (measured with 2.5.1).
const (
	// envPassword is the server's password, which its terminal client
	// reads too; the user is always basicUser.
	envPassword = "OPENCODE_PASSWORD"
	// envLegacyPassword is OpenCode 1's name of it, which 2 still reads:
	// emptied in what the server starts, never set.
	envLegacyPassword = "OPENCODE_SERVER_PASSWORD"
	envConfigContent  = "OPENCODE_CONFIG_CONTENT"
	// envNoClaudeMD turns off OpenCode's CLAUDE.md fallback (a project's,
	// when it has no AGENTS.md, and ~/.claude/CLAUDE.md): set when the
	// engine injected the memory file itself (SessionConfig.
	// InjectedMemory), so it reaches the agent once.
	envNoClaudeMD = "OPENCODE_DISABLE_CLAUDE_CODE_PROMPT"
)

// secretEnv are the server's variables no process it starts gets: its
// password (both names) and the injected config, which carries the user's
// MCP servers' headers.
var secretEnv = []string{envPassword, envLegacyPassword, envConfigContent}

// listening is the server's line on stdout once it listens.
var listening = regexp.MustCompile(`listening on (http://127\.0\.0\.1:[0-9]+)`)

// server is a running `opencode serve` of one session.
type server struct {
	// Server is the piped process (agentkit.StartServer), its environment
	// (Env: the login shell's with the engine's variables) and its stderr.
	*agentkit.Server
	client *client
	// exe is the CLI the server runs, which its terminal client runs too.
	exe string
}

// StartError is a server that did not start: Output is the end of what it
// wrote on stderr.
type StartError = provider.StartError

// startServer runs `opencode serve` in the session's server slot
// (agentkit.StartServer: piped, with the login shell's environment but
// not through the shell, so a profile that prints, reads stdin or execs
// tmux cannot touch it) and waits for the line it prints on stdout once it
// listens, at most StartTimeout. The engine's variables (the credentials,
// the injected config) are set after the login environment is read, so
// the user's profile never sees the password. The server answers from
// that line on: no health request is made.
func (p *Provider) startServer(ctx context.Context, cfg provider.SessionConfig, exe string, config injected) (*server, error) {
	// A new password for one server, never written anywhere.
	password := ids.Token(24)
	opts := p.Opts
	opts.OwnTransport = true
	opts.Listening, opts.ListenOn = listening, agentkit.Stdout
	opts.SetEnv = serverEnv(cfg, password)
	opts.SetEnvFor = func(env []string) []string { return []string{envConfigContent + "=" + string(config.For(env))} }
	// Its bash tool starts commands detached (a group and a session of
	// their own): Piped ends them with the server.
	spec := term.Spec{Path: exe, Args: []string{"serve", "--hostname", "127.0.0.1", "--port", "0"}, Label: "opencode serve"}
	srv, err := agentkit.StartServer(ctx, cfg, opts, spec, Name, slog.Default().With("provider", "opencode"))
	if err != nil {
		return nil, err
	}
	octx, cancel := context.WithTimeout(ctx, p.Opts.StartTimeout)
	defer cancel()
	base, err := srv.Listening(octx)
	if err != nil {
		_ = cfg.Spawner.Close(ServerSlot)
		srv.Release()
		msg := texts.AgentStartFailed(Name, err.Error())
		if errors.Is(octx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			// The start's own bound ran out, not the caller's.
			msg = texts.AgentStartTimeout(Name, p.Opts.StartTimeout, err.Error())
		}
		// What it wrote on stderr, the user's MCP secrets masked: a debug
		// log may print the config it got.
		return nil, &StartError{Message: msg, Output: srv.StderrTail(), Err: err}
	}
	c := &client{Base: base, Password: password, HTTP: p.http}
	return &server{Server: srv, client: c, exe: exe}, nil
}

// serverEnv is what the engine sets in a session's server environment
// (agentkit.ServerOptions.SetEnv) besides the injected config (injected):
// the credentials and, when the engine injected the memory itself,
// envNoClaudeMD.
func serverEnv(cfg provider.SessionConfig, password string) []string {
	set := []string{envPassword + "=" + password, envLegacyPassword + "="}
	if cfg.InjectedMemory != "" {
		set = append(set, envNoClaudeMD+"=1")
	}
	return set
}

// withoutEnv is env without the variables named drop.
func withoutEnv(env []string, drop ...string) []string {
	var out []string
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); !slices.Contains(drop, k) {
			out = append(out, kv)
		}
	}
	return out
}

// newHTTPClient is the provider's HTTP client: no proxy (the servers are
// on loopback) and no overall timeout (the SSE stream is long-lived; every
// other call has its own).
func newHTTPClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &http.Client{Transport: tr}
}
