// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"bytes"
	"encoding/base64"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The OSC 7501 Program Status Protocol: a program tells its terminal
// whether it is idle, working, done, blocked on the user (and why) or
// failed. Third-party format: it is published by Superlogical for its
// terminal Rex (superlogical.com/rex/docs/build/program-status, revision
// 0.4 of 10 Oct 2026), not by the programs that speak it. Claude Code
// speaks it since 2.1.295, and reports only to a terminal that answered
// its probe (`OSC 7501 ; ? ST`, sent with a device attributes query, CSI
// c, right after it: an answer to that one first means no support).
//
// A terminal with Spec.ProgramStatus set answers the probe itself, from
// the output pump and before any viewer gets the output, so the program
// never takes a viewer's answer to its device attributes query (no
// client's emulator speaks the protocol) for the terminal's. It gives the
// reports, decoded and checked as the protocol says, to ProgramStatus.

// ProgramStatus is one OSC 7501 report, or the probe the terminal answered
// (Probe; the other fields are empty).
type ProgramStatus struct {
	Probe bool `json:"probe,omitempty"`
	// State is idle, working, done, blocked, error, or clear (not a
	// state: the record, and those beneath it, are removed).
	State string `json:"state,omitempty"`
	// Kind is what a blocked program waits for: permission, question or
	// auth; "" when absent, unknown, or not blocked.
	Kind string `json:"kind,omitempty"`
	// App is the program's stable identifier (claude-code), ID the record
	// ("" for the root one), Title and Msg its label and its one line of
	// text, decoded.
	App   string `json:"app,omitempty"`
	ID    string `json:"id,omitempty"`
	Title string `json:"title,omitempty"`
	Msg   string `json:"msg,omitempty"`
}

// Program status states and kinds (revision 0.4; the protocol says the
// lists do not change in later revisions).
const (
	StatusIdle    = "idle"
	StatusWorking = "working"
	StatusDone    = "done"
	StatusBlocked = "blocked"
	StatusError   = "error"
	StatusClear   = "clear"
)

// programStatusReply is the terminal's answer to the probe: every state
// and kind of the protocol.
var programStatusReply = []byte("\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\")

var programStatusIntro = []byte("\x1b]7501;")

// The protocol's limits (hard caps of revision 0.4).
const (
	maxStatusSequence = 4096 // OSC through ST
	maxStatusKey      = 16
	maxStatusMsg      = 2732 // encoded; 2048 decoded
	maxStatusTitle    = 256  // encoded; 192 decoded
)

var (
	statusKey   = regexp.MustCompile(`^[a-z]+$`)
	statusValue = regexp.MustCompile(`^[A-Za-z0-9_.,+/=-]*$`)
	statusApp   = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,32}$`)
	statusID    = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,32}(/[A-Za-z0-9_.+-]{1,32}){0,7}$`)
)

// statusParser finds the OSC 7501 sequences of a terminal's output, which
// may be split across chunks.
type statusParser struct {
	// partial is the start of a sequence the last chunk did not finish
	// (or the part of its intro it ended with).
	partial []byte
}

// feed reads chunk and gives its reports and probes, in order.
func (p *statusParser) feed(chunk []byte) []ProgramStatus {
	data := chunk
	if len(p.partial) > 0 {
		data = append(p.partial, chunk...)
		p.partial = nil
	}
	var out []ProgramStatus
	for {
		i := bytes.Index(data, programStatusIntro)
		if i < 0 {
			p.keep(introSuffix(data))
			return out
		}
		body := data[i+len(programStatusIntro):]
		end, next := statusTerminator(body)
		switch {
		case end < 0 && len(data)-i < maxStatusSequence:
			p.keep(data[i:])
			return out
		case end < 0, next < 0:
			// Too long, or an ESC that does not end it: not a report.
			data = body
			continue
		}
		if len(programStatusIntro)+next <= maxStatusSequence {
			if seq := body[:end]; strings.TrimSpace(string(seq)) == "?" {
				out = append(out, ProgramStatus{Probe: true})
			} else if r, ok := ParseProgramStatus(string(seq)); ok {
				out = append(out, r)
			}
		}
		data = body[next:]
	}
}

func (p *statusParser) keep(b []byte) {
	if len(b) > 0 {
		p.partial = append([]byte(nil), b...)
	}
}

// introSuffix is the end of data that could start the intro of a sequence
// the next chunk finishes.
func introSuffix(data []byte) []byte {
	for n := min(len(programStatusIntro)-1, len(data)); n > 0; n-- {
		if bytes.Equal(data[len(data)-n:], programStatusIntro[:n]) {
			return data[len(data)-n:]
		}
	}
	return nil
}

// statusTerminator finds the end of a sequence's body: end is where its
// string terminator (BEL, or ESC \) starts and next where what follows it
// starts. end < 0: no terminator yet. next < 0: an ESC that is not ST.
func statusTerminator(body []byte) (end, next int) {
	for i, b := range body {
		switch b {
		case 0x07:
			return i, i + 1
		case 0x1b:
			if i+1 == len(body) {
				return -1, 0
			}
			if body[i+1] == '\\' {
				return i, i + 2
			}
			return i, -1
		}
	}
	return -1, 0
}

// ParseProgramStatus decodes the body of an OSC 7501 report (what lies
// between `OSC 7501 ;` and ST) as the protocol says: malformed pairs and
// unknown keys are skipped, the last of a repeated key wins, a report
// without a known state, with a key longer than 16 bytes, with an id that
// does not match its grammar, or with a msg or title too long, not base64,
// or with a control character, is discarded whole. progress is not kept.
func ParseProgramStatus(body string) (ProgramStatus, bool) {
	pairs := map[string]string{}
	for _, pair := range strings.Split(body, ":") {
		k, v, ok := strings.Cut(pair, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case !ok || !statusKey.MatchString(k):
			continue
		case len(k) > maxStatusKey:
			return ProgramStatus{}, false // a limit broken
		case !statusValue.MatchString(v):
			if k == "id" {
				// An id outside its grammar never falls back to the root.
				return ProgramStatus{}, false
			}
			continue
		}
		pairs[k] = v
	}
	r := ProgramStatus{State: pairs["state"]}
	switch r.State {
	case StatusIdle, StatusWorking, StatusDone, StatusBlocked, StatusError, StatusClear:
	default:
		return ProgramStatus{}, false
	}
	if id, ok := pairs["id"]; ok {
		if len(id) > 128 || !statusID.MatchString(id) {
			return ProgramStatus{}, false
		}
		r.ID = id
	}
	if r.State == StatusBlocked {
		switch k := pairs["kind"]; k {
		case "permission", "question", "auth":
			r.Kind = k
		}
	}
	if app := pairs["app"]; statusApp.MatchString(app) {
		r.App = app
	}
	var ok bool
	if r.Msg, ok = statusText(pairs["msg"], maxStatusMsg, 2048); !ok {
		return ProgramStatus{}, false
	}
	if r.Title, ok = statusText(pairs["title"], maxStatusTitle, 192); !ok {
		return ProgramStatus{}, false
	}
	return r, true
}

// statusText decodes a free-text value: standard base64 of UTF-8, padding
// optional, at most encoded bytes before decoding and decoded after, with
// no control character.
func statusText(v string, encoded, decoded int) (string, bool) {
	if v == "" {
		return "", true
	}
	if len(v) > encoded {
		return "", false
	}
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	if err != nil || len(b) > decoded || !utf8.Valid(b) {
		return "", false
	}
	s := string(b)
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", false
	}
	return s, true
}
