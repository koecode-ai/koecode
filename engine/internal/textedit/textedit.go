// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package textedit is the one partial edit of a stored text that the
// engine's text tools share (tasks' notes and resolution, knowledge
// entries' bodies, a project's context, a plan's goal, its tasks' summaries
// and working documents): exact strings replaced by others, with the
// semantics of Claude Code's Edit tool. Each store resolves a field's
// change (Resolve) under its own lock on the text it holds at that moment,
// so an edit never works on a stale copy, and saves the result by the same
// path as a whole write.
package textedit

import (
	"errors"
	"fmt"
	"strings"
)

// Edit replaces Old with New in a text. Old must appear exactly once, or
// any number of times with ReplaceAll, which replaces every occurrence
// (left to right, without overlapping, as strings.ReplaceAll).
type Edit struct {
	Old        string
	New        string
	ReplaceAll bool
}

// The reasons an edit is refused. Each comes wrapped with a message for the
// agent; the text is never changed when Apply fails.
var (
	ErrEmptyOld  = errors.New("old_string is empty")
	ErrNoChange  = errors.New("old_string and new_string are the same")
	ErrNotFound  = errors.New("old_string was not found")
	ErrNotUnique = errors.New("old_string is not unique")
	ErrTooLarge  = errors.New("the edited text is too large")
	// ErrWholeAndEdits: a field given both whole and as edits.
	ErrWholeAndEdits = errors.New("a text is given both whole and as edits")
)

// IsInputError reports whether err is an edit refused for its input, not
// a failure of the store that applied it.
func IsInputError(err error) bool {
	for _, e := range []error{ErrEmptyOld, ErrNoChange, ErrNotFound, ErrNotUnique, ErrTooLarge, ErrWholeAndEdits} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// Apply returns text with the edit made and how many occurrences it
// replaced. The result may have at most maxBytes bytes (no limit when
// maxBytes <= 0); its size is worked out before it is built, so an edit
// that would blow a text up never allocates it.
//
// Old is unique only if no other occurrence starts anywhere else in text,
// overlapping ones included: "aa" is not unique in "aaa", where replacing
// "the" one would be a guess.
func (e Edit) Apply(text string, maxBytes int) (string, int, error) {
	if e.Old == "" {
		return "", 0, fmt.Errorf("%w: pass the exact text to replace", ErrEmptyOld)
	}
	if e.Old == e.New {
		return "", 0, fmt.Errorf("%w: there is nothing to change", ErrNoChange)
	}
	first := strings.Index(text, e.Old)
	if first < 0 {
		return "", 0, fmt.Errorf("%w in the current text: read it again and copy the text to replace exactly, with its spaces and line breaks", ErrNotFound)
	}
	var n int
	if e.ReplaceAll {
		n = strings.Count(text, e.Old)
	} else {
		if count := occurrences(text, e.Old, first); count > 1 {
			return "", 0, fmt.Errorf("%w: it appears %d times; include more of the text around it so it matches once, or pass replace_all to replace every occurrence", ErrNotUnique, count)
		}
		n = 1
	}
	if size := len(text) + n*(len(e.New)-len(e.Old)); maxBytes > 0 && size > maxBytes {
		return "", 0, fmt.Errorf("%w: it would have %d bytes, and the limit is %d", ErrTooLarge, size, maxBytes)
	}
	if e.ReplaceAll {
		return strings.ReplaceAll(text, e.Old, e.New), n, nil
	}
	return text[:first] + e.New + text[first+len(e.Old):], 1, nil
}

// ApplyAll makes edits on text one after the other, each on the result of
// the one before, all or nothing: when one is refused the error says which
// and text is not changed. Every intermediate result is held to maxBytes
// too.
func ApplyAll(text string, edits []Edit, maxBytes int) (string, error) {
	for i, e := range edits {
		next, _, err := e.Apply(text, maxBytes)
		if err != nil {
			if len(edits) > 1 {
				return "", fmt.Errorf("edit %d of %d: %w", i+1, len(edits), err)
			}
			return "", err
		}
		text = next
	}
	return text, nil
}

// Resolve is a stored field's new value, which its store works out under
// its lock: whole when it is given, else edits made on current (ApplyAll),
// nil when there is neither (the field does not change). Both at once is
// ErrWholeAndEdits.
func Resolve(whole *string, edits []Edit, current string, maxBytes int) (*string, error) {
	switch {
	case whole != nil && len(edits) > 0:
		return nil, fmt.Errorf("%w: pass one or the other", ErrWholeAndEdits)
	case whole != nil:
		return whole, nil
	case len(edits) == 0:
		return nil, nil
	}
	text, err := ApplyAll(current, edits, maxBytes)
	if err != nil {
		return nil, err
	}
	return &text, nil
}

// occurrences counts where old starts in text, overlapping ones included,
// from first (the first one).
func occurrences(text, old string, first int) int {
	count := 1
	for at := first + 1; at <= len(text)-len(old); {
		i := strings.Index(text[at:], old)
		if i < 0 {
			break
		}
		count++
		at += i + 1
	}
	return count
}
