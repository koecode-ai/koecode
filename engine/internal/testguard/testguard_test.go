// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package testguard

import (
	"go/build/constraint"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// panics reports whether f panicked, and with what.
func panics(f func()) (msg string, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			msg, ok = r.(string), true
		}
	}()
	f()
	return "", false
}

// A test binary is guarded (unless built with a real agent's tag).
func TestOnInTests(t *testing.T) {
	if realTags {
		t.Skip("built with a real agent's tag")
	}
	t.Setenv("KOECODE_REAL_CLAUDE", "")
	t.Setenv("KOECODE_RECORD_CLAUDE", "")
	if !On() {
		t.Fatal("the guard is off in a test binary")
	}
	t.Setenv("KOECODE_REAL_CLAUDE", "1")
	if On() {
		t.Fatal("the guard is on with KOECODE_REAL_CLAUDE=1")
	}
	t.Setenv("KOECODE_REAL_CLAUDE", "")
	t.Setenv("KOECODE_RECORD_CLAUDE", t.TempDir())
	if On() {
		t.Fatal("the guard is on with KOECODE_RECORD_CLAUDE")
	}
}

// A guarded name is the real CLI when bare or outside the temporary
// folder; a fake in a temporary folder and any other program pass.
func TestProgram(t *testing.T) {
	if !On() {
		t.Skip("the guard is off")
	}
	tmp := t.TempDir()
	real := []string{"claude", "codex", "agy", "/usr/local/bin/claude", "/opt/homebrew/bin/codex", "/home/u/.local/bin/grok"}
	allowed := []string{"", "/bin/sh", "git", "/usr/bin/git", filepath.Join(tmp, "claude"), filepath.Join(tmp, "bin", "opencode"), "/usr/local/bin/claudette"}
	if runtime.GOOS == "windows" {
		real = append(real, `C:\Users\u\AppData\Roaming\npm\Claude.CMD`, `C:\tools\codex.exe`)
		allowed = append(allowed, filepath.Join(tmp, "codex.exe"))
	}
	for _, p := range real {
		msg, ok := panics(func() { Program(p) })
		if !ok {
			t.Errorf("Program(%q) did not panic", p)
		} else if !strings.Contains(msg, "real") || !strings.Contains(msg, "docs/agent-tests.md") {
			t.Errorf("Program(%q) panicked with %q", p, msg)
		}
	}
	for _, p := range allowed {
		if msg, ok := panics(func() { Program(p) }); ok {
			t.Errorf("Program(%q) panicked: %s", p, msg)
		}
	}
}

// A lookup does not find a real agent CLI, and finds a fake or any other
// program.
func TestHidden(t *testing.T) {
	if !On() {
		t.Skip("the guard is off")
	}
	for p, want := range map[string]bool{
		"":                                   false,
		"/usr/local/bin/claude":              true,
		"/home/u/.opencode/bin/opencode":     true,
		filepath.Join(t.TempDir(), "claude"): false,
		"/usr/bin/git":                       false,
	} {
		if got := Hidden(p); got != want {
			t.Errorf("Hidden(%q) = %v; want %v", p, got, want)
		}
	}
}

// A fake built in the temporary folder is no real agent after a test
// points the temporary folder elsewhere, as tests that check what their
// sessions leave there do.
func TestHiddenAfterTempMoves(t *testing.T) {
	if !On() {
		t.Skip("the guard is off")
	}
	fake := filepath.Join(t.TempDir(), "codex")
	moved := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, moved)
	}
	if Hidden(fake) {
		t.Fatalf("a fake of the temporary folder (%s) is hidden once TMPDIR is %s", fake, moved)
	}
	if !Hidden("/usr/local/bin/codex") {
		t.Fatal("a real agent is not hidden")
	}
}

// A write in an agent's folder of the real home panics, whatever $HOME
// says; one in a temporary home, or elsewhere in the real home, passes.
func TestWrite(t *testing.T) {
	if !On() {
		t.Skip("the guard is off")
	}
	homes := realHomes()
	if len(homes) == 0 {
		t.Skip("no home")
	}
	home := homes[0]
	t.Setenv("HOME", t.TempDir())
	for _, p := range []string{
		filepath.Join(home, ".claude"),
		filepath.Join(home, ".claude", "settings.json"),
		filepath.Join(home, ".claude.json"),
		filepath.Join(home, ".codex", "config.toml"),
		filepath.Join(home, ".config", "opencode", "opencode.json"),
		filepath.Join(home, ".gemini", "settings.json"),
	} {
		msg, ok := panics(func() { Write(p) })
		if !ok {
			t.Errorf("Write(%q) did not panic", p)
		} else if !strings.Contains(msg, "real home") {
			t.Errorf("Write(%q) panicked with %q", p, msg)
		}
	}
	tmp := os.Getenv("HOME")
	for _, p := range []string{
		"",
		filepath.Join(home, ".claudette"),
		filepath.Join(home, "project", ".claude", "settings.json"),
		filepath.Join(tmp, ".claude", "settings.json"),
		filepath.Join(tmp, ".codex", "config.toml"),
	} {
		if msg, ok := panics(func() { Write(p) }); ok {
			t.Errorf("Write(%q) panicked: %s", p, msg)
		}
	}
}

// Every build tag of the module's tests that runs the real agents
// (*_real, *_record) is one of RealTags, and realtags_on.go is built with
// any of them and only with them.
func TestRealTags(t *testing.T) {
	on, err := os.ReadFile("realtags_on.go")
	if err != nil {
		t.Fatal(err)
	}
	expr := buildConstraint(t, "realtags_on.go", on)
	if expr == nil {
		t.Fatal("realtags_on.go has no build constraint")
	}
	for _, tag := range RealTags {
		if !expr.Eval(func(s string) bool { return s == tag }) {
			t.Errorf("realtags_on.go is not built with %s", tag)
		}
	}
	if expr.Eval(func(string) bool { return false }) {
		t.Error("realtags_on.go is built without any real tag")
	}
	if expr.Eval(func(s string) bool { return !slices.Contains(RealTags, s) }) {
		t.Error("realtags_on.go is built with a tag that is not in RealTags")
	}

	root := filepath.Join("..", "..")
	found := map[string]bool{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) && path != root {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, tag := range tags(buildConstraint(t, path, src)) {
			if strings.HasSuffix(tag, "_real") || strings.HasSuffix(tag, "_record") {
				found[tag] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("no real agent tag found in the module: is the walk wrong?")
	}
	for tag := range found {
		if !slices.Contains(RealTags, tag) {
			t.Errorf("build tag %s runs a real agent but is not in testguard.RealTags", tag)
		}
	}
}

// buildConstraint is the //go:build line of a Go file's header, nil when
// it has none.
func buildConstraint(t *testing.T, name string, src []byte) constraint.Expr {
	t.Helper()
	for _, line := range strings.Split(string(src), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			return nil
		}
		if constraint.IsGoBuild(line) {
			expr, err := constraint.Parse(line)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return expr
		}
	}
	return nil
}

// tags are the tags expr names.
func tags(expr constraint.Expr) []string {
	switch x := expr.(type) {
	case *constraint.TagExpr:
		return []string{x.Tag}
	case *constraint.NotExpr:
		return tags(x.X)
	case *constraint.AndExpr:
		return append(tags(x.X), tags(x.Y)...)
	case *constraint.OrExpr:
		return append(tags(x.X), tags(x.Y)...)
	}
	return nil
}

// The real home is the user database's; without one (a container's uid
// of no user) it is $HOME, but not in a fake agent, whose $HOME is the
// test's temporary one: its own files there are no real home's.
func TestRealHome(t *testing.T) {
	db, testHome := filepath.Join(t.TempDir(), "dev"), filepath.Join(t.TempDir(), "home")
	env := func() (string, error) { return testHome, nil }
	for _, c := range []struct {
		db     string
		isFake bool
		want   string
	}{
		{db + string(filepath.Separator), false, db},
		{db, true, db},
		{"", false, testHome},
		{"", true, ""},
		{"relative", false, ""},
	} {
		if got := realHome(c.db, env, c.isFake); got != c.want {
			t.Errorf("realHome(%q, fake %v) = %q, want %q", c.db, c.isFake, got, c.want)
		}
	}
}
