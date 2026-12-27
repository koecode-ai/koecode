// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package agentkit holds what the providers whose agent runs as a server of
// its own (OpenCode's `opencode serve`, Codex's `codex app-server`, an ACP
// agent over stdio) share, the parts with state: the provider's options,
// CLI and prompt record (ServerProvider), a session's config, context,
// conversation id, prompt start and close (ServerSession), its events
// (Emitter), the CLI's lookup, the end of the server's output (Tail), the
// client ids of the prompts (PromptIDs), the history's items (History),
// the open permission requests by id (Queue), the subagents (Subagents), a
// bounded record (Recent), the replies assembled from their stream and
// handed whole, once each (Replies), the engine's clientInfo (ClientName,
// ClientTitle, ClientVersion) and the serialization of a session's history
// reads (ServerSession.HistoryMu).
//
// It also holds the policies the three providers share, so that none has
// its own:
//   - The end of a turn: Turn is the one record of a session's turn in
//     progress (replies, open tools in start order, subagents), and
//     Turn.End the one sequence that ends it: the replies, the provider's
//     closing events, the tools still open failed in start order, the
//     subagents stopped, then the turn's end once.
//   - A lost connection: ServerSession.WatchServer ends the session when
//     its server is gone. A process that ended is an error with its exit
//     status; a connection that ended while the process runs is
//     agent_server_disconnected, the server's slot is closed and the
//     session ends. Nothing reconnects, retries or reads the state back:
//     reopening the session starts a new server, which resumes the
//     conversation.
//   - An unknown saved conversation: OpenConversation reopens it; when the
//     agent answers its not-found answer a new conversation starts and the
//     chat gets a status line that says so (agent_conversation_unknown),
//     never silently. Every other error fails the open.
//   - Status lines: ServerSession.StatusLine, the one way a provider shows
//     a line of its own in the chat (provider.StatusLineSource).
//   - Plan agents: NewPrintRunner is the one runner core (printrun.Runner)
//     with the provider session's driver. The core owns the job table, the
//     Ready check, the awake-time and stall limits, the stop reason and the
//     finish, as for Claude Code's driver; this driver opens one session
//     per job, answers its permissions with the plan agent's rule
//     (provider.PlanPolicy), and gives the core its stall signal from the
//     session's events (the last event, a tool started and not finished).
//
// Two subpackages serve the agents spoken to over stdio: jsonrpc, the
// JSON-RPC 2.0 connection (Codex's app-server, ACP agents), and protogen,
// the core of the generators of their protocol's Go types from a JSON
// schema. The stateless parts are in package provider (StartError,
// RelPath, JSONObject, the sources of EvStarted). Nothing here knows a
// provider: the provider decides what to report.
package agentkit
