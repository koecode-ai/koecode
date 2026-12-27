// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"slices"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// MinVersion is the oldest Qwen Code whose terminal the engine runs: the
// one its recordings were made with. An older CLI runs over ACP.
var MinVersion = agentkit.NewVersion(0, 29, 9)

// systems are where the recordings and the real CLI passed: macOS,
// Linux and Windows, whose dual output is a named pipe the engine serves
// (tuihooks.StreamPipe) where the others have a FIFO.
var systems = []string{"darwin", "linux", "windows"}

// Systems are the operating systems (runtime.GOOS) where a session of
// Qwen Code may open in its terminal.
func Systems() []string { return slices.Clone(systems) }

// app is Qwen Code's OSC 7501 app id.
const app = "qwen-code"

// atRest are the states Qwen Code reports at rest. done is not one: it
// also comes in the middle of a turn, between a model answer with tool
// calls and the calls (recordings: permission, mcp, subagent, inturn).
var atRest = []string{"idle"}

// HookEvents are the hooks a session gets, Qwen Code's event table: the
// shared hook names Qwen Code 0.29.9 has, which the core translates, and
// InstructionsLoaded, only logged. PermissionRequest is not installed: a
// request opens on the dual output (control_request) and the hook has
// nothing to decide, so it would only hold the terminal's dialog. Nor are
// the hooks no reader needs (MessageDisplay, TodoCreated, TodoCompleted,
// FileChanged, SessionDelete, UserPromptExpansion). Notification stays:
// its idle_prompt follows the engine's own cancel. Every version the
// profile runs knows them all.
var HookEvents = []tuihooks.HookSpec{
	{Name: "SessionStart"}, {Name: "SessionEnd"}, {Name: "Stop"}, {Name: "StopFailure"},
	{Name: "Notification"}, {Name: "PreToolUse"}, {Name: "PostToolUse"},
	{Name: "PostToolUseFailure"}, {Name: "PermissionDenied"},
	{Name: "UserPromptSubmit"}, {Name: "PreCompact"}, {Name: "PostCompact"},
	{Name: "SubagentStart"}, {Name: "SubagentStop"}, {Name: "PostToolBatch"},
	{Name: "InstructionsLoaded"},
}

// Files of a session, in its folder under the engine's state directory
// (hookInstall), which goes with the session.
const (
	// defaultsFile is the system defaults file Qwen Code is given
	// (defaultsVar): the engine's hooks, and the machine's own defaults.
	defaultsFile = "system-defaults.json"
	// streamFile is its dual output (--json-file): a FIFO the session
	// makes and reads (tuihooks.SessionFiles).
	streamFile = "events.jsonl"
	// inputFile is its input file (--input-file): the engine's prompts and
	// answers, which the session makes (tuihooks.SessionFiles).
	inputFile = "input.jsonl"
)

// hookInstall is how Qwen Code's hooks reach it: no option names a
// settings file, so the session's system defaults file, the lowest of
// its settings layers, carries them (defaultsVar, launch). Hooks from the
// system files load whatever the folder's trust and add to the user's and
// the project's. Every event takes HTTP hooks, with a timeout of 5 s (its
// own default is 600). Each session has a folder of its own, with its
// dual output and input file beside the defaults file.
var hookInstall = tuihooks.HookInstall{
	Dir:     "qwen-sessions",
	File:    defaultsFile,
	Timeout: 5,
}

// inPlaceRestarts is Qwen Code's in-place restart rule: /clear ends the
// conversation (SessionEnd clear) and starts another in the same process
// (SessionStart clear), and the dual output goes on under the new id.
var inPlaceRestarts = tuihooks.Restarts{
	Ends:   []string{provider.SourceClear},
	Starts: map[string]string{provider.SourceClear: provider.SourceClear},
}

// inputCommands are the two commands of Qwen Code's input file: submit,
// a prompt it runs as a new turn once idle (a command such as /clear runs
// as a command), and confirmation_response, the answer to a
// control_request (allowed is «allow once», refused is «cancel»).
var inputCommands = tuihooks.InputCommands{Submit: "submit", Answer: "confirmation_response"}

// cancelKey cancels Qwen Code's turn in its terminal: one Ctrl+C. A
// second one soon after may exit the CLI, which the core never presses
// (tuihooks.CancelRepeat).
const cancelKey = "\x03"

// questionTool is Qwen Code's own question tool, which the launch
// excludes: its input file can only answer it with no answers, and keys
// for its dialog are not measured. Questions go through the engine's
// ask_user (tuihooks.QuestionsEngine).
const questionTool = "ask_user_question"

// qwenProfile is Qwen Code's profile (tuihooks.Profile): its launch
// (launch.go), its hooks in the session's system defaults file
// (hookInstall, defaults.go) with its event table, its in-place restart,
// its reports (done is no rest), its requests paired by the model's call
// id (control_request names the call PreToolUse carries as tool_call_id,
// and its control_response closes it, so working after blocked grants
// nothing), prompts and answers on its input file, questions through the
// engine's ask_user, and the cancel in its terminal (one Ctrl+C).
//
// How its turns end, each from its own signal: Stop or StopFailure when
// the turn completes or fails; a refused control_response when a request
// is refused (no Stop); OSC idle, or the first Notification idle_prompt
// after the engine's own Ctrl+C, when it is cancelled (no Stop). OSC done
// and an idle_prompt in the middle of a turn end nothing. A turn the CLI
// opens itself (a background subagent's task-notification) starts with
// the dual output's user line, with no UserPromptSubmit.
func qwenProfile() *tuihooks.Profile {
	return &tuihooks.Profile{
		App:          app,
		AtRest:       atRest,
		WentOnGrants: false,
		Launch:       launch,
		MinVersion:   MinVersion,
		Systems:      systems,
		Hooks:        hookInstall,
		Events:       HookEvents,
		Restarts:     inPlaceRestarts,
		Requests:     tuihooks.PairByCallID,
		Prompt:       tuihooks.ChannelInputFile,
		Permission:   tuihooks.ChannelInputFile,
		Cancel:       tuihooks.ChannelTerminal,
		Questions:    tuihooks.QuestionsEngine,
		Keys:         tuihooks.TerminalKeys{Cancel: cancelKey},
		Files:        tuihooks.SessionFiles{Input: inputFile, Stream: streamFile},
		Input:        inputCommands,
	}
}
