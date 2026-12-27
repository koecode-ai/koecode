// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package texttest reads the arguments of a koewire.Text in tests, as the kinds
// texts.yaml declares: the engine itself never reads a Text's arguments
// back, it only builds them (internal/wire/koewire/texts).
package texttest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/wire/koewire"
)

// String reads the argument name as a string.
func String(t koewire.Text, name string) (string, bool) {
	s, ok := t.Args[name].(string)
	return s, ok
}

// Int reads the argument name as an integer (int, duration_ms, time_ms):
// any integer type, as a decoder leaves it, and nothing else.
func Int(t koewire.Text, name string) (int64, bool) {
	switch x := t.Args[name].(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case int32:
		return int64(x), true
	case int16:
		return int64(x), true
	case int8:
		return int64(x), true
	case uint64:
		if x > 1<<63-1 {
			return 0, false
		}
		return int64(x), true
	case uint32:
		return int64(x), true
	case uint16:
		return int64(x), true
	case uint8:
		return int64(x), true
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	}
	return 0, false
}

// Text reads the argument name as a nested Text.
func Text(t koewire.Text, name string) (koewire.Text, bool) {
	return asText(t.Args[name])
}

// TextList reads the argument name as a list of Texts, in order.
func TextList(t koewire.Text, name string) ([]koewire.Text, bool) {
	arr, ok := t.Args[name].([]any)
	if !ok {
		return nil, false
	}
	out := make([]koewire.Text, len(arr))
	for i, e := range arr {
		if out[i], ok = asText(e); !ok {
			return nil, false
		}
	}
	return out, true
}

// asText reads a free value (a map, as decoded or as built by Value) as a
// Text: it needs its code and its text.
func asText(v any) (koewire.Text, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return koewire.Text{}, false
	}
	if _, ok := m["code"].(string); !ok {
		return koewire.Text{}, false
	}
	if _, ok := m["text"].(string); !ok {
		return koewire.Text{}, false
	}
	b, err := json.Marshal(m)
	if err != nil {
		return koewire.Text{}, false
	}
	var t koewire.Text
	return t, json.Unmarshal(b, &t) == nil
}

// Differs says how the arguments of t differ from want, each a string or a
// whole number (an int) by its name: "" when t has every one of them.
// It is the one comparison of a text's arguments with what a test expects.
func Differs(t koewire.Text, want map[string]any) string {
	names := make([]string, 0, len(want))
	for name := range want {
		names = append(names, name)
	}
	sort.Strings(names)
	var differs []string
	for _, name := range names {
		var got any
		ok := false
		switch want[name].(type) {
		case string:
			got, ok = String(t, name)
		case int:
			var n int64
			n, ok = Int(t, name)
			got = int(n)
		default:
			differs = append(differs, fmt.Sprintf("%s: a test compares strings and whole numbers, not %T", name, want[name]))
			continue
		}
		if !ok || got != want[name] {
			differs = append(differs, fmt.Sprintf("%s is %v, want %v", name, t.Args[name], want[name]))
		}
	}
	return strings.Join(differs, "; ")
}

// snakeWord finds a word written as an identifier is: a tool or one of its
// parameters.
var snakeWord = regexp.MustCompile(`[a-z]+_[a-z_]+`)

// answersIt finds the words the plan's owner is told how a stop is
// answered with.
var answersIt = regexp.MustCompile(`(?i)\b(answer|skip) it\b`)

// TextForAnAgent is ForAnAgent of the words of t that are the engine's:
// what its string arguments say, at any depth, is not (a path, a branch, a
// title, what git or an agent said), and is left out.
func TextForAnAgent(t koewire.Text) string {
	var given []string
	var collect func(v any)
	collect = func(v any) {
		switch x := v.(type) {
		case string:
			if x != "" {
				given = append(given, x)
			}
		case map[string]any:
			if args, ok := x["args"].(map[string]any); ok {
				collect(args)
				return
			}
			for _, e := range x {
				collect(e)
			}
		case []any:
			for _, e := range x {
				collect(e)
			}
		}
	}
	collect(t.Args)
	// The longest first: one may be part of another.
	sort.Slice(given, func(i, j int) bool { return len(given[i]) > len(given[j]) })
	words := t.Text
	for _, g := range given {
		words = strings.ReplaceAll(words, g, "…")
	}
	return ForAnAgent(words)
}

// placeholder is where a template of the catalogue takes an argument.
var placeholder = regexp.MustCompile(`\{[a-z0-9_]+\}`)

// TemplateForAnAgent is ForAnAgent of the words of a template of the
// catalogue: the names of its arguments, which no client shows, are left
// out.
func TemplateForAnAgent(template string) string {
	return ForAnAgent(placeholder.ReplaceAllString(template, "…"))
}

// ForAnAgent is what the words say that is for whoever reads the tools and
// not for a person in a client, "" when nothing: anything between the marks
// a parameter is written in, anything written as an identifier, one of the
// tools an agent has, or how a stop is answered. It is the one check that a
// text a client shows names no tool and no parameter; of a text with
// arguments, TextForAnAgent, and of a template, TemplateForAnAgent.
func ForAnAgent(words string) string {
	if strings.Contains(words, "`") {
		return "`"
	}
	if w := snakeWord.FindString(words); w != "" {
		return w
	}
	for _, name := range catalog.Names() {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).MatchString(words) {
			return name
		}
	}
	return answersIt.FindString(words)
}
