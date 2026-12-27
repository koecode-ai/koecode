// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package opencode is the OpenCode agent provider: one OpenCode 2 `opencode
// serve` per session, on 127.0.0.1
// with a random password, driven only through its HTTP API (/api) and its
// SSE stream (/api/event). The agent terminal is an optional viewer,
// OpenCode's terminal client joined to the server, started on demand.
// OpenCode 1 is not run (MinVersion).
//
// Start (server.go): agentkit.StartServer with OwnTransport, as Codex's
// app-server: piped, with the login shell's environment (term.LoginEnv)
// but not through the shell, whose profile could print, read stdin or
// exec another program. The password and the injected config are set
// after the login environment is read (agentkit.ServerOptions.SetEnv), so
// the profile never sees them. The address is the server's listening line
// on stdout, matched as the stream is read (agentkit.Server.Listening)
// within StartTimeout; the server answers from that line on, so no health
// request is made and the first request is the session's. A server that
// ends first fails the start with its exit status and the end of its
// stderr (StartError). Before it, the CLI's declared version
// (`opencode --version`) is checked (agentkit.VersionGate).
//
// Nothing outside this package depends on it but the composition root
// (internal/provider/builtin) and its test doubles.
//
// Measured with OpenCode 2.5.1 (2026-12-09), the version of the
// recordings of fakeopencode:
//   - `--port 0` takes a free port, read from the server's «listening on»
//     line.
//   - OPENCODE_CONFIG_CONTENT is merged over the user's global config and
//     the project's key by key, and wins on every key it sets; the lists
//     the engine sets (plugins, instructions, skills) are added to theirs.
//     The engine injects the session's config through it in OpenCode 2's
//     own format (config.go) and writes no config file. Only the
//     instructions (the system prompt) and the plugin go in files under
//     the engine's state directory, since both are named by path.
//   - Without OPENCODE_PASSWORD every route answers 401; the user is
//     always "opencode" (OPENCODE_SERVER_USERNAME is gone). The server's
//     children inherit the password: the engine empties it (and OpenCode
//     1's OPENCODE_SERVER_PASSWORD, which 2 still reads, and the injected
//     config) for the commands OpenCode runs for the agent with a plugin
//     whose shell hook create.before sets them empty (envPlugin), and for
//     the koecode MCP server (its `environment`). The user's MCP servers
//     and plugins still inherit them.
//   - The events carry their session (data.sessionID); a subagent is a
//     child session (session.created with parentID) whose execution runs
//     on its own: the parent's subagent tool ends at once and its result
//     reaches the parent as a later message.
//   - A turn is an execution: session.execution.started, then succeeded,
//     failed (with a typed error) or interrupted. The user's message is
//     queued (session.inbox.enqueued, with its text) and delivered
//     (session.inbox.delivered) by the id the client gave it.
//   - Questions are forms (form.created, kind question): one field per
//     question, its options as values; form.replied and form.cancelled end
//     them.
//
// Control (control.go, history.go):
//   - Prompts go by POST /api/session/:id/prompt, which queues the message
//     and answers at once, with the text as it is (delivery steer: during
//     a turn it reaches the model at its next call). The voice context and
//     the engine's extra context go before it as a synthetic message (POST
//     …/synthetic, resume false), read by the model and not shown as a
//     prompt. The provider picks the user message's id (NewMessageID,
//     OpenCode's own layout and clock) and pairs it with the client's
//     message id: EvPromptSubmitted and the history name the prompt by it.
//   - Each permission and question is reported when it is asked, whatever
//     other requests are open, under its own request id, its tool call as
//     ToolCallID. An answer names the request it is for
//     (provider.PermissionAnswer.ToolUseID), any open one; an answer to a
//     request no longer open sends nothing. Answers are once / always /
//     reject; Claude Code's per-option answers are
//     provider.ErrInvalidAnswer (invalid_params). Every close is reported
//     (EvPermissionResolved): a reply or rejection, here or from
//     OpenCode's own terminal, the end of the execution that asked it, a
//     /clear, or the server's end (a lost connection too). Rejecting a
//     permission interrupts the execution and drops the session's other
//     permissions with no reply of theirs, so the mapper closes them all.
//     A question's answers are collected until the last one and sent
//     together; refusing it cancels the form.
//   - A history read (SessionConfig.HistoryOnly) of a session never
//     started opens no OpenCode session; GET /api/session/:id/message is
//     read page by page, oldest first, one message at a time, each bounded.
//   - /clear is a new OpenCode session on the same server (EvEnded, then
//     EvStarted with source clear, as Claude Code's); /compact is POST
//     …/compact, which answers at once: the compaction's start, end or
//     failure come as events. Plan and build mode change the session's
//     agent (POST …/agent).
//   - A turn is kept in agentkit.Turn and ends through its one end
//     (mapper.endTurn): at the execution's end (interrupted as
//     turn_interrupted), at /clear (mapper.Reset) and at the server's end.
//   - A failure's cause comes from its type (failure.go): the account's
//     limits, its credentials, the service, no answer from it (the
//     network's: provider.transport, connect, no-route); a retry OpenCode
//     schedules on its own for one of those but the credentials is
//     EvRetrying.
//
// Agent terminal (attach.go): `opencode --server <url> --session <id>
// <cwd>` with the server's environment (agentkit.Server.Env, the password
// included) less OPENCODE_CONFIG_CONTENT, run by koecode attach-agent.
// The engine starts it for the
// first viewer and stops it once nobody has watched it for
// session.Config.UnwatchedGrace; one that falls is run once more, and
// after a second fall the terminal shows the error and stays. A prompt
// typed in it comes back on the event stream and gets the engine's
// provenance of the keystrokes (the device that typed it).
//   - Each new session creates a conversation even in a shared folder.
//     OpenCode 2.5.1 restores tabs by folder, so attach sets tabs.mode to
//     off in OPENCODE_CLI_CONFIG_CONTENT over the user's other settings.
//     A client ignoring that variable would still open the explicit ID
//     but could show other tabs. This is a display preference only.
//   - /sessions still lets the user open a conversation served by another
//     running session. Both servers can then access the same conversation.
//     /new shows an empty one, which its first message creates (POST
//     /api/session with an id of its own, then …/prompt, measured with
//     2.5.1). Navigation alone sends no notification to the engine:
//     it sees the user's message queued (session.inbox.enqueued, a user
//     item) in a root session that is not its own. It then follows that
//     conversation (control.go, follow): a /clear done in the terminal, the
//     old turn stopped, source clear for a conversation created now and
//     resume for an older one, and the TUI left running
//     (provider.Event.FromTerminal), so what the apps, the voice and the
//     other sessions send goes where the user sees it.
//
// Restarts and failures (session.go):
//   - After an engine restart the session opens another server with the
//     same config and resumes the saved OpenCode session (AgentSessionID);
//     the history comes from the server. The client's ids of the prompts
//     live as long as the engine's run, as Claude Code's: after a restart
//     a prompt is named by OpenCode's message id.
//   - A saved session the server does not have (GET /api/session/:id
//     answers 404, sessionUnknown) starts a new one, and a status line says
//     so (agentkit.OpenConversation, agent_conversation_unknown); any other
//     error fails the open.
//   - /api/event is subscribed once. Its end after its first event, with
//     the server alive, is a lost connection (agentkit's WatchServer): the
//     turn ends with agent_server_disconnected, the server is stopped and
//     the session ends. The server's exit tells which it was, never a
//     wait: when the stream ends first, the server is killed at once, and a
//     status of SIGKILL means it still ran. It is never reopened nor read
//     back: reopening the session starts a new server, which resumes the
//     conversation.
//   - The shell tool's commands run detached (their own session); closing
//     the server ends their groups too (term.Piped ends the detached
//     descendants it finds).
//   - A server that ends by itself ends the session as a `claude` that
//     exits: EvFailed with its exit status (localized), then Done.
//   - The server runs in the session's slot, so `koecode mcp`, its child,
//     is known by its ancestry as that session (host.OwnerOf).
package opencode
