// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package acp is the generic Agent Client Protocol provider: any agent that
// speaks ACP v1 over stdio runs as a
// session, with no code of its own. One provider of kind `acp` serves
// every ACP agent; the session's catalogue id (SessionConfig.Agent, kept
// with the session) names which one, and Options.Agents resolves it to a
// command when the session opens.
//
// Nothing outside this package depends on it but the composition root
// (internal/provider/builtin) and its test double (internal/testutil/fakeacp).
//
// # Protocol
//
// Only ACP v1. The Go types are generated (subpackage protocol, `go run
// ./internal/provider/acp/protocol/gen`) from a pinned copy of the
// official schema by the shared generator (agentkit/protogen); nothing of
// the unstable schema and no third-party ACP library. The connection is
// the shared agentkit/jsonrpc with the "2.0" member: lines on stdout that
// are not JSON-RPC and messages over its limit are logged and dropped, and
// the connection goes on.
//
// # A session
//
//   - One agent process per session, started by agentkit.StartServer in the
//     session's process slot with the login shell's environment; its stderr
//     goes to the log (the last lines name it when it dies) and is never
//     read as protocol. The engine adds no credential, never calls
//     authenticate and never reads the agent's own files: the agent uses
//     the sign-in the user made with its CLI.
//   - initialize asks for version 1 and offers fs.readTextFile,
//     fs.writeTextFile and terminal (never elicitation). Another version is
//     a start error naming both (acp_protocol_version), kept as the agent's
//     last error in the catalogue.
//   - session/new carries the session's folder and one MCP server, the
//     engine's `koecode` (stdio, the `koecode mcp` command and its
//     environment). Its calls are answered as the session, found by process
//     ancestry as for Codex and OpenCode. The engine's system prompt goes in
//     systemPrompt when the agent announces sessionCapabilities.systemPrompt,
//     else with the first prompt (below).
//   - An agent that answers authentication required (-32000) fails the
//     start with acp_login_required, naming its CLI, and its login becomes
//     `required` in the catalogue; an open that works makes it `ok`.
//   - Reopening a saved conversation: session/resume when announced, else
//     session/load (its replay counted for the ids and not shown), else a
//     new conversation with a status line (acp_no_resume). A session/resume
//     or session/load answered -32002 «resource not found»
//     (conversationUnknown) starts a new conversation, and a status line
//     says so (agentkit.OpenConversation, agent_conversation_unknown); any
//     other error fails the start. The session announces `resume`
//     (provider.OpenedCapabilities) only when the agent reopens; nothing else: no agent terminal (TerminalNever), hooks, tool
//     deny, messages between sessions, background turns nor questions.
//   - A model the session asks for is set through the agent's model
//     configOption (a select of category model) when it offers it; else the
//     session runs the agent's model and a status line says so
//     (acp_model_not_applied).
//   - /clear (the exact text) is session/new on the same process, with
//     «session ended» and «session started» of reason clear; any other text
//     starting with "/" goes as a prompt, since ACP carries the agent's
//     commands that way. A process that ends by itself ends the session with
//     an error naming its exit code. Its stdout closed while the process
//     runs (Conn.Done) is a lost connection (agentkit's WatchServer):
//     agent_server_disconnected, the process stopped, nothing reconnects;
//     runTurn then reports nothing of its own. Every status line goes
//     through agentkit.ServerSession.StatusLine.
//
// # The context envelope
//
// session/prompt lasts the turn, so it has no timeout
// (jsonrpc.Conn.CallUntilAnswered), and one prompt runs at a time.
// session/prompt carries the user's text as it is in its own text block.
// The engine's context (the voice context and Extra, and on a
// conversation's first prompt the system prompt and the engine's blocks
// when systemPrompt is not announced) goes in a separate text block
// wrapped in a fixed envelope, <koecode-context>…</koecode-context>. The
// live EvPromptSubmitted is the provider's, with the user's text; history
// read with session/load joins each user message's chunks and drops what
// is enveloped. The envelope never changes: saved conversations depend on
// it.
//
// # Turns and replies
//
// agent_message_chunk updates are put together by agentkit.Replies and
// handed as one EvResponse per reply. A reply's id is the agent's
// messageId; without one it is the prompt's key plus its place in the
// turn, so the live chat and session/load give the same ids. tool_call and
// tool_call_update become tool started / finished with input, output and
// success, and an update of a call still running that tells more of it is
// EvToolUpdated, so its diff shows while its permission is asked.
// thread.go is the one translation of a call's structured fields
// (toolFields, which History shares): its kind as ACP gives it, its
// locations and each diff's path through provider.RelPath (a file outside
// the folder absolute and clean), its diff computed by linediff from the
// agent's texts (never from the disk; the first of a call's diffs is its
// diff) and the files it changed, each counting the + and - lines of its
// hunks. A finished command (kind execute) gives its output whole: the
// engine terminal's that the call embeds (terminalId), with its exit code
// or signal, read out of the mapper's lock, else the text of its content;
// the session cuts its tail. A usage_update is EvUsage with the tokens in
// context and the cost, no counts of a message. agent_thought_chunk parts
// are EvThought, one stretch until the next message, tool call or plan
// (endsThought) or the turn's end, named by the prompt's key and its place
// among the prompt's stretches; a thought cuts no reply, live or in a
// replay, so the replies keep their ids. A plan update is EvPlan, whole,
// named by the prompt's key. Modes, commands and unknown kinds are not
// shown. The connection hands a response only after every update and
// request the agent wrote before it (agentkit/jsonrpc), so when
// session/prompt or session/load returns the session has seen the whole
// turn or replay: nothing waits after an answer. Cancel sends
// session/cancel and answers the open permission requests cancelled; with
// no turn it sends nothing (provider.ErrNoTurn). session/prompt is written
// on the turn's own goroutine, so a Cancel right after SendPrompt waits
// until it is written (CallUntilAnswered's written): the agent never gets
// the cancel before the prompt it cancels. The answer to
// session/prompt with stopReason cancelled ends the turn as interrupted
// (EvTurnInterrupted); any other answer is a finished turn
// (EvProcessingFinished). The turn is kept in agentkit.Turn (the tool's
// title, input, kind and files with each open tool) and ends through its
// one end (mapper.endTurn, agentkit.Turn.End): the replies, the turn's
// closing events, the tools left open failed in start order, then the
// end once; /clear, the restart and the server's end end it the same way.
//
// # An agent that does not stop
//
// After session/cancel the agent gets the cancel bound (DefaultCancelBound,
// 30 s, Options.CancelBound in tests) to answer session/prompt: a limit on
// an external process, armed by Cancel only and disarmed by the answer.
// Each turn has its own session/prompt call (promptCall, made with the
// turn), and Cancel arms the bound on the call of the turn it cancelled:
// an agent that answers the cancel at once ends that turn, and the next
// prompt's call never gets the bound.
// Past it (restart.go) the old server is retired first, so nothing it
// writes afterwards reaches the session and its end is not reported as the
// agent exiting by itself; then the open permissions are answered
// cancelled, the open replies handed and the turn ends as cancelled
// (EvProcessingFinished). The process is stopped and started again in the
// session's server slot, initialized and the conversation the session
// follows at that moment reopened as a start does (session/resume, else
// session/load, else a new one with acp_no_resume), and a status line says
// the agent was restarted (acp_agent_restarted). Meanwhile a prompt is
// refused with provider.ErrBusy and a cancel with provider.ErrNoTurn. A
// restart that fails ends the session with its start error, once, never
// retried. An agent that exits by itself while the bound runs is reported
// by its watcher, and nothing is restarted.
//
// # History
//
// History reads the conversation with session/load, in an agent process of
// its own (the session's when it was opened only to read it), and turns
// its replay into items, walked by the same replayWalk
// (replay.go) the live session counts a reopened replay with, so both give
// the same ids. Each tool call is one item named by its toolCallId, read
// with the live toolFields and toolCallUpdate (thread.go): its title, kind,
// locations and diff (a field an update leaves out keeps the earlier one, a
// later diff replaces it), its final state (running, succeeded or failed;
// updates after the end dropped, as live) and, for a finished command, the
// tail of its content's text as output: a replay has no engine terminal,
// so a command known only by its terminal has none, and no call has a
// duration. Thoughts and plans are items too, with the live ids
// (`<key>-t<n>`, `<key>-plan`) and the live bounds (provider.ThreadPlan,
// CutUTF8 at MaxThoughtBytes), thoughts with no duration. Files modified
// are not rebuilt. Only ACP's «resource not found» answer (-32002) is an
// empty history; any other error, an answer that is not a
// LoadSessionResponse, or a connection that ends first, is returned.
//
// # Permissions
//
// The agent offers its own modes (modes.go): the ones it announces in
// session/new, by their id, and autoMode only when KoeCode knows its Auto
// (Agent.Auto). The session's mode selects the agent's of the same meaning
// (session/set_mode, or Auto's launch options), and the modes announced are
// reported to the catalogue (Options.ReportedModes); a plan agent runs in
// the agent's bypassPermissions mode. Antigravity exposes its announced worker id as
// autoMode in chat while keeping the default manual. Only the agents that offer it run
// plan agents (Unattended), and the ones whose every action goes through
// the engine, measured, in their own mode (byRuleAgent: Grok Build).
//
// decide.go is the one place that decides a session/request_permission,
// and the engine answers nothing by the mode: a KoeCode tool the list allows by its
// name (provider.KoeCodeToolAllowed, the read-only ones in every mode, the
// others but in plan) is answered allow_once and marked on the tool call
// (provider.Event.Approval auto); every other request is asked. A request
// is a KoeCode tool only when its tool call names it without doubt (title
// or name mcp__koecode__<tool>); any other is a tool like the rest, so a
// doubt asks. A plan agent's requests are answered by its path rule
// (planDecide).
//
// The engine never picks allow_always nor reject_always by itself and
// remembers no «always»: the agent may store them in its own
// configuration. A request that lacks the option a decision needs is
// asked. Each request is reported when it comes, whatever others are open,
// and kept by its own id (agentkit.Queue): its tool call's id, the
// session's number of the agent's server and its JSON-RPC id
// (permissionID), never reused in the session's life, so a tool call that
// asks twice asks with two ids; the tool call goes apart in ToolCallID. An
// answer names the request it is for, any open one. The request's options
// go to the session as the agent gave them (Event.Options: id, kind, name),
// and an answer by OptionID picks that option; without one, or with one of
// the engine's own ids, the user's allow, always and deny are
// allow_once, allow_always and reject_once. An option the request does not
// offer, or a per-option answer, is provider.ErrInvalidAnswer, and nothing
// is sent; an answer that names
// no open request is provider.ErrNotPending. The requests still open when
// the turn is cancelled or ends are answered cancelled and reported
// resolved, closed (EvPermissionResolved: nobody answered them). A request after a cancel,
// or with no turn, is answered cancelled without being reported.
//
// # Files and terminals
//
//   - fs/read_text_file and fs/write_text_file take absolute paths: line and
//     limit are honoured, a missing file is ACP's resource not found
//     (-32002) and the session goes on; a write makes its folder and gives
//     files modified; plan refuses writes (-32603). Only a regular file of
//     at most 16 MiB is read, off the connection's goroutine (a device or
//     a FIFO fails at once). The engine reads and
//     writes what the agent asks, outside the folder too: what guards it is
//     the permission the agent asks first and plan mode.
//   - terminal/create runs the command (with args, the program and its
//     arguments; with none, a command line, by the POSIX shell, as Grok
//     Build sends them) in a process slot of the session
//     (terminal-1, terminal-2…) with the environment the agent's server
//     was started with (agentkit.Server.Env: the login shell is not run
//     again) plus the request's, so the host ends it with the session. Output is kept up to
//     outputByteLimit (1 MiB when not given), dropping its start at a
//     character boundary and marking it truncated; the exit status is the
//     real one (a signal by its name). output, wait_for_exit, kill and
//     release are served; release frees the slot, and the last released
//     terminals are kept (releasedKept) for the output of the tool call
//     that embeds one, reported over after it. Plan mode refuses
//     terminal/create, and a plan agent's runs only in a folder it may
//     write.
//   - Every other request of the agent (elicitation/create, extension
//     methods such as vendor/*, unknown ones) is answered -32601 at once and
//     logged: a turn never waits for it.
//
// # The catalogue
//
// Catalog is the ACP part of the agent catalogue (builtin joins it after
// the native agents):
//   - The included agents, in order: Gemini CLI (`gemini --acp`),
//     Antigravity CLI (`agy acp`), GitHub Copilot CLI (`copilot --acp`),
//     and Grok Build
//     (`grok agent stdio`, beta). Each is the official CLI the user
//     installed; the engine downloads and installs nothing. Their known
//     limitations are localized texts (LimitationsText).
//   - Installed is looked up on every read through agentkit.CLI, in
//     parallel, with no cache of a miss: an agent installed while the engine
//     runs shows on the next read. A change of what is installed calls
//     OnChange (agents.changed).
//   - Login (`ok`, `required`, unchecked) and the last error are kept in
//     memory per agent, from what the protocol said (Report); an engine
//     start forgets them, so a user who signed in since can try again.
//   - The user's agents are a name, a command and its arguments, kept in
//     <state>/agents/user-agents.json (folder 0700, file 0600), with no
//     environment so no secret is stored. Their ids are "user-" plus the
//     name in lower case with hyphens. An empty name or command, an id
//     already taken, a package launcher (npx, uvx, bunx; pnpm, npm or yarn
//     with dlx or exec) or a known third-party adapter (claude-agent-acp,
//     codex-acp, amp-acp, pi-acp) is refused; this is a guard against
//     honest mistakes, not a security measure. Only the user's agents can be
//     removed; a session of a removed one fails to start (agent_removed).
//
// # Measured and pending
//
// Everything above is checked against the fake agent (fakeacp), which
// follows the schema. Not yet measured with a real agent, so pending until
// the real tests (real_test.go, tag acp_real) run on a machine with each
// agent installed and signed in:
//   - whether Gemini CLI reads mcpServers from session/new,
//     as the schema says, or wants them elsewhere. Antigravity CLI 1.6.0
//     loaded the server and requested permission for MCP Tool list_tasks;
//   - how each agent names the KoeCode MCP tools in its tool calls (title or
//     name mcp__koecode__<tool>, or another form, which is then asked as any
//     tool);
//   - whether an agent writes notices on stdout (they are logged and
//     dropped either way);
//   - whether each agent gives messageId, announces session/resume,
//     loadSession, systemPrompt, a plan mode or a model option;
//   - the limitations of the catalogue (from the agents' documentation).
package acp
