// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/termtest"
)

// fakePTY is the tests' terminal (termtest.FakePTY) with the CLI's input
// box on its screen.
type fakePTY struct {
	termtest.FakePTY

	mu sync.Mutex
	// box, when set, is the input box's text ScreenText shows; two
	// Escapes in a row empty it, as the CLI does.
	box     *string
	lastEsc bool
	// failAt, when not 0, is the number of writes after which every write
	// fails, as when the terminal goes away in the middle of a prompt;
	// written counts the writes.
	failAt, written int
	// echo: the box shows what is typed (Backspace deletes); lateDraft
	// shows in it at the first write, as keys typed just before that the
	// screen had not drawn yet.
	echo      bool
	lateDraft string
	submit    bool
	stashed   string
}

// failAfter makes every write after the next n fail (0: none fails).
func (p *fakePTY) failAfter(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failAt = 0
	if n > 0 {
		p.failAt = p.written + n
	}
}

var errPTYWrite = errors.New("fakePTY: write failed")

func (p *fakePTY) ScreenText() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.box == nil {
		return nil
	}
	lines := strings.Split(*p.box, "\n")
	if n := len(lines) - boxRows; n > 0 {
		rows := []string{"hola", scrolledUp(n)}
		for _, l := range lines[n:] {
			rows = append(rows, "  "+l)
		}
		return append(rows, "────", "  ⏵⏵ auto mode on")
	}
	return []string{"hola", "────", "❯ " + *p.box, "────", "  ⏵⏵ auto mode on"}
}

// boxRows is how many rows of its input box the CLI shows on a terminal of
// 40 rows; a taller text scrolls it, its end in view.
const boxRows = 15

// scrolledUp is the upper rule of a box scrolled past its first n rows.
func scrolledUp(n int) string {
	return fmt.Sprintf("─── ↑ %d more ", n) + strings.Repeat("─", 100)
}

// holding makes the input box show text.
func (p *fakePTY) holding(text string) {
	p.mu.Lock()
	p.box = &text
	p.mu.Unlock()
}

func (p *fakePTY) Write(b []byte) error { return p.WriteWait(context.Background(), b) }

// WriteWait draws what is typed in the input box, then records it
// (termtest.FakePTY).
func (p *fakePTY) WriteWait(ctx context.Context, b []byte) error {
	p.mu.Lock()
	if p.failAt > 0 && p.written >= p.failAt {
		p.mu.Unlock()
		return errPTYWrite
	}
	p.written++
	esc := string(b) == keyEscape || string(b) == keyEscapeCSI
	if p.box != nil {
		if esc && p.lastEsc {
			empty := ""
			p.box = &empty
		}
		p.lastEsc = esc
	}
	// An Escape is a key, not text: the box does not show it.
	if p.echo && p.box != nil && !esc {
		box := []rune(*p.box)
		if p.lateDraft != "" {
			box = append([]rune(p.lateDraft), box...)
			p.lateDraft = ""
		}
		for _, r := range string(b) {
			switch {
			case r == 0x7f:
				if len(box) > 0 {
					box = box[:len(box)-1]
				}
			case r == '\r' && p.submit:
				box, p.stashed = []rune(p.stashed), ""
			case r == 0x13 && p.submit:
				box, p.stashed = []rune(p.stashed), string(box)
			case r == '\r' || r == 0x1b:
			default:
				box = append(box, r)
			}
		}
		text := string(box)
		p.box = &text
	}
	p.mu.Unlock()
	return p.FakePTY.WriteWait(ctx, b)
}

var _ provider.PTY = (*fakePTY)(nil)

// A prompt's line breaks are typed as Ctrl+J, and its other control
// characters, which the CLI would take as keys (Escape interrupts a turn,
// Ctrl+C clears the box, Ctrl+D ends the CLI, Tab completes), are not
// typed; the prompt as the hook reports it matches the one sent.
func TestPromptKeys(t *testing.T) {
	if got := tuihooks.TypedKeys("a\r\nb\rc\nd"); got != "a\nb\nc\nd" {
		t.Fatalf("PromptKeys = %q", got)
	}
	sent := "salida\x1b[31m roja\x1b[0m\x03\x04\r\n\tfin"
	typed := tuihooks.TypedKeys(sent)
	if typed != "salida[31m roja[0m\n    fin" {
		t.Fatalf("PromptKeys = %q", typed)
	}
	if normPrompt(sent) != normPrompt(typed) {
		t.Fatalf("the prompt sent %q and the one the hook reports %q do not match", normPrompt(sent), normPrompt(typed))
	}
}

func fastTyping() Typing {
	return Typing{PieceBytes: 128, Interval: 2 * time.Millisecond, SubmitDelay: 30 * time.Millisecond,
		RawModeWait: 2 * time.Second, RawModePoll: 5 * time.Millisecond, ConfirmDelay: 20 * time.Millisecond, ClearGap: 10 * time.Millisecond,
		EscapeGap: 30 * time.Millisecond}
}

// TestTypePromptWhole types a 3,000-character prompt of many lines: pieces
// of at most 128 bytes, line breaks as Ctrl+J, no control characters
// before the text, and one Enter at the end after the submit delay.
func TestTypePromptWhole(t *testing.T) {
	var b strings.Builder
	for i := 0; b.Len() < 3000; i++ {
		b.WriteString("Línea número ")
		b.WriteString(strings.Repeat("x", i%40))
		b.WriteString("\r\n")
	}
	prompt := b.String()
	pty := &fakePTY{}
	k := newKeyboard(fastTyping())
	k.Attach(pty)
	if err := k.typePrompt(context.Background(), prompt); err != nil {
		t.Fatal(err)
	}
	writes, times, _ := pty.Typed()
	if len(writes) < 24 || writes[len(writes)-1] != tuihooks.KeyEnter {
		t.Fatalf("%d writes, last %q", len(writes), writes[len(writes)-1])
	}
	body := strings.Join(writes[:len(writes)-1], "")
	if body != tuihooks.TypedKeys(prompt) || strings.ContainsAny(body, "\r\x1b\x15") {
		t.Fatal("typed text differs from the prompt or carries control keys")
	}
	for i, w := range writes[:len(writes)-1] {
		if len(w) > 128 {
			t.Fatalf("piece %d has %d bytes", i, len(w))
		}
		if i > 0 && times[i].Sub(times[i-1]) < 2*time.Millisecond {
			t.Fatalf("piece %d came %v after the previous", i, times[i].Sub(times[i-1]))
		}
	}
	if gap := times[len(times)-1].Sub(times[len(times)-2]); gap < 30*time.Millisecond {
		t.Fatalf("Enter came %v after the text", gap)
	}
	if err := k.typePrompt(context.Background(), " \n "); err != tuihooks.ErrEmptyPrompt {
		t.Fatalf("empty prompt = %v", err)
	}
}

// A canonical tty throws away input past about 1 KB, so a prompt typed into
// one would reach the agent cut. When raw mode does not come within
// RawModeWait, nothing of the prompt, nor its Enter, is written, the typing
// fails with tuihooks.ErrTerminalNotReading (not ErrBusy nor ErrInputInUse),
// and the box is not marked dirty, so the next prompt types no Escape first.
func TestTypingIntoACanonicalTTYFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		typ  func(*keyboard, context.Context, string) error
	}{
		{"typePrompt", (*keyboard).typePrompt},
		{"typeMessage", (*keyboard).typeMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pty := &fakePTY{FakePTY: termtest.FakePTY{CanonicalTTY: true}, echo: true}
			pty.holding("")
			k := newKeyboard(fastTyping())
			k.Typing.RawModeWait = 20 * time.Millisecond
			k.Attach(pty)
			err := tc.typ(k, context.Background(), strings.Repeat("z", 1000))
			if !errors.Is(err, tuihooks.ErrTerminalNotReading) {
				t.Fatalf("typing into a canonical tty = %v, want tuihooks.ErrTerminalNotReading", err)
			}
			if errors.Is(err, provider.ErrBusy) || errors.Is(err, provider.ErrInputInUse) {
				t.Fatalf("%v reads as busy or as input in use", err)
			}
			if w, _, _ := pty.Typed(); len(w) != 0 {
				t.Fatalf("typed %d writes into a canonical tty: %q", len(w), w)
			}
			k.Lock()
			dirty := k.dirty
			k.Unlock()
			if dirty {
				t.Fatal("the box is marked dirty with nothing typed into it")
			}
			// Raw again: the next prompt goes whole, with no Escape first.
			pty.SetCanonical(false)
			if err := tc.typ(k, context.Background(), "otra"); err != nil {
				t.Fatal(err)
			}
			if w, _, _ := pty.Typed(); strings.Join(w, "") != "otra"+tuihooks.KeyEnter {
				t.Fatalf("typed %q", w)
			}
		})
	}
}

// A tty that goes back to canonical mode partway through a prompt, or
// before its Enter, and stays so past RawModeWait: nothing more of the
// prompt and no Enter is written, the typing fails with
// tuihooks.ErrTerminalNotReading, and the part written leaves the box dirty, so the
// next prompt empties it first.
func TestTypingStopsWhenTheTTYTurnsCanonical(t *testing.T) {
	text := strings.Repeat("palabra ", 40) // three pieces
	pieces := len(tuihooks.TypingPieces(text, fastTyping().PieceBytes))
	for _, tc := range []struct {
		name  string
		after int // writes after which the tty is canonical
	}{
		{"midway", 1},
		{"before the Enter", pieces},
	} {
		t.Run(tc.name, func(t *testing.T) {
			canonical := true
			pty := &fakePTY{echo: true}
			pty.SetMode(func(_, writes int) bool { return canonical && writes >= tc.after })
			pty.holding("")
			k := newKeyboard(fastTyping())
			k.Typing.RawModeWait = 20 * time.Millisecond
			k.Attach(pty)
			if err := k.typePrompt(context.Background(), text); !errors.Is(err, tuihooks.ErrTerminalNotReading) {
				t.Fatalf("typePrompt = %v, want tuihooks.ErrTerminalNotReading", err)
			}
			writes, _, canon := pty.Typed()
			if len(writes) != tc.after || canon != 0 {
				t.Fatalf("%d writes, %d of them canonical; want %d raw", len(writes), canon, tc.after)
			}
			if strings.Contains(strings.Join(writes, ""), tuihooks.KeyEnter) {
				t.Fatal("an Enter reached a canonical tty")
			}
			k.Lock()
			dirty := k.dirty
			k.Unlock()
			if !dirty {
				t.Fatal("the box holds part of the prompt and is not dirty")
			}
			// Raw again: the next prompt empties the box first.
			pty.mu.Lock()
			canonical = false
			pty.mu.Unlock()
			if err := k.typePrompt(context.Background(), "otra"); err != nil {
				t.Fatal(err)
			}
			if box, _ := boxState(pty); box != "otra" {
				t.Fatalf("box after the next prompt = %q", box)
			}
		})
	}
}

// Through the session: a prompt sent to a canonical tty fails with
// tuihooks.ErrTerminalNotReading, nothing reaches the agent, and one held behind a
// dialog that meets a canonical tty once the dialog closes fails through
// EvPromptFailed with that error.
func TestSendPromptIntoACanonicalTTYFails(t *testing.T) {
	typing := fastTyping()
	typing.RawModeWait = 20 * time.Millisecond
	s := newSession(provider.SessionConfig{}, Options{Typing: typing, DialogPoll: time.Hour})
	defer s.dialogs.close()
	failed := make(chan provider.Event, 1)
	go func() {
		for ev := range s.Queue.Out() {
			if ev.Kind == provider.EvPromptFailed {
				failed <- ev
			}
		}
	}()
	defer s.Queue.Close()
	s.Route = bareRoute(t)
	pty := &fakePTY{FakePTY: termtest.FakePTY{CanonicalTTY: true}}
	pty.Show("✻ fakeclaude\r\n> ")
	s.Attach(pty)
	ctx := context.Background()
	s.dialogs.sessionStarted()
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "hola", MessageID: "m1"}); !errors.Is(err, tuihooks.ErrTerminalNotReading) {
		t.Fatalf("SendPrompt = %v, want tuihooks.ErrTerminalNotReading", err)
	}

	pty.Show(firstUseScreen)
	s.dialogs.check()
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "adiós", MessageID: "m2"}); err != nil {
		t.Fatalf("a prompt held behind the dialog: %v", err)
	}
	pty.Show(replScreen)
	s.dialogs.check()
	select {
	case ev := <-failed:
		if ev.MessageID != "m2" || ev.Text != "adiós" || !ev.TurnOpened || ev.Message != tuihooks.ErrTerminalNotReading.Error() {
			t.Fatalf("failure %+v", ev)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held prompt's failure was not reported")
	}
	if w, _, _ := pty.Typed(); len(w) != 0 {
		t.Fatalf("typed %q", w)
	}
}

func intp(i int) *int { return &i }

func TestPermissionKeys(t *testing.T) {
	cases := []struct {
		name               string
		a                  provider.PermissionAnswer
		question, ruleMenu bool
		keys               string
		then               []string
	}{
		{"allow", provider.PermissionAnswer{Granted: true}, false, false, "1", nil},
		{"always", provider.PermissionAnswer{Granted: true, Always: true}, false, false, "2", nil},
		{"always with rule menu", provider.PermissionAnswer{Granted: true, Always: true}, false, true, "2", []string{"\r"}},
		{"deny", provider.PermissionAnswer{}, false, true, keyEscape, nil},
		{"refuse a question", provider.PermissionAnswer{}, true, false, "\x1b", nil},
		{"allow a question", provider.PermissionAnswer{Granted: true}, true, false, "", nil},
		{"always on a question", provider.PermissionAnswer{Granted: true, Always: true}, true, true, "", nil},
		{"own option", provider.PermissionAnswer{Option: intp(3)}, false, false, "4", nil},
		{"option 10", provider.PermissionAnswer{Option: intp(9)}, false, false, "10", nil},
	}
	for _, c := range cases {
		keys, then, err := PermissionKeys(c.a, c.question, c.ruleMenu)
		if err != nil || keys != c.keys || strings.Join(then, ",") != strings.Join(c.then, ",") {
			t.Errorf("%s: %q %q %v", c.name, keys, then, err)
		}
	}
	if _, _, err := PermissionKeys(provider.PermissionAnswer{Option: intp(-1)}, false, false); err == nil {
		t.Error("negative option accepted")
	}
	if k, then, err := QuestionKeys(provider.QuestionAnswer{Option: 0}); err != nil || k != "1" || then != nil {
		t.Errorf("question 0 = %q %q %v", k, then, err)
	}
	// The last answer of several questions also picks «Submit answers».
	if k, then, err := QuestionKeys(provider.QuestionAnswer{Option: 1, Submit: true}); err != nil || k != "2" || strings.Join(then, ",") != "1" {
		t.Errorf("last of several = %q %q %v", k, then, err)
	}
	if _, _, err := QuestionKeys(provider.QuestionAnswer{Option: -1}); err == nil {
		t.Error("negative question option accepted")
	}
}

// TestTypingCutOff: a prompt whose typing fails once it began leaves part
// of it in the input box, which the next prompt empties first; and the
// same text sent again is mapped as any prompt when its UserPromptSubmit
// comes (it was swallowed for 10 s).
func TestTypingCutOff(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping()})
	defer s.Queue.Close()
	go func() {
		for range s.Queue.Out() {
		}
	}()
	pty := &fakePTY{}
	pty.holding("")
	s.Attach(pty)
	ctx := context.Background()
	text := strings.Repeat("palabra ", 40) // three pieces
	pty.failAfter(1)
	if _, err := s.typePrompt(ctx, text, false); !errors.Is(err, errPTYWrite) {
		t.Fatalf("typing cut off: %v", err)
	}
	pty.holding(text[:128]) // the first piece stays in the box
	pty.failAfter(0)
	before, _, _ := pty.Typed()
	if _, err := s.typePrompt(ctx, text, false); err != nil {
		t.Fatal(err)
	}
	writes, _, _ := pty.Typed()
	if got := writes[len(before):]; len(got) < 3 || got[0] != keyEscapeCSI || got[1] != keyEscapeCSI || got[2] != text[:128] {
		t.Fatalf("the box was not emptied before the prompt: %q", got)
	}
	var kinds []provider.EventKind
	for _, ev := range s.Translator.Translate(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: text}) {
		kinds = append(kinds, ev.Kind)
	}
	if !slices.Contains(kinds, provider.EvPromptSubmitted) {
		t.Fatalf("the prompt sent again was swallowed: %v", kinds)
	}
}

// TestSessionAnswers drives a session's answers from its hooks: the pending
// request decides the keys.
func TestSessionAnswers(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping()})
	defer s.Queue.Close()
	go func() {
		for range s.Queue.Out() {
		}
	}()
	pty := &fakePTY{}
	s.Attach(pty)
	ctx := context.Background()
	answer := func(a provider.PermissionAnswer) {
		t.Helper()
		if err := s.AnswerPermission(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: "Bash", PermissionSuggestions: []byte(`[{"type":"addRules"}]`)})
	answer(provider.PermissionAnswer{Granted: true, Always: true})
	s.OnHook(tuihooks.HookEvent{HookEventName: "PostToolUse", ToolName: "Bash"})
	s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: "Edit", PermissionSuggestions: []byte(`[]`)})
	answer(provider.PermissionAnswer{Granted: true, Always: true})
	s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: provider.QuestionTool})
	answer(provider.PermissionAnswer{})
	s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: provider.QuestionTool})
	if err := s.AnswerQuestion(ctx, provider.QuestionAnswer{Option: 1}); err != nil {
		t.Fatal(err)
	}
	// Allow on a question types nothing.
	answer(provider.PermissionAnswer{Granted: true})
	if err := s.AnswerQuestion(ctx, provider.QuestionAnswer{Option: 0, Submit: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	writes, _, _ := pty.Typed()
	// The question's refusal is a plain Escape (a menu key); a cancel is
	// Escape as CSI u, which cannot join what is typed next.
	if got := strings.Join(writes, "|"); got != "2|\r|2|\x1b|2|1|1|\x1b[27u" {
		t.Fatalf("keys = %q", got)
	}
}

// TestAnswerWithNoRequestOpen: an answer types keys only while the CLI
// shows a request, and only for the one it shows: with none open, after
// it was answered or closed, or naming another tool call, it types
// nothing (provider.ErrNotPending). A tool run in parallel that ends does
// not close the request shown.
func TestAnswerWithNoRequestOpen(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping()})
	defer s.Queue.Close()
	go func() {
		for range s.Queue.Out() {
		}
	}()
	pty := &fakePTY{}
	s.Attach(pty)
	ctx := context.Background()
	notPending := func(what string, a provider.PermissionAnswer) {
		t.Helper()
		if err := s.AnswerPermission(ctx, a); !errors.Is(err, provider.ErrNotPending) {
			t.Fatalf("%s: AnswerPermission = %v", what, err)
		}
		if err := s.AnswerQuestion(ctx, provider.QuestionAnswer{ToolUseID: a.ToolUseID}); !errors.Is(err, provider.ErrNotPending) {
			t.Fatalf("%s: AnswerQuestion = %v", what, err)
		}
	}
	notPending("idle", provider.PermissionAnswer{Granted: true})
	s.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: "t1"})
	s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: "Bash"})
	s.OnHook(tuihooks.HookEvent{HookEventName: "PostToolUse", ToolName: "Read", ToolUseID: "t2"})
	notPending("another tool call", provider.PermissionAnswer{Granted: true, ToolUseID: "t0"})
	if err := s.AnswerQuestion(ctx, provider.QuestionAnswer{ToolUseID: "t1"}); !errors.Is(err, provider.ErrInvalidAnswer) {
		t.Fatalf("a question's answer to a permission: %v", err)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, ToolUseID: "t1"}); err != nil {
		t.Fatal(err)
	}
	notPending("answered", provider.PermissionAnswer{Granted: true, ToolUseID: "t1"})
	s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: "Bash"})
	s.OnHook(tuihooks.HookEvent{HookEventName: "Stop"})
	notPending("the turn ended", provider.PermissionAnswer{Granted: true})
	if writes, _, _ := pty.Typed(); strings.Join(writes, "|") != "1" {
		t.Fatalf("keys = %q, want only the answer to t1", writes)
	}
}

// Cancel no longer asks the provider whether a turn runs: the engine calls
// it only while the session shows one, and the session's state machine
// alone knows whether it is still in the agent. Whatever the hooks said
// (a prompt, a tool, a permission, a reply, a Stop, a subagent's tool), a
// cancel reads the transcript up to date and types one Escape, and
// reports nothing itself: the agent's own signal ends the turn. The box
// is dirty after it, and the next prompt checks it first.
func TestSessionCancelTypesOneEscape(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping()})
	defer s.Queue.Close()
	var (
		mu     sync.Mutex
		events []provider.EventKind
	)
	go func() {
		for ev := range s.Queue.Out() {
			mu.Lock()
			events = append(events, ev.Kind)
			mu.Unlock()
		}
	}()
	s.Route = bareRoute(t)
	pty := &fakePTY{}
	pty.holding("")
	s.Attach(pty)
	ctx := context.Background()
	escapes := func() int {
		writes, _, _ := pty.Typed()
		return strings.Count(strings.Join(writes, ""), "\x1b")
	}
	for _, step := range []struct {
		hooks []tuihooks.HookEvent
		// closed are the requests the hooks report closed besides their
		// own events: the prompt closes the Bash request left open.
		closed int
	}{
		{},
		{hooks: []tuihooks.HookEvent{{HookEventName: "UserPromptSubmit", Prompt: "hola"}}},
		{hooks: []tuihooks.HookEvent{{HookEventName: "PreToolUse", ToolName: "Read", ToolUseID: "t1"}}},
		{hooks: []tuihooks.HookEvent{{HookEventName: "PermissionRequest", ToolName: "Bash"}}},
		{hooks: []tuihooks.HookEvent{{HookEventName: "UserPromptSubmit", Prompt: "hola"}, {HookEventName: "Stop"}}, closed: 1},
		{hooks: []tuihooks.HookEvent{{HookEventName: "PreToolUse", ToolName: "Read", AgentID: "sa"}}},
	} {
		hooks := step.hooks
		for _, h := range hooks {
			s.OnHook(h)
		}
		// What the hooks reported is drained (every event they map to,
		// and the closes of the requests they end); the cancel adds
		// nothing.
		want := step.closed
		for _, h := range hooks {
			want += len(newTranslator("").Translate(h))
		}
		testutil.Eventually(t, "the hooks' events", 5*time.Second, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(events) >= want
		})
		mu.Lock()
		events = nil
		mu.Unlock()
		before := escapes()
		if err := s.Cancel(ctx); err != nil {
			t.Fatalf("Cancel after %v = %v", hooks, err)
		}
		if got := escapes() - before; got != 1 {
			t.Fatalf("after %v: %d Escapes typed, want 1", hooks, got)
		}
		mu.Lock()
		got := events
		mu.Unlock()
		if len(got) != 0 {
			t.Fatalf("after %v the cancel reported %v: only the agent ends the turn", hooks, got)
		}
	}
	s.kb.Lock()
	defer s.kb.Unlock()
	if !s.kb.dirty {
		t.Fatal("the box is not checked before the next prompt")
	}
}

// stallPTY is a terminal that goes canonical (nobody reads it, as while the
// REPL remounts) once it took after writes: the prompt being typed waits
// there, part of it typed, until the test frees it.
type stallPTY struct {
	*fakePTY
	after int
	free  chan struct{}
}

func (p *stallPTY) Canonical() bool {
	select {
	case <-p.free:
		return false
	default:
	}
	w, _, _ := p.Typed()
	return len(w) >= p.after
}

// A cancel while the engine still types a prompt stops it
// before its Enter: nothing reached the agent, what was typed of it is
// erased so the box is left empty, no Escape is typed, the prompt reports
// provider.ErrNoTurn and the cancel provider.ErrPromptStopped. The
// session's state machine then ends the turn the prompt opened: no hook is
// waited for.
func TestCancelWhileTypingStopsBeforeEnter(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping()})
	defer s.Queue.Close()
	go func() {
		for range s.Queue.Out() {
		}
	}()
	s.Route = bareRoute(t)
	fp := &fakePTY{echo: true}
	fp.holding("")
	pty := &stallPTY{fakePTY: fp, after: 1, free: make(chan struct{})}
	s.Attach(pty)
	ctx := context.Background()
	text := strings.Repeat("palabra ", 40) // three pieces
	sent := make(chan error, 1)
	go func() { sent <- s.SendPrompt(ctx, provider.Prompt{Text: text, MessageID: "m1"}) }()
	testutil.Eventually(t, "the first piece typed", 5*time.Second, func() bool {
		w, _, _ := fp.Typed()
		return len(w) == 1
	})
	if err := s.Cancel(ctx); !errors.Is(err, provider.ErrPromptStopped) {
		t.Fatalf("Cancel = %v, want ErrPromptStopped", err)
	}
	if err := <-sent; !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("SendPrompt = %v, want ErrNoTurn", err)
	}
	close(pty.free)
	writes, _, _ := fp.Typed()
	joined := strings.Join(writes, "")
	if strings.Contains(joined, tuihooks.KeyEnter) || strings.Contains(joined, "\x1b") {
		t.Fatalf("typed %q: no Enter nor Escape may reach the agent", joined)
	}
	if box, _ := boxState(fp); box != "" {
		t.Fatalf("box = %q, want it empty", box)
	}
	// The next prompt goes whole, with nothing glued before it.
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "otra"}); err != nil {
		t.Fatal(err)
	}
	if box, _ := boxState(fp); box != "otra" {
		t.Fatalf("box after the next prompt = %q", box)
	}
	// Once typed, a cancel interrupts the turn: one Escape.
	if err := s.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
}

// A prompt held behind a dialog of the CLI's is dropped by a cancel: it
// never reached the agent, the engine hears it failed, and no Escape goes
// into the dialog.
func TestCancelDropsAPromptHeldBehindADialog(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping(), DialogPoll: time.Hour})
	defer s.Queue.Close()
	failed := make(chan provider.Event, 1)
	go func() {
		for ev := range s.Queue.Out() {
			if ev.Kind == provider.EvPromptFailed {
				failed <- ev
			}
		}
	}()
	s.Route = bareRoute(t)
	pty := &fakePTY{}
	pty.Show(folderTrustScreen)
	s.Attach(pty)
	ctx := context.Background()
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "hola", MessageID: "m1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx); !errors.Is(err, provider.ErrPromptStopped) {
		t.Fatalf("Cancel = %v, want ErrPromptStopped", err)
	}
	ev := <-failed
	if ev.MessageID != "m1" || !ev.TurnOpened {
		t.Fatalf("failed = %+v", ev)
	}
	if w, _, _ := pty.Typed(); len(w) != 0 {
		t.Fatalf("typed %q", w)
	}
}

// The input box as Claude Code 2.1.325 draws it (screens read from the
// real CLI in a PTY): empty, with text, with two lines, and the Rewind
// menu that two Escapes open on an empty box, where no box shows.
func TestInputBox(t *testing.T) {
	rule := strings.Repeat("─", 100)
	head := []string{" ▐▛███▛█   Claude Code v2.1.325", "", rule}
	foot := []string{rule, "  ⏵⏵ auto mode on (shift+tab to cycle)"}
	scrolledDown := "─── ↓ 5 more " + strings.Repeat("─", 87)
	screen := func(box ...string) []string {
		return append(append(append([]string(nil), head...), box...), foot...)
	}
	for _, c := range []struct {
		rows  []string
		text  string
		found bool
	}{
		{screen("❯"), "", true},
		{screen("❯ hola caja"), "hola caja", true},
		{screen("❯ linea uno", "  linea dos"), "linea uno\nlinea dos", true},
		{[]string{" ▐▛███▛█   Claude Code v2.1.325", rule, "  Rewind", "", "  Nothing to rewind to yet.", "", "  Esc to cancel"}, "", false},
		{nil, "", false},
		// Scrolled (2.1.349 and 2.1.351): the cursor at the end, with a
		// paste there, in the middle, and at the start.
		{[]string{"", scrolledUp(16), "  17. linea", "  fin", rule, "  ⏵⏵"}, "↑ 16 more\n17. linea\nfin", true},
		{[]string{"", scrolledUp(16), "  30. linea", "  fin[Pasted text #1 +10 lines]", rule, "", "  paste again to expand"},
			"↑ 16 more\n30. linea\nfin[Pasted text #1 +10 lines]", true},
		{[]string{"", scrolledUp(11), "  12. linea", "  13. linea", scrolledDown, "  ⏵⏵"}, "↑ 11 more\n12. linea\n13. linea\n↓ 5 more", true},
		{[]string{"", rule, "❯ 1. linea", "  2. linea", scrolledDown, "  ⏵⏵"}, "1. linea\n2. linea\n↓ 5 more", true},
		// Only blank rows of the text in view: it is not empty.
		{[]string{"", scrolledUp(3), "", "", rule, "  ⏵⏵"}, "↑ 3 more", true},
		{[]string{"", rule, "❯", "", scrolledDown, "  ⏵⏵"}, "↓ 5 more", true},
	} {
		text, found := inputBox(c.rows)
		if text != c.text || found != c.found {
			t.Errorf("%q: %q %v, want %q %v", c.rows, text, found, c.text, c.found)
		}
	}
}

// After a cancel the box may hold the turn's prompt: the next prompt
// empties it first, with no Escape when the screen shows it empty (two
// would open Rewind), and is not typed when the text stays.
func TestPromptAfterCancelClearsBox(t *testing.T) {
	ctx := context.Background()
	kb := func(p *fakePTY) *keyboard {
		k := newKeyboard(fastTyping())
		k.Attach(p)
		return k
	}
	escapes := func(p *fakePTY) int {
		writes, _, _ := p.Typed()
		return strings.Count(strings.Join(writes, ""), "\x1b")
	}

	// A turn with output: one Escape; the box shows text later (the
	// CLI put it back after all), and the next prompt clears it.
	p := &fakePTY{}
	p.holding("")
	k := kb(p)
	if err := k.cancel(ctx); err != nil {
		t.Fatal(err)
	}
	p.holding("dictado")
	if err := k.typePrompt(ctx, "[KoeCode] aviso"); err != nil {
		t.Fatal(err)
	}
	writes, _, _ := p.Typed()
	joined := strings.Join(writes, "")
	if !strings.HasSuffix(joined, "[KoeCode] aviso\r") || escapes(p) < 2 {
		t.Fatalf("typed %q", joined)
	}

	// Shown empty: no Escape before the prompt.
	p = &fakePTY{}
	p.holding("")
	k = kb(p)
	if err := k.cancel(ctx); err != nil {
		t.Fatal(err)
	}
	if err := k.typePrompt(ctx, "hola"); err != nil {
		t.Fatal(err)
	}
	if n := escapes(p); n != 1 {
		t.Fatalf("%d Escapes, want the cancel's only", n)
	}

	// Text that does not go: the prompt is not typed.
	p = &fakePTY{}
	k = kb(p)
	if err := k.cancel(ctx); err != nil {
		t.Fatal(err)
	}
	sticky := &stickyBox{fakePTY: p}
	k.Attach(sticky)
	if err := k.typePrompt(ctx, "hola"); !errors.Is(err, errInputNotEmpty) {
		t.Fatalf("typePrompt = %v, want errInputNotEmpty", err)
	}
	if writes, _, _ := p.Typed(); strings.Contains(strings.Join(writes, ""), "hola") {
		t.Fatalf("typed %q", writes)
	}
}

// stickyBox shows text in the input box that no key removes.
type stickyBox struct{ *fakePTY }

func (stickyBox) ScreenText() []string {
	return []string{"────", "❯ no se va", "────"}
}

// The engine's own message never goes glued to the user's text: a draft
// in the box stops it before anything is typed. A user prompt must stop
// if Ctrl+S does not clear the box. A late draft stops the engine's
// message before Enter, with only the message itself erased.
func TestMessageNotGluedToADraft(t *testing.T) {
	ctx := context.Background()
	p := &fakePTY{}
	p.holding("borrador")
	k := newKeyboard(fastTyping())
	k.Attach(p)
	if err := k.typeMessage(ctx, "un mensaje"); !errors.Is(err, provider.ErrInputInUse) {
		t.Fatalf("message over a draft = %v", err)
	}
	if w, _, _ := p.Typed(); len(w) != 0 {
		t.Fatalf("typed %q over the draft", w)
	}
	if k.dirty {
		t.Fatal("the user's draft was taken for the engine's leftover")
	}
	if err := k.typePrompt(ctx, "del usuario"); !errors.Is(err, provider.ErrInputInUse) {
		t.Fatalf("the user's own prompt: %v", err)
	}

	p = &fakePTY{echo: true, lateDraft: "borra"}
	p.holding("")
	k = newKeyboard(fastTyping())
	k.Attach(p)
	err := k.typeMessage(ctx, "Message: hola ñandú")
	if !errors.Is(err, provider.ErrInputInUse) {
		t.Fatalf("message with a late draft = %v", err)
	}
	writes, _, _ := p.Typed()
	if slices.Contains(writes, tuihooks.KeyEnter) {
		t.Fatalf("submitted glued to the draft: %q", writes)
	}
	if box, _ := boxState(p); box != "borra" {
		t.Fatalf("the box holds %q, want the user's draft alone", box)
	}

	// With nothing of the user's the message goes as typed.
	p = &fakePTY{echo: true}
	p.holding("")
	k = newKeyboard(fastTyping())
	k.Attach(p)
	if err := k.typeMessage(ctx, "Message: hola"); err != nil {
		t.Fatal(err)
	}
	if writes, _, _ := p.Typed(); writes[len(writes)-1] != tuihooks.KeyEnter {
		t.Fatalf("not submitted: %q", writes)
	}
}

// A prompt of the engine's that the CLI never took stays in its box
// (DiscardInput): the next one empties the box first and goes alone, also
// when the CLI had not read that text yet, so that the box did not show it.
// Without that word the box's text is a draft of the user's, and a message
// is not typed over it.
func TestPromptAfterDiscardedInputGoesAlone(t *testing.T) {
	for _, unread := range []bool{false, true} {
		s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping(), DialogPoll: time.Hour})
		t.Cleanup(func() { s.Queue.Close() })
		go func() {
			for range s.Queue.Out() {
			}
		}()
		s.Route = bareRoute(t)
		pty := &fakePTY{echo: true}
		pty.holding("")
		s.Attach(pty)
		if err := s.SendPrompt(t.Context(), provider.Prompt{Text: "[KoeCode] uno", NewTurn: true}); err != nil {
			t.Fatal(err)
		}
		if box, _ := boxState(pty); box != "[KoeCode] uno" {
			t.Fatalf("the box holds %q, want the prompt the CLI never took", box)
		}
		if err := s.SendPrompt(t.Context(), provider.Prompt{Text: "[KoeCode] dos", NewTurn: true}); !errors.Is(err, provider.ErrInputInUse) {
			t.Fatalf("a message over text nobody said is the engine's = %v", err)
		}
		if unread {
			pty.holding("")
			polls := 0
			pty.SetMode(func(_, _ int) bool {
				if polls++; polls == 3 {
					pty.holding("[KoeCode] uno")
				}
				return polls < 3
			})
		}
		s.DiscardInput()
		if err := s.SendPrompt(t.Context(), provider.Prompt{Text: "[KoeCode] tres", NewTurn: true}); err != nil {
			t.Fatalf("unread %v: the next message = %v", unread, err)
		}
		if box, _ := boxState(pty); box != "[KoeCode] tres" {
			t.Errorf("unread %v: the box holds %q, want the next message alone", unread, box)
		}
	}
}

// A text of the engine's too tall for the CLI's box, which then scrolls and
// shows no «❯», is emptied too before the next prompt, also with a paste at
// its end; nobody having said it is the engine's, it is a draft of the
// user's, and a message is not typed over it.
func TestPromptAfterALongDiscardedInputGoesAlone(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("otra línea del mensaje\n", 2*boxRows))
	for _, left := range []string{long, long + "[Pasted text #1 +10 lines]"} {
		pty := &fakePTY{echo: true}
		pty.holding(left)
		if rows := pty.ScreenText(); strings.Contains(strings.Join(rows, "\n"), "❯") {
			t.Fatalf("the box is not scrolled: %q", rows)
		}
		k := newKeyboard(fastTyping())
		k.Attach(pty)
		if err := k.typeMessage(t.Context(), "[KoeCode] dos"); !errors.Is(err, provider.ErrInputInUse) {
			t.Fatalf("a message over a long draft = %v", err)
		}
		if w, _, _ := pty.Typed(); len(w) != 0 {
			t.Fatalf("typed %q over the draft", w)
		}
		k.Lock()
		k.Left()
		k.Unlock()
		if err := k.typeMessage(t.Context(), "[KoeCode] dos"); err != nil {
			t.Fatal(err)
		}
		if box, _ := boxState(pty); box != "[KoeCode] dos" {
			t.Errorf("the box holds %q, want the next message alone", box)
		}
	}
}

// Typing cut off with part of the prompt in the box says so; one that
// failed before its first key does not.
func TestTypingCutOffSaysWhatItLeft(t *testing.T) {
	text := strings.Repeat("palabra ", 40)
	for after, left := range map[int]bool{0: false, 1: true} {
		pty := &fakePTY{}
		pty.SetMode(func(_, writes int) bool { return writes >= after })
		k := newKeyboard(fastTyping())
		k.Typing.RawModeWait = 20 * time.Millisecond
		k.Attach(pty)
		err := k.typePrompt(t.Context(), text)
		if _, ok := errors.AsType[*provider.PromptLeftError](err); ok != left || !errors.Is(err, tuihooks.ErrTerminalNotReading) {
			t.Errorf("cut off after %d pieces: %#v, want left in the box %v", after, err, left)
		}
	}
}

func TestDraftSubmission(t *testing.T) {
	for _, draft := range []string{"", "mi", "one\ntwo", "[Pasted text #1]", "[Image #1]"} {
		t.Run(draft, func(t *testing.T) {
			p := &fakePTY{echo: true, submit: true}
			p.holding(draft)
			k := newKeyboard(fastTyping())
			k.Attach(p)
			for range 2 {
				if err := k.typePrompt(t.Context(), "chat"); err != nil {
					t.Fatal(err)
				}
				if got, _ := boxState(p); got != draft {
					t.Fatalf("restored %q, want %q", got, draft)
				}
			}
			one := "chat\r"
			if draft != "" {
				one = keyStash + one
			}
			if got := typedInto(p); got != one+one {
				t.Fatalf("keys = %q", got)
			}
		})
	}
}

func TestDraftRefusal(t *testing.T) {
	for _, reason := range []string{"occupied", "concurrent"} {
		t.Run(reason, func(t *testing.T) {
			p := &fakePTY{echo: true, submit: true}
			k := newKeyboard(fastTyping())
			k.Attach(p)
			p.holding("mi")
			if reason == "occupied" {
				if err := k.ClientTyped([]byte(keyStash), p.Write); err != nil {
					t.Fatal(err)
				}
				p.holding("second")
			}
			if reason == "concurrent" {
				var once sync.Once
				p.SetMode(func(_, writes int) bool {
					if writes >= 2 {
						once.Do(func() {
							if err := k.ClientTyped([]byte("x"), p.Write); err != nil {
								t.Error(err)
							}
						})
					}
					return false
				})
			}
			if err := k.typePrompt(t.Context(), "chat"); !errors.Is(err, provider.ErrInputInUse) {
				t.Fatalf("refusal = %v", err)
			}
			if strings.Contains(typedInto(p), "\r") {
				t.Fatal("submitted despite refusal")
			}
			got, _ := boxState(p)
			switch reason {
			case "occupied":
				if got != "second" || p.stashed != "mi" {
					t.Fatalf("box %q, stash %q", got, p.stashed)
				}
			case "concurrent":
				if got != "mix" {
					t.Fatalf("box %q", got)
				}
			}
		})
	}
}

func TestUnreadableEditorUsesClientInput(t *testing.T) {
	s, _ := hookSession(t)
	defer s.Queue.Close()
	p := &fakePTY{}
	k := s.kb
	k.Attach(p)
	send := func(want error) {
		t.Helper()
		before := typedInto(p)
		if err := k.typePrompt(t.Context(), "chat"); !errors.Is(err, want) {
			t.Fatalf("send = %v, want %v", err, want)
		}
		if want == nil {
			before += "chat\r"
		}
		if got := typedInto(p); got != before {
			t.Fatalf("typed %q, want %q", got, before)
		}
	}
	send(nil)
	if err := k.ClientTyped([]byte("mi"), p.Write); err != nil {
		t.Fatal(err)
	}
	send(provider.ErrInputInUse)
	if err := k.ClientTyped([]byte("\r"), p.Write); err != nil {
		t.Fatal(err)
	}
	s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "mi", PromptID: "p1"})
	send(nil)

	// A draft can also come from the CLI itself. Accepting a chat
	// prompt does not acknowledge the draft restored by that same Enter.
	p.echo, p.submit = true, true
	p.holding("draft")
	if err := k.typePrompt(t.Context(), "chat"); err != nil {
		t.Fatal(err)
	}
	s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "chat", PromptID: "p2", MessageID: "M2"})
	p.box = nil
	send(provider.ErrInputInUse)
}

type failChatWrite struct {
	*fakePTY
}

func (p failChatWrite) WriteWait(ctx context.Context, data []byte) error {
	if string(data) == "chat" {
		return errPTYWrite
	}
	return p.fakePTY.WriteWait(ctx, data)
}

func TestDraftRollbackOnWriteFailure(t *testing.T) {
	for _, broken := range []bool{false, true} {
		p := &fakePTY{echo: true, submit: true}
		p.holding("one\ntwo")
		k := newKeyboard(fastTyping())
		k.Attach(failChatWrite{p})
		if broken {
			p.failAfter(1) // Ctrl+S succeeds, but restoring will fail.
		}
		err := k.typePrompt(t.Context(), "chat")
		if !errors.Is(err, errPTYWrite) || errors.Is(err, provider.ErrInputInUse) != broken {
			t.Fatalf("broken=%v: write failure = %v", broken, err)
		}
		if broken {
			if !k.stashUsed || p.stashed != "one\ntwo" {
				t.Fatalf("unprotected stash: %q", p.stashed)
			}
			continue
		}
		if _, left := errors.AsType[*provider.PromptLeftError](err); left || k.dirty {
			t.Fatal("restored draft marked for deletion")
		}
		if got, _ := boxState(p); got != "one\ntwo" {
			t.Fatalf("restored %q", got)
		}
	}
}
