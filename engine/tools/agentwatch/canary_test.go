// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/recfile"
)

// The recordings check lists the agents whose latest release is newer
// than their recordings, and finds nothing itself.
func TestCheckRecordings(t *testing.T) {
	latest := map[string]string{}
	for _, a := range recordedAgents {
		latest[a.id] = a.version()
	}
	codex, _ := findRecorded("codex")
	grok, _ := findRecorded("grok")
	latest["codex"] = bumped(codex.version())
	latest["grok"] = bumped(grok.version())
	latest["claude"] = "1.0.0" // older: not recorded
	w := &watch{net: releases(t, latest)}
	r := checkRecordings(context.Background(), w)
	if r.err != nil || r.finding {
		t.Fatalf("report %+v", r)
	}
	want := []string{"codex@" + latest["codex"], "grok@" + latest["grok"]}
	if !slices.Equal(w.canary, want) {
		t.Errorf("canary %v, want %v", w.canary, want)
	}
	if !strings.Contains(r.summary, "Codex "+codex.version()+" → "+latest["codex"]) {
		t.Errorf("summary %q", r.summary)
	}
}

// bumped is v with its last number one higher.
func bumped(v string) string {
	i := strings.LastIndex(v, ".")
	var n int
	fmt.Sscan(v[i+1:], &n)
	return fmt.Sprintf("%s.%d", v[:i], n+1)
}

// fakeRepo is the canary's git, npm and go: the recorder writes the
// committed recordings, changed by edit, and the rest succeeds.
type fakeRepo struct {
	t      *testing.T
	root   string
	edit   func(name string, b []byte) []byte
	branch bool // origin has the branch
	tests  error
	ran    []command
}

func (f *fakeRepo) run(_ context.Context, dir string, env []string, name string, args ...string) (string, error) {
	cmd := command{dir, env, append([]string{name}, args...)}
	f.ran = append(f.ran, cmd)
	switch {
	case slices.Equal(cmd.args[:2], []string{"git", "ls-remote"}):
		if f.branch {
			return "abc\t" + args[len(args)-1] + "\n", nil
		}
	case name == "go" && slices.Contains(args, "-tags"):
		out := cmd.getenv(recfile.EnvRecordDir)
		pkg := args[len(args)-1]
		a := recordedByPkg(f.t, strings.TrimPrefix(pkg, "./"), cmd.getenv)
		names, err := a.recordingFiles(filepath.Join(f.root, a.pkg))
		if err != nil {
			f.t.Fatal(err)
		}
		for _, n := range names {
			b, err := os.ReadFile(filepath.Join(f.root, a.pkg, n))
			if err != nil {
				f.t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(out, n), f.edit(n, b), 0o600); err != nil {
				f.t.Fatal(err)
			}
		}
	case slices.Equal(cmd.args[:3], []string{"git", "worktree", "add"}):
		wt := args[len(args)-2]
		for _, a := range recordedAgents {
			src := filepath.Join(f.root, a.pkg)
			dst := filepath.Join(wt, "engine", a.pkg)
			if err := os.MkdirAll(dst, 0o755); err != nil {
				f.t.Fatal(err)
			}
			names, _ := a.recordingFiles(src)
			for _, n := range names {
				b, _ := os.ReadFile(filepath.Join(src, n))
				_ = os.WriteFile(filepath.Join(dst, n), b, 0o600)
			}
		}
	case name == "go":
		return "--- FAIL: TestRecordedTurns\n", f.tests
	}
	return "", nil
}

// recordedByPkg is the agent recorded by a run of pkg's recorder (an ACP
// agent by its variable).
func recordedByPkg(t *testing.T, pkg string, getenv func(string) string) recordedAgent {
	for _, a := range recordedAgents {
		if a.pkg == pkg && getenv(recfile.EnvRecordVersion(a.id)) != "" {
			return a
		}
	}
	t.Fatalf("no agent records %s", pkg)
	return recordedAgent{}
}

// needsDiff skips a test that reads a recording's diff where there is no
// diff to make it: the canary runs on Linux, and Windows has none.
func needsDiff(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("diff"); err != nil {
		t.Skip("no diff on this system:", err)
	}
}

func (f *fakeRepo) commands() []string {
	var out []string
	for _, c := range f.ran {
		out = append(out, c.String())
	}
	return out
}

// A new release whose recordings differ: the canary records it with the
// version and folder it is given, pushes a branch with the new recordings
// after running the replaying tests on it, and opens an issue with the
// diff. Once the branch is there it does nothing more for that version.
func TestCanaryRecordsANewRelease(t *testing.T) {
	needsDiff(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	codex, _ := findRecorded("codex")
	version := bumped(codex.version())
	f := &fakeRepo{t: t, root: root, edit: func(name string, b []byte) []byte {
		b = bytes.ReplaceAll(b, []byte(codex.version()), []byte(version))
		if name == "text.jsonl" {
			b = bytes.Replace(b, []byte("Hello from the scripted model."), []byte("Hello from a new model."), 1)
		}
		return b
	}}
	tracker := &fakeTracker{}
	var log bytes.Buffer
	c := &canary{net: releases(t, map[string]string{"codex": version}), tracker: tracker, run: f.run, root: root, prefix: "engine/", repo: "owner/repo", log: &log}
	ctx := context.Background()
	targets, err := c.parseTargets(ctx, "codex")
	if err != nil || len(targets) != 1 || targets[0].version != version {
		t.Fatalf("targets %+v, %v", targets, err)
	}
	if err := c.runAll(ctx, targets, true); err != nil {
		t.Fatal(err)
	}
	branch := "agent-canary/codex-" + version
	var rec command
	for _, cmd := range f.ran {
		if slices.Contains(cmd.args, "-tags") {
			rec = cmd
		}
	}
	if rec.getenv(recfile.EnvRecordVersion("codex")) != version || !strings.HasSuffix(rec.getenv("KOECODE_CODEX_BIN"), filepath.FromSlash("/node_modules/.bin/codex")) || rec.dir != root {
		t.Errorf("recorder: %v in %s", rec.env, rec.dir)
	}
	cmds := f.commands()
	for _, want := range []string{"git worktree add -q -b " + branch, "go test -count=1 " + strings.Join(codex.tests, " "), "git add -A -- " + codex.pkg, "git push -q origin " + branch} {
		if !slices.ContainsFunc(cmds, func(c string) bool { return strings.HasPrefix(c, want) }) {
			t.Errorf("no %q in %q", want, cmds)
		}
	}
	if len(tracker.issues) != 1 {
		t.Fatalf("issues %+v\n%s", tracker.issues, log.String())
	}
	is := tracker.issues[0]
	for _, want := range []string{"Agent canary: Codex", "**1 recordings differ**: `text.jsonl`", "https://github.com/owner/repo/compare/main..." + branch,
		"-{\"emittedAtMs\":0", "Hello from a new model.", "The tests that replay them pass"} {
		if !strings.Contains(is.Title+"\n"+is.Body, want) {
			t.Errorf("issue lacks %q:\n%s", want, is.Body)
		}
	}

	// The recordings differ: the issue says which real tests to run, in
	// realtests' order, and how.
	section := is.Body[strings.Index(is.Body, "## The real tests it calls for"):]
	if !strings.HasPrefix(section, "## The real tests it calls for") {
		t.Fatalf("no real tests in the issue:\n%s", is.Body)
	}
	first, plan := strings.Index(section, "`TestRealReplyWhole`"), strings.Index(section, "`TestRealPlanModeDoesNotWrite`")
	if !strings.Contains(section, "| 1 | `TestE2ECodexPlan` (`e2e`) | scripted, no quota | 2 |") ||
		!strings.Contains(section, "| 2 | `TestE2ECodexAlwaysAsks` (`e2e`) | scripted, no quota | 2 |") ||
		!strings.Contains(section, "| 3 | `TestE2ECodexTerminal` (`e2e`) | none | 0 |") ||
		first < 0 || plan < first || !strings.Contains(section, "| 4 | `TestRealReplyWhole` (`internal/provider/codex`) | scripted, no quota | 1 |") ||
		!strings.Contains(section, "go test -count=1 -tags codex_real -run '^(TestRealReplyWhole|TestRealPlanModeDoesNotWrite|") {
		t.Errorf("the real tests:\n%s", section)
	}

	f.ran, f.branch = nil, true
	if err := c.runAll(ctx, targets, true); err != nil {
		t.Fatal(err)
	}
	if cmds := f.commands(); len(cmds) != 1 || len(tracker.issues) != 1 {
		t.Errorf("with the branch there: %q, %d issues", cmds, len(tracker.issues))
	}
}

// The version the recordings hold, recorded again with the same result
// (a manual run): no branch, no issue. Tests that fail on a new release
// say so in its issue; a recorder that fails opens its own.
func TestCanaryOutcomes(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	grok, _ := findRecorded("grok")
	same := func(_ string, b []byte) []byte { return b }

	f := &fakeRepo{t: t, root: root, edit: same}
	tracker := &fakeTracker{}
	c := &canary{net: releases(t, nil), tracker: tracker, run: f.run, root: root, prefix: "engine/", log: io.Discard}
	targets, err := c.parseTargets(ctx, "grok@"+grok.version())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.runAll(ctx, targets, true); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(f.commands(), func(c string) bool { return strings.HasPrefix(c, "git push") }) || len(tracker.issues) != 0 {
		t.Errorf("the same: %q, issues %+v", f.commands(), tracker.issues)
	}

	f.tests = fmt.Errorf("exit status 1")
	targets[0].version = bumped(grok.version())
	if err := c.runAll(ctx, targets, true); err != nil {
		t.Fatal(err)
	}
	if len(tracker.issues) != 1 || !strings.Contains(tracker.issues[0].Body, "No recording differs") ||
		!strings.Contains(tracker.issues[0].Body, "No real test is due") || strings.Contains(tracker.issues[0].Body, "## The real tests") ||
		!strings.Contains(tracker.issues[0].Body, "The tests that replay them fail") || !strings.Contains(tracker.issues[0].Body, "--- FAIL: TestRecordedTurns") {
		t.Errorf("tests failing: %+v", tracker.issues)
	}

	f.edit = func(string, []byte) []byte { return []byte("not json\n") }
	targets[0].version = bumped(targets[0].version)
	if err := c.runAll(ctx, targets, true); err == nil {
		t.Error("a recording that does not parse: no error")
	}
	if len(tracker.issues) != 2 || tracker.issues[1].Title != "Agent canary: Grok Build (could not run)" {
		t.Errorf("could not record: %+v", tracker.issues)
	}

	if _, err := c.parseTargets(ctx, "nobody"); err == nil {
		t.Error("an unknown agent: no error")
	}
	if _, err := c.parseTargets(ctx, "grok@latest"); err == nil {
		t.Error("a version that is none: no error")
	}
}
