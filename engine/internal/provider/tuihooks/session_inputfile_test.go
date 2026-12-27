// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/termtest"
)

// inputFileProfile is a profile of an agent reached on its input file:
// prompts and answers there, requests paired by id, each session in a
// folder of its own.
func inputFileProfile() *Profile {
	return &Profile{
		App:            "test-agent",
		AtRest:         []string{term.StatusIdle},
		Hooks:          HookInstall{Dir: "test-sessions", File: "settings.json"},
		UnpairedPrefix: "test-request-",
		Requests:       PairByCallID,
		Prompt:         ChannelInputFile,
		Permission:     ChannelInputFile,
		Cancel:         ChannelTerminal,
		Questions:      QuestionsEngine,
		Files:          SessionFiles{Input: "input.jsonl"},
		Input:          InputCommands{Submit: "submit", Answer: "answer"},
	}
}

// inputFileRig is a started session of inputFileProfile, attached to a
// fake terminal, with what its launch was given.
type inputFileRig struct {
	s      *Session
	pty    *termtest.FakePTY
	in     LaunchInput
	folder string
	evs    <-chan []provider.Event
}

func newInputFileRig(t *testing.T, p *Profile) *inputFileRig {
	t.Helper()
	r := &inputFileRig{pty: &termtest.FakePTY{}}
	p.Launch = func(in LaunchInput) (term.Spec, error) {
		r.in = in
		return term.Spec{Path: "agent"}, nil
	}
	cfg := provider.SessionConfig{SessionID: "S", StateDir: t.TempDir(), Cwd: t.TempDir()}
	r.s = NewSession(p, cfg, SessionOptions{Keyboard: NewKeyboard(fastTyping(), nil)})
	hooks := func(string) ([]byte, error) { return []byte(`{"hooks":{}}`), nil }
	if err := r.s.Start(startTestServer(t), "a", nil, hooks, LaunchInput{New: "a"}); err != nil {
		t.Fatal(err)
	}
	r.folder = p.Hooks.Folder(cfg.StateDir, cfg.SessionID)
	r.s.Attach(r.pty)
	r.evs = drain(r.s)
	return r
}

// lines are the input file's lines.
func (r *inputFileRig) lines(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(r.in.InputFile)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// open opens request ref about the call callID of the running turn.
func (r *inputFileRig) open(callID, ref string) {
	r.s.OnHook(HookEvent{HookEventName: "PreToolUse", SessionID: "a", ToolName: "run_shell_command", ToolCallID: callID,
		ToolUseID: "cli-" + callID, ToolInput: []byte(`{"command":"ls"}`), PromptID: "p1"})
	r.s.PermissionAsked(callID, ref, false)
}

// A session whose profile sends prompts and answers on the input file
// makes it, 0600, in its own folder (0700) before the launch, which is
// told its path. A prompt is written as the Submit command only while no
// turn runs or was asked for (else provider.ErrBusy, nothing written); a
// command opens none by itself. Answers name each request by the agent's
// own id: two open requests are answered each by its own, in any order,
// never one for the other; a request answered once, or by the terminal
// first, is provider.ErrNotPending, and an answer the file cannot carry
// provider.ErrInvalidAnswer, neither writing anything. Nothing reaches
// the terminal. Close removes the folder, and the file takes no more.
func TestSessionInputFile(t *testing.T) {
	r := newInputFileRig(t, inputFileProfile())
	s, ctx := r.s, context.Background()
	if want := filepath.Join(r.folder, "input.jsonl"); r.in.InputFile != want {
		t.Fatalf("the launch's input file %q, want %q", r.in.InputFile, want)
	}
	if runtime.GOOS != "windows" {
		for path, mode := range map[string]os.FileMode{r.in.InputFile: 0o600, r.folder: 0o700 | os.ModeDir} {
			if fi, err := os.Stat(path); err != nil || fi.Mode() != mode {
				t.Fatalf("%s: %v %v, want %v", path, fi.Mode(), err, mode)
			}
		}
	}

	if err := s.SendPrompt(ctx, provider.Prompt{Text: "hola"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "otra", NewTurn: true}); !errors.Is(err, provider.ErrBusy) {
		t.Fatalf("a prompt before the first one's turn started: %v", err)
	}
	s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "hola", PromptID: "p1"})
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "otra"}); !errors.Is(err, provider.ErrBusy) {
		t.Fatalf("a prompt in a turn: %v", err)
	}
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "  "}); !errors.Is(err, ErrEmptyPrompt) {
		t.Fatalf("an empty prompt: %v", err)
	}

	r.open("call_1", "r1")
	r.open("call_2", "r2")
	for _, a := range []provider.PermissionAnswer{
		{ToolUseID: "call_1", Granted: true, Always: true},
		{ToolUseID: "call_1", Option: new(int)},
	} {
		if err := s.AnswerPermission(ctx, a); !errors.Is(err, provider.ErrInvalidAnswer) {
			t.Fatalf("answer %+v: %v", a, err)
		}
	}
	// The newer one first: each answer names its own request.
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "call_2"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "call_2", Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("a second answer to the same request: %v", err)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "call_1", Granted: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "call_9", Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("an answer to a request never opened: %v", err)
	}

	// The terminal answers the third request first: its call runs.
	r.open("call_3", "r3")
	s.OnHook(HookEvent{HookEventName: "PostToolUse", SessionID: "a", ToolName: "run_shell_command", ToolCallID: "call_3", PromptID: "p1"})
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "call_3", Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("an answer to a request the terminal answered: %v", err)
	}

	s.OnHook(HookEvent{HookEventName: "Stop", SessionID: "a", PromptID: "p1"})
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "/clear"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "tras /clear"}); err != nil {
		t.Fatalf("a prompt after a command: %v", err)
	}
	s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "tras /clear", PromptID: "p2"})
	s.OnHook(HookEvent{HookEventName: "Stop", SessionID: "a", PromptID: "p2"})

	want := []string{
		`{"type":"submit","text":"hola"}`,
		`{"type":"answer","request_id":"r2","allowed":false}`,
		`{"type":"answer","request_id":"r1","allowed":true}`,
		`{"type":"submit","text":"/clear"}`,
		`{"type":"submit","text":"tras /clear"}`,
	}
	if got := r.lines(t); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("input file\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if writes, _, _ := r.pty.Typed(); len(writes) != 0 {
		t.Errorf("typed %q in the terminal", writes)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.folder); !os.IsNotExist(err) {
		t.Errorf("the session's folder is still there: %v", err)
	}
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "tarde"}); !errors.Is(err, ErrInputFileClosed) {
		t.Errorf("a prompt after Close: %v", err)
	}
}

// The turn the gate follows ends with every end of the main thread's turn
// (Stop, StopFailure, TurnInterrupted) and with the conversation
// (SessionEnd), not with a subagent's, and a late UserPromptSubmit of an
// ended turn opens none.
func TestSessionInputFileTurnEnds(t *testing.T) {
	r := newInputFileRig(t, inputFileProfile())
	s, ctx := r.s, context.Background()
	defer s.Close()
	for i, end := range []func(){
		func() { s.OnHook(HookEvent{HookEventName: "Stop", SessionID: "a", PromptID: "p0"}) },
		func() { s.OnHook(HookEvent{HookEventName: "StopFailure", SessionID: "a", PromptID: "p1", Error: "x"}) },
		func() { s.TurnInterrupted("p2", true, nil) },
		func() { s.OnHook(HookEvent{HookEventName: "SessionEnd", SessionID: "a", Reason: "clear"}) },
	} {
		id := string(rune('0' + i))
		if err := s.SendPrompt(ctx, provider.Prompt{Text: "prompt " + id}); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "prompt " + id, PromptID: "p" + id})
		s.OnHook(HookEvent{HookEventName: "Stop", SessionID: "a", AgentID: "sub", PromptID: "p" + id})
		if !s.Gate.Running() {
			t.Fatalf("%d: a subagent's Stop ended the main thread's turn", i)
		}
		end()
		if s.Gate.Running() {
			t.Fatalf("%d: the turn did not end", i)
		}
	}
	s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "late", PromptID: "p0"})
	if s.Gate.Running() {
		t.Fatal("a late hook of an ended turn opened one")
	}
}

// A session whose files cannot be made never starts and leaves nothing:
// no folder of its own, or no name for its input file.
func TestSessionInputFileRefused(t *testing.T) {
	for name, change := range map[string]func(*Profile){
		"no folder":  func(p *Profile) { p.Hooks.File = "" },
		"no name":    func(p *Profile) { p.Files.Input = "" },
		"a path":     func(p *Profile) { p.Files.Input = "../input.jsonl" },
		"hook file":  func(p *Profile) { p.Files.Input = p.Hooks.File },
		"no command": func(p *Profile) { p.Input.Answer = "" },
	} {
		p := inputFileProfile()
		change(p)
		p.Launch = func(LaunchInput) (term.Spec, error) { return term.Spec{Path: "agent"}, nil }
		cfg := provider.SessionConfig{SessionID: "S", StateDir: t.TempDir()}
		s := NewSession(p, cfg, SessionOptions{})
		hooks := func(string) ([]byte, error) { return []byte(`{}`), nil }
		if err := s.Start(startTestServer(t), "a", nil, hooks, LaunchInput{New: "a"}); err == nil {
			t.Fatalf("%s: started", name)
		}
		entries, _ := os.ReadDir(filepath.Join(cfg.StateDir, p.Hooks.Dir))
		var left bytes.Buffer
		for _, e := range entries {
			left.WriteString(e.Name() + " ")
		}
		if left.Len() != 0 {
			t.Errorf("%s: left %s", name, left.String())
		}
	}
}

// cancelProfile is inputFileProfile with Ctrl+C as its cancel key.
func cancelProfile() *Profile {
	p := inputFileProfile()
	p.Keys.Cancel = "\x03"
	return p
}

// pressed are the cancel keys the terminal got; it got nothing else.
func (r *inputFileRig) pressed(t *testing.T) int {
	t.Helper()
	writes, _, _ := r.pty.Typed()
	for _, w := range writes {
		if w != "\x03" {
			t.Fatalf("typed %q, want only Ctrl+C", writes)
		}
	}
	return len(writes)
}

// With a cancel key, the session presses it itself: once per cancel, only
// while the main thread runs a turn (none while idle, nor for a prompt
// sent whose turn has not started: provider.ErrNoTurn), and a repeat
// within a second of the press is that same cancel, which presses nothing.
// The press is told to the extension (CancelSent) until the turn ends.
// Nothing but the key reaches the terminal, and many cancels at once
// press it once.
func TestSessionCancelKey(t *testing.T) {
	r := newInputFileRig(t, cancelProfile())
	s, ctx := r.s, context.Background()
	defer s.Close()
	clock := time.Unix(1000, 0)
	s.now = func() time.Time { return clock }

	if err := s.Cancel(ctx); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("a cancel while idle: %v", err)
	}
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "hola"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("a cancel before the prompt's turn started: %v", err)
	}
	if n := r.pressed(t); n != 0 {
		t.Fatalf("%d presses with no turn", n)
	}

	s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "hola", PromptID: "p1"})
	if s.Gate.CancelSent() {
		t.Fatal("a cancel told before any")
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() { errs <- s.Cancel(ctx) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := r.pressed(t); n != 1 {
		t.Fatalf("%d presses for one cancel", n)
	}
	if !s.Gate.CancelSent() {
		t.Fatal("the press is not told")
	}
	clock = clock.Add(CancelRepeat - time.Millisecond)
	if err := s.Cancel(ctx); err != nil || r.pressed(t) != 1 {
		t.Fatalf("a repeat within a second: %v, %d presses", err, r.pressed(t))
	}
	// A second later the turn still runs: the cancel is pressed again.
	clock = clock.Add(time.Millisecond)
	if err := s.Cancel(ctx); err != nil || r.pressed(t) != 2 {
		t.Fatalf("a cancel a second later: %v, %d presses", err, r.pressed(t))
	}

	s.OnHook(HookEvent{HookEventName: "Stop", SessionID: "a", PromptID: "p1"})
	if s.Gate.CancelSent() {
		t.Fatal("the press is told after its turn")
	}
	if err := s.Cancel(ctx); !errors.Is(err, provider.ErrNoTurn) || r.pressed(t) != 2 {
		t.Fatalf("a cancel after the turn: %v, %d presses", err, r.pressed(t))
	}
}

// A cancel of a new turn within a second of the press that cancelled the
// one before waits out the second: two presses never come closer.
func TestSessionCancelKeyNextTurn(t *testing.T) {
	r := newInputFileRig(t, cancelProfile())
	s, ctx := r.s, context.Background()
	defer s.Close()
	for i, id := range []string{"p1", "p2"} {
		s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "hola", PromptID: id})
		if err := s.Cancel(ctx); err != nil {
			t.Fatal(err)
		}
		if n := r.pressed(t); n != i+1 {
			t.Fatalf("turn %s: %d presses", id, n)
		}
		s.TurnInterrupted(id, false, nil)
	}
	_, times, _ := r.pty.Typed()
	if gap := times[1].Sub(times[0]); gap < CancelRepeat {
		t.Fatalf("two presses %v apart", gap)
	}
}

// A profile with no cancel key leaves the cancel to its extension, which
// has none here (ErrNoChannel): the session presses nothing.
func TestSessionCancelWithoutKey(t *testing.T) {
	r := newInputFileRig(t, inputFileProfile())
	defer r.s.Close()
	r.s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "hola", PromptID: "p1"})
	if err := r.s.Cancel(context.Background()); !errors.Is(err, ErrNoChannel) || r.pressed(t) != 0 {
		t.Fatalf("cancel: %v", err)
	}
}
