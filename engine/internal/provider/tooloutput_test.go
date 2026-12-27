// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/wire/koewire"
)

// lines is n lines "line <i>", each with its break.
func lines(first, last int) string {
	var b strings.Builder
	for i := first; i <= last; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

func TestOutputTail(t *testing.T) {
	const mb = 1_000_000
	huge := strings.Repeat("x", 10*mb)
	cases := []struct {
		name      string
		raw       string
		want      string // "" with check: only the invariants
		truncated bool
		check     func(t *testing.T, text string)
	}{
		{name: "empty", raw: "", want: ""},
		{name: "only a line break", raw: "\n", want: ""},
		{name: "short", raw: "ok\n", want: "ok"},
		{name: "no final break", raw: "a\nb", want: "a\nb"},
		{name: "empty lines kept", raw: "a\n\n\nb\n", want: "a\n\n\nb"},
		{name: "forty lines", raw: lines(1, 40), want: strings.TrimSuffix(lines(1, 40), "\n")},
		{name: "forty-one lines", raw: lines(1, 41), want: strings.TrimSuffix(lines(2, 41), "\n"), truncated: true},
		{name: "tab kept", raw: "a\tb\n", want: "a\tb"},
		{name: "colors", raw: "\x1b[1;31merror\x1b[0m: x\n", want: "error: x"},
		{name: "OSC title and link", raw: "\x1b]0;title\x07\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\\n", want: "link"},
		{name: "unterminated OSC ends at the line", raw: "a\x1b]0;title\nb\n", want: "a\nb"},
		{name: "charset and keypad escapes", raw: "\x1b(Ba\x1b=b\x1b7c\n", want: "abc"},
		{name: "lone ESC at the end", raw: "a\x1b", want: "a"},
		{name: "C1 CSI", raw: "a\u009b31mb\n", want: "ab"},
		{name: "C1 OSC with ST", raw: "a\u009d0;t\u009cb\n", want: "ab"},
		{name: "controls", raw: "a\x00b\x07c\x08d\x7fe\x0bf\x0cg\n", want: "abcdefg"},
		{name: "invalid bytes", raw: "a\xff\xfeb\xc3\n", want: "a�b�"},
		{name: "bidi controls", raw: "a\u202eb\u2066c\n", want: "abc"},
		{name: "progress bar", raw: "start\n 10%\r 50%\r100%\ndone\n", want: "start\n100%\ndone"},
		{name: "CRLF", raw: "a\r\nb\r\n", want: "a\nb"},
		{name: "progress bar with escapes", raw: "\x1b[2K 10%\r\x1b[2K 99%\r\x1b[2Kok\n", want: "ok"},
		{name: "a line over the bound keeps its end", raw: strings.Repeat("a", OutputTailBytes) + "END\n", truncated: true,
			check: func(t *testing.T, text string) {
				if len(text) != OutputTailBytes || !strings.HasSuffix(text, "aEND") {
					t.Errorf("%d bytes, ends %q", len(text), text[len(text)-8:])
				}
			}},
		{name: "lines over the bound keep the last ones whole", raw: strings.Repeat(strings.Repeat("b", 999)+"\n", 30), truncated: true,
			check: func(t *testing.T, text string) {
				if strings.Count(text, "\n") != 15 || !strings.HasPrefix(text, "bbb") {
					t.Errorf("%d lines", strings.Count(text, "\n")+1)
				}
			}},
		{name: "multibyte cut at a character", raw: strings.Repeat("é", OutputTailBytes) + "\n", truncated: true,
			check: func(t *testing.T, text string) {
				if len(text) != OutputTailBytes || text[0] != "é"[0] {
					t.Errorf("%d bytes, starts %x", len(text), text[0])
				}
			}},
		{name: "50 MB", raw: strings.Repeat("0123456789abcdefghi\n", 50*mb/20) + "last\n", truncated: true,
			check: func(t *testing.T, text string) {
				if strings.Count(text, "\n") != OutputTailLines-1 || !strings.HasSuffix(text, "\nlast") {
					t.Errorf("%d lines, ends %q", strings.Count(text, "\n")+1, text[len(text)-10:])
				}
			}},
		{name: "a line of 10 MB", raw: "first\n" + huge + "END", truncated: true,
			check: func(t *testing.T, text string) {
				if !strings.HasSuffix(text, "xEND") || strings.Contains(text, "first") {
					t.Errorf("ends %q", text[len(text)-8:])
				}
			}},
		{name: "50 MB of NUL and bytes not UTF-8", raw: strings.Repeat("\x00\xff\x80\x1b[31m\r", 50*mb/9) + "\n", want: "\uFFFD", truncated: true},
		{name: "cut inside a character", raw: strings.Repeat("€", outputWindow/3+1) + "\n", truncated: true,
			check: func(t *testing.T, text string) {
				if strings.ContainsRune(text, utf8.RuneError) {
					t.Errorf("a cut character became U+FFFD")
				}
			}},
		{name: "50 MB of escapes", raw: strings.Repeat("\x1b[38;5;196m\x1b]0;t\x07", 50*mb/20), truncated: true,
			check: func(t *testing.T, text string) {
				if text != "" {
					t.Errorf("text %q", text)
				}
			}},
		{name: "a 10 MB progress line", raw: strings.Repeat("\r 42% [=====>   ]", 10*mb/17) + "\rfinished\n", truncated: true,
			check: func(t *testing.T, text string) {
				if text != "finished" {
					t.Errorf("text %q", text)
				}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			out := OutputTail(c.raw)
			if d := time.Since(start); d > 2*time.Second {
				t.Errorf("took %v", d)
			}
			if c.check != nil {
				c.check(t, out.Text)
			} else if out.Text != c.want {
				t.Errorf("text %q, want %q", out.Text, c.want)
			}
			if out.Truncated != c.truncated {
				t.Errorf("truncated %v", out.Truncated)
			}
			checkOutput(t, out)
			if b := OutputTail([]byte(c.raw)); b != out {
				t.Errorf("from bytes %q %v, from a string %q %v", b.Text, b.Truncated, out.Text, out.Truncated)
			}
		})
	}
}

// checkOutput checks the text's invariants and that a chat item with it
// goes through MessagePack and JSON unchanged.
func checkOutput(t *testing.T, out koewire.ToolOutput) {
	t.Helper()
	text := out.Text
	if !utf8.ValidString(text) {
		t.Errorf("not UTF-8")
	}
	for _, r := range text {
		if (r < 0x20 && r != '\n' && r != '\t') || (r >= 0x7f && r < 0xa0) || bidiControl(r) {
			t.Fatalf("control %U in the text", r)
		}
	}
	if len(text) > OutputTailBytes || strings.Count(text, "\n") >= OutputTailLines {
		t.Errorf("%d bytes, %d lines", len(text), strings.Count(text, "\n")+1)
	}
	kind := koewire.ChatToolKindExecute
	code := int64(1)
	out.ExitCode = &code
	item := koewire.ChatItem{ID: "item", SessionID: "session", Rev: 1, Ts: 1, Kind: koewire.ChatItemKindTool,
		Tool: &koewire.ChatTool{ToolUseID: "call", Name: "Bash", State: koewire.ChatToolStateFailed, Kind: &kind, Output: &out}}
	frame := koewire.Frame{Msg: &koewire.ChatUpsert{Item: item}}
	for name, encode := range map[string]func(koewire.Frame) ([]byte, error){"msgpack": koewire.Encode, "json": koewire.EncodeJSON} {
		b, err := encode(frame)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		f, err := koewire.Decode(b)
		if err != nil {
			t.Fatalf("%s: decode: %v", name, err)
		}
		got, ok := f.Msg.(*koewire.ChatUpsert)
		if !ok || got.Item.Tool == nil || got.Item.Tool.Output == nil {
			t.Fatalf("%s: decoded %T", name, f.Msg)
		}
		o := got.Item.Tool.Output
		if o.Text != out.Text || o.Truncated != out.Truncated || o.ExitCode == nil || *o.ExitCode != 1 {
			t.Errorf("%s: round trip %q %v, sent %q %v", name, o.Text, o.Truncated, out.Text, out.Truncated)
		}
	}
}

// The work does not grow with the output: the 50 MB one is not read but for
// its end.
func BenchmarkOutputTail50MB(b *testing.B) {
	raw := []byte(strings.Repeat("0123456789\n", 50_000_000/11))
	b.ResetTimer()
	for b.Loop() {
		OutputTail(raw)
	}
}
