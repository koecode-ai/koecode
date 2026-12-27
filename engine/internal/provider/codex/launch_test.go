// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
)

// emptyTemp points the system's temporary folder (TMPDIR) at a new folder
// of the test's own and returns a check that nothing is in it.
func emptyTemp(t *testing.T) func(when string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", dir)
	return func(when string) {
		t.Helper()
		if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
			t.Fatalf("%s, the temporary folder holds %v (%v), want nothing", when, left, err)
		}
	}
}

// The agent terminal runs the TUI on the session's thread as soon as the
// session has it, before any turn: the app-server rejoins a running
// thread, turns or not (attach.go). A turn changes nothing in the launch
// and announces nothing (no EvLaunchChanged), and a thread resumed by a
// new server has its TUI at once too. Nothing goes in the temporary
// folder.
func TestLaunchBeforeFirstTurn(t *testing.T) {
	r := newRig(t, "")
	empty := emptyTemp(t)
	s := r.mustOpen("s1", provider.SessionConfig{})
	thread := providertest.NextEvent(t, s).AgentSessionID
	empty("once the session opened")

	// The engine's attach-agent (this test binary), never a shell, runs
	// the TUI on the server and the thread.
	self, _ := selfcmd.Path()
	want := []string{"attach-agent", "--agent", "Codex", "--", script.Build(t),
		"-c", "tui.keymap.global.open_agents=[]", "-c", "check_for_update_on_startup=false",
		"resume", "--remote", s.srv.ep.url, "--remote-auth-token-env", tokenEnv, "--", thread}
	ready := func(when string) {
		t.Helper()
		l := s.Launch()
		if l.Terminal != provider.TerminalOnDemand || l.Waiting != "" || l.Command.Path != self || !slices.Equal(l.Command.Args, want) {
			t.Fatalf("launch %s: %v %q %v, want the TUI on %s", when, l.Terminal, l.Waiting, l.Command.Args, thread)
		}
	}
	ready("before the first turn")

	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "first"}); err != nil {
		t.Fatal(err)
	}
	if evs := until(t, s, provider.EvProcessingFinished); len(ofKind(evs, provider.EvLaunchChanged)) != 0 {
		t.Fatalf("the first turn announced a launch change: %v", kinds(evs))
	}
	ready("after the first turn")
	empty("after the turn")
	_ = s.Close()
	empty("once the session closed")

	s2 := r.mustOpen("s2", provider.SessionConfig{AgentSessionID: thread})
	if ev := providertest.NextEvent(t, s2); ev.Kind != provider.EvStarted || ev.Source != provider.SourceResume {
		t.Fatalf("the resumed session's first event %+v, want EvStarted from resume", ev)
	}
	if l := s2.Launch(); l.Waiting != "" || l.Command.Path == "" || l.Command.Args[len(l.Command.Args)-1] != thread {
		t.Fatalf("launch of a resumed thread: %q %v, want the TUI at once", l.Waiting, l.Command.Args)
	}
	empty("once the resumed session opened")
}
