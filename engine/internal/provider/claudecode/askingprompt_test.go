// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/hooktest"
)

const (
	bashStarts      = `{"session_id":"a","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"rm -rf build"},"tool_use_id":"T1"}`
	bashAsks        = `{"session_id":"a","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`
	bashEnds        = `{"session_id":"a","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"rm -rf build"},"tool_use_id":"T1","tool_response":{}}`
	otherStarts     = `{"session_id":"a","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_use_id":"T2"}`
	otherAsks       = `{"session_id":"a","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"ls"}}`
	otherEnds       = `{"session_id":"a","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_use_id":"T2","tool_response":{}}`
	questionStarts  = `{"session_id":"a","hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Apple or pear?","options":[{"label":"Apple"},{"label":"Pear"}]}]},"tool_use_id":"Q1"}`
	questionAsks    = `{"session_id":"a","hook_event_name":"PermissionRequest","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Apple or pear?","options":[{"label":"Apple"},{"label":"Pear"}]}]}}`
	questionEnds    = `{"session_id":"a","hook_event_name":"PostToolUse","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Apple or pear?","options":[{"label":"Apple"},{"label":"Pear"}]}]},"tool_use_id":"Q1","tool_response":{}}`
	elicitationOpen = `{"session_id":"a","hook_event_name":"Elicitation","mcp_server_name":"deploy","message":"Which environment?","mode":"form"}`
	elicitationEnds = `{"session_id":"a","hook_event_name":"ElicitationResult","mcp_server_name":"deploy","action":"accept"}`
)

// askingSession is a running session of a CLI whose terminal is pty. Its
// input box is not on the screen, as while the CLI asks something.
func askingSession(t *testing.T) (*session, *fakePTY, func(hooks ...string), func(state, kind string), func() []provider.Event) {
	t.Helper()
	s, upTo := hookSession(t)
	s.dialogs.poll = 10 * time.Millisecond
	t.Cleanup(s.dialogs.close)
	pty := &fakePTY{}
	pty.Show("✻ fakeclaude\r\n> ")
	s.Attach(pty)
	s.dialogs.sessionStarted()
	hooks := func(bodies ...string) {
		for _, b := range bodies {
			s.OnHook(hooktest.Parse(t, b))
		}
	}
	report := func(state, kind string) {
		s.OnProgramStatus(term.ProgramStatus{State: state, Kind: kind, App: claudeApp})
	}
	return s, pty, hooks, report, upTo
}

func typedInto(pty *fakePTY) string {
	typed, _, _ := pty.Typed()
	return strings.Join(typed, "")
}

func waitTyped(t *testing.T, pty *fakePTY, want string) {
	t.Helper()
	testutil.Eventually(t, "typed "+want, 5*time.Second, func() bool { return typedInto(pty) == want })
}

// nothingTyped gives the watch time to look at the CLI several times.
func nothingTyped(t *testing.T, pty *fakePTY, while string) {
	t.Helper()
	time.Sleep(60 * time.Millisecond)
	if got := typedInto(pty); got != "" {
		t.Fatalf("%s: typed %q into the CLI", while, got)
	}
}

// While the CLI asks the user something, no key of a message reaches its
// terminal: a «1» or the Enter would answer it. The message waits and is
// typed once nothing is asked, whether or not the CLI reports its state.
func TestPromptWaitsWhileTheCLIAsks(t *testing.T) {
	asks := map[string]struct {
		open, end    []string
		kind         string
		reportedOnly bool
	}{
		"permission":  {open: []string{bashStarts, bashAsks}, end: []string{bashEnds}, kind: "permission"},
		"question":    {open: []string{questionStarts, questionAsks}, end: []string{questionEnds}, kind: "question"},
		"elicitation": {open: []string{elicitationOpen}, end: []string{elicitationEnds}, kind: "question"},
		// The report comes before the PermissionRequest hook.
		"permission only reported":    {open: []string{bashStarts}, end: []string{bashEnds}, kind: "permission", reportedOnly: true},
		"another session's message":   {kind: "permission", reportedOnly: true},
		"question with no other hook": {open: []string{questionStarts}, end: []string{questionEnds}, kind: "question", reportedOnly: true},
	}
	sends := map[string]struct {
		send  func(s *session) error
		typed string
	}{
		"message": {func(s *session) error {
			return s.SendPrompt(context.Background(), provider.Prompt{Text: "1", MessageID: "M1"})
		}, "1\r"},
		"clear": {func(s *session) error {
			return s.SendPrompt(context.Background(), provider.Prompt{Text: provider.ClearCommand})
		}, "/clear\r"},
		"reload": {func(s *session) error { return s.ReloadKnowledge(context.Background()) }, "/reload-skills\r"},
		"message over what a cancel left": {func(s *session) error {
			s.DiscardInput()
			return s.SendPrompt(context.Background(), provider.Prompt{Text: "1", MessageID: "M1"})
		}, "1\r"},
	}
	for ask, a := range asks {
		for _, reports := range []bool{true, false} {
			if a.reportedOnly && !reports {
				continue
			}
			for what, c := range sends {
				name := ask + "/" + what
				if !reports {
					name += "/no reports"
				}
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					s, pty, hooks, report, _ := askingSession(t)
					if reports {
						report(term.StatusWorking, "")
					}
					hooks(a.open...)
					if reports {
						report(term.StatusBlocked, a.kind)
					}
					if err := c.send(s); err != nil {
						t.Fatal(err)
					}
					nothingTyped(t, pty, "asking")
					if reports {
						report(term.StatusWorking, "")
					}
					hooks(a.end...)
					waitTyped(t, pty, c.typed)
				})
			}
		}
	}
}

// A message the engine sends on its own is refused, so that the engine
// keeps it and tries again.
func TestGuardedPromptRefusedWhileTheCLIAsks(t *testing.T) {
	s, pty, hooks, _, _ := askingSession(t)
	hooks(bashStarts, bashAsks)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "1", NewTurn: true}); !errors.Is(err, provider.ErrBusy) {
		t.Fatalf("SendPrompt = %v, want ErrBusy", err)
	}
	hooks(bashEnds)
	nothingTyped(t, pty, "refused")
}

// Messages wait until the last of several requests closes, and go in the
// order they were sent.
func TestPromptsWaitForEveryRequest(t *testing.T) {
	s, pty, hooks, _, _ := askingSession(t)
	hooks(bashStarts, bashAsks, otherStarts, otherAsks)
	for _, text := range []string{"uno", "dos"} {
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	hooks(bashEnds)
	nothingTyped(t, pty, "the second request open")
	hooks(otherEnds)
	waitTyped(t, pty, "uno\rdos\r")
}

// The user's answer is typed as ever with a message waiting, which goes
// once the CLI says it went on.
func TestAnswerGoesBeforeTheWaitingPrompt(t *testing.T) {
	s, pty, hooks, report, _ := askingSession(t)
	hooks(bashStarts)
	report(term.StatusBlocked, "permission")
	hooks(bashAsks)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "uno"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	if got := typedInto(pty); got != "1" {
		t.Fatalf("typed %q before the CLI took the answer", got)
	}
	report(term.StatusWorking, "")
	waitTyped(t, pty, "1uno\r")
}

// A permission that opens while a message is typed stops it before its
// Enter. It is typed again, whole, once the box shows what was left there,
// and before the messages sent after it.
func TestPromptCutByARequestIsTypedAgain(t *testing.T) {
	s, pty, hooks, _, _ := askingSession(t)
	pty.holding("")
	pty.mu.Lock()
	pty.echo, pty.submit = true, true
	pty.mu.Unlock()
	hooks(bashStarts)
	asked := false
	pty.SetMode(func(_, writes int) bool {
		if writes == 1 && !asked {
			asked = true
			s.Requests.Asked(hooktest.Parse(t, bashAsks))
		}
		return false
	})
	for _, text := range []string{"uno", "dos"} {
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	// The CLI shows the request in place of its box.
	pty.mu.Lock()
	pty.box = nil
	pty.mu.Unlock()
	time.Sleep(60 * time.Millisecond)
	if got := typedInto(pty); got != "uno" {
		t.Fatalf("typed %q", got)
	}
	hooks(bashEnds)
	time.Sleep(60 * time.Millisecond)
	if got := typedInto(pty); got != "uno" {
		t.Fatalf("typed %q before the box showed", got)
	}
	pty.holding("uno")
	waitTyped(t, pty, "uno"+keyEscapeCSI+keyEscapeCSI+"uno\rdos\r")
}

// A cancel withdraws the message that waits, says it was the cancel, and
// the next one (the engine's, as the agent runs a turn) interrupts it. The
// engine's own /reload-skills stays.
func TestCancelWithAWaitingPrompt(t *testing.T) {
	s, pty, hooks, _, upTo := askingSession(t)
	hooks(bashStarts, bashAsks)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "uno", MessageID: "M1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReloadKnowledge(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(context.Background()); !errors.Is(err, provider.ErrPromptStopped) {
		t.Fatalf("Cancel = %v, want ErrPromptStopped", err)
	}
	failed := ofKind(upTo(), provider.EvPromptFailed)
	if len(failed) != 1 || failed[0].MessageID != "M1" || !failed[0].Stopped {
		t.Fatalf("failed = %+v", failed)
	}
	nothingTyped(t, pty, "the first cancel")
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := typedInto(pty); got != keyEscapeCSI {
		t.Fatalf("typed %q, want the Escape", got)
	}
	hooks(bashEnds)
	waitTyped(t, pty, keyEscapeCSI+"/reload-skills\r")
}
