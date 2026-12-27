// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// The transcript is polled (DefaultTranscriptPoll), so a conversation that
// ends (SessionEnd of /clear) may have lines the last poll did not read,
// among them the turn's last EvUsage and its reply line. The watch reads the
// file to its end before the conversation is let go. Replayed from the
// recording clear, without its pace.
func TestSessionEndReadsTheTranscriptToItsEnd(t *testing.T) {
	s := newReplyTestSession(t)
	// The watch never polls on its own: only the reads the session asks
	// for count, so the test does not depend on a clock.
	s.transcriptPoll = time.Hour
	dir := t.TempDir()
	old, next := filepath.Join(dir, "a.jsonl"), filepath.Join(dir, "b.jsonl")
	hook := func(body string, args ...any) {
		s.OnHook(hooktest.Parse(t, fmt.Sprintf(body, args...)))
	}

	hook(`{"session_id":"a","hook_event_name":"SessionStart","source":"startup","transcript_path":%q}`, old)
	hook(`{"session_id":"a","hook_event_name":"UserPromptSubmit","prompt":"hola"}`)
	hook(`{"session_id":"a","hook_event_name":"Stop","last_assistant_message":"vale"}`)
	// The CLI writes the turn's last lines after its Stop, and the user
	// types /clear at once: no poll read them.
	at := time.Now().UTC().Add(time.Second).Format(time.RFC3339Nano)
	writeLines(t, old,
		fmt.Sprintf(`{"type":"user","uuid":"u1","promptId":"p1","timestamp":%q,"message":{"role":"user","content":"hola"}}`, at),
		fmt.Sprintf(`{"type":"assistant","uuid":"a1","parentUuid":"u1","promptId":"p1","timestamp":%q,"message":{"id":"msg_1","role":"assistant","model":"m","content":[{"type":"text","text":"vale"}],"usage":{"input_tokens":1200,"output_tokens":30}}}`, at))
	hook(`{"session_id":"a","hook_event_name":"SessionEnd","reason":"clear","transcript_path":%q}`, old)
	hook(`{"session_id":"b","hook_event_name":"SessionStart","source":"clear","transcript_path":%q}`, next)

	var usage, ended bool
	for _, ev := range emitted(t, s) {
		switch {
		case ev.Kind == provider.EvUsage && ev.Usage != nil && ev.Usage.Input == 1200:
			if ended {
				t.Fatal("the turn's usage came after the conversation ended")
			}
			if ev.AgentSessionID != "a" {
				t.Fatalf("the turn's usage is of conversation %q, want a", ev.AgentSessionID)
			}
			usage = true
		case ev.Kind == provider.EvEnded:
			ended = true
		}
	}
	if !usage || !ended {
		t.Fatalf("usage read %v, conversation ended %v; want both", usage, ended)
	}
}

// A SessionStart that names another transcript with no SessionEnd before
// it (a spurious one) replaces the watch: the old file is read to its end
// first, as at a SessionEnd.
func TestAnotherTranscriptReadsTheOldOneToItsEnd(t *testing.T) {
	s := newReplyTestSession(t)
	s.transcriptPoll = time.Hour
	dir := t.TempDir()
	old, next := filepath.Join(dir, "a.jsonl"), filepath.Join(dir, "b.jsonl")
	s.OnHook(hooktest.Parse(t, fmt.Sprintf(`{"session_id":"a","hook_event_name":"SessionStart","source":"startup","transcript_path":%q}`, old)))
	at := time.Now().UTC().Add(time.Second).Format(time.RFC3339Nano)
	writeLines(t, old, fmt.Sprintf(`{"type":"assistant","uuid":"a1","timestamp":%q,"message":{"id":"msg_1","role":"assistant","model":"m","content":[{"type":"text","text":"vale"}],"usage":{"input_tokens":1200,"output_tokens":30}}}`, at))
	s.OnHook(hooktest.Parse(t, fmt.Sprintf(`{"session_id":"a","hook_event_name":"SessionStart","source":"startup","transcript_path":%q}`, next)))

	for _, ev := range emitted(t, s) {
		if ev.Kind == provider.EvUsage && ev.Usage != nil && ev.Usage.Input == 1200 {
			return
		}
	}
	t.Fatal("the old transcript's last line was not read")
}

// writeLines appends lines to the file at path.
func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		if _, err := fmt.Fprintln(f, l); err != nil {
			t.Fatal(err)
		}
	}
}
