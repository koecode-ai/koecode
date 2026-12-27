# Claude Code recordings

What the real Claude Code CLI **2.1.341** (`meta.version` of each file, and what `fakeclaude --version` reports while it replays one) sent while the engine drove it, recorded on 2026-12-10 on macOS against the scripted model (`../scriptedmodel`): no Anthropic account, no key, no quota. fakeclaude replays them, so the provider's tests run against what the real CLI sends without needing it (`TestRecordedTurns` and `TestRecordedPrints` in `internal/provider/claudecode`).

## What they hold

| Recording | What happens |
|---|---|
| `text` | `[text]`: UserPromptSubmit, the reply in the transcript, Stop. |
| `permission` | `[bash]` (a `curl` to a closed port): PreToolUse, PermissionRequest, the engine allows it once, PostToolUse, Stop. |
| `permission_refused` | The same request, refused by the engine: Interrupt (`permission_denied`), the refusal in the transcript, no Stop. |
| `question` | `[question]`: AskUserQuestion (Red or Blue) as a PermissionRequest, the engine picks Red, PostToolUse with the answer, Stop. |
| `mcp` | `[list-tasks]`: `mcp__koecode__list_tasks` of the engine's MCP server (a stdio double, `main_test.go`), allowed without asking. |
| `subagent` | `[task]`: Agent starts a `general-purpose` subagent in the background: SubagentStart, PostToolUse («Async agent launched»), the main turn's Stop; the subagent answers a second later (`[late-child]`: its transcript under `subagents/`, SubagentStop), and its `<task-notification>` opens a turn (UserPromptSubmit, Stop). |
| `compact` | A text turn, then `/compact`: PreCompact (`manual`), two SubagentStop of the compaction (empty `agent_type`), SessionStart (`compact`), PostCompact, the summary in the transcript. |
| `clear` | A text turn, then `/clear`: SessionEnd (`clear`) and SessionStart (`clear`) of a new conversation with its own transcript. |
| `cancel` | `[slow]` streams a long answer; the engine cancels (Escape): Interrupt (`stop`), the partial answer and «[Request interrupted by user]» in the transcript, no Stop. |
| `failed` | `[fail]`: the model answers HTTP 400 every time: StopFailure (`unknown`), the error as the assistant's text. |
| `print_text` | `claude -p` as a plan agent runs it (`claudecode.PrintArgs`): `system/init`, the reply, `result`, exit 0. |
| `print_tool` | `claude -p` with `Bash(echo:*)` allowed: the call, its result (`hi`), the reply. |
| `print_denied` | `claude -p` (`dontAsk`) with Bash not allowed: `system/permission_denied`, the refusal as the tool's error, the model goes on, exit 0. |
| `print_mcp` | `claude -p` calling `list_tasks` of the job's MCP server, allowed by the job. |
| `print_failed` | `claude -p` when the model answers HTTP 400: a `result` with `is_error: true` (subtype `success`), exit 1. |

Format (see `recordings.go`): a `meta` line (with the engine's permission mode of the session), then, in the order they came, what the engine typed (`input`: a prompt, or the keys of an answer or a cancel), each hook with the engine's answer (`hook`), each status line's data (`status`), each transcript line (`transcript`, its file relative to the project's folder of transcripts), each OSC 7501 report to the terminal (`report`) and, at a few points, the screen as the engine's emulator saw it (`screen`, a reference that is never replayed). A recording of `claude -p` holds its stdout lines and its exit code.

The transcript lines kept are those the engine reads (`user`, `assistant`, `system`, `attachment`, `continued-in`), without the listings the CLI attaches for the model (its system prompt, skills, agents, deferred tools, its git attribution) nor the text it renders of each attachment (`TranscriptLine`); 2.1.341 also writes `mode`, `permission-mode`, `atis-latch`, `api-request-*`, `file-history-snapshot` and `last-prompt` lines, which are left out.

Placeholders (`normalize.go`), so a recording plays anywhere: `{{session}}` is the engine's conversation (`--session-id`), `{{uuid:N}}` every other id (UUIDs, the subagents' ids, a background task's `runId`), `{{time}}` every timestamp, `{{slug}}` the conversation's name of random words, `{{dir}}` the project, `{{projects}}` the CLI's folder of its transcripts, `{{home}}` its home, `{{tmp}}` its folder of temporary files, `{{socket}}` the messaging socket of `claude -p`, `{{hook_url}}` the hooks' URL. Times and durations (every number under a key ending in `_ms` or `Ms`, and `<duration_ms>` in a text), pids and the CLI's token estimates of a compaction are 0. Ids the scripted model makes (`msg_scripted_N`, `toolu_scripted_N_M`) are the same on every run.

Two recordings of one scenario compare stream by stream (`Streams`): what the engine typed with the hooks, the status lines, the reports, the lines of `claude -p`, and each transcript file. Within a stream the order is the CLI's; between streams it changes by milliseconds from run to run, and the ids are numbered in the streams' order (`Normalizer.Number`), not in the order they came, so it does not move them. Two passes of the whole set in a row gave the same streams in every recording. A pass on Linux (Ubuntu 22.04) gave the same, besides the platform (`osVersion`, the shell's name) and, in `cancel`, how much of the slow answer streamed before the cancel; there the CLI's socket is in the user's runtime folder (`/run/user/<uid>/cc-socks/`), which is `{{socket}}` too. Under load, one pass on Linux left the prompt of two scenarios in the TUI's input box, unsent; they passed again, as four more passes did. The comparison (`compare.go`) leaves those out, as `docs/agent-tests.md` lists.

## How a test uses one

Set `FAKECLAUDE_RECORDING=<name>` (or a path to a `.jsonl`) in fakeclaude's environment (`script.EnvRecording`). The fake reads its flags and the hooks of `--settings` as with a script, then plays the recording in order: hooks are POSTed (or run, for command hooks) with this run's values in the placeholders and a new id for each `{{uuid:N}}`, status lines go to the statusLine command, transcript lines are appended under `$HOME/.claude/projects`, reports are written to the terminal. At each `input` it waits for the engine to type the same thing (a prompt up to its Enter, or the same keys) and ends with code 3, saying why on stderr and in `FAKECLAUDE_LOG`, when it types something else. After the last line it logs `replay done` and stays at rest. With `-p` it writes the recorded stdout lines and exits with the recorded code.

`FAKECLAUDE_REPLAY_PACE=<duration>` (`script.EnvReplayPace`) makes the replay wait that long after a transcript line, a status line or a report, before a line of another kind and at the end. The engine follows those three on its own, beside the hooks, so at full speed which of its sources comes first changes by milliseconds from run to run; with the pause it has read each one before the CLI goes on. `TestRecordedEventsGolden` replays every TUI recording so and pins the events the session gives, normalized, in `internal/provider/claudecode/testdata/golden/recorded-<name>.events.golden`.

## Recording them again

```sh
go test -tags claude_record -run '^TestRecord$' -v ./internal/testutil/fakeclaude/recordings
# one of them:
go test -tags claude_record -run '^TestRecord$/^permission$' -v ./internal/testutil/fakeclaude/recordings
```

It needs `claude` 2.1.335 or newer (`$KOECODE_CLAUDE_BIN`, the PATH or `~/.local/bin/claude`; the version in `$KOECODE_RECORD_CLAUDE_VERSION`, if set) and nothing else (`$KOECODE_RECORD_DIR` writes the recordings there instead of here): it takes under a minute and rewrites the `.jsonl` files here; then `go test ./internal/testutil/fakeclaude/... ./internal/provider/claudecode/` checks them. A recording that differs from the committed one only where the CLI changed is the point of recording again: `git diff` shows what the new version sends.

Each scenario runs the CLI through the engine's own provider (`claudecode.New`, the session's settings, `--session-id`, the PTY of 120×40), with:

- an environment of its own: every `ANTHROPIC_*` and `CLAUDE*` variable of the developer unset, a temporary `HOME` (never the user's `~/.claude` nor `~/.claude.json`), `ANTHROPIC_BASE_URL` pointing at the scripted model, `ANTHROPIC_AUTH_TOKEN=scripted`, `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`, `CLAUDE_CODE_DISABLE_OFFICIAL_MARKETPLACE_AUTOINSTALL=1` and `CLAUDE_CODE_TMPDIR` under the test's folder (`scriptedmodel.Env`);
- `$HOME/.claude.json` with `hasCompletedOnboarding` and the project's `hasTrustDialogAccepted` (`scriptedmodel.AccountJSON`);
- an HTTP proxy that refuses every connection off the machine: a recording where the CLI tried one fails;
- a tap between the CLI and the engine's hook server: the session's settings file names the recorder's server, which records each hook and status line and passes it on to the engine, whose answer goes back to the CLI;
- the permission mode `acceptEdits` (below).

A recording fails when it would hold the real home, the user name or a path of the machine (`checkPrivate`), or when what it waits for does not come in 90 s. The CI never runs it (build tag `claude_record`); it vets it.

`TestStalledPrompt`, under the same tag and with the same real CLI, writes no recording: it stops the CLI's process for a moment while the engine types a prompt (so it needs signals: macOS or Linux), and checks that the CLI takes it whole, once, and that the engine knows it by its id. Run it when the typing, or the CLI, changes:

```sh
go test -tags claude_record -run '^TestStalledPrompt$' -v ./internal/testutil/fakeclaude/recordings
```

`TestPromptAfterOneLeftInTheBox`, run the same way, leaves a prompt in the CLI's input box, cut or whole, also one so long that the CLI scrolls the box, and checks that the CLI takes the next one alone. Run it too when the CLI draws its box otherwise.

## Measured while recording (2.1.341)

- **Without login.** The TUI starts with no account against `ANTHROPIC_BASE_URL` and `ANTHROPIC_AUTH_TOKEN` (sent as `Authorization: Bearer`) and shows «API Usage Billing» under the model. With `ANTHROPIC_API_KEY` instead it shows a «Detected a custom API key» dialog whose default is «No (recommended)», and then says «Not logged in». Requests go to `POST /v1/messages?beta=true`, streamed.
- **Dialogs.** In a new home the CLI first shows its theme and onboarding screens (`hasCompletedOnboarding` skips them), then the folder-trust dialog, whose default is «No, exit» (`projects[<dir>].hasTrustDialogAccepted` skips it). No other dialog came.
- **Network.** Without the two variables above, the CLI connected through the proxy to `api.anthropic.com` (6 times), `downloads.claude.ai` (4), `github.com` and `raw.githubusercontent.com` (once each: the official plugin marketplace) in a short session. With `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` and `CLAUDE_CODE_DISABLE_OFFICIAL_MARKETPLACE_AUTOINSTALL=1`, none. It writes `$HOME/Applications/Claude Code URL Handler.app` (inside the temporary home).
- **Model requests.** The first prompt of a conversation makes a request with no tools for the session's title before the turn's. A request's last message may be one of role `system` (the environment), after the user's. `/compact` makes two requests that ask for text only. An HTTP 400 is tried six times in all, in the TUI and with `-p`.
- **Permission mode.** Without `--permission-mode` (the engine's `default` mode) the CLI runs in its `auto` mode, which 2.1.341 announces as its default and whose classifier asks the model about each tool call. The recordings run in `acceptEdits`: there `touch` and the other file commands run without asking, and `curl` asks.
- **Answer timing.** The CLI reports a request (the blocked report and the PermissionRequest hook) before its dialog takes keys: an answer typed right away (under a second, on 2.1.337 as on 2.1.341) goes to the input box instead, and the dialog stays open. The recorder answers a second after the hook.
- **Subagents.** `Agent` runs in the background: its PostToolUse comes right after SubagentStart, and its end is a `<task-notification>` that opens a turn of its own (UserPromptSubmit, Stop). A subagent that answers at once ends at the same time as the turn that started it, in either order (its SubagentStop before or after the turn's Stop); hence `[late-child]`.
- **`claude -p` failures.** The `result` of a failed run has `is_error: true` with subtype `success`, and the exit code is 1.
