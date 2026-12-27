// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// project is a session folder with a subfolder, and a link inside it that
// leads outside.
func project(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "app", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPathInside(t *testing.T) {
	dir := project(t)
	for path, want := range map[string]bool{
		dir:                                 true,
		filepath.Join(dir, "app", "new.go"): true,
		filepath.Join(dir, "missing", "x"):  true,
		filepath.Join(dir, "out"):           false,
		filepath.Join(dir, "out", "x"):      false,
		filepath.Dir(dir):                   false,
		dir + "-other":                      false,
		"relative":                          false,
	} {
		if got := PathInside(dir, path); got != want {
			t.Errorf("PathInside(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestKoeCodeReadOnly(t *testing.T) {
	for _, tool := range []string{"list_tasks", "get_plan", "list_processes", "get_process_output", "list_decisions", "get_editor_state"} {
		if !KoeCodeToolAllowed(KoeCodeToolPrefix+tool, false) {
			t.Errorf("%s asks", tool)
		}
	}
	for _, tool := range []string{"start_process", "delete_session", "knowledge"} {
		if KoeCodeToolAllowed(KoeCodeToolPrefix+tool, false) {
			t.Errorf("%s is allowed", tool)
		}
	}
	noAsk := KoeCodeNoAskTools(false)
	if !slices.Equal(noAsk[:len(KoeCodeAllowedTools)], KoeCodeAllowedTools) || len(noAsk) != len(slices.Compact(slices.Sorted(slices.Values(noAsk)))) {
		t.Errorf("KoeCodeNoAskTools = %v", noAsk)
	}
	for _, tool := range KoeCodeReadOnlyTools {
		if !slices.Contains(noAsk, tool) {
			t.Errorf("%s not in KoeCodeNoAskTools", tool)
		}
		if slices.Contains(KoeCodeAskTools, tool) {
			t.Errorf("%s is read-only and asked", tool)
		}
	}
	// Koe runs its own list without asking, but for the tools with effect.
	koe := KoeCodeNoAskTools(true)
	for _, tool := range slices.Concat(KoeCodeAllowedTools, KoeCodeReadOnlyTools, OrchestratorAllowedTools) {
		effect := slices.Contains(KoeCodeEffectTools, tool)
		if slices.Contains(koe, tool) == effect || KoeCodeToolAllowed(tool, true) == effect {
			t.Errorf("Koe's %s: effect %v, allowed %v", tool, effect, KoeCodeToolAllowed(tool, true))
		}
	}
}

// An agent's path is absolute as it is, or relative to its folder; a
// relative one with no folder is none.
func TestAgentPath(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(t.TempDir(), "x")
	for _, c := range []struct{ dir, path, want string }{
		{dir, other, other},
		{dir, filepath.Join("a", "b"), filepath.Join(dir, "a", "b")},
		{dir, ".", dir},
		{"", "a", ""},
	} {
		if got := AgentPath(c.dir, c.path); got != c.want {
			t.Errorf("AgentPath(%q, %q) = %q, want %q", c.dir, c.path, got, c.want)
		}
	}
}
