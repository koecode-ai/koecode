// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// Claude Code's profile: its hooks in the --settings file, SessionStart
// and SessionEnd from the command hook, its event table, its reports, its
// requests paired by content and the person reached in its terminal; its
// launch names the session's hook file and gives the first prompt only to
// a new conversation.
func TestClaudeProfile(t *testing.T) {
	p := claudeProfile()
	if p.App != claudeApp || !slices.Equal(p.AtRest, claudeAtRest) || !p.WentOnGrants {
		t.Errorf("profile = %q %v %v", p.App, p.AtRest, p.WentOnGrants)
	}
	if p.Hooks.Option != "--settings" || p.Hooks.Timeout != 5 ||
		!slices.Equal(p.Hooks.CommandOnly, []string{"SessionStart", "SessionEnd"}) {
		t.Errorf("hooks = %+v", p.Hooks)
	}
	if !slices.Equal(p.Events, HookEvents) {
		t.Errorf("events = %v", p.Events)
	}
	if p.Requests != tuihooks.PairByContent || p.Prompt != tuihooks.ChannelTerminal || p.Permission != tuihooks.ChannelTerminal ||
		p.Cancel != tuihooks.ChannelTerminal || p.Questions != tuihooks.QuestionsOwnTool {
		t.Errorf("channels = %+v %v %v %v %v", p.Requests, p.Prompt, p.Permission, p.Cancel, p.Questions)
	}
	cfg := provider.SessionConfig{SessionID: "S1", Cwd: t.TempDir(), InitialPrompt: "hello"}
	in := tuihooks.LaunchInput{Config: cfg, New: "N1", HookFile: "/state/S1.json", Shell: "/bin/sh", Executable: "/opt/claude"}
	spec, err := p.Launch(in)
	if err != nil {
		t.Fatal(err)
	}
	argv := launchArgv(t, provider.Launch{Command: spec})
	// The CLI runs in the folder as the engine names it, links resolved
	// (t.TempDir is under a link on macOS), as it keys the folder by it.
	if spec.Label != "S1" || spec.Dir != folderkey.Resolved(cfg.Cwd) || !hasArgs(argv, "--session-id", "N1") ||
		!hasArgs(argv, "--settings", "/state/S1.json") || !hasArgs(argv, "--", "hello") {
		t.Errorf("new: %s %v", spec.Label, argv)
	}
	in.Resume = "R1"
	if spec, err = p.Launch(in); err != nil {
		t.Fatal(err)
	}
	argv = launchArgv(t, provider.Launch{Command: spec})
	if !hasArgs(argv, "--resume", "R1") || slices.Contains(argv, "--session-id") || slices.Contains(argv, "hello") {
		t.Errorf("resumed: %v", argv)
	}
}
