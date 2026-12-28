// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build qwen_real

package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	qsm "koecode.ai/engine/internal/testutil/fakeqwen/scriptedmodel"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/testutil/realtests"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
	"koecode.ai/enginetest"
)

// realWait is how long the real CLI may take to give one event: its
// start (a Node program) included.
const realWait = 60 * time.Second

// realStartBound is the start bound the fallback runs with: what builtin
// passes from the ACP provider's configured start timeout, kept short so
// the test does not wait the default 60 s.
const realStartBound = 10 * time.Second

// realTotal is the most the whole test may take (realtests.Tests, the
// review's budget).
const realTotal = 10 * time.Minute

// The reply the scripted model gives [text].
const realHello = "Hello from the scripted model. This answer streams in pieces."

// realCLI is the real Qwen Code CLI against the scripted model, in a home
// of its own: no account, no key, no network (sm.Offline refuses every
// connection off the machine), nothing written in the developer's ~/.qwen.
type realCLI struct {
	bin  string
	home string
	env  []string
}

// newRealCLI writes the CLI's settings for the scripted model in a home
// of the test's own, with settings added at their top level (nil: none).
func newRealCLI(t *testing.T, bin string, settings map[string]any) *realCLI {
	t.Helper()
	home := t.TempDir()
	_, _, modelEnv := qsm.New(t, home)
	if len(settings) > 0 {
		addSettings(t, filepath.Join(home, ".qwen", "settings.json"), settings)
	}
	env := slices.Concat(enginetest.HomeEnv(home), []string{defaultsVar + "=" + filepath.Join(t.TempDir(), "none.json")}, modelEnv)
	env = append(env, sm.NewOffline(t).Env()...)
	return &realCLI{bin: bin, home: home, env: env}
}

// addSettings adds settings to the top level of the settings file at path.
func addSettings(t *testing.T, path string, settings map[string]any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]any
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	for k, v := range settings {
		all[k] = v
	}
	if b, err = json.MarshalIndent(all, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := qsm.WriteFile(path, b); err != nil {
		t.Fatal(err)
	}
}

// provider is Qwen Code's provider for the CLI, on the engine's hook
// server, its start bounded by bound.
func (c *realCLI) provider(server *tuihooks.HookServer, bound time.Duration) *Provider {
	return New(Options{Executable: c.bin, Shell: "/bin/sh", Env: c.env, StartTimeout: bound,
		Server: func() (*tuihooks.HookServer, error) { return server, nil }})
}

// realSession is a session of the real CLI in its terminal, as the engine
// runs it: opened, its CLI started in the agent slot, attached, and
// started (provider.StartWatcher).
type realSession struct {
	s     *session
	agent *term.Terminal
}

func openReal(t *testing.T, d **providertest.Driver, budget *realtests.Meter, rig *providertest.Rig, p *Provider, id string, cfg provider.SessionConfig) *realSession {
	t.Helper()
	ps, err := rig.Open(p, nil, id, cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := ps.(*session)
	if *d == nil {
		*d = providertest.NewDriver(t, s, rig.Cwd, realWait)
		(*d).Budget = budget
	} else {
		(*d).S = s
		(*d).Follow(s)
	}
	agent := rig.StartAgent(s, id, "")
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the terminal shows:\n%s", strings.Join(agent.ScreenText(), "\n"))
		}
	})
	s.Attach(agent)
	if err := s.WaitStarted(testutil.Context(t, realWait)); err != nil {
		t.Fatalf("the CLI did not start: %v", err)
	}
	(*d).Next(provider.EvStarted)
	return &realSession{s: s, agent: agent}
}

// quit types /quit into the terminal, as a person ends the CLI, and waits
// for it to exit: SessionEnd ends the conversation. It counts as a prompt:
// a slash command the CLI runs.
func (r *realSession) quit(t *testing.T, d *providertest.Driver) {
	t.Helper()
	d.Budget.Prompt(t)
	// The TUI drops keys typed while it redraws (after /clear): the
	// command is typed again until its input shows it.
	typed := false
	for try := 1; try <= 5 && !typed; try++ {
		if err := r.agent.Write([]byte("/quit")); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) && !typed {
			time.Sleep(100 * time.Millisecond)
			typed = slices.ContainsFunc(r.agent.ScreenText(), func(l string) bool { return strings.Contains(l, "> /quit") })
		}
		if !typed {
			t.Logf("/quit not shown after try %d", try)
		}
	}
	if !typed {
		t.Fatalf("the TUI does not show /quit; the terminal shows:\n%s", strings.Join(r.agent.ScreenText(), "\n"))
	}
	time.Sleep(300 * time.Millisecond)
	if err := r.agent.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.agent.Done():
	case <-time.After(realWait):
		t.Fatalf("the CLI did not exit after /quit; the terminal shows:\n%s", strings.Join(r.agent.ScreenText(), "\n"))
	}
	d.Next(provider.EvEnded)
}

// replied checks the turn's events from from hold text as one response,
// not two (the dual output's assistant line and Stop's
// last_assistant_message give one reply).
func replied(t *testing.T, d *providertest.Driver, from int, text string) {
	t.Helper()
	var got []string
	for _, ev := range d.Since(from, provider.EvResponse) {
		got = append(got, ev.Text)
	}
	if len(got) != 1 || got[0] != text {
		t.Errorf("responses %q, want %q once", got, text)
	}
}

// TestRealQwenTUI runs the session against the real Qwen Code CLI
// (recordings.Version or later: $KOECODE_QWEN_BIN, or qwen on the PATH)
// in its terminal, with the scripted model B0's recordings were made with:
// no account, no quota, no network. It checks on the real CLI what the
// recordings and fakeqwen stand for (realtests.Tests): a reply; a
// permission refused, then one allowed, from the engine (the input
// file); /clear; the conversation from before it resumed by a new CLI; a
// cancel (one Ctrl+C); and, with the CLI's hooks off, the fall back to
// ACP within a short start bound, the same agent then answering over ACP.
// The subtests share their sessions, so they run in order and stop at the
// first failure. The cancel comes after the resume: a cancelled prompt
// stays in the conversation with no answer of the model's after it, and
// the scripted model would read it again with the next prompt. Its budget
// is 8 prompts and 10 minutes.
func TestRealQwenTUI(t *testing.T) {
	budget := realtests.Start(t)
	began := time.Now()
	t.Cleanup(func() {
		if took := time.Since(began); took > realTotal {
			t.Errorf("took %s, over its budget of %s", took.Round(time.Second), realTotal)
		} else {
			t.Logf("took %s of its %s", took.Round(time.Second), realTotal)
		}
	})
	qsm.Isolate(t)
	bin := qsm.Binary(t)
	server := hooktest.StartServer(t)
	cli := newRealCLI(t, bin, nil)
	p := cli.provider(server, realWait)
	rig := providertest.NewRig(t)
	var d *providertest.Driver
	var r *realSession
	var first string

	steps := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"text", func(t *testing.T) {
			r = openReal(t, &d, budget, rig, p, "s1", provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault})
			first = r.s.AgentSessionID()
			from := d.Turn("[text] Say hello.")
			replied(t, d, from, realHello)
		}},
		{"permission refused", func(t *testing.T) {
			refuseShell(t, d)
		}},
		{"permission allowed", func(t *testing.T) {
			from := d.Mark()
			d.Prompt("[run] Create the marker file.")
			ev := d.Next(provider.EvPermissionRequested)
			// «Always» is not Qwen Code's to give from the input file.
			err := r.s.AnswerPermission(testutil.Context(t, realWait), provider.PermissionAnswer{ToolUseID: ev.ToolUseID, Granted: true, Always: true})
			if !errors.Is(err, provider.ErrInvalidAnswer) {
				t.Errorf("always: %v, want ErrInvalidAnswer", err)
			}
			d.Answer(ev, true, false)
			d.Next(provider.EvProcessingFinished)
			if !d.Ran(from, qsm.ShellTool) || !d.Exists("koe-marker.txt") {
				t.Fatalf("the allowed command did not run: %s", d.Kinds())
			}
		}},
		{"clear", func(t *testing.T) {
			d.Prompt("/clear")
			if ended := d.Next(provider.EvEnded); !ended.Restart || ended.Reason != "clear" {
				t.Errorf("end %+v, want a restart for clear", ended)
			}
			if started := d.Next(provider.EvStarted); started.AgentSessionID == "" || started.AgentSessionID == first {
				t.Errorf("new conversation %q after %q", started.AgentSessionID, first)
			}
			r.quit(t, d)
		}},
		{"resume", func(t *testing.T) {
			r = openReal(t, &d, budget, rig, p, "s2", provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault, AgentSessionID: first})
			if got := r.s.AgentSessionID(); got != first {
				t.Errorf("resumed %q, want %q", got, first)
			}
			from := d.Turn("[text] Say hello again.")
			replied(t, d, from, realHello)
		}},
		{"cancel", func(t *testing.T) {
			d.Prompt("[slow] Count.")
			d.Next(provider.EvProcessingStarted)
			if err := r.s.Cancel(testutil.Context(t, realWait)); err != nil {
				t.Fatal(err)
			}
			d.Next(provider.EvTurnInterrupted)
			if r.agent.Ended() {
				t.Fatal("the CLI exited after the engine's Ctrl+C")
			}
			if err := r.s.Cancel(testutil.Context(t, realWait)); !errors.Is(err, provider.ErrNoTurn) {
				t.Errorf("a cancel at rest: %v, want ErrNoTurn", err)
			}
		}},
		{"fallback to ACP with the hooks off", func(t *testing.T) {
			realFallback(t, budget, bin, server)
		}},
	}
	for _, step := range steps {
		if !t.Run(step.name, step.run) {
			return
		}
	}
}

// realFallback: with the CLI's hooks off (disableAllHooks in its user
// settings) no SessionStart reaches the engine, so the start bound ends
// the terminal's start with a FallbackError. Then, as the session manager
// does, the terminal is stopped and the session opened once more with
// StartFallback: the ACP provider opens the same agent over ACP (qwen
// --acp), remembers the failure (TerminalFailed) and says why in a status
// line, and the agent answers there.
func realFallback(t *testing.T, budget *realtests.Meter, bin string, server *tuihooks.HookServer) {
	cli := newRealCLI(t, bin, map[string]any{"disableAllHooks": true})
	var mu sync.Mutex
	var failed []koewire.Text
	a := acp.New(acp.Options{
		Agents: func(_ context.Context, id string) (acp.Agent, error) {
			return acp.Agent{ID: id, Name: Name, Command: bin, Args: []string{"--acp"}}, nil
		},
		Shell: "/bin/sh", Env: cli.env, StartTimeout: realStartBound,
		Terminal: func(_ context.Context, id string) (acp.TerminalChoice, bool) {
			return acp.TerminalChoice{Exe: bin, Terminal: acp.Terminal{
				Open: func(ctx context.Context, cfg provider.SessionConfig, h provider.Host, exe string) (provider.Session, error) {
					q := cli.provider(server, realStartBound)
					q.opts.Executable = exe
					return q.Open(ctx, cfg, h)
				}}}, id == "qwen"
		},
		TerminalFailed: func(_ context.Context, id string, reason koewire.Text) {
			mu.Lock()
			failed = append(failed, reason)
			mu.Unlock()
		},
	})
	t.Cleanup(func() { _ = a.Close() })
	rig := providertest.NewRig(t)
	cfg := provider.SessionConfig{Agent: "qwen", PermissionMode: koewire.PermissionModeDefault}

	ps, err := rig.Open(a, nil, "f1", cfg)
	if err != nil {
		t.Fatal(err)
	}
	tui, ok := ps.(*session)
	if !ok {
		t.Fatalf("opened %T, want Qwen Code's terminal", ps)
	}
	go func() {
		for range tui.Events() {
		}
	}()
	tui.Attach(rig.StartAgent(tui, "f1", ""))
	start := time.Now()
	err = tui.WaitStarted(testutil.Context(t, realWait))
	var fe *provider.FallbackError
	if !errors.As(err, &fe) || fe.Reason.Code != texts.CodeAgentTerminalUnavailable {
		t.Fatalf("start with the hooks off: %v, want a FallbackError by the start bound", err)
	}
	if took := time.Since(start); took > realStartBound+5*time.Second {
		t.Errorf("the fallback took %s, bound %s", took.Round(time.Second), realStartBound)
	}
	_ = rig.Procs.For(host.SessionOwner("f1")).Close(string(term.SlotAgent))
	_ = tui.Close()

	cfg.StartFallback = fe
	ps, err = rig.Open(a, nil, "f2", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ps.(*session); ok {
		t.Fatal("the fallback opened the terminal again")
	}
	d := providertest.NewDriver(t, ps, rig.Cwd, realWait)
	d.Budget = budget
	from := d.Turn("[text] Say hello.")
	var lines []koewire.Text
	for _, ev := range d.Since(0, provider.EvNotification) {
		if ev.Source == provider.StatusLineSource {
			lines = append(lines, ev.Error)
		}
	}
	if len(lines) != 1 || !reflect.DeepEqual(lines[0], fe.Reason) {
		t.Errorf("status lines %+v, want %+v", lines, fe.Reason)
	}
	if len(d.Since(from, provider.EvResponse)) == 0 {
		t.Errorf("no answer over ACP: %s", d.Kinds())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(failed) != 1 || !reflect.DeepEqual(failed[0], fe.Reason) {
		t.Errorf("remembered %+v, want %+v", failed, fe.Reason)
	}
}

// TestRealQwenAuto checks the manual fallback when the scripted model
// cannot supply a classifier verdict.
func TestRealQwenAuto(t *testing.T) {
	budget := realtests.Start(t)
	qsm.Isolate(t)
	cli := newRealCLI(t, qsm.Binary(t), nil)
	rig := providertest.NewRig(t)
	var d *providertest.Driver
	openReal(t, &d, budget, rig, cli.provider(hooktest.StartServer(t), realWait), "auto", provider.SessionConfig{PermissionMode: koewire.PermissionModeAutoMode})
	refuseShell(t, d)
}

func refuseShell(t *testing.T, d *providertest.Driver) {
	t.Helper()
	d.Prompt("[run] Create the marker file.")
	ev := d.Next(provider.EvPermissionRequested)
	if ev.Tool != qsm.ShellTool || ev.ToolUseID == "" {
		t.Fatalf("request %+v, want %s's with its call", ev, qsm.ShellTool)
	}
	d.Answer(ev, false, false)
	d.Next(provider.EvTurnInterrupted)
	if d.Exists("koe-marker.txt") {
		t.Fatal("the refused command ran")
	}
}

func TestRealQwenMissingResume(t *testing.T) {
	realtests.Start(t)
	qsm.Isolate(t)
	cli := newRealCLI(t, qsm.Binary(t), nil)
	rig := providertest.NewRig(t)
	ps, err := rig.Open(cli.provider(hooktest.StartServer(t), realStartBound), nil, "missing", provider.SessionConfig{AgentSessionID: "a2bbcb15-dd2b-45ae-8259-07b793b3c184", PermissionMode: koewire.PermissionModeDefault})
	if err != nil {
		t.Fatal(err)
	}
	s := ps.(*session)
	go func() {
		for range s.Events() {
		}
	}()
	s.Attach(rig.StartAgent(s, "missing", ""))
	err = s.WaitStarted(testutil.Context(t, realWait))
	var fe *provider.FallbackError
	if !errors.As(err, &fe) || fe.Reason.Code != texts.CodeAgentTerminalUnavailable {
		t.Fatalf("missing resume: %v", err)
	}
}
