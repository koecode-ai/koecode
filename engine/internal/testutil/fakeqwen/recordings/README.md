# Qwen Code recordings

What the real Qwen Code CLI (`qwen`, **0.29.9**, npm `@qwen-code/qwen-code`) sent while its terminal interface ran in a PTY against the scripted model (`../scriptedmodel`), recorded on 2026-12-12 on macOS: no account, no key, no quota, no network. They are what `fakeqwen` replays (`../main.go`).

Qwen Code reaches the scripted model through a model of its `modelProviders` (Chat Completions, `security.auth.selectedType` `openai`), written in the settings of a temporary home. The recorder writes nothing in the developer's `~/.qwen`.

## What they show

| Recording | What it shows |
|---|---|
| `text` | A prompt sent through the input file (`submit`). UserPromptSubmit, answered with `additionalContext`, which reaches the model as a part `<qwen:user-prompt-submit-context>` before the prompt. The reply on the dual output (`user`, `stream_event`s, `assistant` with its usage), Stop, OSC `working` and `done`. No `result` line. Then `/quit`: SessionEnd (`prompt_input_exit`) and `session_end`. |
| `permission` | `run_shell_command` asks in the default mode: PreToolUse, PermissionRequest, OSC `blocked kind=permission`, Notification `permission_prompt`, then `control_request` (`can_use_tool`). Allowed from the input file: `control_response` `success`, PostToolUse, Stop. |
| `permission_refused` | The same request refused from the input file: `control_response` with `allowed: false`, PostToolBatch with the call `cancelled`, OSC `done`. No PostToolUse and no Stop: the refusal ends the turn. |
| `permission_terminal` | The same request answered in the terminal: Enter on the dialog's first option («Yes, allow once»). `control_response` reports it, the command runs, Stop. |
| `permission_late` | Answered in the terminal, then from the input file: the late answer gets `control_response` `error` («unknown request_id»). |
| `question` | Qwen's own `ask_user_question`, not excluded: OSC `blocked kind=question` and a `control_request` `can_use_tool` for it. `allowed: true` from the file answers it with no answers («No valid answers were provided.») and the turn goes on. |
| `cancel` | A slow answer interrupted by one Ctrl+C after three chunks: OSC `idle`, Notification `idle_prompt`, the dual output's `assistant` with the partial text and usage 0. No Stop, no StopFailure, no `result`. |
| `failed` | The model answers HTTP 400: OSC `error`, StopFailure (`invalid_request`, with the model's message). No Stop. |
| `clear` | A text turn, then `/clear` sent with `submit`, which runs it as a command: SessionEnd (`clear`) with the old `session_id`, SessionStart (`clear`) with a new one, and the next turn's hooks and dual output under the new id, with no new `session_start`. |
| `resume` | A text turn, `/quit`, then `--resume <id>`: SessionStart (`resume`) with the same `session_id`, a new `session_start` on the new dual output, prompt ids that go on (`…########2`), and a request to the model that holds the first turn (`earlier: 2`). |
| `mcp` | `list_tasks` of the engine's MCP server, given with `--mcp-config`, with `--exclude-tools ask_user_question`. The model looks the deferred tool up (`tool_search select:…`) and runs it with `tool_call`. The hooks and `control_request` name `mcp__koecode__list_tasks`; it asks, and is allowed from the file. The request's tools have no `ask_user_question`. |
| `mcp_allowed` | The same with `--allowed-tools mcp__koecode__list_tasks`: no `control_request`. |
| `subagent` | The agent tool (deferred, so found with `tool_search` and run with `tool_call`) asks; allowed, it starts a general-purpose subagent in the background: SubagentStart (`agent_id` `general-purpose-<call id>`), the subagent's request, its tool hooks with that `agent_id`, SubagentStop. The subagent's command cannot ask: PermissionRequest fires, but there is no `control_request` and the call fails. The main turn's Stop comes before SubagentStop; the subagent's task-notification then opens a turn with no UserPromptSubmit, ended by its Stop. |
| `inturn` | Yolo mode (nothing asks). The recorder answers PostToolUse with `additionalContext`: the model's next request has it at the end of the tool's result. |
| `acp_load` | A TUI conversation whose UserPromptSubmit got `additionalContext`, `/quit`, then `qwen --acp` and `session/load` of it. SessionStart (`resume`), the turn replayed as `user_message_chunk` and `agent_message_chunk` (the hook's context is not replayed), then a `session/prompt` that goes on with the conversation. |
| `acp_to_tui` | A conversation made over ACP (`session/new`, one prompt), then the TUI with `--resume` of its id: SessionStart (`resume`) and a second turn whose request holds the first. |

## Measured while recording

- **No `result` in the TUI.** `session_start` lists `result` among `supported_events`, but the TUI's dual output never writes one: its bridge has no way to (0.29.9's source). A turn's end comes from the hooks: Stop when it completes, StopFailure when it fails.
- **`done` and `idle_prompt` in the middle of a turn.** Whenever the model answers with tool calls, OSC `done` and a Notification `idle_prompt` come before the tools run: the TUI is idle for a moment between the answer and the calls (`permission`, `mcp`, `subagent`, `inturn`). Neither ends a turn.
- **How turns end without Stop.** A refused permission (from the file or the terminal) ends the turn with `control_response` `allowed: false` and PostToolBatch `cancelled`. A Ctrl+C ends it with OSC `idle` and Notification `idle_prompt`. Neither has Stop, StopFailure or `result`.
- **Ids of a call.** `control_request` names the call by the id the model gave it (`call_1_0`), which is PreToolUse's `tool_call_id`. PreToolUse's `tool_use_id` is the CLI's own (`toolu_<ms>_<random>`). PostToolUse carries both, and PostToolBatch has the model's in both fields.
- **Order between channels.** The hooks, the dual output and the OSC reports are three channels, and their order varies. For the same answer, Stop usually comes before the dual output's `assistant` line. PreToolUse may come before the `assistant` line that holds the call.
- **A turn that starts without UserPromptSubmit.** A background subagent's task-notification starts a turn of its own, with no hook. Its start shows only on the dual output (`user` with the notification) and on OSC `working`.
- **Deferred tools.** The tools of the MCP servers and the agent tool are not among the request's tools. The model gets their names in a system reminder, reviews one with `tool_search` and runs it with `tool_call`. The hooks, `control_request` and `--allowed-tools` use the tool's own name. The dual output's `assistant` names `tool_call`, with the tool in its input.
- **Background subagents cannot ask.** A subagent's call that needs permission fails («background agents cannot prompt»). PermissionRequest fires with its `agent_id`, but there is no `control_request` and no OSC `blocked`.
- **Context from hooks.** UserPromptSubmit's `additionalContext` goes to the model as a part before the prompt. PostToolUse's goes at the end of the tool's result. An HTTP hook's answer is read as JSON (`Content-Type: application/json`).
- **Startup.** OSC `idle` comes before SessionStart. InstructionsLoaded (the CLI's `output-language.md`) comes before it too.
- **ACP.** `session/load` reads a conversation the TUI wrote, and `--resume` reads one ACP made. The hooks of the system defaults file run under `--acp` too. Closing the ACP process fires SessionEnd twice.
- **Model requests after a turn.** The follow-up suggestions and the background memory agents ask the model after every turn. The recordings turn them off (`ui.enableFollowupSuggestions`, `memory.enableManagedAutoMemory`, `memory.enableManagedAutoDream`), as they do the tips.
- **Network.** None: the recorder's proxy refused no connection.
- **Two passes.** Two passes in a row give the same lines, except for what depends on timing: how many MessageDisplay hooks come and how much text each has, whether a Notification `idle_prompt` carries a `prompt_id`, and the order between the channels.
- **Not exercised.** SessionDelete, UserPromptExpansion, PreCompact, PostCompact, PermissionDenied, TodoCreated, TodoCompleted and FileChanged are installed but no scenario fires them.

## On Linux

Recorded again on 2026-12-12 on Linux (Ubuntu 24.04, x86_64, Node 24) with the same 0.29.9 and the same scripted model, the recorder cross-compiled (below). All sixteen hold the facts above: `recordings_test.go` passes on them, run there. They differ from these only in what two passes differ in (above), and in:

- the model's requests: «My operating system is: linux» where these say `darwin`;
- `content_length` of a tool's response in PostToolUse and PostToolBatch (`permission`, `permission_terminal`, `permission_late`, `inturn`, `subagent`): the CLI counts the raw text, before the recorder normalizes it, so it follows the length of the process group id (`Process Group PGID: 0`) and of the paths the placeholders stand for (the subagent's `output_file`);
- `duration_ms` in the subagent's task-notification, its run time, which the text keeps and which differs between two passes too;
- the screens, which are references;
- in one of two passes, the place of two lines in their own channel, which follows timing: `permission_late`'s `control_response` `error` (when the CLI reads the late answer from the input file) and, in `acp_load`, the `qwen/notify/session/…` notifications among the replayed chunks. The other pass had them where these do.

No hook, `control_request`, `control_response`, stream line's type or OSC report differs. The files here stay the macOS ones; the Linux ones are not kept, since they hold the same facts.

```sh
GOOS=linux GOARCH=amd64 go test -c -tags qwen_record -o qwen-record.test ./internal/testutil/fakeqwen/recordings
GOOS=linux GOARCH=amd64 go test -c -o recordings.test ./internal/testutil/fakeqwen/recordings
# on the Linux machine, with qwen 0.29.9 on the PATH:
KOECODE_RECORD_DIR=<folder> ./qwen-record.test -test.run '^TestRecord$' -test.v
# the checks of recordings_test.go, on the recordings of the folder it runs in:
(cd <folder> && <path>/recordings.test)
```

## On Windows

Recorded again on 2026-12-12 on Windows 11 (build 26300, x86_64, Node 26) with the same 0.29.9, installed in a folder of its own (`npm install -g --prefix <folder>`), and the same scripted model, the recorder cross-compiled (below) and run over SSH, the TUI in the engine's pseudoconsole (ConPTY). All sixteen hold the facts above: `recordings_test.go` passes on them, run there. They differ from these only in what two passes differ in, in what the Linux ones differ in (`content_length`, the subagent's `duration_ms`, the screens; the two lines of `permission_late` and `acp_load` had their Linux places), and in:

- the model's requests: «My operating system is: win32» and «Shell commands run under: cmd.exe» where these say `darwin` and `bash`;
- the command `[run]` runs, `type nul > koe-marker.txt` (`scriptedmodel.Command`: `cmd.exe` has no `touch`), wherever the call shows: the hooks' `tool_input`, the dual output's input and permission suggestions;
- the separators of the paths, backslashes, in the hooks' `transcript_path` and `file_path` and in the launch's arguments.

No hook, `control_request`, `control_response`, stream line's type or OSC report differs: the pseudoconsole passes the OSC 7501 reports on as they are. The Windows ones are not kept either.

```sh
GOOS=windows GOARCH=amd64 go test -c -tags qwen_record -o qwen-record.test.exe ./internal/testutil/fakeqwen/recordings
GOOS=windows GOARCH=amd64 go test -c -o recordings.test.exe ./internal/testutil/fakeqwen/recordings
# on the Windows machine, in PowerShell, with the CLI's npm shim named:
$env:KOECODE_QWEN_BIN = "<folder>\qwen.cmd"; $env:KOECODE_RECORD_DIR = "<recordings>"
.\qwen-record.test.exe -test.run '^TestRecord$' -test.v
```

## Format

A recording is a JSON-lines file (`recordings.go`). The first line is the `meta` (name, version, description), then, in the order they reached the recorder:

| Kind | What |
|---|---|
| `launch` | A start of the CLI: `transport` `tui` (in a PTY of 120×40) or `acp`, and its `args`. |
| `input` | A line the recorder appended to the input file: `submit` or `confirmation_response`. |
| `keys` | Keys typed into the terminal, with their `action`: `answer`, `cancel`, or `command` (`/quit`). |
| `hook` | A hook's `body` as posted, and the recorder's `answer`. |
| `stream` | A line of the dual output (`--json-file`). |
| `report` | An OSC 7501 report (`state=…:app=qwen-code…`), when it differs from the one before. |
| `acp` | A JSON-RPC message of `qwen --acp`, `from` `client` or `agent`. |
| `model` | One request to the model: how many messages came `earlier`, the messages after the last of the model's (their parts, longer ones cut in the middle), and the tools when they changed. |
| `screen` | The screen at a key point, as the engine's emulator saw it: a reference. The raw PTY output is not kept. |
| `exit` | The CLI's exit code. |

Placeholders, so a recording plays anywhere and two passes compare: `{{session}}` the conversation the recorder started, `{{dir}}` the project, `{{home}}` the CLI's home, `{{root}}` the recorder's folder (also as the screen shortens it), `{{files}}` the session's files (the dual output, the input file, the defaults file), `{{hook_url}}` the hooks' URL, `{{model_url}}` the model's, `{{koecode_mcp}}` the engine's MCP server, `{{install}}` the CLI's installation, `{{project}}` the name the CLI gives the project under `~/.qwen/projects`, `{{hash}}` the hash it adds to some of them, `{{date}}` the day it tells the model, `{{uuid:N}}` every other id (UUIDs and its `toolu_…` ids), `{{time}}` every timestamp. Times, durations and process ids are 0.

`recordings_test.go` checks that every recording is normalized, that they hold one version, and that each still shows the facts above.

## Recording them again

```sh
go test -tags qwen_record -run '^TestRecord$' -v ./internal/testutil/fakeqwen/recordings
# one scenario:
go test -tags qwen_record -run '^TestRecord$/^cancel$' -v ./internal/testutil/fakeqwen/recordings
```

The CLI is `$KOECODE_QWEN_BIN` or `qwen` on the PATH, and it must report the version the recordings hold, or `$KOECODE_RECORD_QWEN_VERSION` to record another. `$KOECODE_RECORD_DIR` writes the recordings there instead of here. It takes about two and a half minutes for all of them, and rewrites the `.jsonl` files here.

Each scenario runs the CLI as the engine would, with:

- a home and a temporary folder of its own (`HOME`, and `USERPROFILE` on Windows), and every variable of the developer's with a prefix `QWEN_`, `OPENAI_`, `DASHSCOPE_`, `ANTHROPIC_`, `GEMINI_`, `GOOGLE_`, `OPENROUTER_`, `REQUESTY_`, `BAILIAN_` or `MODELSCOPE_` unset, and every proxy variable;
- an HTTP hook for each of the 23 events in a system defaults file (`QWEN_CODE_SYSTEM_DEFAULTS_PATH`), posting to the recorder;
- its dual output and input file (`--json-file`, `--input-file`) in a folder of the session's;
- a proxy in front of the scripted model that records each request;
- an HTTP proxy that refuses every connection off the machine: a recording where the CLI tried one fails;
- for `mcp`, the engine's MCP server as a stdio double in the test binary.

A recording fails when it would hold the real home, the user name or a path of the machine (`recfile.CheckPrivate`, `recfile.Unnormalized`) (an account named like the engine, `koecode`, is looked for without the engine's own names, its home in the whole recording, also as JSON escapes a Windows path), or when what it waits for does not come. The CI never runs it (build tag `qwen_record`); it vets it.
