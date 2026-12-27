// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	xterm "github.com/gitpod-io/xterm-go"
)

// cellText is what the cell at x of the screen's first row holds.
func cellText(s *screen, y, x int) string {
	b := s.t.Buffer()
	line := b.Lines.Get(b.YBase + y)
	c := xterm.NewCellData()
	line.LoadCell(x, c)
	if c.Content&xterm.ContentIsCombinedMask != 0 {
		return c.CombinedData
	}
	return string(rune(c.Content & xterm.ContentCodepointMask))
}

// filterAll runs data through a new filter in pieces of n bytes.
func filterAll(data string, n int) string {
	var f markFilter
	var out strings.Builder
	for len(data) > 0 {
		k := min(n, len(data))
		out.Write(f.filter([]byte(data[:k])))
		data = data[k:]
	}
	return out.String()
}

const acute = "́"

func TestMarksOverTheLimitAreDropped(t *testing.T) {
	text := "a" + strings.Repeat(acute, 100) + "b"
	want := "a" + strings.Repeat(acute, maxMarks) + "b"
	for _, n := range []int{1, 2, 3, 7, 4096} {
		if got := filterAll(text, n); got != want {
			t.Errorf("in pieces of %d: %d marks kept, want %d", n, strings.Count(got, acute), maxMarks)
		}
	}
}

// Real text goes through untouched: accents, Vietnamese, emoji sequences
// with joiners and variation selectors, CJK, and a sequence between a
// character and its mark.
func TestRealTextIsKept(t *testing.T) {
	for _, text := range []string{
		"cafe" + acute + " déjà vu",
		"Tiếng Việt có dấu: ệ ộ ữ",
		"👨‍👩‍👧‍👦 ❤️ 🏳️‍🌈 👍🏽",
		"日本語のテキスト",
		"a\x1b[31m" + acute + "\x1b[0m",
		"\x1b]0;título " + strings.Repeat(acute, 3) + "\x07x",
		"x" + strings.Repeat("̀́̂̃", maxMarks/4) + "y",
	} {
		for _, n := range []int{1, 3, 4096} {
			if got := filterAll(text, n); got != text {
				t.Errorf("%q in pieces of %d became %q", text, n, got)
			}
		}
	}
}

// A run is not ended by what the emulator does not print: escape sequences,
// controls, strings, a soft hyphen or invalid UTF-8 between the marks.
func TestARunGoesOnAcrossWhatIsNotPrinted(t *testing.T) {
	for name, sep := range map[string]string{
		"SGR":          "\x1b[31m",
		"ignored CSI":  "\x1b[?<x",
		"OSC":          "\x1b]0;title\x07",
		"DCS":          "\x1bPq#0\x1b\\",
		"SOS":          "\x1bXjunk\x1b\\",
		"C1 ST":        "\u009c",
		"C1 CSI":       "\u009b31m",
		"control":      "\r\b",
		"DEL":          "\x7f",
		"soft hyphen":  "\u00ad",
		"invalid UTF8": "\xff",
	} {
		text := "a" + strings.Repeat(strings.Repeat(acute, 10)+sep, 10)
		if got := strings.Count(filterAll(text, 5), acute); got != maxMarks {
			t.Errorf("%s: %d marks kept, want %d", name, got, maxMarks)
		}
	}
}

// A printed character starts a new run, also a wide one.
func TestAPrintedCharacterStartsANewRun(t *testing.T) {
	text := strings.Repeat("a"+strings.Repeat(acute, maxMarks), 3) + "日" + strings.Repeat(acute, maxMarks)
	if got := filterAll(text, 4096); got != text {
		t.Errorf("%d marks kept, want all %d", strings.Count(got, acute), strings.Count(text, acute))
	}
}

// A code point cut by the end of a write waits for the next one.
func TestACutCodePointWaits(t *testing.T) {
	var f markFilter
	if got := f.filter([]byte("ab\xcc")); string(got) != "ab" {
		t.Fatalf("first write gave %q", got)
	}
	if got := f.filter([]byte("\x81c")); string(got) != acute+"c" {
		t.Fatalf("second write gave %q", got)
	}
}

// Without the filter, "a" and 300,000 U+0301 took 7 s in the emulator.
// With the filter the cell keeps maxMarks and it takes milliseconds.
func TestManyMarksDoNotStallTheEmulator(t *testing.T) {
	s := newScreen(80, 24, DefaultScrollback, nil)
	data := []byte("a" + strings.Repeat(acute, 300_000) + "b")
	start := time.Now()
	feed(s, data)
	took := time.Since(start)
	t.Logf("a + 300,000 marks: %v", took)
	if limit := time.Second; !raceEnabled && took > limit {
		t.Errorf("took %v, over %v", took, limit)
	}
	if got := cellText(s, 0, 0); got != "a"+strings.Repeat(acute, maxMarks) {
		t.Errorf("cell holds %d code points, want %d", utf8.RuneCountInString(got), 1+maxMarks)
	}
	if got := cellText(s, 0, 1); got != "b" {
		t.Errorf("next cell holds %q", got)
	}
}
