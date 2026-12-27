// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
)

// The agent terminal of a Codex session is `codex resume --remote
// ws://127.0.0.1:<port> <thread>`, the TUI joined to the session's own
// server with the session's token (endpoint.go), started by the engine while somebody watches it
// (provider.TerminalOnDemand) and stopped when the last viewer leaves. The
// session lives on its server and is driven by the engine whether the TUI
// runs or not: what is typed in it is a turn of the thread, which comes
// back to the engine as a prompt typed elsewhere (mapper.userMessage);
// an approval goes to both, and the first answer wins
// (serverRequest/resolved closes the other). A TUI that ends, or dies,
// only leaves the server.
//
// The TUI can join the thread as soon as the session has it: the thread
// is always loaded on the session's own server (started or resumed by the
// engine, whose connection stays subscribed), and the app-server rejoins a
// running thread (ThreadResumeParams, «If thread_id identifies a running
// thread, app-server rejoins that thread»), turns or not. Measured with
// 0.175.0, MinVersion: the TUI joins a thread with no turn yet, and what
// is typed in it is the thread's first turn. Before 0.175.0 (0.167.2) the
// TUI could resume a thread only once its first turn wrote it to disk.

// attachArgs are the TUI's arguments on the thread, joined to the
// session's server at url. It never offers its own update (whose default
// answer runs an installer). It sends the token it finds in tokenEnv,
// which only its environment has. The thread goes after `--`: it is never
// read as an option.
// It takes no policy: Codex refuses permission overrides when resuming on
// a remote server («Permission overrides are not supported when resuming
// a remote task», 0.167.2 and 0.171.0), so its turns run with the
// thread's, which every turn of the engine sets again (turnPolicy).
//
// Unbind the Command Center shortcut only in the attached TUI. In Codex
// 0.175.0 and 0.179.0, tui_workspace controls docking. The empty-prompt
// Left shortcut shares the editor's cursor binding, and /agents remains
// available independently of the keymap.
func attachArgs(url, thread string) []string {
	return []string{"-c", "tui.keymap.global.open_agents=[]",
		"-c", "check_for_update_on_startup=false", "resume", "--remote", url,
		"--remote-auth-token-env", tokenEnv, "--", thread}
}

// launch is the session's Launch: the TUI on demand, joined to the
// session's server on the current thread (agentkit.Attach). A session
// without a server has no agent terminal; one whose server has not given a
// thread yet has no command, and the engine answers that its terminal is
// not available.
func (s *session) launch() provider.Launch {
	if s.srv == nil {
		return provider.Launch{Terminal: provider.TerminalNever}
	}
	thread := s.AgentSessionID()
	if thread == "" || s.srv.exe == "" {
		return provider.Launch{Terminal: provider.TerminalOnDemand}
	}
	return s.attach(thread).Launch()
}

// attach is the agent terminal for thread, with the server's environment
// plus the token (endpoint.tuiEnv).
func (s *session) attach(thread string) agentkit.Attach {
	return agentkit.Attach{
		Agent: "Codex",
		Argv:  append([]string{s.srv.exe}, attachArgs(s.srv.ep.url, thread)...),
		Dir:   s.Cfg.Cwd,
		Env:   s.srv.ep.tuiEnv(s.srv.Env),
	}
}
