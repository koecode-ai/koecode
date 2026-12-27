// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// A git that fails between two agents (past its deadline, behind a lock)
// fails the step that needed its answer, with the command and what git
// said: it is never read as «no conflicts» or «no commit».

var (
	headArgs     = []string{"rev-parse", "HEAD"}
	conflictArgs = []string{"diff", "--name-only", "--diff-filter=U"}
)

// sameDir: a and b are the same folder, whatever symlinks lead to them.
func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// gitIn fails the git command args run in dir.
func gitIn(dir string, args []string) func(string, []string) bool {
	return func(d string, a []string) bool { return slices.Equal(a, args) && sameDir(d, dir) }
}

// The git helpers answer git's error, never an empty head or no conflicts,
// and a park never makes a commit without a parent.
func TestGitHelpersAnswerGitsError(t *testing.T) {
	outside := t.TempDir()
	if head, err := plans.GitHead(outside); err == nil {
		t.Errorf("GitHead outside a repository = %q, nil", head)
	}
	if files, err := plans.GitConflicts(outside); err == nil {
		t.Errorf("GitConflicts outside a repository = %v, nil", files)
	}

	repo := filepath.Join(t.TempDir(), "repo")
	newRepo(t, repo)
	head := gitT(t, repo, "rev-parse", "HEAD")
	if got, err := plans.GitHead(repo); err != nil || got != head {
		t.Fatalf("GitHead = %q, %v; want %s", got, err, head)
	}
	if files, err := plans.GitConflicts(repo); err != nil || len(files) != 0 {
		t.Fatalf("GitConflicts with no merge = %v, %v", files, err)
	}

	// A park whose parent git cannot read fails, and parks nothing.
	write(t, filepath.Join(repo, "left.txt"), "left\n")
	restore := plans.FailGit(t, gitIn(repo, headArgs))
	if sha, err := plans.GitPark(repo, "refs/koecode/test", "parked"); err == nil || sha != "" {
		t.Fatalf("GitPark with HEAD unreadable = %q, %v", sha, err)
	}
	if refs := gitT(t, repo, "for-each-ref", "refs/koecode"); refs != "" {
		t.Fatalf("a park was kept: %s", refs)
	}
	// A commit whose head git cannot read is an error, not "".
	if sha, err := plans.GitCommitAll(repo, "work"); err == nil || sha != "" {
		t.Fatalf("GitCommitAll with HEAD unreadable = %q, %v", sha, err)
	}
	restore()
	if parents := strings.Fields(gitT(t, repo, "rev-list", "--parents", "-n", "1", "HEAD")); len(parents) != 2 {
		t.Fatalf("the commit has no parent: %v", parents)
	}

	// A merge in conflict whose conflicts git cannot read is an error, and
	// so is a merge git refuses (a dirty tree), which leaves none in
	// progress.
	gitT(t, repo, "branch", "plan")
	gitT(t, repo, "checkout", "-q", "plan")
	write(t, filepath.Join(repo, "README.md"), "plan side\n")
	gitT(t, repo, "commit", "-q", "-am", "plan side")
	gitT(t, repo, "checkout", "-q", "main")
	write(t, filepath.Join(repo, "README.md"), "lane side\n")
	if files, err := plans.GitBringIn("plan", repo, "main"); err == nil || len(files) != 0 {
		t.Fatalf("GitBringIn into a dirty tree = %v, %v", files, err)
	} else if !strings.Contains(err.Error(), "git merge") {
		t.Fatalf("GitBringIn into a dirty tree: %v", err)
	}
	gitT(t, repo, "commit", "-q", "-am", "lane side")
	restore = plans.FailGit(t, gitIn(repo, conflictArgs))
	if files, err := plans.GitBringIn("plan", repo, "main"); err == nil || !strings.Contains(err.Error(), plans.GitKilled) {
		t.Fatalf("GitBringIn with conflicts unreadable = %v, %v", files, err)
	}
	if files, err := plans.GitBringIn("plan", repo, "main"); err == nil {
		t.Fatalf("GitBringIn with a merge in progress and conflicts unreadable = %v, nil", files)
	}
	restore()
	if files, err := plans.GitBringIn("plan", repo, "main"); err != nil || !slices.Equal(files, []string{"README.md"}) {
		t.Fatalf("GitBringIn with the merge in progress = %v, %v", files, err)
	}

	// A merge whose undo fails says so too.
	gitT(t, repo, "merge", "--abort")
	restore = plans.FailGit(t, gitIn(repo, []string{"merge", "--abort"}))
	err := plans.GitMerge("plan", repo, "main")
	restore()
	if err == nil || !strings.Contains(err.Error(), "git merge --abort: "+plans.GitKilled) {
		t.Fatalf("GitMerge whose undo failed: %v", err)
	}
}

// Whether a lane brings work to the plan branch is what git says of it
// before the merge. A git that cannot tell is an error, never «it brings
// work»: the lane is not merged, and nothing is told as delivered on a
// guess. Once git can tell, it is merged and said to have brought work, and
// a lane merged already brings none.
func TestLaneIsNotMergedWhenGitCannotTellWhatItBrings(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	newRepo(t, repo)
	gitT(t, repo, "checkout", "-q", "-b", "lane")
	write(t, filepath.Join(repo, "lane.txt"), "lane\n")
	gitT(t, repo, "add", "-A")
	gitT(t, repo, "commit", "-q", "-m", "work of the lane")
	gitT(t, repo, "checkout", "-q", "main")
	head := gitT(t, repo, "rev-parse", "HEAD")

	restore := plans.FailGit(t, gitIn(repo, []string{"merge-base", "--is-ancestor", "refs/heads/lane", "refs/heads/main"}))
	brought, err := plans.GitMergeLane("lane", repo, "main")
	restore()
	if err == nil || brought || !strings.Contains(err.Error(), "git merge-base --is-ancestor refs/heads/lane refs/heads/main: "+plans.GitKilled) {
		t.Fatalf("a lane git cannot compare with the plan branch: brought %v, %v", brought, err)
	}
	if got := gitT(t, repo, "rev-parse", "HEAD"); got != head || exists(filepath.Join(repo, "lane.txt")) {
		t.Fatal("the lane was merged without knowing what it brings")
	}

	if brought, err := plans.GitMergeLane("lane", repo, "main"); err != nil || !brought || !exists(filepath.Join(repo, "lane.txt")) {
		t.Fatalf("a lane with work: brought %v, %v", brought, err)
	}
	if brought, err := plans.GitMergeLane("lane", repo, "main"); err != nil || brought {
		t.Fatalf("a lane merged already: brought %v, %v", brought, err)
	}
}

// An integration that cannot read a head stops with git's reason before
// it changes anything it could not undo; what it did before is undone.
func TestIntegrateWithHeadUnreadable(t *testing.T) {
	for _, which := range []string{"worktree", "checkout"} {
		t.Run(which, func(t *testing.T) {
			f := newStepFixture(t)
			rec, wt := f.completeSteps(t, "Integrar")
			// The user's commit: integrating merges it into the plan worktree
			// first.
			write(t, filepath.Join(f.root, "NOTES.md"), "user\n")
			gitT(t, f.root, "add", "-A")
			gitT(t, f.root, "commit", "-q", "-m", "user's notes")
			before := map[string]string{f.root: gitT(t, f.root, "rev-parse", "HEAD"), wt: gitT(t, wt, "rev-parse", "HEAD")}

			dir := wt
			if which == "checkout" {
				dir = f.root
			}
			restore := plans.FailGit(t, gitIn(dir, headArgs))
			_, err := f.runs.Integrate(rec.Plan.ID)
			f.runs.Wait()
			restore()
			if err == nil || !strings.Contains(err.Error(), "git rev-parse HEAD: "+plans.GitKilled) {
				t.Fatalf("integrate with the %s's head unreadable: %v", which, err)
			}
			for d, h := range before {
				if gitT(t, d, "rev-parse", "HEAD") != h || !gitClean(t, d) {
					t.Fatalf("%s moved or was left dirty", d)
				}
			}
			if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusCompleted {
				t.Fatalf("plan %s", st)
			}
		})
	}
}
