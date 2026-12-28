// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import "testing"

func TestIsReport(t *testing.T) {
	reports := []string{
		"\x1b[I", "\x1b[O", // focus
		"\x1b[?62;22c",                     // DA1
		"\x1b[>0;276;0c",                   // DA2
		"\x1b[?2026;2$y",                   // DECRPM
		"\x1b[?997;1n",                     // colour scheme
		"\x1b[?0u",                         // kitty keyboard flags
		"\x1bP>|SwiftTerm\x1b\\",           // XTVERSION
		"\x1b]11;rgb:1a1a/1a1a/1e1e\x1b\\", // OSC 11, ST
		"\x1b]10;rgb:e5e5/e5e5/e5e5\x07",   // OSC 10, BEL
		"\x1b[I\x1b[?62;22c",               // several
		"\x1b[6;32;16t",                    // XTWINOPS: cell size in pixels
		"\x1b[6;16;8t",                     // the same, from the Mac at another font size
		"\x1b[4;768;1280t",                 // text area in pixels
		"\x1b[8;40;120t",                   // text area in characters
		"\x1b[1t",                          // window not iconified
		// What SwiftTerm answers Claude Code at start, as one frame.
		"\x1b[O\x1bP>|SwiftTerm+1216365082d9:\x1b\\\x1b[?0u\x1b]7501;?\x07\x1b[?65;4;1;2;6;21;22;17;28c" +
			"\x1b[?2026;2$y\x1b[6;32;16t\x1b[?1016;2$y",
	}
	for _, r := range reports {
		if !IsReport([]byte(r)) {
			t.Errorf("IsReport(%q) = false", r)
		}
	}
	typed := []string{
		"", "x", "\r", "\x1b", "\x1b[A", "\x1b[1;5C", "\x1b[3~", "\x1b[Z",
		"\x1b[<0;10;5M",                // SGR mouse
		"\x1b[200~hola\x1b[201~",       // paste
		"\x1b[1;2R",                    // Shift-F3, or a cursor position report
		"\x1b[97;5u",                   // kitty key
		"\x1b[Ix",                      // a report and a key
		"\x1b[?62", "\x1b]11;rgb:1a1a", // cut short
		"\x1b[6;32;16",                    // cut short
		"\x1b[t", "\x1b[7t", "\x1b[22;0t", // no report: no code, a command
		"\x1b[6;32;16tx", // a report and a key
	}
	for _, k := range typed {
		if IsReport([]byte(k)) {
			t.Errorf("IsReport(%q) = true", k)
		}
	}
}

// A viewer's terminal answering by itself (the focus report a dump's
// DECSET 1004 makes it send) does not take the driver role; the report
// still reaches the program, and typing still takes it.
func TestReportsDoNotTakeTheDriver(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `stty raw -echo; cat -v`)
	a, _ := subscribe(t, term, SubscribeOptions{ID: "a", Cols: 100, Rows: 30})
	waitDriver(t, a, "a", 100, 30)
	b, _ := subscribe(t, term, SubscribeOptions{ID: "b", Cols: 80, Rows: 24})
	if id := b.Joined().DriverID; id != "a" {
		t.Fatalf("Joined driver = %q, want a", id)
	}

	if err := b.Input([]byte("\x1b[O")); err != nil {
		t.Fatal(err)
	}
	readOutputUntil(t, a, "^[[O") // the program got it
	if id, _, _ := term.Driver(); id != "a" {
		t.Fatalf("a report took the driver role: %q", id)
	}
	assertPTYSize(t, term, 100, 30)

	if err := b.Input([]byte("k")); err != nil {
		t.Fatal(err)
	}
	waitDriver(t, a, "b", 80, 24)
	assertPTYSize(t, term, 80, 24)
}

// A viewer subscribed again (Replace) takes its old one's place in the same
// step: when the old one drove, the new one drives at its size, and the
// other viewers are never told that nobody drives.
func TestReplacedViewerKeepsTheDriverRole(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)
	a, _ := subscribe(t, term, SubscribeOptions{ID: "a", Cols: 100, Rows: 30})
	b, _ := subscribe(t, term, SubscribeOptions{ID: "b", Cols: 80, Rows: 24, Drive: true})
	waitDriver(t, a, "b", 80, 24)

	b2, _ := subscribe(t, term, SubscribeOptions{ID: "b", Cols: 90, Rows: 25, Replace: b})
	if j := b2.Joined(); j.DriverID != "b" || j.Cols != 90 || j.Rows != 25 {
		t.Fatalf("Joined = %q %d×%d, want b 90×25", j.DriverID, j.Cols, j.Rows)
	}
	if ev := next(t, a); ev.Kind != EventDriver || ev.DriverID != "b" || ev.Cols != 90 || ev.Rows != 25 {
		t.Fatalf("the other viewer got %+v, want driver b at 90×25 with nothing in between", ev)
	}
	if n := term.Viewers(); n != 2 {
		t.Fatalf("%d viewers, want 2 (the old one replaced)", n)
	}
	b.Close() // already gone: nothing is announced
	if id, _, _ := term.Driver(); id != "b" {
		t.Fatalf("closing the replaced viewer left driver %q", id)
	}
	assertPTYSize(t, term, 90, 25)
	if err := b2.Input([]byte("x")); err != nil {
		t.Fatal(err)
	}
	readOutputUntil(t, a, "x")
}

func TestClientKeys(t *testing.T) {
	const mouse = "\x1b[<35;119;21M\x1b[<0;139;27M"
	for _, tc := range []struct{ input, want string }{
		{mouse + "\x1b[<0;139;27m", ""},
		{"\x1b[<32;3120;1200M\x1b[<65;4;9M", ""},
		{"\x1b[M !\xff\x1b[M#xy", ""},
		{"\x1b[I\x1b[O\x1b[?1;2c\x1b[6;32;16t\x1b]11;rgb:1/2/3\x1b\\", ""},
		{"\x1b\x1bx", "\x1b\x1bx"},
		{"a" + mouse + "b\x1b[M !!c", "abc"},
		{mouse + "\x1b[200~draft\x1b[201~", "\x1b[200~draft\x1b[201~"},
		{"\x1b[<0;;1M", "\x1b[<0;;1M"},
		{"\x1b[<0;1;2;3M", "\x1b[<0;1;2;3M"},
		{"\x1b[<0;1;2X", "\x1b[<0;1;2X"},
		{"\x1b[M \rx", "\x1b[M \rx"},
		{"\x1b[1;2R\x1b[A", "\x1b[1;2R\x1b[A"},
	} {
		for i := 0; i <= len(tc.input); i++ {
			var stream ClientKeys
			got := string(stream.Feed([]byte(tc.input[:i]))) + string(stream.Feed([]byte(tc.input[i:])))
			if got != tc.want || stream.Pending() {
				t.Fatalf("%q split at %d: keys %q, pending %v, want %q", tc.input, i, got, stream.Pending(), tc.want)
			}
		}
	}
}

func TestEscapeBeforeReport(t *testing.T) {
	for _, report := range []string{"\x1b[<35;7;10M", "\x1b[I", "\x1b[?1;2c", "\x1b[M !!", "\x1b]11;rgb:1/2/3\x07"} {
		for i := len(report); i >= 1; i-- {
			var stream ClientKeys
			got := string(stream.Feed([]byte("\x1b")))
			got += string(stream.Feed([]byte(report[:i])))
			if got != "\x1b" {
				t.Fatalf("Escape before %q: keys %q", report[:i], got)
			}
			got += string(stream.Feed([]byte(report[i:])))
			if got != "\x1b" || stream.Pending() {
				t.Fatalf("Escape then %q split at %d: keys %q, pending %v", report, i, got, stream.Pending())
			}
		}
	}
}
