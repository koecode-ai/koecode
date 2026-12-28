# Chat thread

The one rule of the chat's work thread, common to the Apple apps, the desktop and Android: how the items of a session's
chat become the blocks each app draws. `cases.json` is its table of cases. It is data, not code. Each app writes the
rule once in its own language, and its tests read this table where it is, never a copy, so the apps cannot drift
apart on what the thread shows. The data comes from the engine ([../../engine/docs/protocol.md](../../engine/docs/protocol.md),
«The chat's work thread»).

[paths.json](paths.json) maps each file name from the engine to its project-relative destination or
`null` for plain text. Row, diff and read links share this rule. Both `./src/a.ts` and `src//a.ts` open
`src/a.ts`. Reject absolute paths and any parent segment. Match locations after normalization.

## Step labels

Show the original tool name and its object. Keep case and spelling, including Codex’s
`commandExecution`, `fileChange` and `webSearch`. For MCP, display `mcp__server__tool` as “server · tool”.
When the session provider is `acp`, the name is already the action title. Show it once without an object.
Group reads and searches by distinct name in first-seen order, with a file count, a single search term or a
search count per name. The kind still determines the icon and the localized action for screen readers.

## The table

```json
{"version": 1,
 "cases": [{"name": "…", "working": true, "items": [ChatItem, …], "blocks": [Block, …]}]}
```

- `items` are KoeWire `ChatItem`s as `chat.history` gives them: the newest revision of each item, in the order they
  first appeared. `session_id` and `rev` are left out; a reader fills any. A tool item's `id` is its `tool_use_id`,
  as the engine gives it.
- `working`: the session's last turn is in course (the app shows that the agent works, or waits for the user in the
  middle of the turn).
- `blocks` are what the rule gives, in order. A block names items by their `id`, and carries data, never texts: each
  app names them in its own words.

Every item kind of a reader's chat goes in, with each app's own conversion of an item to its row: a `user` prompt, an
`assistant` text, a `tool` call (a subagent's calls, with `agent_id`, are not rows of the main chat), a `thought`, a
`plan`, the turn's `files`, a `permission` card, and the rows each app already drew (`status`, `error`, `peer`…).

## Blocks

| `block` | Fields | What it is |
| --- | --- | --- |
| `user` | `item` | A user prompt, in its bubble. |
| `text` | `item` | The agent's text, without a bubble. |
| `permission` | `item`, `tool` | A pending permission, as a card where its call is: `tool` is the call it asks for, absent when the chat does not have it. |
| `steps` | `steps` | What the agent did between two of the others, one line per step. |
| `meta` | `start`, `end`, `steps`, `working`, `thinking` | The end of a turn: the time of its first item and of its last (`ts`, milliseconds), how many steps it took, and whether it is in course. |
| `row` | `item` | Any other row, drawn as the app drew it before the thread: a message of another session or of Koe, a subagent's card, a status line, an error, a call blocked by the agent's automatic mode. |

| `step` | Fields | What it is |
| --- | --- | --- |
| `group` | `items`, `reads`, `searches` | Consecutive reads and searches: how many reads, how many searches. |
| `tool` | `item`, `open`, `permission` | One call. `open`: it starts open. `permission`: the answered permission it asked, if any. |
| `permission` | `item` | An answered permission whose call the chat does not have. |

## The rule

1. **Turns.** A turn starts with a user prompt, or with a message from another session that the agent answers (a
   `peer` item not `outgoing` and not of a subagent). The items before the first one are a turn too.
2. **What cuts the thread.** A user prompt, the agent's text and a pending permission are blocks of their
   own. The steps between them are one `steps` block. Any other row is a `row` block, and cuts it too. A `plan` gives
   no block: each app draws it above its composer.
3. **Calls.** Each tool call is a step, but a call with a subagent's card, or blocked by the agent's automatic mode
   (`denial_reason`), which is a `row`. Calls of kind `read` or `search` in a row are one `group`, unless one failed
   (it is a step of its own and breaks the run). A call without `kind` is never grouped; an unknown kind is `other`.
4. **Permissions.** A `permission` without `outcome` is pending. With its call in the chat (`tool_use_id`), it is
   drawn where the call is: pending, the call's step becomes the `permission` block; answered, it is the call's step's
   `permission`. Without its call, pending it is a `permission` block, and answered a `permission` step.
5. **Open by default.** Everything starts closed, with its counts in sight: every edit, every group, every other
   step. The one exception is a call that
   failed (`state` `failed` or `denied`) with nonblank `output.text`: it starts open. A command that succeeded, or one without
   output, starts closed.
6. **Step cards.** Show every row in the stretch, separated by fine dividers. Each row keeps its own disclosure by step id.
   While a call runs, show elapsed time from its `ts` starting at ten seconds. For a group use the earliest running
   call. Hide the time on completion. Repeat the command inside the detail only if it spans lines or the header
   cannot show it in full. Without output only such commands can open. Layout and time do not change the blocks.
7. **Files.** Keep every `files` item in history for timing. It neither draws a block nor cuts a stretch or supplies
   counts. A final text stays in place.
8. **Time.** A finished turn with something of the agent (a text, a thought, a call or a permission) ends with a
   `meta` block. The turn in course ends with one with `working`, unless it waits on a pending
   permission (the card is what the user sees). `start` is the turn's first item, `end` its last; `steps` counts its
   calls (also those drawn as a `row` or as the pending card) and its permissions without a call.
9. **Thinking.** A `thought` never creates a block or breaks a group. Only the working turn can have
   `thinking: true`, when its latest thought has no `duration_ms`. Show “Thinking…” instead of “Working”
   on the same line with the same clock. A duration (even zero) ends the indicator. Finished turns,
   including reloaded history with an unclosed thought, always have `thinking: false`. Never show the text.

An item without the thread's fields (an engine without `chat_thread`, a history from before it) is drawn as before:
without `kind` it is not grouped; without a diff or an output it does not open.

## Changing it

The table and the rule change together, in one commit with every app's rule and test. A new case is added to the end
of `cases` with a name that says what it shows.

### File links

Each key in `paths.json` is a path from a tool. Its value is the relative path sent to Files,
or null for no link. Treat both slashes as separators, skip repeated separators and dot
components, and require a file at the end. Reject rooted paths, a leading tilde, parent
components, colons, NUL and blank paths. Match diff paths to locations after normalization.

### KoeCode notices

[notices.json](notices.json) maps the unchanged body of an app peer message to whether it
offers disclosure. Fold when there are at least four line breaks or more than 280 extended
grapheme clusters. Preview four lines of formatted text and expand in place. The engine
identifies the sender, so a quoted tag never turns a user's prompt into a notice.
