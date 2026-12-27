// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"math"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// Typed reads of a tool's arguments. Args are decoded JSON already checked
// against the tool's input schema, so the readers only say what is there:
// a value of another type counts as absent.

// str is a string argument, "" when absent.
func (a Args) str(key string) string {
	s, _ := a[key].(string)
	return s
}

// strOK is a string argument and whether there is one.
func (a Args) strOK(key string) (string, bool) {
	s, ok := a[key].(string)
	return s, ok
}

// optStr is a string argument, nil when absent.
func (a Args) optStr(key string) *string {
	if s, ok := a[key].(string); ok {
		return &s
	}
	return nil
}

// boolOK is a boolean argument and whether there is one.
func (a Args) boolOK(key string) (bool, bool) {
	b, ok := a[key].(bool)
	return b, ok
}

// flag is a boolean argument, false when absent.
func (a Args) flag(key string) bool {
	b, _ := a[key].(bool)
	return b
}

// strs are the strings of a list argument (other items are skipped); nil
// when absent or not a list.
func (a Args) strs(key string) []string {
	list, ok := a[key].([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// integer is an integer argument (a JSON number, or a string of digits as
// the app accepts), false when absent or not a number.
func (a Args) integer(key string) (int64, bool) {
	switch v := a[key].(type) {
	case float64:
		return int64(v), true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n, err == nil
	}
	return wholeNumber(a[key])
}

// wholeNumber is v when it is one of Go's integer types (an argument a
// caller in the engine made, not decoded JSON), capped to int64.
func wholeNumber(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(min(n, math.MaxInt64)), true
	}
	return 0, false
}

// findByRef is the item ref names: by its id when ref is a UUID, else by its
// name, both regardless of case.
func findByRef[T any](items []T, ref string, id, name func(T) string) (T, bool) {
	byID := ids.IsUUID(ref)
	for _, it := range items {
		if byID && strings.EqualFold(id(it), ref) || !byID && strings.EqualFold(name(it), ref) {
			return it, true
		}
	}
	var zero T
	return zero, false
}

// findByRefOrPart is findByRef and then, for a name, the first item whose
// name contains it regardless of case.
func findByRefOrPart[T any](items []T, ref string, id, name func(T) string) (T, bool) {
	if it, ok := findByRef(items, ref, id, name); ok || ids.IsUUID(ref) {
		return it, ok
	}
	lowered := strings.ToLower(ref)
	for _, it := range items {
		if strings.Contains(strings.ToLower(name(it)), lowered) {
			return it, true
		}
	}
	var zero T
	return zero, false
}

// The ids and names findByRef reads.
func idOfProject(p koewire.Project) string   { return p.ID }
func nameOfProject(p koewire.Project) string { return p.Name }
func idOfSession(s koewire.Session) string   { return s.ID }
func nameOfSession(s koewire.Session) string { return s.Name }
