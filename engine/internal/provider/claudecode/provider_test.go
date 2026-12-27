// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestProviderOpen(t *testing.T) {
	home, state, cwd := t.TempDir(), t.TempDir(), t.TempDir()
	exe := runnableCLI(t)
	p := New(Options{Home: home, Shell: "/bin/sh", Executable: exe})
	defer p.Close()
	if p.Kind() != koewire.AgentProviderClaudeCode || len(p.Capabilities()) == 0 {
		t.Fatal("kind/capabilities")
	}
	ctx := context.Background()

	// New conversation: an id is assigned and passed with --session-id,
	// the default system prompt and the first prompt go on the line.
	s, err := p.Open(ctx, provider.SessionConfig{
		SessionID: "S1", Cwd: cwd, Name: "Demo", StateDir: state,
		PermissionMode: koewire.PermissionModeAcceptEdits, InitialPrompt: "hola",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	l := s.Launch()
	argv := launchArgv(t, l)
	id := s.AgentSessionID()
	// On Unix the login shell runs the CLI; Windows starts it itself.
	// It runs in the folder as the engine names it (folderkey.Resolved).
	if l.Terminal != provider.TerminalAlways || runtime.GOOS != "windows" && l.Command.Path != "/bin/sh" || l.Command.Dir != folderkey.Resolved(cwd) || len(id) != 36 {
		t.Fatalf("launch = %+v id %q", l, id)
	}
	if argv[0] != exe || !hasArgs(argv, "--session-id", id) || !hasArgs(argv, "--name", "Demo") ||
		!hasArgs(argv, "--settings", SettingsPath(state, "S1")) || !hasArgs(argv, "--permission-mode", "acceptEdits") ||
		!slices.Equal(argv[len(argv)-2:], []string{"--", "hola"}) ||
		!slices.ContainsFunc(argv, func(a string) bool {
			return strings.Contains(a, "Always respond in the language the user writes or speaks to you in.")
		}) {
		t.Errorf("argv %q", argv)
	}
	data, err := os.ReadFile(SettingsPath(state, "S1"))
	if err != nil {
		t.Fatal(err)
	}
	url := data[strings.Index(string(data), "http://"):]
	url = url[:strings.IndexByte(string(url), '"')]

	// A hook of the session reaches Events, in order.
	hooktest.Post(t, string(url), hooktest.Hook("SessionStart", id, "source", "startup"))
	hooktest.Post(t, string(url), hooktest.Hook("Stop", "someone-else"))
	hooktest.Post(t, string(url), hooktest.Hook("Stop", id))
	for _, want := range []string{"SessionStart", "Stop"} {
		select {
		case ev := <-s.Events():
			if ev.HookName != want || ev.AgentSessionID != id || len(ev.Raw) == 0 {
				t.Fatalf("event = %+v", ev)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s event", want)
		}
	}
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "x"}); !errors.Is(err, tuihooks.ErrNoPTY) {
		t.Fatalf("SendPrompt = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, ok := <-s.Events(); ok {
		t.Fatal("events not closed")
	}
	if _, err := os.Stat(SettingsPath(state, "S1")); !os.IsNotExist(err) {
		t.Fatal("settings file left behind")
	}
	resp, err := http.Post(string(url), "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("closed session's route = %d", resp.StatusCode)
	}

	// Resume: the transcript exists, so --resume; no first prompt, the
	// given system prompt replaces the default.
	tp := TranscriptPath(home, cwd, "abc")
	if err := os.MkdirAll(filepath.Dir(tp), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tp, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, err := p.Open(ctx, provider.SessionConfig{SessionID: "S2", Cwd: cwd, AgentSessionID: "abc",
		StateDir: state, SystemPrompt: "custom", InitialPrompt: "ignored"}, provider.AllowAll{})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if argv := launchArgv(t, s2.Launch()); !slices.Equal(argv, []string{exe, "--resume", "abc", "--settings", SettingsPath(state, "S2"), "--append-system-prompt", "custom"}) {
		t.Fatalf("resume argv = %q", argv)
	}

	// An id with no transcript starts fresh with that id.
	s3, err := p.Open(ctx, provider.SessionConfig{SessionID: "S3", Cwd: cwd, AgentSessionID: "def", StateDir: state}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s3.Close()
	if argv := launchArgv(t, s3.Launch()); !hasArgs(argv, "--session-id", "def") {
		t.Fatalf("fresh argv = %q", argv)
	}

	if _, err := p.Open(ctx, provider.SessionConfig{SessionID: "S4"}, nil); err == nil {
		t.Fatal("open without state dir")
	}
}
