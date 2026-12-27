// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// The main thread's ends keep a background subagent's request (it outlives
// the main turn), so the subagent's own end must close it: left open, it
// would stay the CLI's head in the session and every answer to a later
// request would be refused. The subagent's SubagentStop, and the transcript's
// end of its task when that hook never came, close that subagent's requests
// (closed, no outcome known), and only its: the next one is answered by its
// own id.
func TestSubagentEndClosesItsRequests(t *testing.T) {
	for _, end := range []struct {
		name string
		fn   func(r *requestRig)
	}{
		{"SubagentStop", func(r *requestRig) {
			r.s.OnHook(tuihooks.HookEvent{HookEventName: "SubagentStop", AgentID: "sub1"})
		}},
		{"task ended", func(r *requestRig) {
			r.s.onTranscript(TranscriptEvent{Kind: TranscriptTaskEnded, ID: "sub1"})
		}},
	} {
		t.Run(end.name, func(t *testing.T) {
			r := newRequestRig(t)
			r.call("toolu_sub", "Bash", `{"command":"pwd"}`, "sub1")
			r.call("toolu_other", "Bash", `{"command":"pwd"}`, "sub2")
			r.call("toolu_main", "Bash", `{"command":"ls"}`, "")
			r.askAs("Bash", `{"command":"pwd"}`, "sub1")
			r.askAs("Bash", `{"command":"pwd"}`, "sub2")
			r.ask("Bash", `{"command":"ls"}`)
			if got := strings.Join(requested(emitted(t, r.s)), ","); got != "toolu_sub,toolu_other,toolu_main" {
				t.Fatalf("requests %s", got)
			}
			end.fn(r)
			if got := strings.Join(resolutions(emitted(t, r.s)), ","); got != "toolu_sub:closed" {
				t.Fatalf("the end of sub1 resolved %q, want toolu_sub only", got)
			}
			ctx := context.Background()
			if err := r.s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "toolu_other", Granted: true}); err != nil {
				t.Fatalf("answer to the next request, by its id: %v", err)
			}
			if err := r.s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "toolu_main", Granted: true}); err != nil {
				t.Fatalf("answer to the main thread's request, by its id: %v", err)
			}
			// sub1's call ended with it: a new request of the same input
			// pairs with a call of its own, not the stale one.
			r.call("toolu_sub_again", "Bash", `{"command":"pwd"}`, "sub1")
			r.askAs("Bash", `{"command":"pwd"}`, "sub1")
			if got := strings.Join(requested(emitted(t, r.s)), ","); got != "toolu_sub_again" {
				t.Fatalf("sub1's next request %s", got)
			}
		})
	}
}

// When the user refuses a background subagent's request in the terminal, the
// CLI sends no hook and writes the refusal only in the subagent's own
// transcript. That transcript, watched from its SubagentStart, closes the
// refused request as denied while the subagent goes on: the main turn does
// not end (no EvToolRejected), and the subagent's next request is the one
// the CLI shows.
func TestSubagentRefusalInItsOwnTranscriptClosesItsRequest(t *testing.T) {
	r := newRequestRig(t)
	conversation := filepath.Join(t.TempDir(), "conv.jsonl")
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "SubagentStart", AgentID: "a0cc49d1f650aee40", AgentType: "general-purpose", TranscriptPath: conversation})
	r.call("toolu_sub", "Bash", `{"command":"rm -rf build"}`, "a0cc49d1f650aee40")
	r.askAs("Bash", `{"command":"rm -rf build"}`, "a0cc49d1f650aee40")
	emitted(t, r.s)

	path := SubagentTranscriptPath(conversation, "a0cc49d1f650aee40")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC().Add(time.Second).Format(time.RFC3339Nano)
	line := `{"type":"user","isSidechain":true,"agentId":"a0cc49d1f650aee40","timestamp":"` + stamp + `","message":{"role":"user","content":[` +
		`{"type":"tool_result","tool_use_id":"toolu_sub","is_error":true,"content":"The user doesn't want to proceed with this tool use. The tool use was rejected."}]}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	var seen []provider.Event
	for {
		ev, ok := nextEvent(t, r.s, 10*time.Second)
		if !ok {
			t.Fatalf("no resolution of the refused request; seen %+v", seen)
		}
		seen = append(seen, ev)
		if ev.Kind == provider.EvPermissionResolved {
			break
		}
	}
	if got := strings.Join(resolutions(seen), ","); got != "toolu_sub:denied" {
		t.Fatalf("the refusal resolved %q, want toolu_sub denied", got)
	}
	for _, e := range seen {
		if e.Kind == provider.EvToolRejected {
			t.Fatalf("a subagent's refusal ended the main turn: %+v", e)
		}
	}
	r.call("toolu_next", "Bash", `{"command":"ls"}`, "a0cc49d1f650aee40")
	r.askAs("Bash", `{"command":"ls"}`, "a0cc49d1f650aee40")
	emitted(t, r.s)
	if err := r.s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: "toolu_next", Granted: true}); err != nil {
		t.Fatalf("answer to the subagent's next request: %v", err)
	}
}

// Only a refusal on the subagent's own lines counts: a tool's result, an
// error that only quotes «rejected» and the conversation's own lines give
// nothing.
func TestParseSubagentLineReadsOnlyItsRefusals(t *testing.T) {
	result := func(sidechain bool, isError bool, text string) string {
		b, _ := json.Marshal(map[string]any{"type": "user", "isSidechain": sidechain, "message": map[string]any{"role": "user",
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "is_error": isError, "content": text}}}})
		return string(b)
	}
	const refusal = "The user doesn't want to proceed with this tool use. The tool use was rejected."
	for name, c := range map[string]struct {
		line string
		want int
	}{
		"refusal":            {result(true, true, refusal), 1},
		"result":             {result(true, false, "ok"), 0},
		"failed git push":    {result(true, true, "! [rejected] main -> main (fetch first)"), 0},
		"main thread":        {result(false, true, refusal), 0},
		"assistant tool use": {`{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{}}]}}`, 0},
	} {
		evs := ParseSubagentLine([]byte(c.line), time.Time{})
		if len(evs) != c.want || (c.want == 1 && (evs[0].Kind != TranscriptToolRejected || evs[0].ToolUseID != "toolu_1")) {
			t.Errorf("%s: %+v, want %d refusal", name, evs, c.want)
		}
	}
}

// The subagent transcript the engine watches from SubagentStart is the
// one the CLI's SubagentStop names (agent_transcript_path), in the
// recordings of Claude Code 2.1.330.
func TestSubagentTranscriptPathIsTheRecordedOne(t *testing.T) {
	for _, name := range []string{"subagent", "subagent-done"} {
		f, err := os.Open(filepath.Join("testdata", "interrupt", name, "hooks.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		var derived, recorded []string
		sc := bufio.NewScanner(f)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var l struct {
				Hook string             `json:"hook"`
				Body tuihooks.HookEvent `json:"body"`
			}
			if json.Unmarshal(sc.Bytes(), &l) != nil {
				continue
			}
			switch l.Hook {
			case "SubagentStart":
				derived = append(derived, SubagentTranscriptPath(l.Body.TranscriptPath, l.Body.AgentID))
			case "SubagentStop":
				recorded = append(recorded, l.Body.AgentTranscriptPath)
			}
		}
		f.Close()
		if len(derived) != 1 || len(recorded) == 0 {
			t.Fatalf("%s: starts %v, stops %v", name, derived, recorded)
		}
		for _, p := range recorded {
			// Recorded on Unix: the same path, in this system's
			// separators.
			if filepath.FromSlash(p) != derived[0] {
				t.Errorf("%s: SubagentStop names %s, the engine watches %s", name, p, derived[0])
			}
		}
	}
}
