# ACP agent recordings

What the real ACP agents of the engine's catalogue sent while the engine's ACP provider drove them, recorded on 2026-12-10 on macOS against the scripted model (`../scriptedmodel`, which gives each agent its wire of `internal/testutil/scriptedmodel`): no account, no key, no quota.

| Agent | Version | How it reaches the scripted model |
|---|---|---|
| Gemini CLI (`gemini`) | **0.73.0** (npm `@google/gemini-cli`) | `GOOGLE_GEMINI_BASE_URL` (the Google GenAI SDK's base URL, which the CLI takes as its «gateway» authentication) with `GEMINI_API_KEY=scripted`: the GenerateContent wire. |
| GitHub Copilot CLI (`copilot`) | **1.0.128** (npm `@github/copilot`) | Its documented BYOK variables (`copilot help environment`): `COPILOT_PROVIDER_TYPE=openai`, `COPILOT_PROVIDER_BASE_URL`, `COPILOT_PROVIDER_API_KEY`, `COPILOT_MODEL`, with `COPILOT_OFFLINE=true`: the Chat Completions wire. |
| Grok Build (`grok`) | **1.0.106** (xAI's installer) | `$HOME/.grok/config.toml`: a model of its own with `base_url` and `api_key`, as default: the Chat Completions wire. |

fakeacp replays them (`FAKEACP_RECORDING`), so the provider's tests run against what each agent sends without needing it (`recorded_test.go` in `internal/provider/acp`). Antigravity is not recorded: see the end.

## What they hold

Each agent has a recording of each scenario (`<agent>_<scenario>.jsonl`), the scenarios of Claude Code's that apply to an ACP agent:

| Scenario | Prompt | What happens |
|---|---|---|
| `text` | `[text]` | The answer in chunks, `end_turn`. |
| `bypass` | `[run]` | Copilot only. The session selects `allow_all=on` and creates the marker without a permission request. |
| `permission` | `[run]` | The model runs `touch koe-marker.txt`; the agent asks (`session/request_permission`), the engine allows it once, the file is created, the model answers «Done.». |
| `permission_refused` | `[run]` | The same request, refused (`reject_once`). Gemini tells the model and goes on («Done.»); Copilot ends the turn with «Info: Operation cancelled by user» as its answer; Grok ends it `cancelled`. |
| `question` | `[question]` | Grok only (below). |
| `mcp` | `[mcp]` | `list_tasks` of the engine's MCP server (`koecode`, given in `session/new`; in the recorder a stdio double, `stdiomcp.KoeCodeTest`). Every agent asks before an MCP tool as before any other; allowed, it runs. |
| `cancel` | `[slow]` | A long answer; after three chunks the engine sends `session/cancel` and `session/prompt` ends `cancelled`. |
| `failed` | `[fail]` | The model answers HTTP 400. Gemini answers `session/prompt` with the model's error; Grok with «Internal error» (the model's message goes in its `_x.ai/session_notification`); Copilot ends the turn `end_turn`, with «Error: 400 The scripted model refuses this prompt.» as its answer. |

Format (`recordings.go`): a `meta` line (name, agent, version, the engine's permission mode), then every message the engine sent the agent (`client`) followed by the messages the agent sent until the engine's next one (`agent`): the shared JSON-RPC format of `recfile` (`rpc.go`), the same as Codex's.

Placeholders, so a recording plays anywhere: `{{session}}` the agent's session, `{{dir}}` the session's folder, `{{home}}` the agent's home, `{{root}}` the recorder's folder, `{{koecode_mcp}}` the command of the engine's MCP server, `{{install}}` the agent's installation (its npm `node_modules`, or the folder of its executable), `{{uuid:N}}` every other UUID, `{{time}}` every timestamp. A folder is also replaced where it appears escaped in a URL (`%2F`), as Grok names its session files. Times and durations (keys ending in `Ms`, `_ms` or `At`), pids and `usage_update`'s `used` are 0; a command's `env` (Grok builds it from a map) is written sorted; the operating system in a user agent is `(recording-os)` and the folder Grok was built in, up to its sources' `crates/`, is `/agent-build/crates/` (another folder on each platform).

## How a test uses one

Set `FAKEACP_RECORDING=<name>` (or a path to a `.jsonl`) in fakeacp's environment (`script.EnvRecording`). The fake answers each message of the engine that matches the next step (the same method, or an answer to the same id) with what the agent sent after it: a new session id at `session/new`, `{{dir}}` the `cwd` the engine gave, a new id for each `{{uuid:N}}`, the time now in `{{time}}`. The agent's answer to a request of the engine carries that request's id in whichever step it comes (`session/prompt`'s comes after the turn's permissions). A step whose message is a notification or a request the agent refused may be passed over; a request that matches nothing is answered «method not found». The engine's answers to the agent's requests are logged (`script.Answers`), so a test checks what the engine chose.

## Recording them again

```sh
KOECODE_GEMINI_BIN=… KOECODE_COPILOT_BIN=… KOECODE_GROK_BIN=… \
  go test -tags acp_record -run '^TestRecord$' -v ./internal/testutil/fakeacp/recordings
# one agent, or one scenario:
go test -tags acp_record -run '^TestRecord$/^grok$' -v ./internal/testutil/fakeacp/recordings
go test -tags acp_record -run '^TestRecord$/^gemini$/^cancel$' -v ./internal/testutil/fakeacp/recordings
```

Each agent is found in `$KOECODE_<ID>_BIN` or the PATH, and must report the version its recordings hold (`Version`), or `$KOECODE_RECORD_<ID>_VERSION` (`KOECODE_RECORD_GROK_VERSION`…) to record another; `$KOECODE_RECORD_DIR` writes the recordings there instead of here (the canary, `docs/agent-tests.md`). Gemini and Copilot install with `npm install --prefix <folder> @google/gemini-cli @github/copilot` in any folder (never global); Grok with xAI's installer. It takes a minute or two for the three, rewrites the `.jsonl` files here, and `go test ./internal/testutil/fakeacp/... ./internal/provider/acp/` checks them; `git diff` shows what a new version sends.

Each scenario runs the agent through the engine's own ACP provider (`acp.New`, the catalogue's command for it), with:

- an environment of its own: a temporary `HOME` and `TMPDIR` (never the user's `~/.gemini`, `~/.copilot` or `~/.grok`), every variable of the developer's with a prefix `GEMINI_`, `GOOGLE_`, `COPILOT_`, `GH_`, `GITHUB_`, `XAI_`, `GROK_`, `OPENAI_` or `ANTHROPIC_` unset, and the agent's settings (`scriptedmodel.Agent`);
- an HTTP proxy that refuses every connection off the machine: a recording where the agent tried one fails. None of the three tried one;
- a tap between the provider and the agent: the catalogue's command runs the test binary, which runs the agent and records each line both ways;
- the engine's MCP server, a stdio double in the test binary.

A recording fails when it would hold the real home, the user name or a path of the machine (`recfile.CheckPrivate`, `recfile.Unnormalized`), or when what it waits for does not come. The CI never runs it (build tag `acp_record`); it vets it.

## Measured while recording

- **Gemini's two ways.** Gemini CLI has a hidden `--fake-responses <file>` flag «for testing», which plays a fixed list of model responses in order, whatever the request: it needs a flag the engine does not pass and cannot answer what the agent asks. Its base URL reaches the same scripted model as every other agent and runs the agent as the engine launches it, so the recordings use it.
- **Gemini and folder trust.** With folder trust on (its default), Gemini CLI starts no MCP server in a folder the user has not trusted, the engine's `koecode` included, and says nothing over ACP. The recordings turn folder trust off (`security.folderTrust.enabled`). In a real session the engine's MCP tools are only there once the user trusts the project's folder in Gemini.
- **Copilot offline.** With `COPILOT_OFFLINE=true` and the BYOK variables the CLI needs no GitHub login and opened no connection off the machine. It reports `configOptions` and modes whose ids are URLs, which the engine does not know (it logs them).
- **Grok and permissions.** Grok runs the commands it judges safe without asking (`touch` among them). The recordings add a rule of the user's to `config.toml` (`[permission] rules`, `ask` for `touch *`) so it asks.
- **Grok and MCP.** Grok defers the MCP servers' tools: the model calls `use_tool` with `tool_name` `koecode__list_tasks`. Grok makes a request for the session's title (its only tool, `session_title`) and adds a reminder as a second user message when the MCP servers connect.
- **Grok's questions.** Grok's `ask_user_question` asks the client through its own extension, `_x.ai/ask_user_question`, which the engine does not implement: the engine answers «method not found», the tool fails, no question reaches the user, and the turn goes on. Gemini CLI and Copilot CLI offer the model no tool to ask the user.
- **Refusal.** A refused permission ends Grok's turn `cancelled` (the engine reports the turn interrupted); Gemini and Copilot go on.
- **Two passes.** Two passes in a row give the same messages in every recording. What changes is their order where the agent sends them from parallel work (Copilot's `configOptions` and `available_commands_update`; Grok's `_x.ai/mcp/init_progress` and `_x.ai/mcp_initialized`, as its MCP connection ends before or after the prompt), and Copilot's `available_commands_update` sometimes holds a `rubber-duck` command and sometimes not. A pass on Linux (Ubuntu 22.04) gave the same, besides the platform: Copilot's package for it in `authMethods`, Grok's build folder and its token estimate (`_meta.totalTokens`). The comparison (`compare.go`) takes the parallel work as a set and leaves the rest out, as `docs/agent-tests.md` lists.

## Not recorded

- **Antigravity** (`agy acp`) is not measured yet: its CLI was not at hand, and whether it can be pointed at another model is still to be checked.

Antigravity uses scripted tests.
