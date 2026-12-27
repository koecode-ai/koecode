// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// launchArgv is the CLI and its arguments as a session's launch starts
// them: on Unix the words of the login shell's line, which execs the CLI
// (exec, then each word quoted in '…'); on Windows, which starts the CLI
// itself with no shell, the program and its arguments.
func launchArgv(t *testing.T, l provider.Launch) []string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return append([]string{l.Command.Path}, l.Command.Args...)
	}
	if len(l.Command.Args) == 0 {
		t.Fatalf("launch with no line: %+v", l)
	}
	line := l.Command.Args[len(l.Command.Args)-1]
	rest, ok := strings.CutPrefix(line, "exec ")
	if !ok {
		t.Fatalf("the line does not exec the CLI: %s", line)
	}
	return shellWords(t, rest)
}

// shellWords splits line into the words a POSIX shell reads in it, for a
// line of words quoted in '…' and of \-escaped characters only.
func shellWords(t *testing.T, line string) []string {
	t.Helper()
	var words []string
	var word strings.Builder
	inWord, quoted, escaped := false, false, false
	for _, c := range line {
		switch {
		case escaped:
			word.WriteRune(c)
			escaped = false
		case quoted:
			if c == '\'' {
				quoted = false
			} else {
				word.WriteRune(c)
			}
		case c == '\'':
			quoted, inWord = true, true
		case c == '\\':
			escaped, inWord = true, true
		case c == ' ':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(c)
			inWord = true
		}
	}
	if quoted || escaped {
		t.Fatalf("a quote left open in %s", line)
	}
	if inWord {
		words = append(words, word.String())
	}
	return words
}

// hasArgs reports whether argv has args, one after the other.
func hasArgs(argv []string, args ...string) bool {
	for i := range argv {
		if i+len(args) <= len(argv) && slices.Equal(argv[i:i+len(args)], args) {
			return true
		}
	}
	return false
}

// argValue is the argument after flag in argv, and whether flag is there.
func argValue(argv []string, flag string) (string, bool) {
	i := slices.Index(argv, flag)
	if i < 0 || i+1 >= len(argv) {
		return "", false
	}
	return argv[i+1], true
}
