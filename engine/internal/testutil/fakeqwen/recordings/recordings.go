// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package recordings holds what the real Qwen Code CLI (the version they
// hold) sent while its terminal interface ran against the scripted model
// (fakeqwen/scriptedmodel), and the format they are written in. See
// README.md for what each one shows and how to record them again (`go
// test -tags qwen_record`).
//
// A recording is a JSON-lines file whose first line is the Meta. Then, in
// the order they came: each start of the CLI (KindLaunch: in its terminal,
// or as an ACP server), what the recorder wrote to the CLI's input file
// (KindInput) or typed into its terminal (KindKeys), every hook it posted
// with the answer it got (KindHook), each line of its dual output
// (KindStream), each report of its state to its terminal (KindReport, OSC
// 7501), each message of an ACP connection (KindACP), what each request
// to the model held (KindModel), its exit (KindExit) and, at the
// scenario's key points, the screen as the engine's emulator saw it
// (KindScreen: a reference).
//
// Values that change from run to run or name the recording machine are
// placeholders (recfile.Normalizer): Session for the conversation the
// recorder started, UUID(n) for every other id in order of appearance,
// recfile.Time for timestamps, the folders and URLs by theirs, and the
// times, durations and process ids at 0.
package recordings

import (
	"embed"
	"encoding/json"
	"io"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Line kinds.
const (
	KindMeta   = recfile.KindMeta
	KindLaunch = "launch"
	KindInput  = "input"
	KindKeys   = "keys"
	KindHook   = "hook"
	KindStream = "stream"
	KindReport = "report"
	KindACP    = "acp"
	KindModel  = "model"
	KindScreen = "screen"
	KindExit   = "exit"
)

// Transports of a launch.
const (
	TransportTUI = "tui"
	TransportACP = "acp"
)

// Key actions: why the recorder typed into the terminal.
const (
	// ActionAnswer answers a permission in the terminal.
	ActionAnswer = "answer"
	// ActionCancel interrupts the turn.
	ActionCancel = "cancel"
	// ActionCommand types a command of the TUI (/quit).
	ActionCommand = "command"
)

// Who sent an ACP message.
const (
	FromClient = "client"
	FromAgent  = "agent"
)

// Placeholders of a recording, besides recfile's.
const (
	// Session is the conversation the recorder started (--session-id,
	// or the one ACP's session/new made).
	Session = "{{session}}"
	// Dir is the project folder, Home the CLI's home, Root the
	// recorder's temporary folder and Files the folder of the session's
	// files (the dual output, the input file, the defaults file).
	Dir   = "{{dir}}"
	Home  = "{{home}}"
	Root  = "{{root}}"
	Files = "{{files}}"
	// HookURL is the URL the hooks post to; ModelURL the scripted
	// model's base URL.
	HookURL  = "{{hook_url}}"
	ModelURL = "{{model_url}}"
	// KoeCodeMCP is the command of the engine's MCP server (the
	// recorder's test binary).
	KoeCodeMCP = "{{koecode_mcp}}"
	// Install is the CLI's installation folder.
	Install = "{{install}}"
	// Project is the name the CLI gives the project folder under
	// ~/.qwen/projects (its path, every character but letters and digits
	// a dash), and Hash the hash of the path it adds to some of them.
	Project = "{{project}}"
	Hash    = "{{hash}}"
	// Date is the day the CLI tells the model it is.
	Date = "{{date}}"
)

// Placeholders are every placeholder a recording may hold besides
// recfile.Time and the UUIDs.
var Placeholders = []string{Session, Dir, Home, Root, Files, HookURL, ModelURL, KoeCodeMCP, Install, Project, Hash, Date}

// Ext is the extension of a recording file.
const Ext = ".jsonl"

// Meta is the first line of a recording.
type Meta struct {
	Kind string `json:"kind"`
	// Name is the recording's name, its file name without Ext.
	Name string `json:"name"`
	// Version is the Qwen Code version it was recorded with.
	Version string `json:"version"`
	// Description says what the recording shows.
	Description string `json:"description"`
}

// Line is one line of a recording after the meta: its Kind and the fields
// of that kind.
type Line struct {
	Kind string `json:"kind"`
	// Transport and Args: KindLaunch, the CLI's arguments.
	Transport string   `json:"transport,omitempty"`
	Args      []string `json:"args,omitempty"`
	// Data: KindInput (the line written), KindStream (the line read),
	// KindACP (the message).
	Data json.RawMessage `json:"data,omitempty"`
	// Action and Keys: KindKeys.
	Action string `json:"action,omitempty"`
	Keys   string `json:"keys,omitempty"`
	// Hook, Body and Answer: KindHook, the event's name, what the CLI
	// posted and what the recorder answered.
	Hook   string          `json:"hook,omitempty"`
	Body   json.RawMessage `json:"body,omitempty"`
	Answer json.RawMessage `json:"answer,omitempty"`
	// Report: KindReport, what the OSC 7501 sequence carries.
	Report string `json:"report,omitempty"`
	// From: KindACP, FromClient or FromAgent.
	From string `json:"from,omitempty"`
	// Model: KindModel.
	Model *ModelRequest `json:"model,omitempty"`
	// Label and Rows: KindScreen.
	Label string   `json:"label,omitempty"`
	Rows  []string `json:"rows,omitempty"`
	// Code: KindExit.
	Code *int `json:"code,omitempty"`
}

// ModelRequest is what one request to the model held: how many messages
// of the conversation came before (system messages left out), the
// messages after the last of the model's (the new prompt with what the
// CLI or a hook added to it, or the tools' outputs), system messages left
// out, and the tools it offered, when they differ from the request
// before.
type ModelRequest struct {
	Earlier  int            `json:"earlier"`
	Messages []ModelMessage `json:"messages"`
	Tools    []string       `json:"tools,omitempty"`
}

// ModelMessage is one message of a request: its role and the texts of its
// parts (one for a message of plain text), each, once normalized, its
// first and last MaxModelText/2 bytes when it is longer.
type ModelMessage struct {
	Role  string   `json:"role"`
	Parts []string `json:"parts"`
}

// MaxModelText is how much of a part's text a ModelMessage keeps at most.
const MaxModelText = 400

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

// Version is the Qwen Code version the embedded recordings were recorded
// with.
func Version() string { return set.Version() }

// Parse reads a recording from r.
func Parse(r io.Reader) (*Recording, error) {
	rec := &Recording{}
	keep := func(l Line) error { rec.Lines = append(rec.Lines, l); return nil }
	handlers := map[string]func(Line) error{}
	for _, k := range []string{KindLaunch, KindInput, KindKeys, KindHook, KindStream, KindReport, KindACP, KindModel, KindScreen, KindExit} {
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
