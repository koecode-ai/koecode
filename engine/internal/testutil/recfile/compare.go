// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Two recordings of one scenario compare by their streams: what each
// source of the recording sent, in the order it sent it. The order
// between streams changes with timing from run to run, so a comparison
// never looks at it; within a stream it holds, but where the source sends
// from work it does in parallel (Stream.AnyOrder). What two runs may show
// besides, and says nothing of what the agent speaks to the engine, is an
// Accepted difference, left out of both. Canonical is the text two
// recordings compare by: equal texts, the same recording.

// Stream is one source of a recording's lines.
type Stream struct {
	// Name says which source it is ("client", "thread {{thread}}").
	Name string
	// Lines are its lines, each a JSON value with its placeholders.
	Lines []json.RawMessage
	// AnyOrder: its lines come from work the source does in parallel, in
	// an order that changes from run to run; they compare as a set.
	AnyOrder bool
}

// Accepted is a difference two recordings of one scenario may show that
// says nothing of what the agent speaks to the engine: the platform a
// recording was made on, or something the agent sends or not from run to
// run. A comparison takes it out of both recordings. Name and Why say what
// it is and why it is accepted (docs/agent-tests.md lists them all).
type Accepted struct {
	Name, Why string
	// Rules normalize it away in every line (a number that changes, a
	// text of the machine).
	Rules *Rules
	// Edit takes it out of a line of stream, decoded (UseNumber), in
	// place; false leaves the line out.
	Edit func(stream string, line any) bool
}

// Version is the placeholder a comparison puts in place of the agent's
// version, so that a new version compares with the old one.
const Version = "{{version}}"

// Platform are the differences between recordings of one agent made on
// two platforms (macOS and Linux), which every comparison accepts.
var Platform = []Accepted{
	{
		Name: "operating system",
		Why:  "The agent reports the system it runs on (its user agent, its platform field).",
		Rules: &Rules{
			Keys: map[string]string{"platformOs": "{{os}}", "platform": "{{os}}", "osVersion": "{{os}}"},
			Texts: []Rewrite{
				{RE: regexp.MustCompile(`\((?:Mac OS|macOS|Darwin|Linux|Ubuntu|Debian|Fedora|Windows|recording-os)[^)]*\)( [\w.-]+ \()?`), With: "({{os}})$1"},
				{RE: regexp.MustCompile(`\(\{\{os\}\}\) [\w.-]+ \(`), With: "({{os}}) {{terminal}} ("},
			},
		},
	},
	{
		Name: "shell",
		Why:  "The agent runs commands with the user's shell, which is the machine's, and may name it.",
		Rules: &Rules{
			Keys:  map[string]string{"shell": "{{shell}}"},
			Texts: []Rewrite{{RE: regexp.MustCompile(`/(?:usr/)?bin/(?:zsh|bash|dash|sh)\b`), With: "{{shell}}"}},
		},
	},
	{
		Name: "platform package",
		Why:  "An npm agent runs the binary of its package for the platform (`@github/copilot-linux-x64`).",
		Rules: &Rules{Texts: []Rewrite{
			{RE: regexp.MustCompile(`-(?:darwin|linux|win32|windows)-(?:arm64|x64)(?:-musl|-baseline)*`), With: "-{{platform}}"},
		}},
	},
	{
		Name:  "token estimates",
		Why:   "An agent's own count of a prompt's tokens (Grok's `totalTokens`, Codex's after a compaction) weighs its system prompt, which names the platform and the shell.",
		Rules: &Rules{Volatile: func(key string) bool { return key == "totalTokens" }},
	},
}

// Canonical is the text two recordings of a scenario compare by: each
// stream after its name, every line with its version as Version and the
// accepted differences taken out (accepted, then Platform), as JSON with
// its keys sorted; the lines of an AnyOrder stream sorted; and the
// UUID(n) placeholders numbered again in the order they come in this
// text, so that how the streams interleaved in a run does not move them.
// An AnyOrder stream sorts by its lines with the placeholders seen before
// it numbered and its own unnumbered, then numbers its own in that order.
func Canonical(streams []Stream, version string, accepted []Accepted) ([]byte, error) {
	all := append(slices.Clone(accepted), Platform...)
	n := numbering{}
	var b bytes.Buffer
	for _, st := range streams {
		var lines []string
		for _, raw := range st.Lines {
			line, keep, err := canonicalLine(st.Name, raw, version, all)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", st.Name, err)
			}
			if keep {
				lines = append(lines, line)
			}
		}
		if st.AnyOrder {
			slices.SortStableFunc(lines, func(a, b string) int { return strings.Compare(n.key(a), n.key(b)) })
		}
		if len(lines) == 0 {
			continue
		}
		b.WriteString("## " + st.Name)
		if st.AnyOrder {
			b.WriteString(" (any order)")
		}
		b.WriteByte('\n')
		for _, l := range lines {
			b.WriteString(n.number(l))
			b.WriteByte('\n')
		}
	}
	return b.Bytes(), nil
}

// canonicalLine is one line of Canonical, and whether it stays.
func canonicalLine(stream string, raw json.RawMessage, version string, accepted []Accepted) (string, bool, error) {
	var err error
	for _, a := range accepted {
		if a.Rules == nil {
			continue
		}
		if raw, err = NewNormalizer(nil, nil, *a.Rules).JSON(raw); err != nil {
			return "", false, err
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", false, err
	}
	for _, a := range accepted {
		if a.Edit != nil && !a.Edit(stream, v) {
			return "", false, nil
		}
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", false, err
	}
	line := strings.TrimSuffix(out.String(), "\n")
	if version != "" {
		line = strings.ReplaceAll(line, version, Version)
	}
	return line, true, nil
}

// numbering numbers a recording's UUID(n) placeholders again, in the
// order Canonical writes them: each one's new placeholder.
type numbering map[string]string

// number is line with its placeholders numbered, a new one the next
// number.
func (n numbering) number(line string) string {
	return uuidPlaceRE.ReplaceAllStringFunc(line, func(m string) string {
		place, ok := n[m]
		if !ok {
			place = UUID(len(n) + 1)
			n[m] = place
		}
		return place
	})
}

// key is line as an AnyOrder stream sorts it: the placeholders numbered
// so far numbered, the others unnumbered, so that lines that differ only
// in the numbering of their own sort as one.
func (n numbering) key(line string) string {
	return uuidPlaceRE.ReplaceAllStringFunc(line, func(m string) string {
		if place, ok := n[m]; ok {
			return place
		}
		return "{{uuid}}"
	})
}

// RPCStreams are the streams of a JSON-RPC recording (steps): the
// client's messages with its lookups, in order, then the other side's,
// each in the stream streamOf names ("" leaves it out). The streams come
// in the order their first message came, those that compare as a set
// (anyOrder) last.
func RPCStreams(steps []RPCStep, client string, streamOf func(m RPCMessage) string, anyOrder func(stream string) bool) []Stream {
	out := []Stream{{Name: client}}
	index := map[string]int{client: 0}
	add := func(name string, raw json.RawMessage) {
		i, ok := index[name]
		if !ok {
			i = len(out)
			index[name] = i
			out = append(out, Stream{Name: name, AnyOrder: anyOrder != nil && anyOrder(name)})
		}
		out[i].Lines = append(out[i].Lines, raw)
	}
	for _, st := range steps {
		add(client, st.Client)
		for _, l := range st.Lookups {
			add(client, l.Request)
			add(client, l.Response)
		}
	}
	for _, st := range steps {
		for _, raw := range st.Server {
			if name := streamOf(DecodeRPC(raw)); name != "" {
				add(name, raw)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Stream) int {
		switch {
		case a.AnyOrder == b.AnyOrder:
			return 0
		case a.AnyOrder:
			return 1
		}
		return -1
	})
	return out
}

// MetaLine is a recording's meta line as a comparison takes it: without
// its version, which Canonical replaces anyway, so that a meta that
// changed says so.
func MetaLine(meta any) (json.RawMessage, error) {
	b, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	delete(m, "version")
	return json.Marshal(m)
}

// FieldIs reports whether v, a decoded JSON object, holds value at the
// path of keys.
func FieldIs(v any, value string, keys ...string) bool {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		v = m[k]
	}
	s, ok := v.(string)
	return ok && s == value
}

// Change is a change of a recording's file, for CheckCompare.
type Change struct {
	Name string
	Edit func(raw []byte) []byte
}

// CheckCompare checks a format's comparison (canonical) on a recording
// (raw): its canonical text is the same twice, each change of same
// compares equal to it (an accepted difference, an order that does not
// count) and each of differ does not. A change that leaves the file as it
// was fails: the recording no longer holds what the case changes.
func CheckCompare(t testing.TB, canonical func([]byte) ([]byte, error), raw []byte, same, differ []Change) {
	t.Helper()
	want, err := canonical(raw)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := canonical(raw); err != nil || !bytes.Equal(again, want) {
		t.Fatalf("not the same twice (%v)", err)
	}
	for _, group := range []struct {
		changes []Change
		equal   bool
	}{{same, true}, {differ, false}} {
		for _, c := range group.changes {
			changed := c.Edit(bytes.Clone(raw))
			if bytes.Equal(changed, raw) {
				t.Errorf("%s: changes nothing", c.Name)
				continue
			}
			got, err := canonical(changed)
			if err != nil {
				t.Errorf("%s: %v", c.Name, err)
				continue
			}
			if equal := bytes.Equal(got, want); equal != group.equal {
				t.Errorf("%s: compares equal: %v, want %v", c.Name, equal, group.equal)
			}
		}
	}
}

// SwapLines is a Change's edit: raw with its first line that holds a and
// its first that holds b swapped.
func SwapLines(a, b string) func(raw []byte) []byte {
	return func(raw []byte) []byte {
		lines := bytes.Split(raw, []byte("\n"))
		i := slices.IndexFunc(lines, func(l []byte) bool { return bytes.Contains(l, []byte(a)) })
		j := slices.IndexFunc(lines, func(l []byte) bool { return bytes.Contains(l, []byte(b)) })
		if i >= 0 && j >= 0 {
			lines[i], lines[j] = lines[j], lines[i]
		}
		return bytes.Join(lines, []byte("\n"))
	}
}

// Replace is a Change's edit: raw with its first old as new.
func Replace(old, new string) func(raw []byte) []byte {
	return func(raw []byte) []byte { return bytes.Replace(raw, []byte(old), []byte(new), 1) }
}

// DropLine is a Change's edit: raw without its first line that holds s.
func DropLine(s string) func(raw []byte) []byte {
	return func(raw []byte) []byte {
		lines := bytes.Split(raw, []byte("\n"))
		if i := slices.IndexFunc(lines, func(l []byte) bool { return bytes.Contains(l, []byte(s)) }); i >= 0 {
			lines = slices.Delete(lines, i, i+1)
		}
		return bytes.Join(lines, []byte("\n"))
	}
}
