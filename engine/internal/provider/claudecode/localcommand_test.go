// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bufio"
	"os"
	"slices"
	"testing"
	"time"
)

// The CLI's records of local commands, recorded on Claude Code 2.1.331
// (/context, /usage closed with Escape, /model closed with Escape, and an
// unknown command): one event per command, from its output line or its
// «Unknown command» line, and none from the name lines.
func TestLocalCommandRecords(t *testing.T) {
	f, err := os.Open("testdata/localcommand/claude-2.1.331.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var got []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		for _, ev := range ParseTranscriptLine(sc.Bytes(), time.Time{}) {
			if ev.Kind != TranscriptLocalCommand {
				t.Fatalf("event %+v from a local command's line", ev)
			}
			got = append(got, ev.Text)
		}
	}
	if want := []string{"/context", "/usage", "/model", "/nonexistentxyz"}; !slices.Equal(got, want) {
		t.Fatalf("local commands = %q, want %q", got, want)
	}
}

// Other "system" lines and a user's text that reads like the CLI's are no
// command's record.
func TestLocalCommandRecordsOnlyTheCLIs(t *testing.T) {
	for _, line := range []string{
		`{"type":"system","subtype":"turn_duration","durationMs":1200}`,
		`{"type":"system","subtype":"informational","content":"Unknown command words"}`,
		`{"type":"system","subtype":"local_command","content":"<command-name>/usage</command-name>"}`,
		`{"type":"user","message":{"role":"user","content":"Unknown command: /x"},"uuid":"u1"}`,
	} {
		for _, ev := range ParseTranscriptLine([]byte(line), time.Time{}) {
			if ev.Kind == TranscriptLocalCommand {
				t.Fatalf("%s gave %+v", line, ev)
			}
		}
	}
}

// The watch hands out the commands in the order typed; one the CLI took
// as a prompt, or that was never typed, leaves it; a new conversation
// forgets them all.
func TestCommandWatch(t *testing.T) {
	var w commandWatch
	if _, ok := w.done(); ok {
		t.Fatal("a record with no command typed by the engine was taken")
	}
	w.add("/usage")
	w.add(" /find-skills x ")
	w.add("/context")
	if !w.remove("/find-skills x") {
		t.Fatal("the command the CLI took as a prompt was not in the watch")
	}
	for _, want := range []string{"/usage", "/context"} {
		if got, ok := w.done(); !ok || got != want {
			t.Fatalf("done = %q, %v; want %q", got, ok, want)
		}
	}
	w.add("/model")
	w.reset()
	if _, ok := w.done(); ok {
		t.Fatal("a command outlived the conversation it was typed into")
	}
}
