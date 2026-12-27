// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package textedit

import (
	"errors"
	"strings"
	"testing"
)

func TestApply(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		edit     Edit
		max      int
		want     string
		replaced int
		err      error
	}{
		{name: "one match", text: "alpha beta gamma", edit: Edit{Old: "beta", New: "BETA"}, want: "alpha BETA gamma", replaced: 1},
		{name: "deletes", text: "alpha beta gamma", edit: Edit{Old: " beta", New: ""}, want: "alpha gamma", replaced: 1},
		{name: "multi-line", text: "a\nb\nc\n", edit: Edit{Old: "b\nc", New: "B\nC"}, want: "a\nB\nC\n", replaced: 1},
		{name: "not found", text: "alpha", edit: Edit{Old: "beta", New: "x"}, err: ErrNotFound},
		{name: "case matters", text: "Alpha", edit: Edit{Old: "alpha", New: "x"}, err: ErrNotFound},
		{name: "several", text: "a-b-a", edit: Edit{Old: "a", New: "x"}, err: ErrNotUnique},
		{name: "overlapping", text: "aaa", edit: Edit{Old: "aa", New: "b"}, err: ErrNotUnique},
		{name: "replace all", text: "a-b-a", edit: Edit{Old: "a", New: "x", ReplaceAll: true}, want: "x-b-x", replaced: 2},
		{name: "replace all, one", text: "a-b", edit: Edit{Old: "a", New: "x", ReplaceAll: true}, want: "x-b", replaced: 1},
		{name: "replace all, overlapping", text: "aaa", edit: Edit{Old: "aa", New: "b", ReplaceAll: true}, want: "ba", replaced: 1},
		{name: "replace all, none", text: "abc", edit: Edit{Old: "z", New: "x", ReplaceAll: true}, err: ErrNotFound},
		{name: "empty old", text: "abc", edit: Edit{Old: "", New: "x"}, err: ErrEmptyOld},
		{name: "empty old on empty text", text: "", edit: Edit{Old: "", New: "x"}, err: ErrEmptyOld},
		{name: "same text", text: "abc", edit: Edit{Old: "b", New: "b"}, err: ErrNoChange},
		{name: "at the limit", text: "abc", edit: Edit{Old: "b", New: "bb"}, max: 4, want: "abbc", replaced: 1},
		{name: "past the limit", text: "abc", edit: Edit{Old: "b", New: "bbb"}, max: 4, err: ErrTooLarge},
		{name: "replace all past the limit", text: "a,a,a", edit: Edit{Old: "a", New: "aa", ReplaceAll: true}, max: 7, err: ErrTooLarge},
		{name: "shrinking a text over the limit", text: "abcdef", edit: Edit{Old: "cdef", New: ""}, max: 4, want: "ab", replaced: 1},
		{name: "unicode", text: "año café", edit: Edit{Old: "café", New: "té"}, want: "año té", replaced: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, n, err := c.edit.Apply(c.text, c.max)
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("err = %v, want %v", err, c.err)
				}
				if !IsInputError(err) {
					t.Errorf("IsInputError(%v) = false", err)
				}
				if got != "" || n != 0 {
					t.Errorf("a refused edit returned %q, %d", got, n)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want || n != c.replaced {
				t.Errorf("got %q (%d), want %q (%d)", got, n, c.want, c.replaced)
			}
		})
	}
}

// The refusal says how many times old_string appears, so the agent knows
// to widen it or to pass replace_all.
func TestNotUniqueSaysHowMany(t *testing.T) {
	_, _, err := Edit{Old: "x", New: "y"}.Apply("x x x", 0)
	if err == nil || !strings.Contains(err.Error(), "3 times") || !strings.Contains(err.Error(), "replace_all") {
		t.Fatalf("err = %v", err)
	}
}

// An edit that would blow a text up is refused before the result is built:
// a one-byte old_string replaced everywhere in a large text by a large
// new_string.
func TestTooLargeIsNotBuilt(t *testing.T) {
	text := strings.Repeat("a", 1<<20)
	huge := strings.Repeat("b", 1<<20)
	allocs := testing.AllocsPerRun(1, func() {
		if _, _, err := (Edit{Old: "a", New: huge, ReplaceAll: true}).Apply(text, 1<<20); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err = %v", err)
		}
	})
	if allocs > 10 {
		t.Errorf("%v allocations for a refused edit", allocs)
	}
}

// ApplyAll makes the edits in order, each on the one before's result, and
// changes nothing when one is refused, saying which.
func TestApplyAll(t *testing.T) {
	got, err := ApplyAll("uno dos tres", []Edit{{Old: "uno", New: "1"}, {Old: "1 dos", New: "1 2"}, {Old: " ", New: "-", ReplaceAll: true}}, 0)
	if err != nil || got != "1-2-tres" {
		t.Fatalf("got %q %v", got, err)
	}
	got, err = ApplyAll("uno dos", []Edit{{Old: "uno", New: "1"}, {Old: "uno", New: "x"}}, 0)
	if !errors.Is(err, ErrNotFound) || got != "" || !strings.HasPrefix(err.Error(), "edit 2 of 2: ") {
		t.Fatalf("second refused: %q %v", got, err)
	}
	if _, err := ApplyAll("ab", []Edit{{Old: "a", New: "aaaa"}, {Old: "aaaa", New: "a"}}, 4); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("an intermediate result past the limit: %v", err)
	}
	if got, err := ApplyAll("same", nil, 0); err != nil || got != "same" {
		t.Fatalf("no edits: %q %v", got, err)
	}
}

func TestResolve(t *testing.T) {
	whole := "whole"
	if got, err := Resolve(&whole, nil, "current", 0); err != nil || got != &whole {
		t.Fatalf("whole: %v %v", got, err)
	}
	if got, err := Resolve(nil, nil, "current", 0); err != nil || got != nil {
		t.Fatalf("neither: %v %v", got, err)
	}
	if got, err := Resolve(nil, []Edit{{Old: "cur", New: "re"}}, "current", 0); err != nil || got == nil || *got != "rerent" {
		t.Fatalf("edits: %v %v", got, err)
	}
	if _, err := Resolve(&whole, []Edit{{Old: "cur", New: "re"}}, "current", 0); !errors.Is(err, ErrWholeAndEdits) || !IsInputError(err) {
		t.Fatalf("both: %v", err)
	}
	if _, err := Resolve(nil, []Edit{{Old: "x", New: "y"}}, "", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("edits on an empty text: %v", err)
	}
}

func TestIsInputError(t *testing.T) {
	if IsInputError(errors.New("disk full")) || IsInputError(nil) {
		t.Fatal("a store's own failure is not the caller's")
	}
}
