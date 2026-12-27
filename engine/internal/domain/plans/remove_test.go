// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/wire/koewire"
)

// The one remover of plan folders removes read-only trees in one pass and
// reports each path it left with its reason; every caller logs it with the
// plan or the job (remove.go).

// readOnly makes dir refuse new entries and the removal of its own until
// the test ends.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	denied.Writes(t, dir)
}

// deniedText is how this system words a refused write: what a log or an
// error says of a folder that cannot be removed.
func deniedText(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	undo := denied.Writes(t, dir)
	defer undo()
	err := os.Mkdir(filepath.Join(dir, "x"), 0o700)
	pe, ok := errors.AsType[*fs.PathError](err)
	if !ok || !os.IsPermission(err) {
		t.Fatalf("a refused write: %v", err)
	}
	return pe.Err.Error()
}

// writeIn writes text to path, making its folders.
func writeIn(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, path, text)
}

// syncBuffer is a log sink safe for concurrent writes.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// captureLog is a RunConfig.Log whose lines the test reads.
func captureLog(buf *syncBuffer) func(*plans.RunConfig) {
	return func(c *plans.RunConfig) { c.Log = slog.New(slog.NewTextHandler(buf, nil)) }
}

// logged says whether a line of log holds every one of parts.
func logged(log string, parts ...string) bool {
	return slices.ContainsFunc(strings.Split(log, "\n"), func(line string) bool {
		for _, p := range parts {
			if !strings.Contains(line, p) {
				return false
			}
		}
		return true
	})
}

// A tree with read-only folders (a Go module cache) and a link out of it
// goes in one pass; the link's target stays.
func TestRemoveTreeOnePass(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "tree")
	mod := filepath.Join(root, "go", "pkg", "mod", "m@v1")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(mod, "go.mod"), "module m\n")
	if err := os.Chmod(filepath.Join(mod, "go.mod"), 0o444); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{mod, filepath.Dir(mod)} {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(dir, "outside")
	writeIn(t, filepath.Join(outside, "keep"), "x")
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	if left := plans.RemoveTree(root); len(left) != 0 {
		t.Fatalf("left: %v", left)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "keep")); err != nil {
		t.Fatalf("the link's target went: %v", err)
	}
	if left := plans.RemoveTree(root); len(left) != 0 {
		t.Fatalf("removing what is not there: %v", left)
	}
}

// A folder whose parent cannot be written is reported with its error, and
// nothing under it is named again; what could go, went.
func TestRemoveTreeReportsWhatItLeft(t *testing.T) {
	outer := filepath.Join(t.TempDir(), "outer")
	root := filepath.Join(outer, "tree")
	writeIn(t, filepath.Join(root, "sub", "f"), "x")
	readOnly(t, outer)

	left := plans.RemoveTree(root)
	if len(left) != 1 || left[0].Path != root || !os.IsPermission(left[0].Err) {
		t.Fatalf("left: %v, want %s with a permission error", left, root)
	}
	if !strings.Contains(left[0].String(), root+": ") {
		t.Fatalf("String() = %q", left[0].String())
	}
	if isDir(filepath.Join(root, "sub")) {
		t.Fatal("what could be removed was kept")
	}
}

// A worktree git cannot remove is reported with git's error and kept with
// its branch, the plan's folder is not removed under it, and the caller
// logs it with the plan and the path.
func TestRemoveWorkspaceGitRefuses(t *testing.T) {
	var log syncBuffer
	f := newBuildFixtureWith(t, plans.Settings{}, captureLog(&log))
	newRepo(t, f.root, "app")
	done, wt := f.completeOneStep(t, "Rechazo")
	gitT(t, f.root, "merge", "-q", "--ff-only", done.Plan.Run.Branch)
	plans.FailGit(t, func(dir string, args []string) bool {
		return len(args) > 2 && args[0] == "worktree" && args[1] == "remove" && args[len(args)-1] == wt
	})

	left, _ := plans.RemoveWorkspace(*done.Plan.Run, nil, "")
	if len(left) != 1 || left[0].Path != wt || !strings.Contains(left[0].Err.Error(), "git worktree remove --force "+wt+": "+plans.GitKilled) {
		t.Fatalf("left: %v, want %s with git's error", left, wt)
	}
	if !isDir(wt) || !plans.GitBranchExists(done.Plan.Run.Branch, f.root) {
		t.Fatal("the worktree git refused to remove lost its folder or its branch")
	}
	build := *done.Plan.Run.BuildOutputRoot
	if isDir(build) {
		t.Fatal("the plan's build folder stayed")
	}

	// Through Delete, the caller logs it.
	if _, err := f.svc.Delete(f.user, done.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if !logged(log.String(), "plan workspace: left in place", "plan="+done.Plan.ID, "path="+wt, plans.GitKilled) {
		t.Fatalf("not logged with the plan and the path:\n%s", log.String())
	}
	if !isDir(wt) || !plans.GitBranchExists(done.Plan.Run.Branch, f.root) {
		t.Fatal("deleting the plan removed the worktree git refused to remove, or its branch")
	}
}

// What an earlier start left that cannot be cleared (a worktree git
// refuses to remove, a folder that cannot be deleted) makes the start fail
// with that path and reason before it creates any branch or worktree.
func TestStartFailsOnAbandonedWorkspace(t *testing.T) {
	f := newRunFixture(t)
	newRepo(t, f.root, "app")
	rec := f.launchableSteps(t, "Restos", "app")
	base := filepath.Join(f.worktrees, "plan-"+num(rec.Plan.Number)+"-"+rec.Plan.ID[:8])
	branch := "plan/" + num(rec.Plan.Number) + "-restos"
	// An earlier start's worktree, on a branch of its own.
	old := filepath.Join(base, "sample-app")
	gitT(t, f.root, "worktree", "add", "-q", "-b", "earlier", old)
	restore := plans.FailGit(t, func(dir string, args []string) bool {
		return len(args) > 2 && args[0] == "worktree" && args[1] == "remove"
	})

	notStarted := func(what string) {
		t.Helper()
		if plans.GitBranchExists(branch, f.root) || worktreeCount(t, f.root) != 2 {
			t.Fatalf("%s: branch %v, worktrees %d", what, plans.GitBranchExists(branch, f.root), worktreeCount(t, f.root))
		}
		if got := f.get(t, rec.Plan.ID); got.Plan.Status != koewire.PlanStatusDrafting || got.Plan.Run != nil || len(f.started) != 0 {
			t.Fatalf("%s: plan %s %v", what, got.Plan.Status, got.Plan.Run)
		}
	}
	_, err := f.runs.Start(rec.Plan.ID, f.user)
	pe, ok := err.(*rpc.Error)
	if !ok || pe.Code != koewire.RPCErrorCodeConflict || !strings.Contains(pe.Message, old+": git worktree remove --force") ||
		!strings.Contains(pe.Message, plans.GitKilled) || !strings.Contains(pe.Message, base) {
		t.Fatalf("err = %#v", err)
	}
	notStarted("git refuses")
	if !isDir(old) {
		t.Fatal("the worktree git refused to remove was deleted under it")
	}

	// The folder itself cannot be deleted.
	restore()
	gitT(t, f.root, "worktree", "remove", "--force", old)
	write(t, filepath.Join(base, "stray"), "x")
	readOnly(t, f.worktrees)
	_, err = f.runs.Start(rec.Plan.ID, f.user)
	pe, ok = err.(*rpc.Error)
	if !ok || !strings.Contains(pe.Message, base+": ") || !strings.Contains(pe.Message, deniedText(t)) {
		t.Fatalf("err = %#v", err)
	}
	if plans.GitBranchExists(branch, f.root) || worktreeCount(t, f.root) != 1 {
		t.Fatal("the start created a branch or a worktree")
	}
	if got := f.get(t, rec.Plan.ID); got.Plan.Status != koewire.PlanStatusDrafting {
		t.Fatalf("plan %s", got.Plan.Status)
	}
}

// A plan's build folder that cannot be removed when it builds nothing more
// is logged with the plan and the path.
func TestDropBuildsLogsWhatItLeft(t *testing.T) {
	var log syncBuffer
	f := newBuildFixtureWith(t, plans.Settings{}, captureLog(&log))
	newRepo(t, f.root, "app")
	rec := f.start(t, f.launchableSteps(t, "Sin borrar", "app").Plan.ID)
	b := f.agent(t, 1)
	root := *rec.Plan.Run.BuildOutputRoot
	readOnly(t, filepath.Dir(root))

	if _, err := f.runs.Abort(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.exit(t, b.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	if !logged(log.String(), "plan's build output: left in place", "plan="+rec.Plan.ID, "path="+root, deniedText(t)) {
		t.Fatalf("not logged with the plan and the path:\n%s", log.String())
	}
}

// An agent's temporary folder that cannot be removed when its job ends, or
// at the engine's start, is logged with the job (at the end) and the path.
func TestAgentTempsLogWhatTheyLeft(t *testing.T) {
	var log syncBuffer
	dir := t.TempDir()
	prefix := filepath.Join(dir, "kc-mine")
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) {
		c.AgentTemp = prefix
		captureLog(&log)(c)
	})
	newRepo(t, f.root, "app")
	stale := prefix + "-0badc0de"
	writeIn(t, filepath.Join(stale, "f"), "x")
	rec := f.start(t, f.launchableSteps(t, "Temporales", "app").Plan.ID)
	b := f.agent(t, 1)
	tmp, _ := envOf(b, "TMPDIR")
	tmp = strings.TrimSuffix(tmp, string(filepath.Separator))
	if !isDir(tmp) {
		t.Fatalf("no TMPDIR %q", tmp)
	}
	readOnly(t, dir)

	if _, err := f.runs.Abort(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.exit(t, b.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	if !logged(log.String(), "agent's temporary folder: left in place", "job="+b.ID, "path="+tmp, deniedText(t)) {
		t.Fatalf("job's TMPDIR not logged with the job and the path:\n%s", log.String())
	}

	f.runs.ResumeAfterStart()
	f.runs.Wait()
	if !logged(log.String(), "old agent temporary folder: left in place", "path="+stale, deniedText(t)) {
		t.Fatalf("stale TMPDIR not logged with its path:\n%s", log.String())
	}
}

// A failed start whose undo git refuses logs the worktree it left with the
// plan and the path, and keeps that worktree's branch.
func TestUndoWorkspaceLogsWhatItLeft(t *testing.T) {
	var log syncBuffer
	f := newBuildFixtureWith(t, plans.Settings{}, captureLog(&log))
	newRepo(t, f.root)
	rec := f.launchableSteps(t, "Deshacer", "a", "b")
	// The second step's copy cannot be made, and git refuses to remove
	// what the start made before it.
	second := "-step-" + num(workSteps(rec)[1].Number)
	plans.FailGit(t, func(dir string, args []string) bool {
		if len(args) < 3 || args[0] != "worktree" {
			return false
		}
		return args[1] == "remove" || args[1] == "add" && slices.ContainsFunc(args, func(a string) bool { return strings.HasSuffix(a, second) })
	})

	if _, err := f.runs.Start(rec.Plan.ID, f.user); err == nil {
		t.Fatal("the start did not fail")
	}
	base := filepath.Join(f.worktrees, "plan-"+num(rec.Plan.Number)+"-"+rec.Plan.ID[:8])
	root, _ := plans.GitToplevel(f.root)
	wt := filepath.Join(base, filepath.Base(root))
	if !logged(log.String(), "failed start: left in place", "plan="+rec.Plan.ID, "path="+wt, plans.GitKilled) {
		t.Fatalf("not logged with the plan and the path:\n%s", log.String())
	}
	if !isDir(wt) || !plans.GitBranchExists("plan/"+num(rec.Plan.Number)+"-deshacer", f.root) {
		t.Fatal("the worktree git refused to remove lost its folder or its branch")
	}
}
