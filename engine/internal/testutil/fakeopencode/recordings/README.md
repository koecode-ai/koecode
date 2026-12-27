# OpenCode recordings

Event sequences of the real `opencode serve` (2.5.1, the version the provider was checked against; `meta.version` of each file, and what fakeopencode's `/api/info` reports). fakeopencode replays them, so the provider's tests run against what the real server sends without needing OpenCode itself.

## What they hold

| Recording | What happens |
|---|---|
| `text` | A text answer streamed with session.text.delta, from the execution's start to its success and idle. |
| `tool_completed` | The read tool, from its input to its success (no permission asked). |
| `tool_error` | The read tool on a missing file: the tool fails. |
| `permission` | A shell command asks permission (permission.asked), the client answers once (permission.replied) and the tool succeeds. |
| `permission_reject` | A shell command asks permission and the client rejects it: the tool fails. |
| `permission_parallel` | Two shell calls in one step ask two permissions at once; the client answers the first asked once, then the second once. |
| `permission_parallel_reject` | Two permissions at once; the client rejects the first asked. |
| `file_edited` | write asks permission (edit), the client answers once, the file is written and the session diff has it. |
| `question` | The question tool asks with a form (form.created), the client answers Red (form.replied) and the tool succeeds. |
| `question_reject` | The question tool asks with a form and the client cancels it. |
| `subagent` | The subagent tool starts a general subagent: a child session with our parentID that answers and goes idle. |
| `compacted` | A text answer, then /compact (POST /api/session/:id/compact) until the compaction ends. |
| `session_error` | The model answers HTTP 400: the step and the execution fail, then idle. |
| `abort` | A slow answer interrupted with POST /api/session/:id/interrupt: the execution is interrupted, then idle. |

Each file is JSON lines (see `recordings.go`): a `meta` line, then every `request` the recorder made, each followed by the `event`s `/api/event` sent until the next request. Every recording starts with `POST /api/session`. After each wait the recorder also reads `GET /api/session/:id`, `/permission` and `/form`, and at the end `/message?order=asc&limit=200` and `/diff`: these GETs are the *lookups* of the step they were made in, not steps. A lookup is stored by its path without the query.

Placeholders: `{{session}}` is our session id, `{{dir}}` the project folder, `{{root}}` the recorder's temporary folder and `{{home}}` the home folder. Other ids (messages, tool calls, permissions, forms, the child session) are kept as recorded. `server.connected` and `server.heartbeat` are not recorded: the fake sends its own.

## How a test uses one

Set `FAKEOPENCODE_RECORDING=<name>` (or a path to a `.jsonl`) in the fake server's environment (`script.EnvRecording`):

- A request that matches the recording's next step gets what the real server answered, and that step's events go to every `/api/event` subscriber. The recorded session becomes the one the client created (`POST /api/session`) or, when the client resumes instead, the session its first request names. The recorded user message takes the id the client chose for its prompt.
- A request that is not the next step plays nothing. Control routes answer as the real server does with nothing to say (`interrupt`, `synthetic`, `command`, `compact`, `agent`, `model`, the replies to permissions and forms, a form's `DELETE`).
- A GET is answered from the last lookup of its path recorded up to the step played last (so `GET …/permission` lists the permission while it is pending and nothing after the reply). Without one, lists are empty.
- Subscribe to `/api/event` before the request that plays a step: the events are not kept for later subscribers, as with the real server. `FAKEOPENCODE_PACE` (a Go duration) spaces them.
- Every request is logged to `FAKEOPENCODE_LOG` (`script.ReadLog`), including `GET /api/event`, so the test checks what the provider sent.

## Recording them again

```sh
go test -tags opencode_record -run TestRecord -v ./internal/testutil/fakeopencode/recordings
# one of them:
go test -tags opencode_record -run 'TestRecord/^permission$' -v ./internal/testutil/fakeopencode/recordings
```

It needs `opencode` 2.5.1 or newer (`$KOECODE_OPENCODE_BIN`, the PATH or `~/.opencode/bin/opencode`, as the e2e tests; the version in `$KOECODE_RECORD_OPENCODE_VERSION`, if set), `git` and nothing else (`$KOECODE_RECORD_DIR` writes the recordings there instead of here): no model account, no network for the model. Each scenario runs its own `opencode serve` with its own XDG folders (never the user's data or config), a random password and the injected config of the engine's `default` mode (edits, commands and the web ask). The model is a scripted OpenAI-compatible endpoint inside the test (`../scriptedmodel`, also used by the provider's tests against the real binary): a marker in the prompt (`[text]`, `[read]`, `[bash]`, `[question]`, `[task]`…) decides its answer, so every run calls the same tools. The prompt of a compaction carries OpenCode's summary `<template>`, and the scripted model fills its blanks: OpenCode 2 fails a compaction whose summary leaves the template's sections out. The server, its tools, permissions, forms, subagents, compaction and events are the real ones. The project folder is a git repository on branch `main`, named, since OpenCode reports the branch and a machine's default may be another. It takes about a minute and rewrites the `.jsonl` files here; then `go test ./internal/testutil/fakeopencode/...` checks them.

`detached_record_test.go` (same tag) runs the real binary through the provider with the scripted model (`[run <cmd>]`) and checks that a command of the shell tool sees no server password (`OPENCODE_PASSWORD` and `OPENCODE_SERVER_PASSWORD` empty) and that a detached command it starts ends when the session closes (`TestDetachedCommandEndsWithSession`).

Why a scripted model: a real model would not call the same tools every time, and OpenCode's free models are not dependable for it.

## Measured while recording (2.5.1)

- Every event is `{id, created, type, data}`, with `location` and `durable` on some; the session is `data.sessionID` (a form's is `data.form.sessionID`).
- A turn is an execution: `session.execution.started`, then `succeeded`, `failed` or `interrupted`. The prompt is `session.inbox.enqueued` (`inboxID`, `item`) and then `delivered`.
- Each model call is a step: `session.step.started`, then `ended` or `failed`, both with the `files` it changed and its `tokens`.
- Text streams as `session.text.started`, `delta` and `ended`, by assistant message and ordinal.
- A tool is `session.tool.input.started`, `called`, then `success` or `failed` (and `progress` while it runs).
- `permission.asked` has `id`, `action`, `resources` and `source {messageID, id}` (the tool call); `permission.replied` closes it. Two permissions asked in one step stay open together. Rejecting one rejects every open permission of the session, and the execution is interrupted.
- The question tool asks with a form: `form.created` (`form {id, sessionID, metadata {kind: question, tool {messageID, id}}, fields}`), then `form.replied` or `form.cancelled`. A reply answers 204. A cancelled form interrupts the execution.
- The subagent is a `session.created` with `parentID` = our session and its `agent`; its events carry its own session. When it ends, our session takes another step (the subagent's summary).
- Compaction: `session.compaction.started`, `delta` and `ended` (or `failed`).
- A model error: the step fails and the execution fails with a structured error (`type`, `message`, `status`, `retryAfterMs`) (`session.retry.scheduled` announces a retry; none of these recordings has one).
- Interrupt (`POST /api/session/:id/interrupt`) ends the execution `interrupted`.
- `GET /api/session/:id/message` is newest first unless `order=asc`; its `cursor.next` stays set until a page comes back empty.
- Two recordings of a scenario give the same requests, with their answers and lookups, and the same events of each session, each in its order; between requests and events, and between a session and its subagent's, the order changes from run to run. So does the order of the work OpenCode does in parallel with the turn: a step's tools run at once (their shells and results come as the commands end), and a subagent's result reaches its parent's inbox while the parent's step goes on. A pass on Linux (Ubuntu 22.04) gave the same, besides `provider.updated` and `model.updated`, sent once on macOS and twice on Linux, and the hashes of `session.instructions.updated`. The comparison (`compare.go`) takes the parallel work as a set and leaves those out, as `docs/agent-tests.md` lists. `session_error` was recorded again on 2026-12-10, after the scripted model's error body gained its `type`.
