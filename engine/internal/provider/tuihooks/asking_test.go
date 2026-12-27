// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/termtest"
)

func typedSession(t *testing.T) (*Session, *termtest.FakePTY) {
	t.Helper()
	s := NewSession(testProfile(), provider.SessionConfig{SessionID: "S"}, SessionOptions{Keyboard: NewKeyboard(fastTyping(), nil)})
	t.Cleanup(s.Queue.Close)
	go func() {
		for range s.Events() {
		}
	}()
	pty := &termtest.FakePTY{}
	s.Attach(pty)
	return s, pty
}

func typed(pty *termtest.FakePTY) string {
	w, _, _ := pty.Typed()
	return strings.Join(w, "")
}

// An agent that asks the user something while a prompt is typed gets no
// more of it, nor its Enter, whichever of its signals says so and however
// much was typed. The next prompt erases what stayed in the box.
func TestPromptStopsWhenTheAgentAsks(t *testing.T) {
	text := strings.Repeat("a", 300) // three pieces
	asks := map[string]struct{ ask, end func(s *Session) }{
		"request": {
			func(s *Session) { s.Requests.Asked(HookEvent{ToolName: "Bash"}) },
			func(s *Session) { s.Requests.CloseAll(true) },
		},
		"report": {
			func(s *Session) { s.Status.Report(term.ProgramStatus{State: term.StatusBlocked}) },
			func(s *Session) { s.Status.Report(term.ProgramStatus{State: term.StatusWorking}) },
		},
	}
	for name, a := range asks {
		for after := range 4 {
			s, pty := typedSession(t)
			asked := false
			// The keyboard reads the tty's mode right before each write.
			pty.SetMode(func(_, writes int) bool {
				if writes == after && !asked {
					asked = true
					a.ask(s)
				}
				return false
			})
			err := s.Keyboard.TypeText(context.Background(), text, false)
			if !errors.Is(err, ErrAsking) || !errors.Is(err, provider.ErrBusy) {
				t.Fatalf("%s after %d pieces: %v", name, after, err)
			}
			if _, left := errors.AsType[*provider.PromptLeftError](err); left != (after > 0) {
				t.Fatalf("%s after %d pieces: left = %v", name, after, left)
			}
			before := typed(pty)
			if want := text[:min(after*128, len(text))]; before != want {
				t.Fatalf("%s after %d pieces: typed %q", name, after, before)
			}
			a.end(s)
			if err := s.Keyboard.TypeText(context.Background(), "b", false); err != nil {
				t.Fatal(err)
			}
			if got, want := typed(pty), before+strings.Repeat(KeyBackspace, len(before))+"b\r"; got != want {
				t.Fatalf("%s after %d pieces: then typed %q", name, after, got)
			}
		}
	}
}

// A cancel that stops a prompt while the agent asks erases nothing: the
// Backspaces would go to what it asks.
func TestCancelErasesNothingWhileTheAgentAsks(t *testing.T) {
	s, pty := typedSession(t)
	pty.SetMode(func(_, writes int) bool { return writes == 1 })
	done := make(chan error, 1)
	go func() { done <- s.Keyboard.TypeText(context.Background(), "hola", false) }()
	testutil.Eventually(t, "the text typed", 5*time.Second, func() bool { return typed(pty) == "hola" })
	s.Requests.Asked(HookEvent{ToolName: "Bash"})
	if stopped, err := s.Keyboard.StopTyping(context.Background()); !stopped || err != nil {
		t.Fatal(stopped, err)
	}
	if err := <-done; !errors.Is(err, ErrStoppedByCancel) {
		t.Fatal(err)
	}
	if got := typed(pty); got != "hola" {
		t.Fatalf("typed %q", got)
	}
}

// The agent asks about a call only once its PreToolUse is answered, and
// that waits for the Enter of the prompt being typed: what it asks never
// shows between the two.
func TestCallStartWaitsForThePromptBeingTyped(t *testing.T) {
	s, pty := typedSession(t)
	pty.SetMode(func(_, writes int) bool { return writes == 1 })
	prompt := make(chan error, 1)
	go func() { prompt <- s.Keyboard.TypeText(context.Background(), "hola", false) }()
	testutil.Eventually(t, "the text typed", 5*time.Second, func() bool { return typed(pty) == "hola" })
	hook := make(chan string, 1)
	go func() {
		s.OnHook(HookEvent{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: "T1", SessionID: "a"})
		hook <- typed(pty)
	}()
	select {
	case got := <-hook:
		t.Fatalf("the hook was answered with %q typed", got)
	case <-time.After(50 * time.Millisecond):
	}
	pty.SetMode(nil)
	if err := <-prompt; err != nil {
		t.Fatal(err)
	}
	if got := <-hook; got != "hola\r" {
		t.Fatalf("the hook was answered with %q typed", got)
	}
}
