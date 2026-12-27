// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package codex is the Codex (OpenAI) agent provider: one `codex app-server`
// per session, in the session's process
// slot, spoken to with JSON-RPC 2.0 (agentkit/jsonrpc), the surface the
// VS Code extension and the TUI use: over a WebSocket on the loopback that
// only the session's token opens (endpoint.go), so that the agent
// terminal, `codex resume --remote` on the same server, is started on
// demand (attach.go, Launch is TerminalOnDemand). Only the stable API: initialize
// never asks for the experimental one.
//
// Start (server.go, endpoint.go): agentkit.StartServer with OwnTransport,
// with the login shell's environment but not through the shell. The port
// is the server's listening line on stderr (`listening on:
// ws://127.0.0.1:<port>`), matched as the stream is read
// (agentkit.Server.Listening) however much came before it, within
// StartTimeout; only a loopback address is taken. A server that ends
// first fails the start with its exit status and the end of its stderr.
//
// The agent terminal (attach.go) can start as soon as the session has its
// thread: the app-server rejoins a running thread, turns or not, so the
// TUI never waits for the first turn.
//
// Nothing outside this package depends on it but the composition root
// (internal/provider/builtin) and its test doubles
// (internal/testutil/fakecodex).
//
// Version: MinVersion (0.175.0), the release whose schema the protocol
// types are generated from (protocol, `go run
// ./internal/provider/codex/protocol/gen`) and the recordings were made
// with. Available is true only for a CLI of that version or newer, found
// as OpenCode's (a configured path, else the login shell's PATH); an older
// one is not offered and leaves a line in the log, and opening a saved
// session with it fails with a localized error naming both versions.
//
// Measured with codex 0.175.0 (model gpt-6-luna; the recordings of fakecodex
// and their README):
//   - An accepted turn/steer gives a userMessage item with the steer's
//     clientUserMessageId as clientId, which may come before the steer's
//     answer; the steered prompt is reported once either way
//     (mapper.steered). The model's request in flight stops and a new
//     one starts with the steer.
//   - A failed turn's codexErrorInfo may also be a spend limit of the
//     OpenAI account (apiKeySpendLimitExceeded, projectSpendLimitExceeded,
//     organizationSpendLimitExceeded: a usage limit), bioPolicy (as
//     cyberPolicy) or inferenceHookDenied (the workspace's inference
//     hook); each shows a text of its own (failure.go).
//   - A dynamic tool's answer is one of three shapes (content items,
//     structured content, an error); the engine registers none and turns down
//     every call with empty content items.
//
// Measured with codex 0.167.2 (2026-11-12, model gpt-6-luna; the
// recordings of that version), still true with 0.175.0 unless said above:
//   - What a thread asks wins over the user's config.toml: with `never` +
//     `danger-full-access` there, thread/start's response gives the
//     thread's policy and sandbox, and the approvals came.
//   - `untrusted` + `workspace-write` (no mode of the engine uses it
//     since each agent offers its own)
//     asks before an edit (item/fileChange/requestApproval, whose params carry no changes:
//     they are in the item's item/started) and before a command not known
//     safe. Every approval ends with serverRequest/resolved.
//   - A command approval offered [accept, acceptWithExecpolicyAmendment,
//     cancel]: no acceptForSession nor decline listed. The provider still
//     answers accept / acceptForSession / decline (the schema's
//     decisions); the file change took acceptForSession.
//   - MCP tools ask through mcpServer/elicitation/request
//     (`_meta.codex_approval_kind: mcp_tool_call`, `_meta.tool_name`): the
//     engine's own `koecode` server's follow provider.KoeCodeToolAllowed, as
//     Claude Code's settings do (delete_session, start_process… ask); any
//     other elicitation is declined. With approval policy `never` (plan,
//     bypassPermissions) Codex asks nothing: in plan (read-only) it refuses
//     every MCP call that needs an approval («MCP tool call requires
//     approval, but approval policy is never»; a tool annotated readOnlyHint
//     runs), in bypassPermissions it runs them all (measured with the
//     scripted model).
//   - thread/inject_items with a developer message before turn/start
//     reaches the model and stays out of the history: the voice context
//     and the engine's Extra go that way, not as the user's text.
//   - thread/compact/start is stable: `{}` at once, then a turn of its own
//     with a contextCompaction item (compacting_started / finished).
//   - Subagents: the child threads' notifications come on the same
//     connection with the child's threadId. The spawn shows as a
//     subAgentActivity item (kind started / completed, agentThreadId); the
//     only collabAgentToolCall seen was `wait`. Both are mapped:
//     collabAgentToolCall spawnAgent's receiverThreadIds and its final
//     agentsStates too.
//   - turn/steer with a wrong expectedTurnId, or after the turn ended, is
//     -32600; the accepted steer gives no userMessage item (it does since
//     0.175.0, above).
//   - turn/interrupt gives `{}`, then turn/completed `interrupted`; the
//     partial answer item never completes. That end is the interrupted end
//     of the turn (EvTurnInterrupted), apart from `completed`, which stays
//     a finished turn also after a cancel that came too late.
//   - A failed turn is `error` (willRetry false), then turn/completed
//     `failed` with the same error.
//   - A long command may produce no notifications until it is ready.
//     Only DefaultModelRetries consecutive willRetry errors trigger
//     turn/interrupt (stall.go). EvFailed carries the last retry's cause.
//     Codex's turn/completed then ends the failed turn as finished.
//   - Each retry of a model with no network (0.179.0, its address refused
//     or not resolved) carries codexErrorInfo
//     {"responseStreamDisconnected":{"httpStatusCode":null}}: no answer,
//     the network's. 0.167.2 sent none.
//   - Every turn's userMessage item carries its turn/start's
//     clientUserMessageId as clientId (every recording that sends one):
//     the engine's prompts are paired by it, since turns typed in Codex's
//     terminal start on the same thread.
//   - thread/resume of a thread the server does not know is -32600 "no
//     rollout found for thread id …" (threadNotFound). A resume replayed the last thread/tokenUsage/updated (attempt 1's
//     recording; the committed one's thread has no usage to replay).
//   - thread/read with includeTurns sends a deprecationNotice; the
//     paginated thread/items/list works on a server that only reads,
//     without resuming.
//   - Plan mode (`never` + `read-only`): asked for a plan, the model
//     answered in one message, wrote nothing and nothing was asked (an
//     earlier recording that asked it to write also asked nothing; the
//     provider declines any approval that still comes in plan mode).
//   - item/permissions/requestApproval comes only with the feature
//     request_permissions_tool (under development, off by default).
//
// Decisions:
//   - Modes (Policy), Codex's presets: default (and acceptEdits, and
//     anything else) → on-request + workspace-write, the person reviewing;
//     autoMode → the same with the auto_review reviewer; plan → never +
//     read-only; bypassPermissions → never + danger-full-access. An
//     escalation that reaches the session is always a card. In plan mode every approval (command, file, permissions)
//     that still comes is declined without being shown.
//   - thread/start and thread/resume carry the folder by its real path,
//     the model (none when empty), the mode's policy and sandbox,
//     developerInstructions (agenttext's system prompt, Codex variant, then
//     the engine's blocks) and, in config, only mcp_servers.koecode. The
//     session's name is the thread's (thread/name/set).
//   - Prompts: turn/start with the text as it is and a clientUserMessageId
//     of the provider ("koecode-…") paired with the client's message id;
//     during a turn, turn/steer with expectedTurnId, and turn/start when
//     the server refuses it. A steer reports its own EvPromptSubmitted.
//   - Tool names: commandExecution, fileChange, webSearch,
//     mcp__<server>__<tool> (as Claude Code names MCP tools) and a dynamic
//     tool's namespace__tool. A tool's ToolUseID is its item id. An
//     approval's is its item id plus "/" and its JSON-RPC request id
//     ("approval/" and the request id when it has no item), so one item
//     that asks twice asks with two ids; its ToolCallID is the item.
//     ToolPermissions ("requestPermissions") is the tool of an approval of
//     wider permissions.
//   - The work thread (thread.go), one reading of an item for the live chat
//     and the history: a tool's kind (commandExecution → execute,
//     fileChange → edit, webSearch → fetch, the rest other) and locations
//     (a file change's paths, a command's folder when it is not the
//     session's); a command's aggregatedOutput and exitCode; the
//     durationMs Codex gives (the session's clock times a call without
//     one); a reasoning item of the session's thread is a thought, opened
//     at its start and closed at its end with its summary (never the raw
//     content) and the time between the two; turn/plan/updated is the
//     turn's plan, whole on every update, one item per turn. A subagent's
//     reasoning and plan stay out. The plan-mode plan item (experimental)
//     and the reasoning deltas are not read.
//   - Usage: EvUsage once per model call (thread/tokenUsage/updated whose
//     total grew, in a turn seen started), the subagents' too; Codex counts
//     cached and cache-written tokens inside inputTokens, the engine apart.
//   - Approvals are reported when the server asks them, each with its
//     own id, while others are open; an answer goes to the open approval
//     it names, any of them (allow → accept, always → acceptForSession,
//     deny → decline; wider permissions for the turn, the session or
//     none); per-option answers are provider.ErrInvalidAnswer, and one
//     without an id or for an approval already answered or resolved sends
//     nothing (provider.ErrNotPending). An approval that closes without
//     the engine's answer is reported with EvPermissionResolved: closed,
//     with no outcome known, after serverRequest/resolved (an answer in
//     Codex's terminal or an interrupted turn: the server does not say
//     how it was answered) or the server's end; denied by /clear and
//     /compact, which decline the open ones. Approvals outlive the turn's end (a subagent's), and
//     the thread's replies reach the session while one is open.
//   - Every other server request is answered at once and logged:
//     item/tool/call fails, the old execCommandApproval/applyPatchApproval
//     are denied, and the rest (item/tool/requestUserInput, which is
//     experimental, the account's tokens, attestation, unknown methods) get
//     -32601. AnswerQuestion is ErrInvalidAnswer.
//   - /clear (the exact text) interrupts the turn, starts a new thread on
//     the same server (sessionStartSource clear) and reports EvEnded and
//     EvStarted with reason and source clear; /compact (any text after it
//     dropped) is thread/compact/start.
//   - History: thread/items/list newest first, pages of 200, the last 500
//     chat items, with the live ids; tools the user declined are failed. A
//     stopped session is read by a server opened only for it (no
//     thread/start, thread/resume nor turn/start), reads go one at a time,
//     a session never started reads nothing and starts nothing. Only the
//     server's answer for a thread it does not know (-32601 «thread/items/
//     list is not supported yet», recorded in unknown_thread.jsonl) is an
//     empty history; every other error is returned.
//   - A turn is kept in agentkit.Turn and ends through its one end
//     routine
//     (mapper.endTurn, agentkit.Turn.End): at turn/completed, at /clear and
//     at the server's end. A subagent's own turn that completes fails only
//     its tools (Turn.FailTools).
//   - A saved thread the server does not know (threadNotFound: the code
//     and the message's start, since Codex answers -32600 for other
//     refusals too) starts a new thread, and a status line says so
//     (agentkit.OpenConversation, agent_conversation_unknown); any other
//     error of thread/resume fails the open.
//   - A server that ends by itself ends the session with a localized error
//     naming its exit status; the connection that ends while the server
//     runs is a lost connection (agentkit's WatchServer:
//     agent_server_disconnected, the server stopped, nothing reconnects).
//     The process's exit tells the two apart: when the connection ends
//     first, the server is killed at once, and a status of SIGKILL means
//     it still ran.
//     Its stderr goes to the log, never into the JSON-RPC channel. Calls fail when the server sends nothing for jsonrpc.DefaultTimeout;
//     a message over jsonrpc.DefaultMaxMessage is dropped with a log line.
//   - Capabilities: resume, and the agent terminal on demand. No questions
//     (experimental), no
//     hooks, no tool deny with a reason, no messages between sessions and
//     no background turns.
package codex
