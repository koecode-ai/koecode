// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil"
)

// A manual PreCompact names the /compact the CLI took, with the
// instructions typed after it, as the prompt the box shows if the CLI
// drops it; an automatic compaction took no prompt and changes nothing.
func TestManualPreCompactNamesTheCommandTaken(t *testing.T) {
	s := newSession(provider.SessionConfig{SessionID: "s"}, Options{Typing: fastTyping()})
	s.Route = bareRoute(t)
	t.Cleanup(func() {
		s.drop.disarm()
		s.Queue.Close()
	})
	go func() {
		for range s.Queue.Out() {
		}
	}()
	s.drop.took("Reply with OK.", "C1", "P1", true)

	s.OnHook(tuihooks.HookEvent{HookEventName: "PreCompact", Trigger: "auto"})
	if got := s.drop.last.text; got != "Reply with OK." {
		t.Fatalf("an automatic compaction changed the prompt taken to %q", got)
	}
	s.OnHook(tuihooks.HookEvent{HookEventName: "PreCompact", Trigger: "manual", CustomInstructions: "keep the plan"})
	if got := s.drop.last; got.text != "/compact keep the plan" || got.messageID != "" {
		t.Fatalf("prompt taken %+v, want /compact keep the plan with no id", got)
	}
	if !boxShowsPrompt("/compact keep the plan", s.drop.last.text) {
		t.Fatal("the box with the command back does not show it")
	}
	s.OnHook(tuihooks.HookEvent{HookEventName: "PreCompact", Trigger: "manual"})
	if !boxShowsPrompt("/compact  <optional custom summarization instructions>", s.drop.last.text) {
		t.Fatalf("the box with /compact and its hint does not show %q", s.drop.last.text)
	}
}

// watchedSession is a session of the recorded CLI on a terminal whose input
// box the test draws, with the events it reports.
type watchedSession struct {
	s   *session
	pty *boxPTY
	mu  sync.Mutex
	evs []provider.Event
}

func newWatchedSession(t *testing.T, typing Typing) *watchedSession {
	t.Helper()
	w := &watchedSession{s: newSession(provider.SessionConfig{SessionID: "s"}, Options{Typing: typing})}
	w.s.Route = bareRoute(t)
	w.s.version = recordedCLI
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range w.s.Queue.Out() {
			w.mu.Lock()
			w.evs = append(w.evs, ev)
			w.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		w.s.drop.disarm()
		w.s.Queue.Close()
		<-done
	})
	w.pty = &boxPTY{fakePTY: &fakePTY{}}
	w.pty.holding("")
	w.s.Attach(w.pty)
	return w
}

// dropped are the prompts reported dropped so far.
func (w *watchedSession) dropped() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, ev := range w.evs {
		if ev.Kind == provider.EvTurnInterrupted && ev.Dropped {
			out = append(out, ev.Text)
		}
	}
	return out
}

// waitDropped waits until prompt is reported dropped.
func (w *watchedSession) waitDropped(t *testing.T, prompt string) {
	t.Helper()
	testutil.Eventually(t, "the drop of "+prompt, 2*time.Second, func() bool {
		return slices.Contains(w.dropped(), prompt)
	})
}

// A prompt typed while no turn of the CLI runs starts with no answer: the
// model's answer of the turn before is not its own. Else a cancel right after
// its Enter (before its UserPromptSubmit) would watch no box, and the prompt
// the CLI puts back would leave the session cancelling.
func TestCancelRightAfterTheEnterWatchesTheBox(t *testing.T) {
	w := newWatchedSession(t, fastTyping())
	ctx := context.Background()
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "uno", PromptID: "P1"})
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: "T1", PromptID: "P1"})
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "Stop", PromptID: "P1"})

	if _, err := w.s.typePrompt(ctx, provider.Prompt{Text: "dos"}); err != nil {
		t.Fatal(err)
	}
	if err := w.s.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	w.pty.draw("dos")
	w.waitDropped(t, "dos")
}

// The CLI puts a dropped prompt back in its box about 30 ms after the
// Interrupt hook, so a message sent as soon as the hook ends the turn (a
// queued one) finds the box empty and then holding the old prompt. The box is
// checked once the gap after the Escape passed, and the watch goes on while
// the prompt is typed, so the old prompt is reported dropped and cleared.
func TestPromptTypedAfterTheInterruptWaitsForTheDroppedPrompt(t *testing.T) {
	for _, guarded := range []bool{true, false} {
		t.Run(fmt.Sprintf("guarded=%v", guarded), func(t *testing.T) {
			typing := fastTyping()
			typing.EscapeGap = 300 * time.Millisecond
			w := newWatchedSession(t, typing)
			w.pty.echo = true
			ctx := context.Background()
			w.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "viejo", PromptID: "P1"})
			if err := w.s.Cancel(ctx); err != nil {
				t.Fatal(err)
			}
			w.s.OnHook(tuihooks.HookEvent{HookEventName: "Interrupt", PromptID: "P1", Source: "user", Reason: "stop"})

			sent := make(chan error, 1)
			go func() { sent <- w.s.SendPrompt(ctx, provider.Prompt{Text: "nuevo", NewTurn: guarded}) }()
			// The CLI puts the prompt back well within the gap after the
			// Escape (measured: about 50 ms after it, testdata/interrupt/dropped).
			time.Sleep(50 * time.Millisecond)
			w.pty.draw("viejo")
			if err := <-sent; err != nil {
				t.Fatalf("the prompt after the interrupt: %v", err)
			}
			w.waitDropped(t, "viejo")
			if box := w.pty.boxText(); box != "nuevo" {
				t.Fatalf("box %q, want only the new prompt", box)
			}
		})
	}
}

// kinds are the kinds of the events reported so far.
func (w *watchedSession) kinds() []provider.EventKind {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []provider.EventKind
	for _, ev := range w.evs {
		if ev.Kind != 0 {
			out = append(out, ev.Kind)
		}
	}
	return out
}

// settled waits until every event pushed so far was reported.
func (w *watchedSession) settled(t *testing.T) {
	t.Helper()
	w.s.Queue.Push(provider.Event{Text: endMark})
	testutil.Eventually(t, "the events", 2*time.Second, func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return len(w.evs) > 0 && w.evs[len(w.evs)-1].Text == endMark
	})
}

// The CLI writes an assistant line of a turn an Interrupt ended to the
// transcript after the hook (streaming), and it may be read once the next
// prompt opened its turn. It does not count as that turn's answer: an
// assistant line answers the turn of the last line that named a prompt_id.
func TestLateAnswerOfAnEndedTurnIsNotTheNextOnes(t *testing.T) {
	w := newWatchedSession(t, fastTyping())
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "uno", PromptID: "P1"})
	w.s.onTranscript(TranscriptEvent{Kind: TranscriptUserPrompt, Text: "uno", ID: "L1", PromptID: "P1"})
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "Interrupt", PromptID: "P1", Reason: "stop"})
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "dos", PromptID: "P2"})

	w.s.onTranscript(TranscriptEvent{Kind: TranscriptUsage, Usage: Usage{Output: 1}})
	if w.s.drop.answered {
		t.Fatal("the late answer of P1 answered P2's turn")
	}
	if err := w.s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.pty.draw("dos")
	w.waitDropped(t, "dos")

	w.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "tres", PromptID: "P3"})
	w.s.onTranscript(TranscriptEvent{Kind: TranscriptUserPrompt, Text: "tres", ID: "L3", PromptID: "P3"})
	w.s.onTranscript(TranscriptEvent{Kind: TranscriptUsage, Usage: Usage{Output: 1}})
	if !w.s.drop.answered {
		t.Fatal("an answer after P3's line did not answer its turn")
	}
}

// An Interrupt hook that does not end the main thread's running turn ends
// nothing: one of a turn that ended already (delivered late, or after the
// Stop of the same turn) and one a subagent sent. The running turn and its
// request stay open.
func TestInterruptOfNoRunningTurnEndsNothing(t *testing.T) {
	w := newWatchedSession(t, fastTyping())
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "uno", PromptID: "P1"})
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "Stop", PromptID: "P1"})
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "dos", PromptID: "P2"})
	input := json.RawMessage(`{"command":"ls"}`)
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", ToolName: "Bash", ToolInput: input, ToolUseID: "T1", PromptID: "P2"})
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: "Bash", ToolInput: input, PromptID: "P2"})
	w.settled(t)
	before := len(w.kinds())

	w.s.OnHook(tuihooks.HookEvent{HookEventName: "Interrupt", PromptID: "P1", Reason: "stop"})
	w.s.OnHook(tuihooks.HookEvent{HookEventName: "Interrupt", PromptID: "P2", AgentID: "a1", Reason: "stop"})
	w.settled(t)
	if after := w.kinds()[before:]; len(after) != 0 {
		t.Fatalf("events after Interrupts of no running turn: %v", after)
	}
	if _, _, err := w.s.Requests.Answering("T1"); err != nil {
		t.Fatalf("P2's request: %v", err)
	}
}

// An Interrupt with reason permission_denied refuses only the request the CLI
// showed: that one, the oldest, is denied, and the others of the main thread
// are closed with no outcome. When the engine typed the refusal, the request
// it refused is closed with its answer, and the others are closed: none is
// denied.
func TestRefusedPermissionDeniesOnlyTheRequestShown(t *testing.T) {
	for _, c := range []struct {
		name   string
		engine bool
		want   map[string]provider.PermissionOutcome
	}{
		{"in the terminal", false, map[string]provider.PermissionOutcome{"T1": provider.PermissionDenied, "T2": provider.PermissionClosed}},
		{"by the engine", true, map[string]provider.PermissionOutcome{"T2": provider.PermissionClosed}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWatchedSession(t, fastTyping())
			w.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "uno", PromptID: "P1"})
			for _, r := range []struct{ id, input string }{{"T1", `{"command":"ls"}`}, {"T2", `{"command":"pwd"}`}} {
				in := json.RawMessage(r.input)
				w.s.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", ToolName: "Bash", ToolInput: in, ToolUseID: r.id, PromptID: "P1"})
				w.s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: "Bash", ToolInput: in, PromptID: "P1"})
			}
			if c.engine {
				if err := w.s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: "T1"}); err != nil {
					t.Fatal(err)
				}
			}
			w.s.OnHook(tuihooks.HookEvent{HookEventName: "Interrupt", PromptID: "P1", Reason: interruptRefused})
			w.settled(t)
			got := map[string]provider.PermissionOutcome{}
			w.mu.Lock()
			for _, ev := range w.evs {
				if ev.Kind == provider.EvPermissionResolved {
					got[ev.ToolUseID] = ev.Resolution
				}
			}
			w.mu.Unlock()
			if !maps.Equal(got, c.want) {
				t.Fatalf("requests resolved %v, want %v", got, c.want)
			}
		})
	}
}
