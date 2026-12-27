// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func feed(chunks ...string) *outputBuffer {
	b := newOutputBuffer()
	for _, c := range chunks {
		_, _ = b.Write([]byte(c))
	}
	return b
}

func TestOutputPlainText(t *testing.T) {
	cases := []struct {
		name   string
		chunks []string
		want   []string
	}{
		{"lines", []string{"hola\nadiós\n"}, []string{"hola", "adiós"}},
		{"line being written", []string{"uno\ndos"}, []string{"uno", "dos"}},
		{"crlf", []string{"uno\r\ndos\r\n"}, []string{"uno", "dos"}},
		{"carriage return overwrites", []string{"10%\r50%\r100%\n"}, []string{"100%"}},
		{"carriage return across chunks", []string{"10%\r", "99%"}, []string{"99%"}},
		{"sgr dropped", []string{"\x1b[1;32mok\x1b[0m\n"}, []string{"ok"}},
		{"csi split across chunks", []string{"a\x1b[", "38;5;", "200mb\n"}, []string{"ab"}},
		{"osc with bel", []string{"\x1b]0;title\x07text\n"}, []string{"text"}},
		{"osc with st", []string{"\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\\n"}, []string{"link"}},
		{"two-byte escape", []string{"\x1b7x\x1b8y\n"}, []string{"xy"}},
		{"intermediate", []string{"\x1b(Bz\n"}, []string{"z"}},
		{"backspace", []string{"abc\x08\x08d\n"}, []string{"ad"}},
		{"tab kept, controls dropped", []string{"a\tb\x07\x00\x7fc\n"}, []string{"a\tbc"}},
		{"empty lines", []string{"\n\nx\n"}, []string{"", "", "x"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := feed(c.chunks...).Tail(100); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestOutputLimits(t *testing.T) {
	b := newOutputBuffer()
	for i := range OutputMaxLines + 500 {
		fmt.Fprintf(b, "line %d\n", i)
	}
	all := b.Tail(1 << 20)
	if len(all) != OutputMaxLines {
		t.Fatalf("kept %d lines, want %d", len(all), OutputMaxLines)
	}
	if all[0] != "line 500" || all[len(all)-1] != fmt.Sprintf("line %d", OutputMaxLines+499) {
		t.Errorf("first %q, last %q", all[0], all[len(all)-1])
	}
	if got := b.Tail(2); !reflect.DeepEqual(got, all[len(all)-2:]) {
		t.Errorf("tail 2 = %q", got)
	}
	if got := b.Tail(0); len(got) != 0 {
		t.Errorf("tail 0 = %q", got)
	}

	long := feed(strings.Repeat("x", OutputMaxLineBytes+100) + "\n").Tail(1)
	if len(long[0]) != OutputMaxLineBytes {
		t.Errorf("long line kept %d bytes, want %d", len(long[0]), OutputMaxLineBytes)
	}
	// A character cut at the limit is replaced, never invalid UTF-8.
	cut := feed(strings.Repeat("x", OutputMaxLineBytes-1) + "ñ\n").Tail(1)[0]
	if !strings.HasSuffix(cut, "�") {
		t.Errorf("cut character: %q", cut[len(cut)-4:])
	}
}

func TestOutputTailDoesNotAlias(t *testing.T) {
	b := feed("a\nb\nc")
	got := b.Tail(10)
	got[0] = "changed"
	_, _ = b.Write([]byte("\nd\n"))
	if again := b.Tail(10); !reflect.DeepEqual(again, []string{"a", "b", "c", "d"}) {
		t.Errorf("got %q", again)
	}
}

// Between two runs there is a blank line, also when the first ended in the
// middle of a line or of an escape sequence.
func TestOutputSeparate(t *testing.T) {
	for name, tc := range map[string]struct {
		before string
		want   []string
	}{
		"after a newline":   {"hola\n", []string{"hola", "", "otra"}},
		"mid-line":          {"hola\n^C", []string{"hola", "^C", "", "otra"}},
		"after a prompt":    {"hola\r\n$ ", []string{"hola", "$ ", "", "otra"}},
		"inside a sequence": {"hola\n\x1b[3", []string{"hola", "", "otra"}},
		"nothing yet":       {"", []string{"", "otra"}},
	} {
		b := feed(tc.before)
		b.separate()
		_, _ = b.Write([]byte("otra"))
		if got := b.Tail(10); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
