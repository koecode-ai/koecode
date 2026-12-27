// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package recfile is what the fake agents' recordings share: a set of
// recording files embedded in a package (fakecodex/recordings,
// fakeopencode/recordings), listed by name, loaded by name or path, and
// the agent version they were recorded with; and the reader of their JSON
// lines (Read), which hands each line to its format by kind, and the
// substitution of their placeholders (Placeholders).
package recfile

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// KindMeta is the kind of a recording's meta line, its first.
const KindMeta = "meta"

// Read reads a recording's JSON lines from r. Blank lines are skipped; a
// line of KindMeta is decoded into meta; any other line is decoded as an L
// and handed to the handler of its kind (kindOf). A line that is not JSON,
// has a kind with no handler or is refused by its handler fails the read,
// with its number.
func Read[L any](r io.Reader, meta any, kindOf func(L) string, handlers map[string]func(L) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for n := 1; sc.Scan(); n++ {
		if err := readLine(sc.Bytes(), meta, kindOf, handlers); err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
	}
	return sc.Err()
}

// readLine is one line of Read.
func readLine[L any](b []byte, meta any, kindOf func(L) string, handlers map[string]func(L) error) error {
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	var l L
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	kind := kindOf(l)
	if kind == KindMeta {
		return json.Unmarshal(b, meta)
	}
	handle, ok := handlers[kind]
	if !ok {
		return fmt.Errorf("unknown kind %q", kind)
	}
	return handle(l)
}

// AddToLast adds a line that does not start a step to the last of steps,
// the one it belongs to, with add. With no step yet it fails: the line
// (what) comes before any step.
func AddToLast[S any](steps []S, what string, add func(*S)) error {
	if len(steps) == 0 {
		return fmt.Errorf("%s before any step", what)
	}
	add(&steps[len(steps)-1])
	return nil
}

// Set is a package's embedded recordings: the files of FS ending in Ext,
// read with Parse.
type Set[T any] struct {
	FS  embed.FS
	Ext string
	// Parse reads one recording.
	Parse func(io.Reader) (T, error)
	// VersionOf is the agent version a recording was recorded with.
	VersionOf func(T) string
}

// Names lists the embedded recordings, sorted, without Ext.
func (s Set[T]) Names() []string {
	entries, _ := s.FS.ReadDir(".")
	var out []string
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), s.Ext); ok {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Load reads a recording: an embedded one by name, or a file when name has
// a path separator or ends in Ext.
func (s Set[T]) Load(name string) (T, error) {
	var (
		b    []byte
		err  error
		zero T
	)
	if strings.ContainsRune(name, os.PathSeparator) || strings.HasSuffix(name, s.Ext) {
		b, err = os.ReadFile(name)
	} else {
		b, err = s.FS.ReadFile(name + s.Ext)
	}
	if err != nil {
		return zero, fmt.Errorf("recording %s: %w", name, err)
	}
	rec, err := s.Parse(bytes.NewReader(b))
	if err != nil {
		return zero, fmt.Errorf("recording %s: %w", name, err)
	}
	return rec, nil
}

// Version is the agent version of the first embedded recording (each
// package's tests check they all hold the same), "" when there is none.
func (s Set[T]) Version() string {
	names := s.Names()
	if len(names) == 0 {
		return ""
	}
	rec, err := s.Load(names[0])
	if err != nil {
		return ""
	}
	return s.VersionOf(rec)
}

// Placeholders substitutes a recording's placeholders, which stand inside
// its JSON strings: pairs are old/new as strings.NewReplacer takes them,
// each new value written as the content of a JSON string, so a value with
// a backslash or a quote (a Windows path) keeps the recording JSON.
func Placeholders(pairs ...string) *strings.Replacer {
	out := make([]string, len(pairs))
	for i, s := range pairs {
		if i%2 == 1 {
			s = jsonText(s)
		}
		out[i] = s
	}
	return strings.NewReplacer(out...)
}

// jsonText is s as the content of a JSON string, without its quotes.
func jsonText(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSuffix(b.String(), "\n"), `"`), `"`)
}
