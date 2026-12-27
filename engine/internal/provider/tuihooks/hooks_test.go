// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import "testing"

// restarts is an in-place restart rule with every kind of entry: sources
// adopted after any end (clear, compact), and one adopted only after an
// end of its own reason (resume).
var restarts = Restarts{Starts: map[string]string{"clear": "", "compact": "", "resume": "resume"}}

func parsedHook(t *testing.T, body string) HookEvent {
	t.Helper()
	ev, err := ParseHookEvent([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestSessionFilterInPlaceRestart(t *testing.T) {
	cwd := t.TempDir()
	f := newSessionFilter("A1", cwd, restarts)
	ev := func(name, id, source string) HookEvent {
		return HookEvent{HookEventName: name, SessionID: id, Source: source, Cwd: cwd}
	}
	steps := []struct {
		ev   HookEvent
		want bool
	}{
		{ev("SessionStart", "A1", "startup"), true},
		// A spurious startup with another id (CLI bug #23932) is not ours.
		{ev("SessionStart", "X9", "startup"), false},
		// Not ended yet: a clear from another id is not adopted.
		{ev("SessionStart", "B1", "clear"), false},
		{HookEvent{HookEventName: "SessionEnd", SessionID: "A1", Reason: "clear"}, true},
		// After the end, another CLI starting in the same cwd is not ours…
		{ev("SessionStart", "C1", "startup"), false},
		{ev("SessionStart", "C1", "resume"), false},
		// …nor a clear in another folder…
		{HookEvent{HookEventName: "SessionStart", SessionID: "D1", Source: "clear", Cwd: "/elsewhere"}, false},
		// …but /clear in place is: the session now owns B1.
		{ev("SessionStart", "B1", "clear"), true},
		{ev("Stop", "A1", ""), false},
		{ev("Stop", "B1", ""), true},
		// An in-process /resume: ended with reason resume, started with source resume.
		{HookEvent{HookEventName: "SessionEnd", SessionID: "B1", Reason: "resume"}, true},
		{ev("SessionStart", "R1", "resume"), true},
		{ev("UserPromptSubmit", "R1", ""), true},
	}
	for i, s := range steps {
		if got := f.accept(s.ev); got != s.want {
			t.Fatalf("step %d %s(%s, %s): accept = %v", i, s.ev.HookEventName, s.ev.SessionID, s.ev.Source, got)
		}
	}
	if f.current() != "R1" {
		t.Fatalf("current = %s", f.current())
	}

	// With no id assigned before launch, the first SessionStart is adopted.
	g := newSessionFilter("", "", restarts)
	if g.accept(ev("Stop", "Z", "")) || !g.accept(ev("SessionStart", "Z", "startup")) || g.current() != "Z" {
		t.Fatal("first SessionStart not adopted")
	}
}

// The engine answers Elicitation with no decision, so the CLI shows its
// own dialog.
func TestElicitationAnsweredWithNoDecision(t *testing.T) {
	ev := parsedHook(t, `{"session_id":"a","hook_event_name":"Elicitation","mcp_server_name":"deploy"}`)
	if answer, _ := hookResponse(nil, "s", ev, Answers{}); !answer.empty() {
		t.Fatalf("answer = %+v", answer)
	}
}
