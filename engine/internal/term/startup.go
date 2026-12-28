// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// StartupTail is only for the local log of a failed terminal launch.
// Keep the original argument boundaries, including after a login shell
// has expanded the command. Redact before cutting any long lines.
func (t *Terminal) StartupTail(spec Spec) []string {
	t.mu.Lock()
	rows := t.screen.plainRows(true)
	t.mu.Unlock()
	var values []string
	add := func(value string) {
		for _, line := range strings.Split(value, "\n") {
			if v := strings.TrimSpace(line); v != "" {
				values = append(values, v, SingleQuote(v))
			}
		}
	}
	addEnv := func(pairs []string) {
		for _, kv := range pairs {
			if _, v, ok := strings.Cut(kv, "="); ok && v != "" {
				// Short values like SHLVL=1 would erase version digits, so mask only the full assignment.
				if utf8.RuneCountInString(strings.TrimSpace(v)) < 4 {
					add(kv)
				} else {
					add(v)
				}
			}
		}
	}
	addEnv(childEnv(spec.Env))
	if spec.user != nil {
		addEnv(spec.user.Env)
	}
	args := spec.Args
	if spec.userArgs != nil {
		args = spec.userArgs
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			if _, value, attached := strings.Cut(arg, "="); attached {
				add(value)
			}
			continue
		}
		add(arg)
		if _, value, assignment := strings.Cut(arg, "="); assignment {
			add(value)
		}
	}
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	var pairs []string
	for _, v := range values {
		pairs = append(pairs, v, "[redacted]")
	}
	mask := strings.NewReplacer(pairs...)
	var tail []string
	for i := len(rows) - 1; i >= 0 && len(tail) < 5; i-- {
		line := strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) {
				return -1
			}
			return r
		}, rows[i])
		if line == "" {
			continue
		}
		safe := []rune(mask.Replace(line))
		tail = append(tail, string(safe[:min(len(safe), 256)]))
	}
	slices.Reverse(tail)
	return tail
}
