// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// jl builds one transcript line.
func jl(t *testing.T, m map[string]any) string {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func userLine(content any, extra ...any) map[string]any {
	m := map[string]any{"type": "user", "uuid": "u-1", "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"message": map[string]any{"role": "user", "content": content}}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i].(string)] = extra[i+1]
	}
	return m
}

func assistantLine(blocks ...map[string]any) map[string]any {
	return map[string]any{"type": "assistant", "uuid": "a-1", "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"message": map[string]any{"role": "assistant", "model": "claude-x", "content": blocks,
			"usage": map[string]any{"input_tokens": 3, "output_tokens": 5, "cache_read_input_tokens": 7,
				"cache_creation": map[string]any{"ephemeral_5m_input_tokens": 11, "ephemeral_1h_input_tokens": 13}}}}
}

func kinds(evs []TranscriptEvent) string {
	var s []string
	for _, e := range evs {
		s = append(s, fmt.Sprint(e.Kind))
	}
	return strings.Join(s, ",")
}

func TestParseTranscriptLine(t *testing.T) {
	old := time.Time{}
	text := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	toolResult := func(content any, isError bool) map[string]any {
		return map[string]any{"type": "tool_result", "tool_use_id": "tu-1", "content": content, "is_error": isError}
	}
	peer := "Another Claude session sent a message:\n<cross-session-message from-name=\"Web\">The deploy was rejected and the build interrupted.</cross-session-message>"

	// Assistant: usage, text (cleaned API error), tool use, thought.
	evs := ParseTranscriptLine([]byte(jl(t, assistantLine(text("  Hola  "),
		text(`API Error: 500 {"error":{"type":"api_error","message":"Overloaded"}}`),
		map[string]any{"type": "tool_use", "id": "tu-9", "name": "Bash", "input": map[string]any{"command": "ls"}},
		map[string]any{"type": "thinking", "thinking": "hmm"}))), old)
	if kinds(evs) != fmt.Sprint(TranscriptUsage, ",", TranscriptAssistantText, ",", TranscriptAssistantText, ",", TranscriptToolUse, ",", TranscriptThought) {
		t.Fatalf("assistant events = %s", kinds(evs))
	}
	if evs[4].Text != "hmm" || evs[4].ID != ThoughtID("a-1", 0) || evs[4].Took != nil {
		t.Fatalf("thought = %+v", evs[4])
	}
	if evs[0].Usage != (Usage{3, 5, 7, 11, 13, "claude-x", ""}) || evs[1].Text != "Hola" ||
		evs[2].Text != "API Error: Overloaded (api_error)" || evs[3].Tool != "Bash" || evs[3].ToolUseID != "tu-9" {
		t.Fatalf("assistant = %+v", evs)
	}

	cases := []struct {
		name string
		line map[string]any
		want []TranscriptKind
	}{
		// The CLI's records of an interruption and of a refusal: no event
		// (its Interrupt hook ends the turn), no prompt and no result.
		{"interrupt string", userLine("[Request interrupted by user]"), nil},
		{"interrupt block", userLine([]any{text("[Request interrupted by user for tool use]")}), nil},
		{"rejected tool", userLine([]any{toolResult("The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file). STOP what you are doing and wait for the user to tell you how to proceed.", true)}), nil},
		{"tool result", userLine([]any{toolResult("ok", false)}), []TranscriptKind{TranscriptToolResult}},
		{"tool result blocks", userLine([]any{toolResult([]any{text("a"), text("b")}, false)}), []TranscriptKind{TranscriptToolResult}},
		// These must not read as the user refusing a tool.
		{"peer message with the words", userLine(peer), []TranscriptKind{TranscriptPeerMessage}},
		{"peer message as block", userLine([]any{text(peer)}), []TranscriptKind{TranscriptPeerMessage}},
		{"delivery notice", userLine("[Cross-session delivery notice] your message was rejected"), nil},
		{"git push rejected", userLine([]any{toolResult(" ! [rejected]        main -> main (fetch first)\nerror: failed to push some refs", true)}), []TranscriptKind{TranscriptToolResult}},
		{"user prompt with the words", userLine("why was my request interrupted and rejected?"), []TranscriptKind{TranscriptUserPrompt}},
		{"sidechain", userLine("[Request interrupted by user]", "isSidechain", true), nil},
		{"compaction summary", userLine("[Request interrupted by user] earlier", "isCompactSummary", true), nil},
		{"api request blob", map[string]any{"type": "api-request-blob", "message": map[string]any{"role": "assistant", "content": []any{text("dup")}}}, nil},
		{"continued in", map[string]any{"type": "continued-in", "continuedInSessionId": "0F9A5C4E-1111-4222-8333-944455556666"}, []TranscriptKind{TranscriptContinuedIn}},
		{"continued in bad id", map[string]any{"type": "continued-in", "continuedInSessionId": "nope"}, nil},
	}
	for _, c := range cases {
		evs := ParseTranscriptLine([]byte(jl(t, c.line)), old)
		var want []string
		for _, k := range c.want {
			want = append(want, fmt.Sprint(k))
		}
		if kinds(evs) != strings.Join(want, ",") {
			t.Errorf("%s: events %s, want %v", c.name, kinds(evs), c.want)
		}
	}
	evs = ParseTranscriptLine([]byte(jl(t, userLine(peer))), old)
	if evs[0].Peer != (PeerIncoming{PeerName: "Web", Body: "The deploy was rejected and the build interrupted.", Kind: koewire.ChatPeerKindSession}) || evs[0].ID != "u-1" {
		t.Fatalf("peer = %+v", evs[0])
	}
	evs = ParseTranscriptLine([]byte(jl(t, map[string]any{"type": "continued-in", "continuedInSessionId": "0F9A5C4E-1111-4222-8333-944455556666"})), old)
	if evs[0].SessionID != "0f9a5c4e-1111-4222-8333-944455556666" {
		t.Fatalf("continued in = %q", evs[0].SessionID)
	}
	// Lines older than the watch are skipped.
	line := userLine("[Request interrupted by user]")
	line["timestamp"] = "2020-01-01T00:00:00Z"
	if evs := ParseTranscriptLine([]byte(jl(t, line)), time.Now()); len(evs) != 0 {
		t.Fatal("old line reported")
	}
	if evs := ParseTranscriptLine([]byte("{not json"), old); len(evs) != 0 {
		t.Fatal("bad line reported")
	}
}

// collector gathers a watcher's events.
type collector struct {
	mu  sync.Mutex
	evs []TranscriptEvent
}

func (c *collector) sink(ev TranscriptEvent) {
	c.mu.Lock()
	c.evs = append(c.evs, ev)
	c.mu.Unlock()
}

func (c *collector) texts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, e := range c.evs {
		if e.Kind == TranscriptAssistantText {
			out = append(out, e.Text)
		}
	}
	return out
}

func (c *collector) waitTexts(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := c.texts()
		if strings.Join(got, "|") == strings.Join(want, "|") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("texts = %q, want %q", got, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func appendFile(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func say(t *testing.T, s string) string {
	return jl(t, assistantLine(map[string]any{"type": "text", "text": s})) + "\n"
}

func TestTranscriptWatcher(t *testing.T) {
	dir := t.TempDir()

	// An existing file is read from its end.
	path := filepath.Join(dir, "a.jsonl")
	appendFile(t, path, say(t, "before"))
	c := &collector{}
	w := WatchTranscript(path, 5*time.Millisecond, c.sink)
	defer w.Stop()
	appendFile(t, path, say(t, "one"))
	c.waitTexts(t, "one")

	// A line being written is only read once complete.
	line := say(t, "two")
	appendFile(t, path, line[:20])
	time.Sleep(30 * time.Millisecond)
	appendFile(t, path, line[20:])
	c.waitTexts(t, "one", "two")

	// Replaced (as the CLI rewrites the file): read from the start again, lines
	// from before the watch skipped by their time.
	tmp := filepath.Join(dir, "tmp")
	old := assistantLine(map[string]any{"type": "text", "text": "ancient"})
	old["timestamp"] = "2020-01-01T00:00:00.000Z"
	appendFile(t, tmp, jl(t, old)+"\n"+say(t, "three"))
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	c.waitTexts(t, "one", "two", "three")

	// Flush reads what is there now, synchronously (the Stop hook).
	w.Stop()
	c2 := &collector{}
	w2 := WatchTranscript(path, time.Hour, c2.sink)
	defer w2.Stop()
	appendFile(t, path, say(t, "four"))
	w2.Flush()
	if got := c2.texts(); len(got) != 1 || got[0] != "four" {
		t.Fatalf("after flush = %q", got)
	}

	// A file that does not exist yet is read from its start once it appears.
	later := filepath.Join(dir, "b.jsonl")
	c3 := &collector{}
	w3 := WatchTranscript(later, 5*time.Millisecond, c3.sink)
	defer w3.Stop()
	time.Sleep(20 * time.Millisecond)
	appendFile(t, later, say(t, "first")+say(t, "second"))
	c3.waitTexts(t, "first", "second")

	// Truncated: read again from the start.
	if err := os.WriteFile(later, []byte(say(t, "fresh")), 0o600); err != nil {
		t.Fatal(err)
	}
	c3.waitTexts(t, "first", "second", "fresh")
}
