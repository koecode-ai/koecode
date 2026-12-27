# Copilot CLI terminal recordings

Recorded on macOS with Copilot CLI 1.0.128 and Python 3. The opt-in
test uses a temporary HOME, an offline loopback Chat Completions model,
a stdio MCP server and an HTTP plugin. It keeps OSC 7501, HTTP hooks and
the selected fields of each conversation's events.jsonl separately.
New recordings also keep an observation-order trace of HTTP hooks,
DECSET/DECRST 2004 and OSC 7501. Older recordings only establish order
within each channel. Log order is separate in both cases. The driver uses fixed
delays for input and answers DA1. It never interprets the screen.

From the engine directory, replay the checks with
`go test ./internal/testutil/fakecopilot -run '^TestCopilotRecordings$'`.
To replace one fixture, use
`go test -tags copilot_record ./internal/testutil/fakecopilot -run '^TestRecordCopilot$/^allowed$' -count=1`.
Inspect changes before committing. A version change requires reviewing
the key bindings, hooks and reports before updating the version check.

* allow and deny answer a shell request with 1 and Escape. On denial
  abort precedes permission.completed. interrupt sends Ctrl+C while the
  permission is open and records the cancelled completion. cancel sends
  Ctrl+C during a running tool. steer ends with SessionEnd after Stop
  without an intervening done report.
* mcp and allowed call the same koecode-ping tool. Only the latter
  supplies --allow-tool koecode(ping).
* clear changes the conversation ID. resume restarts the process with
  the same ID. sidebar opens another conversation with /new and tries
  Left, Down, Enter. The third prompt stayed in the second conversation.
  A separate /resume test returned to the first conversation without
  SessionStart. A prompt hook alone cannot identify the foreground
  conversation before typing. Subagents also send prompts and Stop under
  another ID. SubagentStart uses a different payload (route in the fixture).
* steer injects a second message during sleep. compact runs /compact.
  error returns HTTP 400. subagent runs a synchronous explore task.
* switch uses /new followed by /resume inside the same process. Its three
  prompt hooks must name A, B and A in that order. draft stashes text
  with Ctrl+S, sends first, then submits the restored draft. A second
  Ctrl+S on an empty input restores old and the next prompt becomes
  oldsecond. Do not send Ctrl+S unconditionally before a remote prompt.


## Linux and Windows

All 14 cases passed the same recording checks with 1.0.128 on Ubuntu 24.04 and Windows 11. Keep the macOS fixtures as the common replay. The Windows shell tool is PowerShell. ConPTY carries the idle, working, permission, error and completion reports. The first fixed-delay Windows run reached idle without submitting a prompt. For a first-paste probe, observe DECSET 2004, root idle and a visible cursor (DECSET 25) together on each launch. In separate trials on all three systems, pasting at idle alone with DECSET 2004 active lost the prompt. Waiting for cursor visibility produced UserPromptSubmit. The scripted fixture delays do not test that distinction. A graceful quit releases the session for the resume case.

On Windows run `uv run --python 3.12 --with pywinpty python record.py allowed` with the native executable on PATH or the npm installation in the default user location. The recorder selects ConPTY and a fresh user profile. With the resulting JSON for each case in a temporary `recordings` folder, copy `recordings_test.go` beside that folder and run `go test recordings_test.go -run '^TestCopilotRecordings$'`. Keep the account separate from the offline recorder.
