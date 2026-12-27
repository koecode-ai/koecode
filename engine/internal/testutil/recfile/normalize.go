// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Placeholders every agent's recordings share.
const (
	// Time is a timestamp (RFC 3339).
	Time = "{{time}}"
)

// UUID is the placeholder of the n-th id (from 1) a recording holds that
// has no placeholder of its own: a UUID, or an id the agent makes that a
// Normalizer was told about (Normalizer.ID, Rules.IDKeys).
func UUID(n int) string { return "{{uuid:" + strconv.Itoa(n) + "}}" }

var (
	uuidRE      = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	timeRE      = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)
	uuidPlaceRE = regexp.MustCompile(`\{\{uuid:(\d+)\}\}`)
)

// Rules are what an agent's recordings normalize besides what every
// recording does (the folders, the UUIDs and the timestamps).
type Rules struct {
	// Volatile reports whether a number under key changes from run to
	// run (a time, a duration, a process id): it is written as 0.
	Volatile func(key string) bool
	// IDKeys are the keys whose string values are ids that are no UUID,
	// numbered as UUIDs where they appear.
	IDKeys []string
	// Keys are the keys whose string value is always a placeholder (a
	// name of random words).
	Keys map[string]string
	// Texts rewrite every string, after its ids and before its times.
	Texts []Rewrite
	// Sorted are the keys whose arrays hold a set whose order changes
	// from run to run (an environment made from a map): their elements
	// are written sorted.
	Sorted []string
}

// Rewrite replaces what RE matches with With.
type Rewrite struct {
	RE   *regexp.Regexp
	With string
}

// Normalizer turns what a recording holds into its placeholders: the
// folders, the ids that have one of their own (a session, a thread),
// every other UUID or id it was told about as UUID(n), numbered in the
// order they first come and the same across the lines of one recording,
// timestamps as Time, and what its Rules say.
type Normalizer struct {
	rules Rules
	// paths are the folders and their placeholders, longest first.
	paths [][2]string
	// named are the UUIDs with a placeholder of their own, lower case;
	// literal the other ids with one, as they are written.
	named   map[string]string
	literal [][2]string
	// others are the agent's ids that are no UUID (Normalizer.ID).
	others []string
	ids    map[string]int
}

// NewNormalizer normalizes with named, the ids with a placeholder of their
// own (id → placeholder), and folders, the placeholder → value pairs (a
// path may be given several times, as it was created and as it resolves).
// A folder is also found escaped in a URL, its slashes as %2F (an agent
// that names a file by its folder).
func NewNormalizer(named map[string]string, folders map[string][]string, rules Rules) *Normalizer {
	n := &Normalizer{rules: rules, named: map[string]string{}, ids: map[string]int{}}
	for id, place := range named {
		switch {
		case id == "":
		case uuidRE.MatchString(id):
			n.named[strings.ToLower(id)] = place
		default:
			n.literal = append(n.literal, [2]string{id, place})
		}
	}
	sort.SliceStable(n.literal, func(i, j int) bool { return len(n.literal[i][0]) > len(n.literal[j][0]) })
	for place, paths := range folders {
		for _, p := range paths {
			if p != "" {
				n.paths = append(n.paths, [2]string{escapedPath(p), place})
				for _, f := range JSONForms(p) {
					n.paths = append(n.paths, [2]string{f, place})
				}
			}
		}
	}
	sort.SliceStable(n.paths, func(i, j int) bool { return len(n.paths[i][0]) > len(n.paths[j][0]) })
	return n
}

// escapedPath is path with its slashes as %2F.
func escapedPath(path string) string { return strings.ReplaceAll(path, "/", "%2F") }

// JSONForms are path as it is, and as it shows inside a JSON string and
// inside a JSON string in a JSON string (an argument that is JSON, as a
// recording keeps it): its backslashes doubled once and twice. A path with
// no backslash (Unix) has only its own form.
func JSONForms(path string) []string {
	forms := []string{path}
	for range 2 {
		e := strings.ReplaceAll(forms[len(forms)-1], `\`, `\\`)
		if e == forms[len(forms)-1] {
			break
		}
		forms = append(forms, e)
	}
	return forms
}

// ID adds an id of the agent's that is no UUID (a subagent's), numbered as
// one where it appears.
func (n *Normalizer) ID(id string) {
	if id != "" && !slices.Contains(n.others, id) {
		n.others = append(n.others, id)
	}
}

// Text is s with its placeholders.
func (n *Normalizer) Text(s string) string {
	for _, p := range n.paths {
		s = strings.ReplaceAll(s, p[0], p[1])
	}
	for _, l := range n.literal {
		s = strings.ReplaceAll(s, l[0], l[1])
	}
	for _, id := range n.others {
		if strings.Contains(s, id) {
			s = strings.ReplaceAll(s, id, n.place(id))
		}
	}
	s = uuidRE.ReplaceAllStringFunc(s, func(id string) string {
		if place, ok := n.named[strings.ToLower(id)]; ok {
			return place
		}
		return n.place(strings.ToLower(id))
	})
	for _, r := range n.rules.Texts {
		s = r.RE.ReplaceAllString(s, r.With)
	}
	return timeRE.ReplaceAllString(s, Time)
}

func (n *Normalizer) place(id string) string {
	if place, ok := n.named[strings.ToLower(id)]; ok {
		return place
	}
	i, ok := n.ids[id]
	if !ok {
		i = len(n.ids) + 1
		n.ids[id] = i
	}
	return UUID(i)
}

// JSON is the JSON value raw with its placeholders in every string (keys
// too) and the volatile numbers at 0. Its keys keep their order.
func (n *Normalizer) JSON(raw []byte) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	if err := n.value(dec, &out, ""); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// value copies the next value of dec to out, normalized; key is the key it
// is the value of.
func (n *Normalizer) value(dec *json.Decoder, out *bytes.Buffer, key string) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch t := tok.(type) {
	case json.Delim:
		if t == '[' && slices.Contains(n.rules.Sorted, key) {
			return n.sortedArray(dec, out)
		}
		closing := map[json.Delim]byte{'{': '}', '[': ']'}[t]
		out.WriteByte(byte(t))
		for i := 0; dec.More(); i++ {
			if i > 0 {
				out.WriteByte(',')
			}
			k := ""
			if t == '{' {
				kt, err := dec.Token()
				if err != nil {
					return err
				}
				k = kt.(string)
				WriteString(out, n.Text(k))
				out.WriteByte(':')
			}
			if err := n.value(dec, out, k); err != nil {
				return err
			}
		}
		if _, err := dec.Token(); err != nil {
			return err
		}
		out.WriteByte(closing)
	case string:
		place, fixed := n.rules.Keys[key]
		switch {
		case fixed:
			WriteString(out, place)
		case slices.Contains(n.rules.IDKeys, key) && t != "":
			WriteString(out, n.place(t))
		default:
			WriteString(out, n.Text(t))
		}
	case json.Number:
		if n.rules.Volatile != nil && n.rules.Volatile(key) {
			out.WriteString("0")
		} else {
			out.WriteString(t.String())
		}
	case bool:
		out.WriteString(strconv.FormatBool(t))
	case nil:
		out.WriteString("null")
	default:
		return fmt.Errorf("unexpected token %v", tok)
	}
	return nil
}

// sortedArray copies the rest of an array of dec to out, normalized, its
// elements sorted.
func (n *Normalizer) sortedArray(dec *json.Decoder, out *bytes.Buffer) error {
	var elems []string
	for dec.More() {
		var b bytes.Buffer
		if err := n.value(dec, &b, ""); err != nil {
			return err
		}
		elems = append(elems, b.String())
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	slices.Sort(elems)
	out.WriteString("[" + strings.Join(elems, ",") + "]")
	return nil
}

// WriteString writes s to out as a JSON string, without HTML escapes.
func WriteString(out *bytes.Buffer, s string) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	out.Write(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

// Expand is s, a recording's JSON, with now() in each Time and id(n) in
// each UUID(n) (nil leaves them).
func Expand(s string, now func() string, id func(n int) string) string {
	if now != nil && strings.Contains(s, Time) {
		s = strings.ReplaceAll(s, Time, now())
	}
	if id != nil {
		s = uuidPlaceRE.ReplaceAllStringFunc(s, func(m string) string {
			i, _ := strconv.Atoi(uuidPlaceRE.FindStringSubmatch(m)[1])
			return id(i)
		})
	}
	return s
}

// NewIDs is the id of a replay for each UUID(n): a new one from fresh the
// first time, the same one after.
func NewIDs(fresh func() string) func(n int) string {
	var mu sync.Mutex
	ids := map[int]string{}
	return func(n int) string {
		mu.Lock()
		defer mu.Unlock()
		if ids[n] == "" {
			ids[n] = fresh()
		}
		return ids[n]
	}
}

var (
	placeRE   = regexp.MustCompile(`\{\{[a-z_]+(:\d+)?\}\}`)
	machineRE = regexp.MustCompile(`(/|%2F)(private|var(/|%2F)folders|tmp|Users|home)(/|%2F)`)
)

// Unnormalized lists what a recording, b, holds that should be a
// placeholder: a UUID, a timestamp, a path of the machine, or a
// placeholder that is not UUID(n) nor one of known.
func Unnormalized(b []byte, known ...string) []string {
	s := string(b)
	var out []string
	if m := uuidRE.FindString(s); m != "" {
		out = append(out, "id "+m+" kept")
	}
	if m := timeRE.FindString(s); m != "" {
		out = append(out, "time "+m+" kept")
	}
	if m := machineRE.FindString(s); m != "" {
		out = append(out, "a path of the machine ("+m+") kept")
	}
	for _, p := range placeRE.FindAllString(s, -1) {
		if !slices.Contains(known, p) && p != Time && !uuidPlaceRE.MatchString(p) && !slices.Contains(out, "unknown placeholder "+p) {
			out = append(out, "unknown placeholder "+p)
		}
	}
	return out
}
