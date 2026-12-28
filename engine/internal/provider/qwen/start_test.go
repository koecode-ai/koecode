// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/provider/tuihooks"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/fakeqwen/script"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
	"koecode.ai/enginetest"
)

// TestWaitStarted: a session in Qwen Code's terminal has started once the
// CLI's first SessionStart came; a CLI that ends before it (one that
// refused an option) or that sends none within the start bound (its hooks
// never reach the engine) is a *provider.FallbackError with the same
// notice, so the engine opens the conversation through ACP. The engine's
// own context ending is not a fallback. A session in the terminal
// announces the agent terminal's capabilities.
func TestWaitStarted(t *testing.T) {
	server := hooktest.StartServer(t)
	open := func(t *testing.T, exe string, bound time.Duration, env ...string) *session {
		t.Helper()
		p := New(Options{Executable: exe, Shell: "/bin/sh", Typing: fastTyping(), StartTimeout: bound,
			Server: func() (*tuihooks.HookServer, error) { return server, nil },
			Env:    slices.Concat(enginetest.HomeEnv(t.TempDir()), []string{defaultsVar + "=" + filepath.Join(t.TempDir(), "none.json")}, env)})
		r := providertest.NewRig(t)
		ps, err := r.Open(p, nil, "s1", provider.SessionConfig{})
		if err != nil {
			t.Fatal(err)
		}
		s := ps.(*session)
		events := providertest.NewEventLog(t, 10*time.Second)
		events.Follow(s)
		s.Attach(r.StartAgent(s, "s1", ""))
		return s
	}
	// cli is a CLI that does s instead of Qwen Code's start.
	cli := func(t *testing.T, s fakecli.Spec) string {
		t.Helper()
		return fakecli.Write(t, filepath.Join(t.TempDir(), "qwen"), s)
	}

	t.Run("started", func(t *testing.T) {
		s := fakeQwenSession(t, open)
		if err := s.WaitStarted(t.Context()); err != nil {
			t.Fatalf("WaitStarted: %v", err)
		}
		if got := s.OpenedCapabilities(); !slices.Contains(got, koewire.ProviderCapabilityAgentTerminal) ||
			!slices.Contains(got, koewire.ProviderCapabilityHooks) {
			t.Fatalf("OpenedCapabilities %q", got)
		}
	})
	t.Run("ended before its start", func(t *testing.T) {
		s := open(t, cli(t, fakecli.Spec{Stderr: "error: unknown option\n", Exit: 1}), time.Minute)
		err := s.WaitStarted(t.Context())
		var fe *provider.FallbackError
		if !errors.As(err, &fe) || errors.Is(fe, context.DeadlineExceeded) || fe.Reason.Code != texts.CodeAgentTerminalUnavailable {
			t.Fatalf("WaitStarted: %v, want a terminal fallback notice", err)
		}
	})
	t.Run("no SessionStart within the bound", func(t *testing.T) {
		s := open(t, cli(t, fakecli.Spec{SleepMS: 30_000}), 200*time.Millisecond)
		start := time.Now()
		err := s.WaitStarted(t.Context())
		var fe *provider.FallbackError
		if !errors.As(err, &fe) || !errors.Is(fe, context.DeadlineExceeded) || fe.Reason.Code != texts.CodeAgentTerminalUnavailable {
			t.Fatalf("WaitStarted: %v, want a terminal fallback notice", err)
		}
		if took := time.Since(start); took > 10*time.Second {
			t.Fatalf("WaitStarted took %v with a bound of 200ms", took)
		}
	})
	t.Run("the engine's context ends", func(t *testing.T) {
		s := open(t, cli(t, fakecli.Spec{SleepMS: 30_000}), time.Minute)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := s.WaitStarted(ctx)
		var fe *provider.FallbackError
		if errors.As(err, &fe) || !errors.Is(err, context.Canceled) {
			t.Fatalf("WaitStarted: %v, want the context's error", err)
		}
	})
}

// fakeQwenSession is a session on fakeqwen replaying the text recording.
func fakeQwenSession(t *testing.T, open func(*testing.T, string, time.Duration, ...string) *session) *session {
	t.Helper()
	return open(t, script.Build(t), time.Minute, script.EnvRecording+"=text", script.EnvInputPoll+"=20ms",
		script.EnvLog+"="+filepath.Join(t.TempDir(), "fake.log"))
}
