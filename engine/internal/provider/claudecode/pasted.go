// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"strings"
	"unicode"

	"koecode.ai/engine/internal/provider/tuihooks"
)

// The CLI (2.1.32x) wraps text it takes for a paste in
// `<pasted_content id="abcd">` … `</pasted_content id="abcd">` in the prompt
// it reports (UserPromptSubmit, transcript). The engine types prompts so
// they are not taken for a paste, but one may still be, and it is the
// engine's all the same: the prompt is read without the wrapper.
//
// What was typed cannot be told exactly from a wrapped prompt: the wrapper
// puts line breaks of its own around the paste, and the one before its
// closing tag only when the paste does not end in one (2.1.349). So when
// the paste was cut at a line break, the prompt without the wrapper may
// lack it, and a wrapped prompt is compared with a text that was typed
// leaving out the line breaks beside the wrapper, and no other difference
// (pastedAs).

const (
	pastedOpen  = `<pasted_content id="`
	pastedClose = `</pasted_content id="`
)

// UnwrapPasted is text with every pasted_content block replaced by its body.
// A block is the opening tag with a 4-hex id, a newline, the body, a
// newline and the closing tag with the same id; up to two newlines around
// it belong to the wrapper. Anything that does not match stays as it is.
func UnwrapPasted(text string) string { return strings.Join(splitPasted(text), "") }

// splitPasted is text cut where its pasted_content blocks begin and end,
// without their wrappers: what is before the first, its body, what is
// after it, and so on; the text alone when it has no block.
func splitPasted(text string) []string {
	var parts []string
	var b strings.Builder // the part being read, outside any block
	rest := text
	for {
		i := strings.Index(rest, pastedOpen)
		if i < 0 {
			break
		}
		body, end, ok := pastedBlock(rest[i:])
		if !ok {
			b.WriteString(rest[:i+len(pastedOpen)])
			rest = rest[i+len(pastedOpen):]
			continue
		}
		b.WriteString(trimNewlinesRight(rest[:i], 2))
		parts = append(parts, b.String(), body)
		b.Reset()
		rest = trimNewlinesLeft(rest[i+end:], 2)
	}
	b.WriteString(rest)
	return append(parts, b.String())
}

// pastedAs compares the prompt the CLI reports with the texts typed
// (tuihooks.Answers.PromptTyped): nil when nothing of it is wrapped, else
// whether a text, as it was typed and without surrounding whitespace, is
// the prompt's, whatever line breaks each has beside the wrappers.
func pastedAs(prompt string) func(typed string) bool {
	parts := splitPasted(tuihooks.TypedKeys(prompt))
	if len(parts) == 1 {
		return nil
	}
	for i := range parts {
		parts[i] = strings.Trim(parts[i], "\n")
	}
	blank := func(part string) bool { return strings.TrimSpace(part) == "" }
	for len(parts) > 0 && blank(parts[0]) {
		parts = parts[1:]
	}
	for len(parts) > 0 && blank(parts[len(parts)-1]) {
		parts = parts[:len(parts)-1]
	}
	if n := len(parts); n > 0 {
		parts[0] = strings.TrimLeftFunc(parts[0], unicode.IsSpace)
		parts[n-1] = strings.TrimRightFunc(parts[n-1], unicode.IsSpace)
	}
	return func(typed string) bool {
		// No part begins or ends with a line break, so where each one goes
		// is certain.
		for _, part := range parts {
			rest, ok := strings.CutPrefix(strings.TrimLeft(typed, "\n"), part)
			if !ok {
				return false
			}
			typed = rest
		}
		return typed == ""
	}
}

// pastedBlock parses a block at the start of s: its body and its length.
func pastedBlock(s string) (body string, end int, ok bool) {
	head := len(pastedOpen)
	if len(s) < head+4+3 {
		return "", 0, false
	}
	id := s[head : head+4]
	for _, c := range id {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return "", 0, false
		}
	}
	if s[head+4:head+7] != "\">\n" {
		return "", 0, false
	}
	start := head + 7
	closing := "\n" + pastedClose + id + `">`
	// The body is the shortest that reaches a closing tag.
	j := strings.Index(s[start:], closing)
	if j < 0 {
		return "", 0, false
	}
	bodyEnd := start + j
	return s[start:bodyEnd], bodyEnd + len(closing), true
}

func trimNewlinesRight(s string, max int) string {
	for i := 0; i < max && strings.HasSuffix(s, "\n"); i++ {
		s = s[:len(s)-1]
	}
	return s
}

func trimNewlinesLeft(s string, max int) string {
	for i := 0; i < max && strings.HasPrefix(s, "\n"); i++ {
		s = s[1:]
	}
	return s
}
