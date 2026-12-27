# Codex recordings

JSON-RPC conversations with the real `codex app-server` **0.175.0** (`meta.version` of each file, and what `fakecodex --version` reports), recorded on 2026-12-10 on macOS against the scripted model (`../scriptedmodel`, the Responses API on a local port): no OpenAI account, no key, no quota. fakecodex replays them, so the provider's tests run against what the real server sends without needing Codex. The sets before (0.167.2 on 2026-11-12, 0.175.0 on 2026-12-09) were recorded with a real model and an API-key account; what they measured is under «Measured while recording» below.

## What they hold

Each scenario's prompt carries a marker of the scripted model (`[text]`, `[slow]`, `[command-edit]`…, listed in `../scriptedmodel`), so every run calls the same tools.

| Recording | Mode | What happens |
|---|---|---|
| `failed` | default | `[fail]`: the model answers HTTP 400: `error` (`willRetry: false`), `turn/completed` `failed` with the model's error as the message. |
| `text` | default | `thread/inject_items` (a developer message), a text turn (`[text]`: four `item/agentMessage/delta`), then `thread/compact/start` until its `contextCompaction` item completes (a model call of its own, as with any provider that is not OpenAI's). |
| `command_edit` | default, approval `untrusted` | `[command-edit]`, three model answers one after another: the MCP tool `echo` of the `koecode-test` server (approval as `mcpServer/elicitation/request`, accepted), `touch koe-marker.txt` (`item/commandExecution/requestApproval`, `accept`), `notes.txt` created with apply_patch (`item/fileChange/requestApproval`, `acceptForSession`), final answer. |
| `steer_interrupt` | default | A long answer (`[slow]`) typed without tools: `turn/steer` with a wrong `expectedTurnId` (error), with the right one (ok: another long answer), `turn/interrupt` after its third delta (turn `interrupted`), a late `turn/steer` (error). A turn after it gets fakecodex's default answer. |
| `steer_interrupt_reopen` | default | A new server on the same `CODEX_HOME`: the history lookups of the stopped thread, `thread/resume` of an unknown thread (error) and of ours. |
| `interrupt` | default | A long answer (`[slow]`) interrupted after its third delta: `turn/completed` `interrupted`, the answer cut. |
| `subagent` | default, feature `multi_agent_v2` | `[collab-task]`: `spawn_agent` of the `collaboration` tools (a `subAgentActivity` item), the child thread's notifications, `wait_agent` (a `collabAgentToolCall` `wait`), final answer. |
| `plan` | plan | A text answer (`[text]`) in `never` + `read-only`: nothing written, nothing asked. |
| `unknown_thread` | default | History reads without a turn: `thread/items/list` of a thread the server does not know (error), then the lookups of the thread just started and named (empty lists). No model call. |
| `permissions` | acceptEdits | With the feature `request_permissions_tool` (under development, off by default) turned on in the thread's config, `[permissions]`: `item/permissions/requestApproval` for network access, answered with the profile and `scope: turn`. |

Format (see `recordings.go`): a `meta` line, then every `client` message the recorder sent, each followed by the `server` messages until the next one. At the end of each scenario the recorder reads the thread as a history does (`thread/read`, `thread/read` with `includeTurns`, `thread/turns/list` with `itemsView: full`, `thread/items/list` descending): these are *lookups*, a client line with the response in `lookup`, not steps.

Placeholders (`recfile.Normalizer` with `Rules`, the same normalizer as Claude Code's recordings): `{{thread}}` is the recorder's main thread, `{{unknown_thread}}` the thread it asks about without the server knowing it, `{{dir}}` its project folder, `{{codex_home}}` its `CODEX_HOME`, `{{root}}` its temporary folder, `{{home}}` its home folder and `{{uuid:N}}` every other UUID (turns, items, child threads, the installation), numbered in the order they first come; the MCP server's command is `koecode-test-mcp` and the machine's name `recording-host`. Every number under a key ending in `Ms` or `At` (times) is 0, a command's `processId` is numbered as an id, the date in a rollout's path is 2000-01-01 and the platform in the user agent `recording-os`. Ids the scripted model makes (`msg_N`, `call_N_M`, which Codex keeps as its items' ids) are the same on every run, and so are the token counts (the model reports 1200 input and 30 output tokens a call).

Two recordings of a scenario give the same client messages and the same server messages of each thread, each in its order; between the two, the order changes with the pipe's timing. Two passes of the whole set in a row gave that in every recording but `steer_interrupt_reopen`, where the MCP server's `mcpServer/startupStatus/updated` (`ready`) comes before or after the resume's answers: Codex starts its MCP servers in the background. A pass on Linux (Ubuntu 22.04) gave the same, besides the platform (`platformOs`, the user agent's system and terminal, the shell) and one notification: after a file edit Codex sends `turn/diff/updated` on macOS and not on Linux. The comparison (`compare.go`) takes each thread in its order and leaves those out, as `docs/agent-tests.md` lists.

## How a test uses one

Run `fakecodex app-server` (`script.Build`, `script.Env`) with `FAKECODEX_RECORDING=<name>` (or a path to a `.jsonl`, so a test can write its own):

- A client message that matches the next step (same method, or a response with the same id; a recorded `turnId`/`expectedTurnId`, or a `thread/resume` of another thread, must match too) gets the server messages that followed it. Steps whose client message is a notification, `thread/name/set`, `thread/inject_items` or a request answered with an error (the recorder's probes) may be passed over.
- `{{thread}}` becomes the thread the client starts (a new id) or resumes; `{{dir}}` the `cwd` it gave; each `{{uuid:N}}` a new id, the same all along the replay, so the client's `turn/steer` and `turn/interrupt` carry back the turn's.
- History reads are answered from the last lookup recorded up to the step played last (or the recording's last one, for a server that only reads).
- Anything else gets the default answers of `main.go`. `FAKECODEX_LOG` has every message the fake read (`script.ReadLog`, `script.Requests`, `script.Methods`); `FAKECODEX_PACE` spaces the replayed messages.

## Recording them again

```sh
go test -tags codex_record -run TestRecord -v ./internal/testutil/fakecodex/recordings
# one of them:
go test -tags codex_record -run 'TestRecord/^plan$' -v ./internal/testutil/fakecodex/recordings
```

It needs `codex` 0.175.0 (`$KOECODE_CODEX_BIN`, the PATH or `~/.local/bin/codex`; `npm install @openai/codex@0.175.0` in a temporary folder gives one), or the version in `$KOECODE_RECORD_CODEX_VERSION`, and nothing else (`$KOECODE_RECORD_DIR` writes the recordings there instead of here): no account and no network. The pass takes under a minute and rewrites the `.jsonl` files here; then `go test ./internal/testutil/fakecodex/... ./internal/provider/codex/` checks them, and `git diff` shows what the new version sends.

Each scenario runs its own server and its own scripted model, with:

- an environment of its own: the developer's `OPENAI_*`, `CODEX_*` and proxy variables unset, a temporary `HOME` and `CODEX_HOME`;
- a `config.toml` that makes the scripted model the default (`scriptedmodel.ConfigTOML`: a `model_providers` entry with `wire_api = "responses"` and no retries), whose `approval_policy = "never"` and `sandbox_mode = "danger-full-access"` contradict what the threads ask for, with `check_for_update_on_startup = false`, the features `plugins`, `remote_plugin` and `apps` off and `[analytics] enabled = false`;
- an HTTP proxy that refuses every connection off the machine: a recording where the server tried one fails;
- its own git project; the threads start as the engine starts them: `approvalPolicy` and `sandbox` of the mode, `developerInstructions`, and in `config` a stdio MCP server (`koecode-test`, the test binary itself with `FAKECODEX_RECORD_MCP=1`).

A recording fails when it would hold the developer's home or account. The interrupts wait for a number of deltas, not a time: `[slow]` streams a chunk every 300 ms, so the cut falls between two. The CI never runs it (build tag `codex_record`); it vets it.

## Measured while recording against the scripted model (0.175.0, 2026-12-10)

- **No account.** With its provider in `config.toml` and no `auth.json`, the server starts, runs every turn and never asks to log in. It sends `POST /v1/responses` only.
- **Network.** Without the settings above, a short session connected through the proxy to `github.com` and `api.github.com` (the curated plugins) and to `chatgpt.com`; with them, to nothing.
- **A model it has no metadata for** (`scripted`) gets a `warning` («Model metadata for `scripted` not found…») at the first turn and the classic function tools: `exec_command`, `write_stdin`, the MCP resources, `request_user_input`, `view_image`, `multi_agent_v1.*`, each MCP server's tools in a namespace (`mcp__koecode_test.echo`), `get_goal`, `create_goal`, `update_goal`, `web_search`; `request_permissions` with its feature. With `multi_agent_v2` the subagent tools are the `collaboration` namespace (`spawn_agent` with `task_name`, `message`, `fork_turns`; `wait_agent`; `send_message`, `followup_task`, `interrupt_agent`, `list_agents`).
- **Parallel calls.** Three calls in one answer ran one after another, each with its approval in order, but the next call's `item/started` and the last approval's `serverRequest/resolved` came in either order from run to run; `command_edit` answers one call at a time.
- **Compaction.** With a provider that is not OpenAI's, `thread/compact/start` makes a model call of its own («You are performing a CONTEXT CHECKPOINT COMPACTION…», no tools) and reports its usage; its token estimate counts the run's paths, so the recorder's temporary folder has a name of a fixed length.
- **Subagents of `multi_agent_v2`.** A `spawn_agent` without `fork_turns: none` hands the child the parent's whole conversation; the child's request then ends with an `agent_message` («Message Type: NEW_TASK…») whose payload was empty, so the child got the default answer. The child's end reaches the parent as an `agent_message` («Message Type: FINAL_ANSWER…»).
- **Failed request.** An HTTP 400 with `request_max_retries = 0` gives `error` with the response body as the message and `turn/completed` `failed`, no retry.

## Measured while recording with a real model (0.175.0, 2026-12-09)

What changed from 0.167.2; the rest of the next section still holds.

- **An accepted `turn/steer` gives a `userMessage` item** with the steer's `clientUserMessageId` as `clientId`, right after the steer's answer (the provider reports the steered prompt once whichever comes first). The model's request in flight stops (the answer item got one delta, `one`) and a new one starts with the steer: `reasoning` started, then the interrupt.
- **The engine's `default` mode (`on-request` + `workspace-write`) asks nothing for `touch` and `apply_patch` inside the folder**; `untrusted` asks for both, with the same shapes as 0.167.2 (`availableDecisions` without `acceptForSession` nor `decline` for the command). Item ids of commands and file changes start with `exec-`.
- `codexErrorInfo` of a failed turn may also be `apiKeySpendLimitExceeded`, `projectSpendLimitExceeded`, `organizationSpendLimitExceeded`, `bioPolicy` and `inferenceHookDenied` (schema only, none recorded).
- `item/permissions/requestApproval`'s `reason` is the model's words («You asked me to request network access.»).
- `thread/start` sends `thread/started` after its answer, and items carry `startedAtMs` and `completedAtMs`; the turn's `rootTurnId` and `itemsView`.

## Measured while recording with a real model (0.167.2, 2026-11-12)

- **The engine's settings win over `config.toml`.** With `never` + `danger-full-access` in `config.toml`, `thread/start`'s response gives the thread's `untrusted` and `workspaceWrite` (or `never` + `readOnly` in plan mode), and the approvals came.
- **`untrusted` + `workspace-write` asks before editing** (`item/fileChange/requestApproval`) and before a command that is not known safe (`touch`). Its params carry no changes: they are in the `fileChange` item's `item/started` (path, `kind`, `diff`). Every approval ends with `serverRequest/resolved` (`requestId`).
- **Command approval decisions**: under `untrusted`, `availableDecisions` was `["accept", {"acceptWithExecpolicyAmendment": …}, "cancel"]`: no `acceptForSession` nor `decline` offered for the command (the file change took `acceptForSession`). The command's `approvalId` was absent (null for ordinary shell commands).
- **MCP tools ask through `mcpServer/elicitation/request`** (`tool_call_mcp_elicitation` is stable and on): `serverName`, `mode: form`, `message` ("Allow the koecode-test MCP server to run tool "echo"?"), `_meta.codex_approval_kind: "mcp_tool_call"`, `tool_name`, `tool_params`, `persist: ["session","always"]`, empty `requestedSchema`. Answering `{"action":"accept","content":{}}` runs the tool. The binary knows a per-server `default_tools_approval_mode` key; it was not measured, so the provider can accept the elicitation of its own `koecode` server itself.
- **Context for one prompt**: `thread/inject_items` (stable) with a `developer` message before `turn/start` reaches the model (it answered with the injected code word) and does not show in the history (`thread/items/list` holds only the user message and the answer).
- **`thread/compact/start` is stable and works**: `{}` at once, then a turn of its own (`turn/started`, `contextCompaction` started and completed, `turn/completed`).
- **Subagents**: the child's notifications (`thread/status/changed`, `turn/started`, `item/*`, `thread/tokenUsage/updated`, `turn/completed`) arrive on the same connection with the child's `threadId`, without subscribing. The spawn shows as a `subAgentActivity` item (`kind: started`, `agentThreadId`, `agentPath`, `model`) and its end as another (`kind: completed`); the only `collabAgentToolCall` was `tool: "wait"` with empty `receiverThreadIds` and `agentsStates`. The child asked nothing.
- **`turn/steer`**: a wrong `expectedTurnId` gives error -32600 "expected active turn id `…` but found `…`"; after the turn ended, -32600 "no active turn to steer". The accepted steer gave `{turnId}` and no `userMessage` item before the interrupt.
- **Interrupt**: `turn/interrupt` gives `{}`, then `turn/completed` `interrupted`; the partial answer item never completed.
- **Failed turn**: `error` with `willRetry: false` then `turn/completed` `failed` with the same `error` (`message`, `codexErrorInfo`).
- **`thread/resume`** of a thread the server does not know: -32600 "no rollout found for thread id …". In attempt 1's recording a resume replayed the last `thread/tokenUsage/updated`; in this one the thread had only an interrupted turn, without usage, and the resume sent none.
- **`thread/items/list` of a thread the server does not know** (`unknown_thread`, 2026-11-22): -32601 "thread/items/list is not supported yet", not the -32600 "no rollout found" of `thread/resume`; 0.171.0 answers the same. A thread it knows without turns gives an empty list once named (`thread/name/set`); a probe outside the recorder, of a thread started and not named, got the same -32601 (also on 0.171.0). The Codex provider's `History` reads this answer as an empty history and returns every other error.
- **`thread/read` with `includeTurns`** sends a `deprecationNotice` (use `thread/turns/list` and `thread/items/list`); both lists work on a server that only reads, without resuming.
- **Plan mode** (`never` + `read-only`): asked for a plan without tools, the model answered in one message, wrote nothing and was asked nothing. (A recording of attempt 1 that asked it to write a file with apply_patch also gave no tool call and no approval; it is not kept.)
- **`item/permissions/requestApproval`** only comes with the feature `request_permissions_tool` (under development, off by default); its params carry `permissions` (`network`, `fileSystem`), `reason` and `cwd`, and `{permissions, scope: "turn"}` was accepted.
- Noise: `remoteControl/status/changed` after `initialize`, `mcpServer/startupStatus/updated` (starting, ready) per MCP server, `thread/goal/cleared` on resume, `turn/diff/updated` after edits.
