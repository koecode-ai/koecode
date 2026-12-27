// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// The sequences Claude Code 2.1.332 wrote on the folder-trust dialog, on
// accepting it and on a turn (claudecode/testdata/programstatus), around
// other output, with both terminators.
const recordedStatus = "\x1b[?25l\x1b]7501;?\x07\x1b[c" +
	"\x1b]7501;state=blocked:app=claude-code:kind=permission:msg=dHJ1c3QgdGhpcyBmb2xkZXI=\x07Accessing workspace:" +
	"\x1b]0;title\x07\x1b]7501;state=clear\x07\x1b]7501;state=idle:app=claude-code\x1b\\" +
	"\x1b[2K\x1b]7501;state=working:app=claude-code\x07ok\x1b]7501;state=done:app=claude-code\x07"

var recordedReports = []ProgramStatus{
	{Probe: true},
	{State: StatusBlocked, Kind: "permission", App: "claude-code", Msg: "trust this folder"},
	{State: StatusClear},
	{State: StatusIdle, App: "claude-code"},
	{State: StatusWorking, App: "claude-code"},
	{State: StatusDone, App: "claude-code"},
}

func TestProgramStatusReportsWhateverTheChunks(t *testing.T) {
	for size := 1; size <= len(recordedStatus); size++ {
		var p statusParser
		var got []ProgramStatus
		for i := 0; i < len(recordedStatus); i += size {
			got = append(got, p.feed([]byte(recordedStatus[i:min(i+size, len(recordedStatus))]))...)
		}
		if !reflect.DeepEqual(got, recordedReports) {
			t.Fatalf("chunks of %d bytes: got %+v, want %+v", size, got, recordedReports)
		}
	}
}

func TestProgramStatusFollowsTheProtocol(t *testing.T) {
	cases := []struct {
		name, body string
		want       *ProgramStatus
	}{
		{"padding is optional", "state=blocked:kind=question:msg=" + strings.TrimRight(b64("ab"), "="), &ProgramStatus{State: StatusBlocked, Kind: "question", Msg: "ab"}},
		{"the last of a repeated key wins", "state=working:state=idle", &ProgramStatus{State: StatusIdle}},
		{"unknown keys and malformed pairs are skipped", "state=done:colour=red:junk:=x:progress=40", &ProgramStatus{State: StatusDone}},
		{"white space around keys and values goes", " state = idle : app = claude-code ", &ProgramStatus{State: StatusIdle, App: "claude-code"}},
		{"kind only with blocked", "state=working:kind=permission", &ProgramStatus{State: StatusWorking}},
		{"an unknown kind is absent", "state=blocked:kind=coffee", &ProgramStatus{State: StatusBlocked}},
		{"a child record", "state=blocked:id=build/test:kind=auth", &ProgramStatus{State: StatusBlocked, ID: "build/test", Kind: "auth"}},
		{"no state", "app=claude-code", nil},
		{"an unknown state", "state=sleeping", nil},
		{"a bad id", "state=idle:id=a//b", nil},
		{"an id with a byte outside the values", "state=idle:id=a b", nil},
		{"a key over 16 bytes", "state=idle:abcdefghijklmnopq=1", nil},
		{"msg not base64", "state=blocked:msg=a", nil},
		{"a byte outside the values skips its pair", "state=blocked:msg=!!!", &ProgramStatus{State: StatusBlocked}},
		{"a control character in msg", "state=blocked:msg=" + b64("two\nlines"), nil},
		{"a control character in title", "state=idle:title=" + b64("tab\there"), nil},
		{"msg too long", "state=blocked:msg=" + b64(strings.Repeat("x", 2049)), nil},
		{"msg not UTF-8", "state=blocked:msg=" + base64.StdEncoding.EncodeToString([]byte{0xff, 0xfe}), nil},
	}
	for _, c := range cases {
		var p statusParser
		got := p.feed([]byte("\x1b]7501;" + c.body + "\x1b\\"))
		switch {
		case c.want == nil && len(got) != 0:
			t.Errorf("%s: got %+v, want it discarded", c.name, got)
		case c.want != nil && (len(got) != 1 || got[0] != *c.want):
			t.Errorf("%s: got %+v, want %+v", c.name, got, *c.want)
		}
	}
}

// A sequence that never ends, or that an ESC other than ST breaks, is no
// report, and does not hide the next one.
func TestProgramStatusSkipsBrokenSequences(t *testing.T) {
	var p statusParser
	got := p.feed([]byte("\x1b]7501;state=idle\x1b[31m\x1b]7501;state=done\x07"))
	if want := []ProgramStatus{{State: StatusDone}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	got = p.feed([]byte("\x1b]7501;state=idle:app=" + strings.Repeat("a", maxStatusSequence)))
	got = append(got, p.feed([]byte("\x07\x1b]7501;state=working\x07"))...)
	if want := []ProgramStatus{{State: StatusWorking}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after an overlong sequence: got %+v, want %+v", got, want)
	}
}

// The terminal answers the program's probe itself and gives the reports,
// in order; the program reads the answer as the terminal's.
func TestTerminalAnswersTheProbeAndGivesTheReports(t *testing.T) {
	needsSh(t)
	var (
		mu  sync.Mutex
		got []ProgramStatus
	)
	n := len(programStatusReply)
	script := fmt.Sprintf(`stty raw -echo; printf '\033]7501;?\007\033[c'; ans=$(dd bs=1 count=%d 2>/dev/null | od -An -c | tr -d ' \n'); `+
		`printf '\033]7501;state=bl'; sleep 0.1; printf 'ocked:app=claude-code:kind=permission:msg=%s\033\\'; printf 'answer[%%s]\n' "$ans"; sleep 0.2`, n, b64("trust this folder"))
	term, err := StartTerminal(SlotAgent, Spec{
		Path: "/bin/sh", Args: []string{"-c", script}, Grace: 500 * time.Millisecond,
		ProgramStatus: func(r ProgramStatus) {
			mu.Lock()
			got = append(got, r)
			mu.Unlock()
		},
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	waitDone(t, term)

	mu.Lock()
	defer mu.Unlock()
	want := []ProgramStatus{{Probe: true}, {State: StatusBlocked, Kind: "permission", App: "claude-code", Msg: "trust this folder"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reports %+v, want %+v", got, want)
	}
	if out := string(term.Scrollback()); !strings.Contains(out, `answer[033]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth033\]`) {
		t.Fatalf("the program did not read the terminal's answer: %q", out)
	}
}

// Without ProgramStatus the terminal stays out of the protocol: a probe
// gets no answer.
func TestTerminalWithoutProgramStatusDoesNotAnswer(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `stty raw -echo; printf '\033]7501;?\007'; ans=$(dd bs=1 count=1 2>/dev/null & p=$!; sleep 0.5; kill $p 2>/dev/null); printf 'answer[%s]\n' "$ans"`)
	waitDone(t, term)
	if out := string(term.Scrollback()); !strings.Contains(out, "answer[]") {
		t.Fatalf("a terminal without ProgramStatus answered the probe: %q", out)
	}
}

func TestPasteMode(t *testing.T) {
	tr := &Terminal{screen: newScreen(80, 24, 0, nil)}
	tr.screen.write([]byte("\x1b[?25l\x1b[?2004h"))
	if b, c := tr.PasteMode(); !b || c {
		t.Fatal(b, c)
	}
	tr.screen.write([]byte("\x1b[?25h"))
	if b, c := tr.PasteMode(); !b || !c {
		t.Fatal(b, c)
	}
}
