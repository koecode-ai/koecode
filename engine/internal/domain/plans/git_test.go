// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/gitexec"
	"koecode.ai/engine/internal/wire/koewire"
)

// lockIndex leaves the index lock a git killed half way leaves behind:
// git commands that write the index fail until unlock runs.
func lockIndex(t *testing.T, dir string) (unlock func()) {
	t.Helper()
	gitDir := gitT(t, dir, "rev-parse", "--absolute-git-dir")
	lock := filepath.Join(gitDir, "index.lock")
	write(t, lock, "")
	unlock = func() {
		if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	t.Cleanup(unlock)
	return unlock
}

// The plans' git helpers report git's failures instead of taking them for
// "no changes" or "discarded".
func TestGitHelpersReturnErrors(t *testing.T) {
	if changed, err := plans.GitHasChanges(t.TempDir()); err == nil {
		t.Errorf("GitHasChanges outside a repository = %v, nil; want git's error", changed)
	}

	repo := filepath.Join(t.TempDir(), "repo")
	newRepo(t, repo)
	head := gitT(t, repo, "rev-parse", "HEAD")
	if _, _, err := plans.CommitLeftWork(repo, "main", "nothing"); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, repo, "rev-parse", "HEAD"); got != head {
		t.Error("a clean worktree got a commit")
	}

	write(t, filepath.Join(repo, "README.md"), "changed\n")
	write(t, filepath.Join(repo, "new.txt"), "new\n")
	unlock := lockIndex(t, repo)
	if changed, err := plans.GitHasChanges(repo); err != nil || !changed {
		t.Fatalf("GitHasChanges with changes = %v, %v", changed, err)
	}
	if _, _, err := plans.CommitLeftWork(repo, "main", "work"); err == nil {
		t.Error("CommitLeftWork with the index locked answered nil")
	}
	if err := plans.GitDiscardChanges(repo); err == nil {
		t.Error("GitDiscardChanges with the index locked answered nil")
	}
	unlock()
	if err := plans.GitDiscardChanges(repo); err != nil {
		t.Fatal(err)
	}
	if changed, err := plans.GitHasChanges(repo); err != nil || changed {
		t.Errorf("after discarding: changes %v, %v", changed, err)
	}
}

// A merge resolved keeping this side changes no file, and is still
// something to commit: the commit concludes it, so the other branch is in
// and bringing it in again finds nothing left to merge. Both planners
// commit what an agent left through this one rule.
func TestCommitConcludesAMergeThatChangedNothing(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	newRepo(t, repo)
	gitT(t, repo, "checkout", "-q", "-b", "other")
	write(t, filepath.Join(repo, "README.md"), "theirs\n")
	gitT(t, repo, "commit", "-q", "-am", "theirs")
	gitT(t, repo, "checkout", "-q", "main")
	write(t, filepath.Join(repo, "README.md"), "ours\n")
	gitT(t, repo, "commit", "-q", "-am", "ours")
	if files, err := plans.GitBringIn("other", repo, "main"); err != nil || !slices.Equal(files, []string{"README.md"}) {
		t.Fatalf("the merge in conflict: %v, %v", files, err)
	}
	write(t, filepath.Join(repo, "README.md"), "ours\n")
	gitT(t, repo, "add", "-A")
	if changed, err := plans.GitHasChanges(repo); err != nil || changed {
		t.Fatalf("the resolution left something to commit (%v, %v): the case is not the one under test", changed, err)
	}
	if _, _, err := plans.CommitLeftWork(repo, "main", "resolved"); err != nil {
		t.Fatal(err)
	}
	if parents := strings.Fields(gitT(t, repo, "rev-list", "--parents", "-n", "1", "HEAD")); len(parents) != 3 {
		t.Fatalf("the merge was not concluded: HEAD has %d parents", len(parents)-1)
	}
	head := gitT(t, repo, "rev-parse", "HEAD")
	if files, err := plans.GitBringIn("other", repo, "main"); err != nil || len(files) != 0 || gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Errorf("bringing the branch in again: %v, %v, HEAD moved %v", files, err, gitT(t, repo, "rev-parse", "HEAD") != head)
	}
}

// detachedWithACommit leaves the worktree at wt on a detached HEAD with a
// commit made there, which no branch has.
func detachedWithACommit(t *testing.T, wt string) {
	t.Helper()
	gitT(t, wt, "checkout", "-q", "--detach")
	write(t, filepath.Join(wt, "late.txt"), "late\n")
	gitT(t, wt, "add", "-A")
	gitT(t, wt, "commit", "-q", "-m", "made off the branch")
}

// TestWorktreeLongPaths: a worktree the engine adds reads core.longpaths
// on where git needs it (Windows), for the agents' own git, and nothing is
// written elsewhere; a value the repository already has stays.
func TestWorktreeLongPaths(t *testing.T) {
	want := ""
	if gitexec.LongPaths {
		want = "true"
	}
	for _, c := range []struct{ name, set, want string }{
		{"unset", "", want},
		{"the user's", "false", "false"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := filepath.Join(t.TempDir(), "repo")
			newRepo(t, repo)
			if c.set != "" {
				gitT(t, repo, "config", "--local", "core.longpaths", c.set)
			}
			wt := filepath.Join(t.TempDir(), "wt")
			if err := plans.GitAddWorktree(repo, wt, "koe/long", ""); err != nil {
				t.Fatal(err)
			}
			// The value the worktree's git reads, without the engine's -c
			// and the machine's and the user's configuration.
			cmd := exec.Command("git", "-C", wt, "config", "--get", "core.longpaths")
			cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
			out, _ := cmd.Output()
			if got := strings.TrimSpace(string(out)); got != c.want {
				t.Errorf("core.longpaths in the worktree = %q, want %q", got, c.want)
			}
		})
	}
}

// What git lists as a repository's worktrees is read whole, whatever the
// folder is called: a working copy at a path with a line break in it is a
// working copy, and one off its branch there stops what any other stops.
// Read line by line, git's list gave half its path, the copy was taken for
// a folder git does not list, and nothing was asked of it.
func TestWorktreeAtAPathWithALineBreakIsAWorkingCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows allows no line break in a file name")
	}
	base := t.TempDir()
	var major, minor int
	version := gitT(t, base, "--version")
	if _, err := fmt.Sscanf(version, "git version %d.%d", &major, &minor); err != nil {
		t.Fatalf("git version %q: %v", version, err)
	}
	if major < 2 || major == 2 && minor < 36 {
		t.Skipf("%s lacks git worktree list -z, needed for paths with line breaks since Git 2.36", version)
	}
	repo := filepath.Join(base, "repo")
	newRepo(t, repo)
	wt := filepath.Join(base, "two\nlines")
	gitT(t, repo, "worktree", "add", "-q", "-b", "plan/odd", wt)
	run := &koewire.PlanRunInfo{Branch: "plan/odd", Worktrees: []koewire.PlanWorktree{{RepoRoot: repo, Path: wt}}}
	if err := plans.CopiesOnBranch(run); err != nil {
		t.Fatalf("a copy on its branch: %v", err)
	}
	detachedWithACommit(t, wt)
	err := plans.CopiesOnBranch(run)
	if err == nil || !strings.Contains(err.Error(), "the plan's worktree "+wt+" is not on its branch plan/odd: its HEAD is detached at ") {
		t.Fatalf("a copy off its branch at a path with a line break: %v", err)
	}
}

// A git that does not know the option the list is asked for with (-z,
// which git has since 2.36) says so by its status, and the list is asked
// for without it: the worktrees are read all the same.
func TestWorktreeListWithAGitThatHasNoNulOption(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	newRepo(t, repo)
	wt := filepath.Join(base, "the copy")
	gitT(t, repo, "worktree", "add", "-q", "-b", "plan/old", wt)
	detachedWithACommit(t, wt)
	// A git that takes `worktree … -z` for a usage error, as one before
	// 2.36: this test binary (oldGit).
	t.Setenv(envOldGit, real)
	plans.UseGit(t, os.Args[0])
	run := &koewire.PlanRunInfo{Branch: "plan/old", Worktrees: []koewire.PlanWorktree{{RepoRoot: repo, Path: wt}}}
	err = plans.CopiesOnBranch(run)
	if err == nil || !strings.Contains(err.Error(), "the plan's worktree "+wt+" is not on its branch plan/old") {
		t.Fatalf("a copy off its branch, with a git that has no -z: %v", err)
	}
}

// A worktree whose folder went without git stays in git's list, as
// prunable, until it is pruned. A folder made again where it was is one
// git lists and cannot read: the plan is not integrated, as with any copy
// git cannot read, and the refusal says what git says of it and how to go
// on, which nothing told before. Pruned, it is a folder git does not list:
// nothing is asked of it, and the plan is integrated by its branch.
func TestFolderMadeAgainWhereAWorktreeWasSaysHowToGoOn(t *testing.T) {
	f := newBuildFixture(t, plans.Settings{})
	newRepo(t, f.root, "app")
	rec, wt := f.completeOneStep(t, "Rehecha")
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if list := gitT(t, f.root, "worktree", "list", "--porcelain"); !strings.Contains(list, "prunable") {
		t.Fatalf("git does not list the worktree whose folder went as prunable:\n%s", list)
	}
	repo := rec.Plan.Run.Worktrees[0].RepoRoot
	wayOut := "; nothing was changed. Git lists it as prunable, a worktree it has no working copy in any more, and on its branch: " +
		"with nothing of that folder to keep, forget it with `git worktree prune` in " + repo + " and try again"
	// The plan has no review step: it is integrated accepting that.
	_, err := f.runs.IntegrateAs(rec.Plan.ID, f.user, true)
	if err == nil || !strings.HasPrefix(err.Error(), "the plan's worktree "+wt+" could not be read (git symbolic-ref -q HEAD: ") || !strings.HasSuffix(err.Error(), wayOut) {
		t.Fatalf("integrate with a folder made again where the plan's worktree was: %v", err)
	}
	if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusCompleted {
		t.Fatalf("plan %s, want completed", st)
	}

	gitT(t, repo, "worktree", "prune")
	merged, err := f.runs.IntegrateAs(rec.Plan.ID, f.user, true)
	f.runs.Wait()
	if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("integrate, pruned: %v, plan %s", err, merged.Plan.Status)
	}
	if !exists(filepath.Join(f.root, "app", "core.go")) {
		t.Error("the plan's work is not in the user's branch")
	}
}

// The way out says what goes with it when git had the copy off its
// branch: what was committed there is in no branch.
func TestFolderMadeAgainWhereAWorktreeOffItsBranchWas(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	newRepo(t, repo)
	wt := filepath.Join(base, "the copy")
	gitT(t, repo, "worktree", "add", "-q", "-b", "plan/gone", wt)
	detachedWithACommit(t, wt)
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	run := &koewire.PlanRunInfo{Branch: "plan/gone", Worktrees: []koewire.PlanWorktree{{RepoRoot: repo, Path: wt}}}
	err := plans.CopiesOnBranch(run)
	want := "; nothing was changed. Git lists it as prunable, a worktree it has no working copy in any more, and not on its branch plan/gone: " +
		"`git worktree prune` in " + repo + " forgets it, with whatever was committed there off the branch"
	if err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Fatalf("a folder made again where a copy off its branch was: %v", err)
	}
}
