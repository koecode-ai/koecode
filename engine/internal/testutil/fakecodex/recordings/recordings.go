// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package recordings holds JSON-RPC conversations recorded from the real
// `codex app-server` (the Version they hold) and the format fakecodex
// replays them from. See README.md for what each one holds and how to
// record them again (`go test -tags codex_record`).
//
// A recording is a JSON-lines file. Its first line is the Meta; then every
// message the recorder (the client) sent (Kind "client") is followed by the
// messages the server sent until the recorder's next message (Kind
// "server"). A client message and the server messages after it are a Step.
// The reads the recorder made to check the state (thread/read and the
// paginated lists, LookupMethods) are not steps: they are the Lookups of
// the step they were made in, with what the server answered.
//
// Values that change from run to run or name the recording machine are
// placeholders (recfile.Normalizer with Rules): Thread for the recorder's
// main thread id, UnknownThreadPlace for the thread it asks about without
// the server knowing it, Dir for its project folder, CodexHome for its
// CODEX_HOME, Root for its temporary folder, Home for its home folder and
// recfile.UUID(n) for every other UUID (turns, items, child threads),
// numbered in the order they first come. fakecodex gives each a new id.
package recordings

import (
	"bytes"
	"embed"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Placeholders in a recording.
const (
	Thread    = "{{thread}}"
	Dir       = "{{dir}}"
	CodexHome = "{{codex_home}}"
	Root      = "{{root}}"
	Home      = "{{home}}"
)

// UnknownThread is the thread id the recorder asks about to record the
// server's answers for a thread it does not know; UnknownThreadPlace its
// placeholder.
const (
	UnknownThread      = "019a0000-0000-7000-8000-000000000000"
	UnknownThreadPlace = "{{unknown_thread}}"
)

// Rules are what a recording normalizes besides its folders, ids and
// timestamps: every number under a key ending in Ms or At (the server's
// times, in milliseconds or seconds) is 0, a command's processId is
// numbered as an id, the date in a rollout file's path is 2000-01-01 and
// the platform in the server's user agent is "recording-os".
var Rules = recfile.Rules{
	Volatile: func(key string) bool { return strings.HasSuffix(key, "Ms") || strings.HasSuffix(key, "At") },
	IDKeys:   []string{"processId"},
	Texts: []recfile.Rewrite{
		{RE: regexp.MustCompile(`sessions/\d{4}/\d{2}/\d{2}/rollout-\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-`), With: "sessions/2000/01/01/rollout-2000-01-01T00-00-00-"},
		{RE: regexp.MustCompile(`\((Mac OS|Linux|Windows)[^)]*\)`), With: "(recording-os)"},
	},
}

// Line kinds.
const (
	KindMeta   = recfile.KindMeta
	KindClient = "client"
	KindServer = "server"
)

// Ext is the extension of a recording file.
const Ext = ".jsonl"

// LookupMethods are the client requests recorded as lookups: reads that
// change nothing, answered by fakecodex at any time from the last one
// recorded up to the step played last.
var LookupMethods = []string{"thread/read", "thread/turns/list", "thread/items/list"}

// Meta is the first line of a recording.
type Meta struct {
	Kind string `json:"kind"`
	// Name is the recording's name, its file name without Ext.
	Name string `json:"name"`
	// Version is the Codex version it was recorded with.
	Version string `json:"version"`
	// Description says what the recording shows.
	Description string `json:"description"`
	// Model is the model the thread ran with.
	Model string `json:"model,omitempty"`
	// Mode is the engine permission mode whose policy and sandbox the
	// thread was started with.
	Mode string `json:"mode,omitempty"`
}

// The format of a JSON-RPC recording (recfile.RPCLine and the rest).
type (
	// Line is one message of a recording.
	Line = recfile.RPCLine
	// Message is a decoded JSON-RPC message.
	Message = recfile.RPCMessage
	// Lookup is a read the recorder made and what the server answered.
	Lookup = recfile.RPCLookup
	// Step is one client message of a recording and the server messages
	// that followed it until the next one.
	Step = recfile.RPCStep
)

// Decode decodes raw as a Message (the zero Message when it is not JSON).
func Decode(raw []byte) Message { return recfile.DecodeRPC(raw) }

// Recording is a parsed recording.
type Recording struct {
	Meta  Meta
	Steps []Step
}

//go:embed *.jsonl
var files embed.FS

var set = recfile.Set[*Recording]{FS: files, Ext: Ext, Parse: Parse, VersionOf: func(r *Recording) string { return r.Meta.Version }}

// Names lists the embedded recordings.
func Names() []string { return set.Names() }

// Load reads a recording: an embedded one by name, or a file when name has
// a path separator or ends in Ext.
func Load(name string) (*Recording, error) { return set.Load(name) }

// Parse reads a recording from r.
func Parse(r io.Reader) (*Recording, error) {
	rec := &Recording{}
	steps, err := recfile.ParseRPC(r, &rec.Meta, KindClient, KindServer)
	if err != nil {
		return nil, err
	}
	rec.Steps = steps
	return rec, nil
}

// IsLookup reports whether method is one of LookupMethods.
func IsLookup(method string) bool { return slices.Contains(LookupMethods, method) }

// ServerMessages is every server message of the recording, in order.
func (r *Recording) ServerMessages() []Message { return recfile.RPCServerMessages(r.Steps) }

// Notifications is every server notification of method (every one when
// method is empty), in order.
func (r *Recording) Notifications(method string) []Message {
	var out []Message
	for _, m := range r.ServerMessages() {
		if m.IsNotification() && (method == "" || m.Method == method) {
			out = append(out, m)
		}
	}
	return out
}

// Version is the Codex version the embedded recordings were recorded with
// (all of them, TestRecordingsHoldTheirMessages): what `fakecodex
// --version` reports by default.
func Version() string { return set.Version() }

// Replacer substitutes a recording's placeholders, then the old/new pairs
// of extra, each value as the content of a JSON string
// (recfile.Placeholders).
func Replacer(thread, dir, codexHome, root, home string, extra ...string) *strings.Replacer {
	return recfile.Placeholders(append([]string{Thread, thread, UnknownThreadPlace, UnknownThread, Dir, dir, CodexHome, codexHome, Root, root, Home, home}, extra...)...)
}

// Retext is recording name with the agent message whose whole text is from
// streamed as chunks instead (recfile.Retext): its text and number of
// item/agentMessage/delta change, nothing else. A test hands it to
// fakecodex as a file.
func Retext(name, from string, chunks []string) ([]byte, error) {
	b, err := files.ReadFile(name + Ext)
	if err != nil {
		return nil, err
	}
	rec, err := Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	var item string
	for _, m := range rec.Notifications("item/completed") {
		var p struct {
			Item struct{ Type, ID, Text string }
		}
		if json.Unmarshal(m.Params, &p) == nil && p.Item.Type == "agentMessage" && p.Item.Text == from {
			item = p.Item.ID
		}
	}
	itemJSON, _ := json.Marshal(item)
	return recfile.Retext(b, from, chunks, func(line []byte) bool {
		return item != "" && bytes.Contains(line, []byte(`"method":"item/agentMessage/delta"`)) && bytes.Contains(line, append([]byte(`"itemId":`), itemJSON...))
	}, func(l map[string]any, text string) {
		recfile.Path(l, "message", "params").(map[string]any)["delta"] = text
	})
}

// File is the bytes of recording name.
func File(name string) ([]byte, error) { return files.ReadFile(name + Ext) }
