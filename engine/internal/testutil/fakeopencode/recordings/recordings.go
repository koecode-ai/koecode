// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package recordings holds SSE sequences recorded from the real
// `opencode serve` (the Version they hold) and the format fakeopencode replays
// them from. See README.md for what each one holds and how to record them
// again (`go test -tags opencode_record`).
//
// A recording is a JSON-lines file. Its first line is the Meta; then every
// request the recorder made to the server (Kind "request") is followed by
// the events the server's /api/event stream sent until the next request
// (Kind "event"). GET requests the recorder made to read the state back (pending
// permissions and questions, status, history, diff) are recorded too, as
// the lookups of the step they were made in. Values that change from run to run or name the recording
// machine are placeholders: Session for the recorder's session id, Dir for
// its project folder, Root for its temporary folder and Home for the home
// folder.
package recordings

import (
	"bytes"
	"embed"
	"encoding/json"
	"io"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Placeholders in a recording.
const (
	Session = "{{session}}"
	Dir     = "{{dir}}"
	Root    = "{{root}}"
	Home    = "{{home}}"
)

// Line kinds.
const (
	KindMeta    = recfile.KindMeta
	KindRequest = "request"
	KindEvent   = "event"
)

// Ext is the extension of a recording file.
const Ext = ".jsonl"

// Meta is the first line of a recording.
type Meta struct {
	Kind string `json:"kind"`
	// Name is the recording's name, its file name without Ext.
	Name string `json:"name"`
	// Version is the OpenCode version it was recorded with.
	Version string `json:"version"`
	// Description says what the recording shows.
	Description string `json:"description"`
	// Model is the "provider/model" the server ran with.
	Model string `json:"model,omitempty"`
}

// Line is one request or event of a recording.
type Line struct {
	Kind string `json:"kind"`

	// Request lines.
	Method string `json:"method,omitempty"`
	// Path has Session where the session id was; it has no query.
	Path     string          `json:"path,omitempty"`
	Body     json.RawMessage `json:"body,omitempty"`
	Status   int             `json:"status,omitempty"`
	Response json.RawMessage `json:"response,omitempty"`
	// MessageID is the user message the request created (prompts), so a
	// replay can give it the id the client chose.
	MessageID string `json:"messageID,omitempty"`

	// Event lines: the event as /api/event sent it (its `data:`).
	Event json.RawMessage `json:"event,omitempty"`
}

// Step is one request of a recording and the events that followed it.
// GET requests are not steps: they are the Lookups of the step they were
// made in, what the server answered them once that step's events were out.
type Step struct {
	Request Line
	Events  []json.RawMessage
	Lookups []Line
}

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
	err := recfile.Read(r, &rec.Meta, func(l Line) string { return l.Kind }, map[string]func(Line) error{
		KindRequest: func(l Line) error {
			if l.Method == "GET" && len(rec.Steps) > 0 {
				return recfile.AddToLast(rec.Steps, "lookup", func(s *Step) { s.Lookups = append(s.Lookups, l) })
			}
			rec.Steps = append(rec.Steps, Step{Request: l})
			return nil
		},
		KindEvent: func(l Line) error {
			return recfile.AddToLast(rec.Steps, "event", func(s *Step) { s.Events = append(s.Events, l.Event) })
		},
	})
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// Event is the envelope of an OpenCode event.
type Event struct {
	ID   string          `json:"id,omitempty"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// SessionID is the session the event's data names, if any.
func (e Event) SessionID() string {
	var p struct {
		SessionID string `json:"sessionID"`
	}
	_ = json.Unmarshal(e.Data, &p)
	return p.SessionID
}

// Events is every event of the recording, in order.
func (r *Recording) Events() []Event {
	var out []Event
	for _, s := range r.Steps {
		for _, raw := range s.Events {
			var ev Event
			_ = json.Unmarshal(raw, &ev)
			out = append(out, ev)
		}
	}
	return out
}

// Version is the OpenCode version the embedded recordings were recorded
// with (all of them, TestRecordingsHoldTheirEvents): what fakeopencode
// reports.
func Version() string { return set.Version() }

// Replacer substitutes a recording's placeholders, then the old/new pairs
// of extra, each value as the content of a JSON string
// (recfile.Placeholders).
func Replacer(session, dir, root, home string, extra ...string) *strings.Replacer {
	return recfile.Placeholders(append([]string{Session, session, Dir, dir, Root, root, Home, home}, extra...)...)
}

// Script is a recording a test writes, not one of the real server: the
// session created (session.created), then one prompt whose user message is
// messageID and whose events are events, each an event (type and data)
// with Session for the session id. A test hands it to fakeopencode as a
// file, to play a turn no recording holds.
func Script(description, messageID string, events ...string) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	_ = enc.Encode(Meta{Kind: KindMeta, Name: "script", Version: "script", Description: description})
	_ = enc.Encode(Line{Kind: KindRequest, Method: "POST", Path: "/api/session", Body: json.RawMessage(`{}`), Status: 200,
		Response: json.RawMessage(`{"data":{"id":"` + Session + `","location":{"directory":"` + Dir + `"}}}`)})
	_ = enc.Encode(Line{Kind: KindEvent, Event: json.RawMessage(`{"type":"session.created","data":{"sessionID":"` + Session +
		`","location":{"directory":"` + Dir + `"}}}`)})
	_ = enc.Encode(Line{Kind: KindRequest, Method: "POST", Path: "/api/session/" + Session + "/prompt", Status: 200, MessageID: messageID,
		Response: json.RawMessage(`{"data":{"id":"` + messageID + `","sessionID":"` + Session + `","type":"user"}}`)})
	for _, ev := range events {
		_ = enc.Encode(Line{Kind: KindEvent, Event: json.RawMessage(ev)})
	}
	return b.Bytes()
}

// Retext is recording name with the reply whose whole text is from
// streamed as chunks instead (recfile.Retext): its text and number of
// session.text.delta change, nothing else. A test hands it to
// fakeopencode as a file.
func Retext(name, from string, chunks []string) ([]byte, error) {
	b, err := files.ReadFile(name + Ext)
	if err != nil {
		return nil, err
	}
	rec, err := Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	var message string
	ordinal := -1
	for _, ev := range rec.Events() {
		var d struct {
			AssistantMessageID string `json:"assistantMessageID"`
			Ordinal            int    `json:"ordinal"`
			Text               string `json:"text"`
		}
		if ev.Type == "session.text.ended" && json.Unmarshal(ev.Data, &d) == nil && d.Text == from {
			message, ordinal = d.AssistantMessageID, d.Ordinal
		}
	}
	key, _ := json.Marshal(message)
	return recfile.Retext(b, from, chunks, func(line []byte) bool {
		return message != "" && bytes.Contains(line, []byte(`"type":"session.text.delta"`)) &&
			bytes.Contains(line, append([]byte(`"assistantMessageID":`), key...)) &&
			bytes.Contains(line, []byte(`"ordinal":`+strconv.Itoa(ordinal)))
	}, func(l map[string]any, text string) {
		recfile.Path(l, "event", "data").(map[string]any)["delta"] = text
	})
}
