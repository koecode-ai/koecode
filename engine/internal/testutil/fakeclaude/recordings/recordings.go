// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package recordings holds what the real Claude Code CLI (the Version
// they hold) sent while it ran against the scripted model
// (fakeclaude/scriptedmodel), and the format fakeclaude replays them from.
// See README.md for what each one holds and how to record them again (`go
// test -tags claude_record`).
//
// A recording is a JSON-lines file whose first line is the Meta. A
// recording of the TUI (Meta.Mode "tui") holds, in the order they came:
// what the engine typed (KindInput: a prompt, the keys of an answer or of
// a cancel), every hook the CLI sent with the engine's answer (KindHook),
// each new status line's data (KindStatus), each line the CLI wrote to a
// transcript (KindTranscript), each report of its state to its terminal
// (KindReport, OSC 7501) and, at the scenario's key points, the screen as
// the engine's emulator saw it (KindScreen: a reference, never replayed).
// A recording of `claude -p` (Meta.Mode "print") holds its stdout lines
// (KindStdout) and its exit code (KindExit).
//
// Values that change from run to run or name the recording machine are
// placeholders (Normalizer): Session for the engine's conversation,
// UUID(n) for every other id in order of appearance, Time for timestamps,
// Dir, Projects, Home, Root, Tmp and Socket for the files and folders,
// HookURL for the hooks' URL, and the durations at 0. fakeclaude puts its
// own in their place (Values.Expand), so a recording plays in any test,
// and two recordings of the same scenario compare line by line. The
// transcript lines keep what the engine reads (TranscriptLine).
package recordings

import (
	"embed"
	"encoding/json"
	"io"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Line kinds.
const (
	KindMeta       = recfile.KindMeta
	KindInput      = "input"
	KindHook       = "hook"
	KindStatus     = "status"
	KindTranscript = "transcript"
	KindReport     = "report"
	KindScreen     = "screen"
	KindStdout     = "stdout"
	KindExit       = "exit"
)

// Modes of a recording.
const (
	ModeTUI   = "tui"
	ModePrint = "print"
)

// Input actions: what the engine did that typed into the terminal.
const (
	// ActionPrompt is a prompt sent (or a command such as /compact).
	ActionPrompt = "prompt"
	// ActionAnswer is the answer to a permission or a question.
	ActionAnswer = "answer"
	// ActionCancel is an interrupt.
	ActionCancel = "cancel"
	// ActionKeys are keys typed outside an action (the second key of an
	// answer, typed after a pause).
	ActionKeys = "keys"
)

// Ext is the extension of a recording file.
const Ext = ".jsonl"

// Meta is the first line of a recording.
type Meta struct {
	Kind string `json:"kind"`
	// Name is the recording's name, its file name without Ext.
	Name string `json:"name"`
	// Version is the Claude Code version it was recorded with.
	Version string `json:"version"`
	// Description says what the recording shows.
	Description string `json:"description"`
	// Mode is ModeTUI or ModePrint.
	Mode string `json:"mode"`
	// PermissionMode is the engine's permission mode of the session.
	PermissionMode string `json:"permission_mode,omitempty"`
}

// Line is one line of a recording after the meta: its Kind and the fields
// of that kind.
type Line struct {
	Kind string `json:"kind"`
	// Action, Text and Keys: KindInput (Text for a prompt).
	Action string `json:"action,omitempty"`
	Text   string `json:"text,omitempty"`
	Keys   string `json:"keys,omitempty"`
	// Hook and Body: KindHook; Body also KindStatus. Answer is the
	// engine's answer to the hook, when it gave one.
	Hook   string          `json:"hook,omitempty"`
	Body   json.RawMessage `json:"body,omitempty"`
	Answer json.RawMessage `json:"answer,omitempty"`
	// File and Data: KindTranscript, the transcript's path relative to
	// the project's folder of transcripts (Projects) and the line.
	File string          `json:"file,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
	// Report: KindReport, what the OSC 7501 sequence carries.
	Report string `json:"report,omitempty"`
	// Label and Rows: KindScreen.
	Label string   `json:"label,omitempty"`
	Rows  []string `json:"rows,omitempty"`
	// Stdout: KindStdout, one line. Code: KindExit.
	Stdout json.RawMessage `json:"stdout,omitempty"`
	Code   *int            `json:"code,omitempty"`
}

// Recording is a parsed recording.
type Recording struct {
	Meta  Meta
	Lines []Line
}

//go:embed *.jsonl
var files embed.FS

var set = recfile.Set[*Recording]{FS: files, Ext: Ext, Parse: Parse, VersionOf: func(r *Recording) string { return r.Meta.Version }}

// Names lists the embedded recordings.
func Names() []string { return set.Names() }

// Load reads a recording: an embedded one by name, or a file when name has
// a path separator or ends in Ext.
func Load(name string) (*Recording, error) { return set.Load(name) }

// Version is the Claude Code version the embedded recordings were recorded
// with (all of them: TestRecordingsHoldOneVersion).
func Version() string { return set.Version() }

// File is the bytes of recording name.
func File(name string) ([]byte, error) { return files.ReadFile(name + Ext) }

// Parse reads a recording from r.
func Parse(r io.Reader) (*Recording, error) {
	rec := &Recording{}
	keep := func(l Line) error { rec.Lines = append(rec.Lines, l); return nil }
	handlers := map[string]func(Line) error{}
	for _, k := range []string{KindInput, KindHook, KindStatus, KindTranscript, KindReport, KindScreen, KindStdout, KindExit} {
		handlers[k] = keep
	}
	if err := recfile.Read(r, &rec.Meta, func(l Line) string { return l.Kind }, handlers); err != nil {
		return nil, err
	}
	return rec, nil
}

// Hooks is the recording's hooks of name (every hook when name is
// empty), in order.
func (r *Recording) Hooks(name string) []Line {
	var out []Line
	for _, l := range r.Lines {
		if l.Kind == KindHook && (name == "" || l.Hook == name) {
			out = append(out, l)
		}
	}
	return out
}
