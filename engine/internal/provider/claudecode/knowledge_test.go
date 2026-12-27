// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestBuildCommandPluginDirs is the knowledge base on the command line: one
// quoted --plugin-dir per knowledge folder, in order, after the system prompt
// and before the permission mode.
func TestBuildCommandPluginDirs(t *testing.T) {
	argv := BuildCommand(CommandConfig{
		NewSessionID:   "id",
		SystemPrompt:   "p",
		PluginDirs:     []string{"/data/knowledge/global", "/data/it's/projects/0f8e"},
		PermissionMode: koewire.PermissionModePlan,
		InitialPrompt:  "hi",
		Shell:          "/bin/sh",
	}).Argv
	want := []string{"claude", "--session-id", "id", "--append-system-prompt", "p",
		"--plugin-dir", "/data/knowledge/global", "--plugin-dir", "/data/it's/projects/0f8e",
		"--permission-mode", "plan", "--", "hi"}
	if !slices.Equal(argv, want) {
		t.Fatalf("argv =\n%q\nwant\n%q", argv, want)
	}
	if argv := BuildCommand(CommandConfig{Shell: "/bin/sh"}).Argv; slices.Contains(argv, "--plugin-dir") {
		t.Fatalf("no folders, argv = %q", argv)
	}
}

// TestOpenPassesKnowledgeDirs: the session's KnowledgeDirs reach the CLI.
func TestOpenPassesKnowledgeDirs(t *testing.T) {
	p := New(Options{Home: t.TempDir(), Shell: "/bin/sh", Executable: runnableCLI(t)})
	defer p.Close()
	for _, dirs := range [][]string{
		{"/k/global", "/k/projects/9164cba2-56c2-4688-bba5-638830f8eaba"},
		{"/k/global"},
		nil,
	} {
		s, err := p.Open(context.Background(), provider.SessionConfig{
			SessionID: "S1", Cwd: t.TempDir(), StateDir: t.TempDir(), KnowledgeDirs: dirs,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		argv := launchArgv(t, s.Launch())
		if got := strings.Count("\x00"+strings.Join(argv, "\x00")+"\x00", "\x00--plugin-dir\x00"); got != len(dirs) {
			t.Errorf("%d folders, %d --plugin-dir in %q", len(dirs), got, argv)
		}
		for _, d := range dirs {
			if !hasArgs(argv, "--plugin-dir", d) {
				t.Errorf("argv lacks %s: %q", d, argv)
			}
		}
		s.Close()
	}
}

// TestReloadKnowledgeTypesReloadSkills: the reload is /reload-skills typed
// and submitted as a prompt is, through the same queue as prompts.
func TestReloadKnowledgeTypesReloadSkills(t *testing.T) {
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping()})
	defer s.Queue.Close()
	go func() {
		for range s.Queue.Out() {
		}
	}()
	r, ok := provider.Session(s).(provider.KnowledgeReloader)
	if !ok {
		t.Fatal("the Claude Code session is no KnowledgeReloader")
	}
	pty := &fakePTY{}
	s.Attach(pty)
	if err := r.ReloadKnowledge(context.Background()); err != nil {
		t.Fatal(err)
	}
	writes, _, _ := pty.Typed()
	if len(writes) < 2 || writes[len(writes)-1] != tuihooks.KeyEnter ||
		strings.Join(writes[:len(writes)-1], "") != "/reload-skills" {
		t.Fatalf("typed %q", writes)
	}
}
