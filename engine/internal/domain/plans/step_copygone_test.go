// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// The ways a completed plan's workspace goes: integrating the plan and
// archiving it.
var removalWays = map[string]func(f *stepFixture, planID string) (plans.Record, error){
	"integrate": func(f *stepFixture, planID string) (plans.Record, error) { return f.runs.Integrate(planID) },
	"archive":   func(f *stepFixture, planID string) (plans.Record, error) { return f.svc.Archive(f.user, planID) },
}

// Where a working copy was when its folder was removed by hand.
type goneAt int

const (
	// goneOnItsBranch: on the branch the plan gave it.
	goneOnItsBranch goneAt = iota
	// goneDetached: detached at the tip of its branch, a commit a branch has.
	goneDetached
	// goneOffEveryBranch: detached, with a commit made there since: one that
	// is in no branch.
	goneOffEveryBranch
)

// goneCopy is a completed plan one of whose working copies had its folder
// removed by hand, so git keeps its worktree listed, as prunable, at the
// commit it was at, which is returned with the plan. at says where the copy
// was then.
func goneCopy(t *testing.T, at goneAt) (f *stepFixture, rec plans.Record, head string) {
	t.Helper()
	f = newStepFixture(t)
	rec, _ = f.reviewedCopies(t)
	lane := rec.Plan.Run.Lanes[len(rec.Plan.Run.Lanes)-1]
	if at != goneOnItsBranch {
		gitT(t, lane.Path, "checkout", "-q", "--detach")
	}
	if at == goneOffEveryBranch {
		write(t, filepath.Join(lane.Path, "late.txt"), "late\n")
		gitT(t, lane.Path, "add", "-A")
		gitT(t, lane.Path, "commit", "-q", "-m", "made off the copy's branch")
	}
	head = strings.TrimSpace(gitT(t, lane.Path, "rev-parse", "HEAD"))
	if err := os.RemoveAll(lane.Path); err != nil {
		t.Fatal(err)
	}
	return f, rec, head
}

// A working copy detached from any branch, with a commit, whose folder was
// removed by hand, still shows in git's worktree list, as prunable.
// Integrating or archiving the plan would forget that worktree and lose the
// commit, which is in no branch. Neither does: both refuse, give the commit
// so its owner can put it on a branch, and change nothing. And what the
// refusal says to do is the way: with the commit on a branch, it goes on.
func TestNothingIsRemovedThatCouldCarryACommitInNoBranch(t *testing.T) {
	for name, way := range removalWays {
		t.Run(name, func(t *testing.T) {
			f, rec, head := goneCopy(t, goneOffEveryBranch)
			_, err := way(f, rec.Plan.ID)
			f.runs.Wait()
			if err == nil {
				t.Fatalf("%s removed a copy whose detached commit is in no branch", name)
			}
			short := head[:12]
			has(t, "the refusal", err.Error(), "at the commit "+short+", which is on no branch and a prune would forget",
				"put it on a branch (git -C ", " branch <name> "+short+") and try again; nothing was changed")
			if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusCompleted {
				t.Fatalf("the plan is %s, not left completed", st)
			}
			// The commit is still an object: nothing pruned the worktree.
			if out, cerr := exec.Command("git", "-C", f.root, "cat-file", "-e", head).CombinedOutput(); cerr != nil {
				t.Fatalf("the detached commit %s was lost: %v (%s)", head, cerr, out)
			}
			// On a branch, as the refusal says, the commit is kept, and the
			// plan is no longer held for it.
			gitT(t, f.root, "branch", "rescued", short)
			if _, err := way(f, rec.Plan.ID); err != nil {
				t.Fatalf("%s with the commit put on a branch, as its refusal said: %v", name, err)
			}
			f.runs.Wait()
			if got := strings.TrimSpace(gitT(t, f.root, "rev-parse", "rescued")); got != head {
				t.Fatalf("the branch the commit was put on is at %s, not %s", got, head)
			}
		})
	}
}

// The refusal is for a commit that is in no branch, and git is who says
// whether it is. A copy detached at a commit that a branch has, such as the
// tip of its own, and then removed by hand holds nothing a prune would lose:
// the plan is integrated, or archived, with nothing asked of it. The refusal
// once said «which is on no branch» of any detached copy that was gone.
func TestAGoneCopyDetachedAtACommitOfABranchIsNotRefused(t *testing.T) {
	for name, way := range removalWays {
		t.Run(name, func(t *testing.T) {
			f, rec, head := goneCopy(t, goneDetached)
			if in := gitT(t, f.root, "branch", "--contains", head); strings.TrimSpace(in) == "" {
				t.Fatalf("the commit %s the copy was detached at is in no branch", head)
			}
			got, err := way(f, rec.Plan.ID)
			f.runs.Wait()
			if err != nil {
				t.Fatalf("%s was refused for a gone copy detached at a commit a branch has: %v", name, err)
			}
			if got.Plan.Status == koewire.PlanStatusCompleted {
				t.Fatalf("%s left the plan completed", name)
			}
		})
	}
}

// A git that cannot tell whether the commit is in a branch is not taken for
// a commit that is in one: the plan is refused, saying that it could not
// tell, and nothing is removed.
func TestAGoneCopyGitCannotPlaceIsRefused(t *testing.T) {
	f, rec, head := goneCopy(t, goneDetached)
	plans.FailGit(t, func(_ string, args []string) bool { return len(args) > 0 && args[0] == "for-each-ref" })
	_, err := f.runs.Integrate(rec.Plan.ID)
	f.runs.Wait()
	refused(t, "integrating with a gone copy git cannot place", err,
		"at the commit "+head[:12]+", and could not tell whether it is in a branch (", plans.GitKilled+"): put it on one if it is in none",
		"nothing was changed")
	lacks(t, "the refusal", err.Error(), "which is on no branch")
	if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusCompleted {
		t.Fatalf("the plan is %s, not left completed", st)
	}
}

// A copy that is gone and that git lists on its branch is passed by: its
// commits are that branch's, so forgetting the worktree loses nothing, and
// nothing is asked of git about it. So the plan is integrated, or archived,
// also when git could not say which branches have its commit: the refusal
// of a commit git cannot place is only for a copy that was on no branch.
func TestAGoneCopyOnItsBranchIsNotRefused(t *testing.T) {
	for name, way := range removalWays {
		t.Run(name, func(t *testing.T) {
			f, rec, _ := goneCopy(t, goneOnItsBranch)
			lane := rec.Plan.Run.Lanes[len(rec.Plan.Run.Lanes)-1]
			if listed := gitT(t, f.root, "worktree", "list", "--porcelain"); !strings.Contains(listed, "branch refs/heads/"+lane.Branch+"\n") {
				t.Fatalf("git does not list the gone copy on its branch %s:\n%s", lane.Branch, listed)
			}
			plans.FailGit(t, func(_ string, args []string) bool { return len(args) > 0 && args[0] == "for-each-ref" })
			got, err := way(f, rec.Plan.ID)
			f.runs.Wait()
			if err != nil {
				t.Fatalf("%s was refused for a gone copy that is on its branch: %v", name, err)
			}
			if got.Plan.Status == koewire.PlanStatusCompleted {
				t.Fatalf("%s left the plan completed", name)
			}
		})
	}
}

// Removing the workspace of a plan forgets the worktree of a copy of its own
// whose folder is gone, and that one alone. The repository may keep others
// git lists the same way, another plan's or the user's own, and what one of
// them detached at a commit may be all that holds it: the engine once ran
// `git worktree prune`, which forgot every one of them.
func TestRemovingAPlansWorkspaceForgetsNoOtherGoneWorktree(t *testing.T) {
	for name, way := range removalWays {
		t.Run(name, func(t *testing.T) {
			f, rec, _ := goneCopy(t, goneOnItsBranch)
			lane := rec.Plan.Run.Lanes[len(rec.Plan.Run.Lanes)-1]
			// A worktree of the user's own, detached at a commit of its own,
			// whose folder went without git.
			mine := filepath.Join(t.TempDir(), "mine")
			gitT(t, f.root, "worktree", "add", "-q", "--detach", mine)
			write(t, filepath.Join(mine, "mine.txt"), "mine\n")
			gitT(t, mine, "add", "-A")
			gitT(t, mine, "commit", "-q", "-m", "the user's own, on no branch")
			head := strings.TrimSpace(gitT(t, mine, "rev-parse", "HEAD"))
			if err := os.RemoveAll(mine); err != nil {
				t.Fatal(err)
			}
			if _, err := way(f, rec.Plan.ID); err != nil {
				t.Fatal(err)
			}
			f.runs.Wait()
			listed := gitT(t, f.root, "worktree", "list", "--porcelain")
			if strings.Contains(listed, filepath.Base(lane.Path)+"\n") {
				t.Fatalf("git still lists the plan's gone copy %s:\n%s", lane.Path, listed)
			}
			if !strings.Contains(listed, "HEAD "+head+"\n") {
				t.Fatalf("the user's own gone worktree, at %s, was forgotten with the plan's:\n%s", head, listed)
			}
		})
	}
}
