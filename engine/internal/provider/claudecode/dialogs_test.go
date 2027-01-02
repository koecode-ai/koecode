// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil"
)

// folderTrustScreen is the folder-trust dialog as CLI 2.1.322 draws it:
// words placed by cursor moves, colours, an OSC title.
const folderTrustScreen = "\x1b]0;claude\x07\x1b[2J\x1b[1;1H\x1b[38;2;255;193;7mAccessing\x1b[1Cworkspace:\x1b[39m\r\n" +
	"\x1b[1mQuick\x1b[1Csafety\x1b[1Ccheck:\x1b[22m Is\x1b[1Cthis\x1b[1Ca\x1b[1Cproject\x1b[1Cyou\x1b[1Ccreated\r\n" +
	"or one you trust? \x1b[36m❯ 1. Yes, I trust this folder\x1b[39m\r\n"

// firstUseScreen is a first-use dialog of a newly installed CLI: a question,
// its options and the footer, then only cursor moves.
const firstUseScreen = "\x1b[2K\x1b[1mTry the new fullscreen renderer?\x1b[22m\r\n" +
	"\x1b[36m❯ 1. Yes\x1b[39m\r\n  2. Not now\r\n\r\n\x1b[2mEnter\x1b[1Cto\x1b[1Cconfirm\x1b[1C·\x1b[1CEsc\x1b[1Cto\x1b[1Ccancel\x1b[22m\r\n\x1b[?25l\x1b[3A"

// replScreen is the REPL drawn after a dialog closed.
const replScreen = "\x1b[2J\x1b[H╭──────────────────────────────────────────╮\r\n│ > \x1b[7m \x1b[27m                                      │\r\n" +
	"╰──────────────────────────────────────────╯\r\n  ? for shortcuts\r\n"

func TestDetectDialog(t *testing.T) {
	cases := []struct {
		name  string
		out   string
		trust bool // read the folder-trust dialog from the screen
		want  provider.Dialog
	}{
		{"folder trust", folderTrustScreen, true, provider.DialogFolderTrust},
		// Only one marker, split across escape sequences.
		{"folder trust second marker", "\x1b[2mIs this a \x1b[0mproject you created or one you trust?", true, provider.DialogFolderTrust},
		// The folder-trust dialog is over once the conversation started,
		// and a CLI that reports its state reports it (programstatus.go).
		{"folder trust after start, or reported", folderTrustScreen, false, provider.DialogNone},
		{"prompt about trust", "\x1b[1m❯\x1b[0m Do you trust me? workspace ready", true, provider.DialogNone},
		// Only the recent output counts.
		{"scrolled out", folderTrustScreen + strings.Repeat("x", dialogTail), true, provider.DialogNone},
		{"first use", "✻ fakeclaude\r\n> " + firstUseScreen, false, provider.DialogOther},
		{"first use before start", firstUseScreen, true, provider.DialogOther},
		{"first use answered", firstUseScreen + replScreen, false, provider.DialogNone},
		{"nothing", replScreen, false, provider.DialogNone},
	}
	for _, c := range cases {
		if got := detectDialog([]byte(c.out), c.trust); got != c.want {
			t.Errorf("%s: dialog %v, want %v (text %q)", c.name, got, c.want, terminalPlainText([]byte(c.out)))
		}
	}
}

// TestPromptWaitsForDialog: a prompt sent while the CLI shows a dialog is
// not typed (it would answer the dialog); the dialog is reported, and once
// the user closed it the prompts go, once each and in order.
func TestPromptWaitsForDialog(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping(), DialogPoll: 10 * time.Millisecond})
	defer s.dialogs.close()
	dialogs := make(chan provider.Dialog, 16)
	go func() {
		for ev := range s.Queue.Out() {
			if ev.Kind == provider.EvDialog {
				dialogs <- ev.Dialog
			}
		}
	}()
	defer s.Queue.Close()
	pty := &fakePTY{}
	pty.Show("✻ fakeclaude\r\n> ")
	s.Attach(pty)
	s.dialogs.sessionStarted()
	pty.Show(replScreen + "\r\nTeach auto mode about your environment?\r\n1. Yes 2. Not now\r\nenter to confirm · esc to cancel")

	ctx := context.Background()
	if err := s.SendPrompt(ctx, provider.Prompt{Text: provider.ClearCommand, ClearContext: true}); err != provider.ErrBusy {
		t.Fatalf("clear behind a dialog = %v", err)
	}
	for _, p := range []string{"uno", "dos"} {
		if err := s.SendPrompt(ctx, provider.Prompt{Text: p}); err != nil {
			t.Fatal(err)
		}
	}
	if d := waitDialog(t, dialogs); d != provider.DialogOther {
		t.Fatalf("dialog %v, want other", d)
	}
	time.Sleep(50 * time.Millisecond)
	if typed, _, _ := pty.Typed(); len(typed) != 0 {
		t.Fatalf("typed into the dialog: %q", typed)
	}

	pty.Show(replScreen)
	if d := waitDialog(t, dialogs); d != provider.DialogNone {
		t.Fatalf("dialog %v, want none", d)
	}
	testutil.Eventually(t, "each prompt typed once and in order", 2*time.Second, func() bool {
		typed, _, _ := pty.Typed()
		s.dialogs.mu.Lock()
		flushing := s.dialogs.typing
		s.dialogs.mu.Unlock()
		return strings.Join(typed, "") == "uno\rdos\r" && !flushing
	})
	// With no dialog, a prompt is typed at once.
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "tres"}); err != nil {
		t.Fatal(err)
	}
	if typed, _, _ := pty.Typed(); strings.Join(typed, "") != "uno\rdos\rtres\r" {
		t.Fatalf("typed %q", typed)
	}
}

func waitDialog(t *testing.T, ch <-chan provider.Dialog) provider.Dialog {
	t.Helper()
	select {
	case d := <-ch:
		return d
	case <-time.After(2 * time.Second):
		t.Fatal("no dialog event")
		return 0
	}
}

// TestQueuedPromptFailureIsReported: a prompt held behind a dialog that
// cannot be typed once the dialog closes is reported (EvPromptFailed, with
// its id and whether it was to open the turn), not dropped: the session
// would stay processing on a turn the agent never saw.
func TestQueuedPromptFailureIsReported(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping(), DialogPoll: 10 * time.Millisecond})
	defer s.dialogs.close()
	failed := make(chan provider.Event, 4)
	go func() {
		for ev := range s.Queue.Out() {
			if ev.Kind == provider.EvPromptFailed {
				failed <- ev
			}
		}
	}()
	defer s.Queue.Close()
	pty := &fakePTY{}
	pty.Show("✻ fakeclaude\r\n> ")
	s.Attach(pty)
	s.dialogs.sessionStarted()
	pty.Show(firstUseScreen)
	ctx := context.Background()
	for _, id := range []string{"m1", "m2"} {
		if err := s.SendPrompt(ctx, provider.Prompt{Text: "hola " + id, MessageID: id}); err != nil {
			t.Fatalf("a prompt held behind the dialog: %v", err)
		}
	}
	pty.failAfter(1) // the first prompt's Enter and all after it fail
	pty.Show(replScreen)
	for _, want := range []provider.Event{{MessageID: "m1", Text: "hola m1", TurnOpened: true}, {MessageID: "m2", Text: "hola m2", TurnOpened: true}} {
		select {
		case ev := <-failed:
			if ev.MessageID != want.MessageID || ev.Text != want.Text || ev.TurnOpened != want.TurnOpened || !strings.Contains(ev.Message, errPTYWrite.Error()) {
				t.Fatalf("failure %+v, want %+v", ev, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("the failure of %s was not reported", want.MessageID)
		}
	}
}

// TestStartWaitsForInputBox: the CLI's SessionStart comes before its REPL,
// and a dialog it shows at its start (the fullscreen renderer's offer)
// comes after SessionStart, in place of its input box. The session says
// the CLI runs (EvStarted) only once the input box shows with no dialog:
// until then it is starting, and the dialog is one of its start, so no prompt
// goes into it. A prompt typed then would answer the offer (its Enter chooses
// «Yes»), the CLI would never take it and the session would stay processing.
func TestStartWaitsForInputBox(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping(), DialogPoll: 10 * time.Millisecond})
	defer s.dialogs.close()
	events := make(chan provider.Event, 16)
	go func() {
		for ev := range s.Queue.Out() {
			if ev.Kind == provider.EvStarted || ev.Kind == provider.EvDialog {
				events <- ev
			}
		}
	}()
	defer s.Queue.Close()
	pty := &fakePTY{}
	s.Attach(pty)
	s.OnHook(tuihooks.HookEvent{HookEventName: "SessionStart", SessionID: "A1", Source: "resume"})
	pty.Show(firstUseScreen)

	ev := next(t, events)
	if ev.Kind != provider.EvDialog || ev.Dialog != provider.DialogOther {
		t.Fatalf("first event %v (dialog %v), want the dialog before the start", ev.Kind, ev.Dialog)
	}
	select {
	case ev := <-events:
		t.Fatalf("event %v while the CLI shows its dialog, want none", ev.Kind)
	case <-time.After(100 * time.Millisecond):
	}

	// The user answered in the terminal: the REPL draws its input box.
	pty.Show(replScreen)
	pty.holding("")
	if ev := next(t, events); ev.Kind != provider.EvDialog || ev.Dialog != provider.DialogNone {
		t.Fatalf("event %v (dialog %v), want the dialog closed", ev.Kind, ev.Dialog)
	}
	if ev := next(t, events); ev.Kind != provider.EvStarted || ev.AgentSessionID != "A1" || ev.Source != "resume" {
		t.Fatalf("event %+v, want the start once the input box shows", ev)
	}
}

// TestStartWithInputBoxAtOnce: a CLI whose input box shows when its
// SessionStart comes, as on every start with no dialog, runs at once; a
// later SessionStart (a /clear) is not held.
func TestStartWithInputBoxAtOnce(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping(), DialogPoll: time.Hour})
	defer s.dialogs.close()
	defer s.Queue.Close()
	pty := &fakePTY{}
	pty.holding("")
	s.Attach(pty)
	for _, source := range []string{"startup", "clear"} {
		s.OnHook(tuihooks.HookEvent{HookEventName: "SessionStart", SessionID: "A1", Source: source})
		select {
		case ev := <-s.Queue.Out():
			if ev.Kind != provider.EvStarted || ev.Source != source {
				t.Fatalf("event %+v, want the start of %s", ev, source)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no start of %s", source)
		}
	}
}

// TestHeldStartGoesBeforeLaterHooks: a hook after the first SessionStart
// says the CLI runs, though its box was never read (a prompt typed in the
// terminal): the held start goes first, then the hook's events.
func TestHeldStartGoesBeforeLaterHooks(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping(), DialogPoll: time.Hour})
	defer s.dialogs.close()
	defer s.Queue.Close()
	s.Attach(&fakePTY{})
	s.OnHook(tuihooks.HookEvent{HookEventName: "SessionStart", SessionID: "A1", Source: "startup"})
	s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", SessionID: "A1", Prompt: "hola"})
	var kinds []provider.EventKind
	for len(kinds) < 2 {
		select {
		case ev := <-s.Queue.Out():
			if ev.Kind != 0 {
				kinds = append(kinds, ev.Kind)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("events %v", kinds)
		}
	}
	if kinds[0] != provider.EvStarted {
		t.Fatalf("events %v, want the start first", kinds)
	}
}

func next(t *testing.T, ch <-chan provider.Event) provider.Event {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
		return provider.Event{}
	}
}

func TestDialogFooterByteOffsets(t *testing.T) {
	for _, prefix := range []string{"─" + strings.Repeat("x", dialogTail-2-len(dialogFooter)), "İİİİİİİİİİ"} {
		if got := detectDialog([]byte(prefix+strings.ToLower(dialogFooter)), false); got != provider.DialogOther {
			t.Errorf("dialog = %v", got)
		}
	}
}
