// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// addRun appends worktree to the run of a plan, as an older engine or
// another repository of the plan left it.
func (f *buildFixture) addRun(t *testing.T, planID string, worktree koewire.PlanWorktree) {
	t.Helper()
	if _, err := f.s.Update(planID, func(r *plans.Record) error {
		r.Plan.Run.Worktrees = append(r.Plan.Run.Worktrees, worktree)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A folder that was a repository of its own when the plan started, now a
// folder of the monorepo, goes into the monorepo's branch: its old base
// branch neither stops the integration nor keeps a plan integrated by hand
// from being marked merged.
func TestIntegrateFolderNowInAMonorepo(t *testing.T) {
	stale := "swiftterm-2.0"
	for _, byHand := range []bool{false, true} {
		f := newStepFixture(t)
		rec, wt := f.completeSteps(t, "Monorepo")
		f.addRun(t, rec.Plan.ID, koewire.PlanWorktree{RepoRoot: filepath.Join(f.root, "app"), Path: filepath.Join(f.worktrees, "App"), BaseBranch: &stale})
		if byHand {
			gitT(t, f.root, "merge", "-q", "--ff-only", rec.Plan.Run.Branch)
			f.restart(t)
			if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusMerged {
				t.Fatalf("integrated by hand: %s", st)
			}
			continue
		}
		merged, err := f.runs.Integrate(rec.Plan.ID)
		f.runs.Wait()
		if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
			t.Fatalf("integrate: %v %s", err, merged.Plan.Status)
		}
		if !gitClean(t, f.root) || isDir(wt) {
			t.Fatal("the checkout is not clean or the worktree stayed")
		}
	}
}

// The folder of a worktree the run names that is still on disk and is no
// longer a working copy of the repository (the repository it was a worktree
// of became a folder of the monorepo, and its own .git went) is not asked to
// be on the plan branch: the plan is integrated by the plan's worktree, as
// when that folder is gone.
func TestIntegrateWithTheFolderOfAStaleWorktreeStillThere(t *testing.T) {
	stale := "swiftterm-2.0"
	for _, how := range []string{"an empty folder", "a .git file that points nowhere"} {
		t.Run(how, func(t *testing.T) {
			f := newStepFixture(t)
			rec, wt := f.completeSteps(t, "Monorepo")
			old := filepath.Join(f.worktrees, "App")
			if err := os.MkdirAll(old, 0o755); err != nil {
				t.Fatal(err)
			}
			if how != "an empty folder" {
				write(t, filepath.Join(old, ".git"), "gitdir: "+filepath.Join(f.root, "app", ".git", "worktrees", "App")+"\n")
			}
			f.addRun(t, rec.Plan.ID, koewire.PlanWorktree{RepoRoot: filepath.Join(f.root, "app"), Path: old, BaseBranch: &stale})
			merged, err := f.runs.Integrate(rec.Plan.ID)
			f.runs.Wait()
			if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
				t.Fatalf("integrate: %v %s", err, merged.Plan.Status)
			}
			if !gitClean(t, f.root) || isDir(wt) || !exists(filepath.Join(f.root, "app", "core.go")) {
				t.Fatal("the checkout is not clean, the worktree stayed or the plan's work is missing")
			}
		})
	}
}

// A worktree of the plan that git lists and cannot read is not known to be
// on the plan branch: nothing is integrated, and the refusal names it.
func TestIntegrateRefusesAWorktreeGitCannotRead(t *testing.T) {
	f := newStepFixture(t)
	rec, wt := f.completeSteps(t, "Ilegible")
	if err := os.Remove(filepath.Join(wt, ".git")); err != nil {
		t.Fatal(err)
	}
	user := gitT(t, f.root, "rev-parse", "HEAD")
	_, err := f.runs.Integrate(rec.Plan.ID)
	if err == nil {
		t.Fatal("integrated with a worktree git cannot read")
	}
	msg := err.Error()
	// Git lists a worktree whose link to the repository went as prunable:
	// the refusal says so, and how to go on.
	if !strings.HasPrefix(msg, "the plan's worktree "+wt+" could not be read (git symbolic-ref -q HEAD: ") ||
		!strings.HasSuffix(msg, "); nothing was changed. Git lists it as prunable, a worktree it has no working copy in any more, and on its branch: "+
			"with nothing of that folder to keep, forget it with `git worktree prune` in "+rec.Plan.Run.Worktrees[0].RepoRoot+" and try again") {
		t.Fatalf("the refusal does not name the worktree, or does not say how to go on: %s", msg)
	}
	// A person is told what git said of it, without the way round it.
	said, _ := texttest.String(wantDetail(t, err, texts.CodePlanErrorIntegrateFailed, nil), "error")
	if !strings.HasPrefix(said, wt+" could not be read (git symbolic-ref -q HEAD: ") || strings.Contains(said, "prune") {
		t.Fatalf("what a client is told git said: %s", said)
	}
	if gitT(t, f.root, "rev-parse", "HEAD") != user || !isDir(wt) {
		t.Fatal("the user's checkout moved or the worktree went")
	}
	if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusCompleted {
		t.Fatalf("plan %s, want completed", st)
	}
}

// A plan over two repositories integrates both or neither: a conflict in
// the second undoes the first's merge, and uncommitted changes in the way
// in the second stop it before anything changes.
func TestIntegrateIsAllOrNothing(t *testing.T) {
	f := newStepFixture(t)
	rec, wt := f.completeSteps(t, "Dos repositorios")
	branch := rec.Plan.Run.Branch
	// The user's commit in the first repository: integrating merges it into
	// the plan branch.
	write(t, filepath.Join(f.root, "NOTES.md"), "user\n")
	gitT(t, f.root, "add", "-A")
	gitT(t, f.root, "commit", "-q", "-m", "user's notes")

	other, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	newRepo(t, other)
	write(t, filepath.Join(other, ".gitignore"), "local.dat\ncache/\n")
	gitT(t, other, "add", "-A")
	gitT(t, other, "commit", "-q", "-m", "ignore the local files")
	otherWT := filepath.Join(f.worktrees, "other")
	gitT(t, other, "worktree", "add", "-q", "-b", branch, otherWT)
	for _, dir := range []string{other, otherWT} {
		if err := os.Mkdir(filepath.Join(dir, "cache"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(otherWT, "b.txt"), "plan\n")
	write(t, filepath.Join(otherWT, ".gitignore"), "")
	write(t, filepath.Join(otherWT, "local.dat"), "plan\n")
	write(t, filepath.Join(otherWT, "cache", "c.dat"), "plan\n")
	gitT(t, otherWT, "add", "-A")
	gitT(t, otherWT, "commit", "-q", "-m", "plan's b")
	main := "main"
	f.addRun(t, rec.Plan.ID, koewire.PlanWorktree{RepoRoot: other, Path: otherWT, BaseBranch: &main})

	head := func(dir string) string { return gitT(t, dir, "rev-parse", "HEAD") }
	unchanged := func(what string, before map[string]string) {
		t.Helper()
		for dir, h := range before {
			if head(dir) != h || !gitClean(t, dir) {
				t.Fatalf("%s: %s moved or was left dirty", what, dir)
			}
		}
		if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusCompleted {
			t.Fatalf("%s: plan %s", what, st)
		}
	}

	// A conflict in the second repository.
	write(t, filepath.Join(other, "b.txt"), "user\n")
	gitT(t, other, "add", "-A")
	gitT(t, other, "commit", "-q", "-m", "user's b")
	before := map[string]string{f.root: head(f.root), wt: head(wt), other: head(other), otherWT: head(otherWT)}
	if _, err := f.runs.Integrate(rec.Plan.ID); err == nil || !strings.Contains(err.Error(), "conflicts in b.txt") {
		t.Fatalf("conflict: %v", err)
	}
	unchanged("conflict", before)
	gitT(t, other, "reset", "-q", "--hard", "HEAD~1")

	// Uncommitted changes in the way in the second repository.
	write(t, filepath.Join(other, "b.txt"), "mine\n")
	before = map[string]string{f.root: head(f.root), wt: head(wt), otherWT: head(otherWT)}
	_, err = f.runs.Integrate(rec.Plan.ID)
	if err == nil || !strings.Contains(err.Error(), "uncommitted changes in files the plan changes (b.txt)") {
		t.Fatalf("in the way: %v", err)
	}
	wantDetail(t, err, texts.CodePlanErrorIntegrateUncommitted, map[string]any{"repo": other, "files": "b.txt"})
	unchanged("in the way", before)
	gitT(t, other, "clean", "-q", "-f")

	// A file git ignores there, whose only copy is that one, is in the way
	// too: git would write over it.
	before[other] = head(other)
	for _, name := range []string{"local.dat", "cache/c.dat"} {
		mine := filepath.Join(other, filepath.FromSlash(name))
		write(t, mine, "mine\n")
		_, err = f.runs.Integrate(rec.Plan.ID)
		if err == nil || !strings.Contains(err.Error(), "files git ignores that the plan adds ("+name+"): move or delete them") {
			t.Fatalf("ignored %s in the way: %v", name, err)
		}
		wantDetail(t, err, texts.CodePlanErrorIntegrateIgnored, map[string]any{"repo": other, "files": name})
		if b, _ := os.ReadFile(mine); string(b) != "mine\n" {
			t.Fatalf("the user's ignored %s has %q", name, b)
		}
		unchanged("ignored in the way", before)
		if err := os.Remove(mine); err != nil {
			t.Fatal(err)
		}
	}
	// One of another name in an ignored folder is not.
	write(t, filepath.Join(other, "cache", "other.dat"), "mine\n")

	merged, err := f.runs.Integrate(rec.Plan.ID)
	f.runs.Wait()
	if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("integrate: %v %s", err, merged.Plan.Status)
	}
	for _, repo := range []string{f.root, other} {
		if plans.GitBranchExists(branch, repo) {
			t.Fatalf("%s: the plan branch stayed", repo)
		}
	}
	if gitT(t, other, "show", "HEAD:b.txt") != "plan" {
		t.Fatal("the second repository did not get the plan's work")
	}
}

// What refuses to integrate a completed plan says why to its two readers:
// whoever reads the tools is told so in English, and a person in a client a
// code of the catalogue with what it is about. The user's checkout on no
// branch, uncommitted changes in the plan's worktree, a git that fails and,
// when what was already done could not be undone, that too. Nothing of the
// user's moves in any of them, and the plan stays completed.
func TestIntegrateRefusalsSayWhyToAClient(t *testing.T) {
	f := newStepFixture(t)
	rec, wt := f.completeSteps(t, "Rechazos")
	planID, repo := rec.Plan.ID, rec.Plan.Run.Worktrees[0].RepoRoot
	// A commit of the user's: integrating merges it into the plan branch
	// first, which is what a failure after it has to undo.
	write(t, filepath.Join(f.root, "NOTES.md"), "user\n")
	gitT(t, f.root, "add", "-A")
	gitT(t, f.root, "commit", "-q", "-m", "user's notes")
	user, plan := gitT(t, f.root, "rev-parse", "HEAD"), gitT(t, wt, "rev-parse", "HEAD")
	// The worktree as git lists it, which is how the integration names it.
	listed, err := filepath.EvalSymlinks(wt)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(what, message, code string, args map[string]any) koewire.Text {
		t.Helper()
		_, err := f.runs.Integrate(planID)
		if err == nil || !strings.Contains(err.Error(), message) || rpc.Code(err) != koewire.RPCErrorCodeConflict {
			t.Fatalf("%s: refused with %v, want a conflict with %q", what, err, message)
		}
		if gitT(t, f.root, "rev-parse", "HEAD") != user {
			t.Fatalf("%s: the user's checkout moved", what)
		}
		if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
			t.Fatalf("%s: plan %s, want completed", what, st)
		}
		return wantDetail(t, err, code, args)
	}

	// The user's checkout on no branch.
	gitT(t, f.root, "checkout", "-q", "--detach")
	refused("on no branch", repo+" is not on a branch", texts.CodePlanErrorIntegrateNoBranch, map[string]any{"repo": repo})
	gitT(t, f.root, "checkout", "-q", "main")

	// Something uncommitted in the plan's worktree.
	write(t, filepath.Join(wt, "left.txt"), "left\n")
	refused("the plan's worktree with changes", "the plan's worktree "+listed+" has uncommitted changes: commit or discard them, then integrate again; nothing was changed",
		texts.CodePlanErrorIntegrateWorktreeUncommitted, map[string]any{"worktree": listed})
	if err := os.Remove(filepath.Join(wt, "left.txt")); err != nil {
		t.Fatal(err)
	}

	// Git fails at the fast-forward of the user's checkout: the merge into
	// the plan branch is undone, and a person is told what git said.
	forward := func(_ string, args []string) bool { return slices.Contains(args, "--ff-only") }
	restore := plans.FailGit(t, forward)
	said, _ := texttest.String(refused("git fails", plans.GitKilled, texts.CodePlanErrorIntegrateFailed, nil), "error")
	restore()
	if !strings.Contains(said, plans.GitKilled) || gitT(t, wt, "rev-parse", "HEAD") != plan {
		t.Fatalf("git fails: a client is told %q, and the plan's worktree is at %s", said, gitT(t, wt, "rev-parse", "HEAD"))
	}

	// And when that merge cannot be undone either, it says so, with what
	// failed and what is left as it was not.
	restore = plans.FailGit(t, func(dir string, args []string) bool { return forward(dir, args) || args[0] == "reset" })
	detail := refused("not undone", "; what was already done could not be undone: "+listed+" is not back at "+plan,
		texts.CodePlanErrorIntegrateNotUndone, nil)
	restore()
	failed, _ := texttest.String(detail, "error")
	left, _ := texttest.String(detail, "left")
	if !strings.Contains(failed, plans.GitKilled) || !strings.HasPrefix(left, listed+" is not back at "+plan) {
		t.Fatalf("not undone: a client is told that %q failed and %q is left", failed, left)
	}

	// With git back, the plan is integrated.
	merged, err := f.runs.Integrate(planID)
	f.runs.Wait()
	if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("integrate: %v %s", err, merged.Plan.Status)
	}
}

// The refusals of an integration that name files name the first of them
// and count the rest, to both readers: the files of the user's with
// uncommitted changes that the plan changes, and those in conflict with
// the user's branch. A client is given the count as a number of its own.
func TestIntegrateNamesTheFirstFilesAndCountsTheRest(t *testing.T) {
	f := newStepFixture(t)
	rec, wt := f.completeSteps(t, "Muchos ficheros")
	planID, repo, branch := rec.Plan.ID, rec.Plan.Run.Worktrees[0].RepoRoot, rec.Plan.Run.Branch
	const more = 3
	files := make([]string, plans.MaxFilesTold+more)
	for i := range files {
		files[i] = fmt.Sprintf("many-%02d.txt", i)
		write(t, filepath.Join(wt, files[i]), "plan\n")
	}
	gitT(t, wt, "add", "-A")
	gitT(t, wt, "commit", "-q", "-m", "plan's many files")
	named := strings.Join(files[:plans.MaxFilesTold], ", ")
	told := fmt.Sprintf("%s and %d more", named, more)

	// The same files, uncommitted in the user's checkout.
	for _, file := range files {
		write(t, filepath.Join(f.root, file), "mine\n")
	}
	_, err := f.runs.Integrate(planID)
	if err == nil || !strings.Contains(err.Error(), "uncommitted changes in files the plan changes ("+told+"): ") || strings.Contains(err.Error(), files[plans.MaxFilesTold]) {
		t.Fatalf("in the way: %v", err)
	}
	wantDetail(t, err, texts.CodePlanErrorIntegrateUncommittedMore, map[string]any{"repo": repo, "files": named, "more": more})

	// Ignored there.
	exclude := filepath.Join(f.root, ".git", "info", "exclude")
	write(t, exclude, "many-*\n")
	_, err = f.runs.Integrate(planID)
	if err == nil || !strings.Contains(err.Error(), "files git ignores that the plan adds ("+told+"): move or delete them") {
		t.Fatalf("ignored in the way: %v", err)
	}
	wantDetail(t, err, texts.CodePlanErrorIntegrateIgnoredMore, map[string]any{"repo": repo, "files": named, "more": more})
	write(t, exclude, "")

	// And committed there: a conflict in each.
	gitT(t, f.root, "add", "-A")
	gitT(t, f.root, "commit", "-q", "-m", "user's many files")
	_, err = f.runs.Integrate(planID)
	if err == nil || !strings.HasPrefix(err.Error(), "conflicts in "+told+" between the user's branch main and the plan branch "+branch) {
		t.Fatalf("conflict: %v", err)
	}
	wantDetail(t, err, texts.CodePlanErrorIntegrateConflictMore, map[string]any{
		"files": named, "base": "main", "branch": branch, "worktree": folderkey.Resolved(wt), "more": more})
	if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
		t.Fatalf("plan %s, want completed", st)
	}
}

// Marking merged a plan the user integrated by hand touches nothing of
// theirs, removes the worktree and keeps the plan branch while its commits
// are not in the user's branch.
func TestMarkIntegratedByHand(t *testing.T) {
	f := newStepFixture(t)
	rec, wt := f.completeSteps(t, "A mano")
	before := gitT(t, f.root, "rev-parse", "HEAD")
	merged, err := f.runs.MarkIntegratedAs(rec.Plan.ID, plans.Actor{})
	f.runs.Wait()
	if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("mark: %v %s", err, merged.Plan.Status)
	}
	if gitT(t, f.root, "rev-parse", "HEAD") != before {
		t.Fatal("the checkout moved")
	}
	if isDir(wt) {
		t.Fatal("the worktree stayed")
	}
	if !plans.GitBranchExists(rec.Plan.Run.Branch, f.root) {
		t.Fatal("the plan branch, not in the user's branch, was deleted")
	}
	if _, err := f.runs.MarkIntegratedAs(rec.Plan.ID, plans.Actor{}); err == nil {
		t.Fatal("a merged plan was marked again")
	}
}

// Marking by hand a plan whose repository git cannot read is refused, as
// integrating it is: whether its working copies are on their branches is
// not known, and its workspace goes with the mark. Nothing is marked and
// nothing is removed, and the refusal names the repository. Once it can be
// read the plan is marked.
func TestMarkIntegratedByHandRefusesARepositoryGitCannotRead(t *testing.T) {
	for model, makePlan := range completedPlans() {
		t.Run(model, func(t *testing.T) {
			m := makePlan(t)
			f, planID := m.f, m.rec.Plan.ID
			repo := m.rec.Plan.Run.Worktrees[0].RepoRoot
			if err := os.Rename(repo, repo+".away"); err != nil {
				t.Fatal(err)
			}
			_, err := f.runs.MarkIntegratedAs(planID, f.user)
			f.runs.Wait()
			wantErr(t, err, koewire.RPCErrorCodeConflict, "could not read the repository "+repo+" (is its disk mounted?); nothing was changed")
			wantDetail(t, err, texts.CodePlanErrorRepoUnreadable, map[string]any{"repo": repo})
			if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
				t.Fatalf("plan %s, want completed", st)
			}
			if !isDir(m.wt) {
				t.Fatal("the plan's worktree went")
			}
			if err := os.Rename(repo+".away", repo); err != nil {
				t.Fatal(err)
			}
			merged, err := f.runs.MarkIntegratedAs(planID, f.user)
			f.runs.Wait()
			if err != nil || merged.Plan.Status != koewire.PlanStatusMerged || isDir(m.wt) {
				t.Fatalf("by hand, with the repository back: %v, plan %s, worktree there %v", err, merged.Plan.Status, isDir(m.wt))
			}
		})
	}
}

// offItsBranch checks, for the completed plan rec whose worktree is wt,
// that nothing is integrated while that worktree is not on the plan
// branch: on a detached HEAD or on another branch, with commits made
// there, Integrate changes nothing, says where the worktree is and leaves
// the plan completed; back on the plan branch with those commits, the plan
// is integrated with them.
func offItsBranch(t *testing.T, f *buildFixture, rec plans.Record, wt string) {
	t.Helper()
	branch := rec.Plan.Run.Branch
	detachedWithACommit(t, wt)
	late := gitT(t, wt, "rev-parse", "HEAD")
	user, plan := gitT(t, f.root, "rev-parse", "HEAD"), gitT(t, f.root, "rev-parse", branch)
	refused := func(where string) {
		t.Helper()
		_, err := f.runs.Integrate(rec.Plan.ID)
		want := "the plan's worktree " + wt + " is not on its branch " + branch + ": " + where + ". Nothing is committed or merged there: put it back on " +
			branch + ", with the commits made off it that are to keep, and try again; nothing was changed"
		wantErr(t, err, koewire.RPCErrorCodeConflict, want)
		// A client is told where the copy is: on another branch, or at a
		// commit.
		if on, isBranch := strings.CutPrefix(where, "it is on "); isBranch {
			wantDetail(t, err, texts.CodePlanCopyOnOtherBranch, map[string]any{"path": wt, "branch": branch, "other": on})
		} else {
			wantDetail(t, err, texts.CodePlanCopyDetached, map[string]any{"path": wt, "branch": branch, "commit": late[:12]})
		}
		if gitT(t, f.root, "rev-parse", "HEAD") != user || gitT(t, f.root, "rev-parse", branch) != plan || gitT(t, wt, "rev-parse", "HEAD") != late {
			t.Fatalf("%s: the user's checkout, the plan branch or the worktree moved", where)
		}
		if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusCompleted {
			t.Fatalf("%s: plan %s, want completed", where, st)
		}
	}
	refused("its HEAD is detached at " + late[:12])
	gitT(t, wt, "checkout", "-q", "-b", "elsewhere")
	refused("it is on elsewhere")

	gitT(t, wt, "checkout", "-q", branch)
	gitT(t, wt, "merge", "-q", "--ff-only", late)
	merged, err := f.runs.Integrate(rec.Plan.ID)
	f.runs.Wait()
	if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("integrate, back on the plan branch: %v %s", err, merged.Plan.Status)
	}
	if !exists(filepath.Join(f.root, "late.txt")) {
		t.Error("what was put back on the plan branch did not reach the user's branch")
	}
}

// A plan whose worktree was left off the plan branch is not integrated
// from the branch alone.
func TestIntegrateRefusesAWorktreeOffThePlanBranch(t *testing.T) {
	f := newStepFixture(t)
	rec, wt := f.completeSteps(t, "Fuera de su rama")
	offItsBranch(t, f.buildFixture, rec, wt)
}

// entries are the names of what is in the folder dir.
func entries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range list {
		out = append(out, e.Name())
	}
	return out
}

// completedPlan is a completed plan of steps, with its worktree and how its
// engine starts again.
type completedPlan struct {
	f       *buildFixture
	rec     plans.Record
	wt      string
	restart func(t *testing.T)
}

// completedPlans makes a completed plan that worked in its worktree alone,
// and one whose steps worked in copies of their own.
func completedPlans() map[string]func(t *testing.T) completedPlan {
	return map[string]func(t *testing.T) completedPlan{
		"worktree alone": func(t *testing.T) completedPlan {
			f := newStepFixture(t)
			rec, wt := f.completeSteps(t, "Ya unida")
			return completedPlan{f.buildFixture, rec, wt, f.restart}
		},
		"steps": func(t *testing.T) completedPlan {
			f := newStepFixture(t)
			rec, wt := f.reviewedCopies(t)
			return completedPlan{f.buildFixture, rec, wt, f.restartEngine}
		},
	}
}

// integrationWays are the ways a completed plan comes to be merged with
// its workspace removed. Each returns the refusal it was given; the start
// is given none.
func integrationWays() map[string]func(t *testing.T, m completedPlan) error {
	return map[string]func(t *testing.T, m completedPlan) error{
		"integrate": func(t *testing.T, m completedPlan) error {
			_, err := m.f.runs.Integrate(m.rec.Plan.ID)
			return err
		},
		"by hand": func(t *testing.T, m completedPlan) error {
			_, err := m.f.runs.MarkIntegratedAs(m.rec.Plan.ID, m.f.user)
			return err
		},
		"start": func(t *testing.T, m completedPlan) error {
			m.restart(t)
			return nil
		},
	}
}

// With the plan branch already in the user's branch and a worktree of the
// plan off that branch with a commit made there, nothing marks the plan
// merged and nothing of its workspace is removed, however it is asked:
// integrating it, marking it integrated by hand, and the start that finds
// the branch in the user's. The commit is in no branch, and would go with
// the worktree. Whoever asks is told which worktree and where it is; back
// on the plan branch with that commit, the plan is integrated with it.
func TestNothingIsRemovedWithAWorktreeOffThePlanBranch(t *testing.T) {
	models, ways := completedPlans(), integrationWays()
	for model, makePlan := range models {
		for name, way := range ways {
			t.Run(model+"/"+name, func(t *testing.T) {
				m := makePlan(t)
				f, planID, branch, wt := m.f, m.rec.Plan.ID, m.rec.Plan.Run.Branch, m.wt
				gitT(t, f.root, "merge", "-q", "--ff-only", branch)
				detachedWithACommit(t, wt)
				late := gitT(t, wt, "rev-parse", "HEAD")
				user := gitT(t, f.root, "rev-parse", "HEAD")
				// Whatever is in the plan's folder before stays.
				folder := filepath.Dir(wt)
				before := entries(t, folder)

				err := way(t, m)
				f.runs.Wait()
				if name != "start" {
					wantErr(t, err, koewire.RPCErrorCodeConflict, "the plan's worktree "+wt+" is not on its branch "+branch+": its HEAD is detached at "+late[:12]+
						". Nothing is committed or merged there: put it back on "+branch+", with the commits made off it that are to keep, and try again; nothing was changed")
				}
				if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
					t.Fatalf("plan %s, want completed", st)
				}
				if !isDir(wt) || gitT(t, wt, "rev-parse", "HEAD") != late || !plans.GitBranchExists(branch, f.root) {
					t.Fatal("the worktree, the commit made off the plan branch or the plan branch went")
				}
				for _, l := range m.rec.Plan.Run.Lanes {
					if !isDir(l.Path) {
						t.Errorf("the working copy %s went", l.Path)
					}
				}
				if after := entries(t, folder); !slices.Equal(after, before) {
					t.Errorf("the plan's folder had %v and has %v", before, after)
				}
				if gitT(t, f.root, "rev-parse", "HEAD") != user {
					t.Fatal("the user's checkout moved")
				}

				// Back on the plan branch with that commit: it is integrated.
				gitT(t, wt, "checkout", "-q", branch)
				gitT(t, wt, "merge", "-q", "--ff-only", late)
				merged, err := f.runs.Integrate(planID)
				f.runs.Wait()
				if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
					t.Fatalf("integrate, back on the plan branch: %v %s", err, merged.Plan.Status)
				}
				if !exists(filepath.Join(f.root, "late.txt")) || isDir(wt) {
					t.Error("what was put back on the plan branch did not reach the user's branch, or the worktree stayed")
				}
			})
		}
	}
}

// The copy of a step is a working copy of the plan as its worktree is: with one off its own branch, a commit made there is in no
// branch, and it would go with the copy when the plan's workspace is
// removed. So nothing is integrated and nothing is removed, however the
// plan comes to be merged, and the refusal names the copy and says where
// it is. Back on its branch with that commit, the plan is integrated, and
// the commit stays in the copy's branch, which is kept.
func TestNothingIsRemovedWithACopyOffItsBranch(t *testing.T) {
	models := completedPlans()
	// Only the plan whose steps worked in copies of their own has them.
	delete(models, "worktree alone")
	for model, makePlan := range models {
		for name, way := range integrationWays() {
			t.Run(model+"/"+name, func(t *testing.T) {
				m := makePlan(t)
				f, planID, branch := m.f, m.rec.Plan.ID, m.rec.Plan.Run.Branch
				if len(m.rec.Plan.Run.Lanes) == 0 {
					t.Fatal("the plan has no working copy beside its worktree")
				}
				lane := m.rec.Plan.Run.Lanes[0]
				if name != "integrate" {
					gitT(t, f.root, "merge", "-q", "--ff-only", branch)
				}
				detachedWithACommit(t, lane.Path)
				late := gitT(t, lane.Path, "rev-parse", "HEAD")
				user := gitT(t, f.root, "rev-parse", "HEAD")

				err := way(t, m)
				f.runs.Wait()
				if name != "start" {
					wantErr(t, err, koewire.RPCErrorCodeConflict, "the plan's working copy "+lane.Path+" is not on its branch "+lane.Branch+": its HEAD is detached at "+late[:12]+
						". Nothing is committed or merged there: put it back on "+lane.Branch+", with the commits made off it that are to keep, and try again; nothing was changed")
					wantDetail(t, err, texts.CodePlanCopyDetached, map[string]any{"path": lane.Path, "branch": lane.Branch, "commit": late[:12]})
				}
				if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
					t.Fatalf("plan %s, want completed", st)
				}
				if !isDir(lane.Path) || gitT(t, lane.Path, "rev-parse", "HEAD") != late || !isDir(m.wt) || !plans.GitBranchExists(branch, f.root) {
					t.Fatal("the copy, the commit made off its branch, the plan's worktree or the plan branch went")
				}
				if gitT(t, f.root, "rev-parse", "HEAD") != user {
					t.Fatal("the user's checkout moved")
				}

				// Back on its branch with that commit: the plan is integrated,
				// and the commit, which the plan branch never had, stays in the
				// branch of the copy.
				gitT(t, lane.Path, "checkout", "-q", lane.Branch)
				gitT(t, lane.Path, "merge", "-q", "--ff-only", late)
				merged, err := f.runs.Integrate(planID)
				f.runs.Wait()
				if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
					t.Fatalf("integrate, back on its branch: %v %s", err, merged.Plan.Status)
				}
				if isDir(lane.Path) || isDir(m.wt) {
					t.Error("the workspace of the merged plan stayed")
				}
				if in := gitT(t, f.root, "for-each-ref", "--contains", late, "--format=%(refname:short)"); in != lane.Branch {
					t.Errorf("the commit put back on %s is in %q", lane.Branch, in)
				}
				if kept := merged.Integrated.Kept; !slices.Equal(kept, []string{lane.Branch}) {
					t.Errorf("the plan says these branches stay: %q, want %s", kept, lane.Branch)
				}
			})
		}
	}
}

// Archiving or deleting a plan removes its workspace with nothing
// integrated, so it asks the same of its working copies: with the plan's
// worktree, or the copy of a step, off its branch, a commit made there is
// in no branch and would go with the copy. Nothing is archived or deleted
// and nothing is removed, and the refusal names the copy and says where it
// is. Back on its branch with that commit, the plan is archived and the
// commit stays in a branch, which is kept: it was never integrated. A
// repository git cannot read stops neither: nothing can be asked of it,
// and a plan whose repository is gone is still to be archived or deleted.
func TestNothingIsArchivedOrDeletedWithACopyOffItsBranch(t *testing.T) {
	retire := map[string]func(m completedPlan) error{
		"archive": func(m completedPlan) error {
			_, err := m.f.svc.Archive(m.f.user, m.rec.Plan.ID)
			return err
		},
		"delete": func(m completedPlan) error {
			_, err := m.f.svc.Delete(m.f.user, m.rec.Plan.ID)
			return err
		},
	}
	// The copy that is off its branch, with what it is called and its branch.
	copies := map[string]func(m completedPlan) (what, path, branch string){
		"the plan's worktree": func(m completedPlan) (string, string, string) {
			return "the plan's worktree", m.wt, m.rec.Plan.Run.Branch
		},
		"the copy of a step": func(m completedPlan) (string, string, string) {
			lane := m.rec.Plan.Run.Lanes[0]
			return "the plan's working copy", lane.Path, lane.Branch
		},
	}
	for model, makePlan := range completedPlans() {
		for how, do := range retire {
			for which, pick := range copies {
				if model == "worktree alone" && which == "the copy of a step" {
					// This plan works in its worktree alone.
					continue
				}
				t.Run(model+"/"+how+"/"+which, func(t *testing.T) {
					m := makePlan(t)
					f, planID := m.f, m.rec.Plan.ID
					what, path, branch := pick(m)
					detachedWithACommit(t, path)
					late := gitT(t, path, "rev-parse", "HEAD")

					err := do(m)
					f.runs.Wait()
					wantErr(t, err, koewire.RPCErrorCodeConflict, what+" "+path+" is not on its branch "+branch+": its HEAD is detached at "+late[:12]+
						". Nothing is committed or merged there: put it back on "+branch+", with the commits made off it that are to keep, and try again; nothing was changed")
					wantDetail(t, err, texts.CodePlanCopyDetached, map[string]any{"path": path, "branch": branch, "commit": late[:12]})
					if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
						t.Fatalf("plan %s, want completed", st)
					}
					if !isDir(path) || gitT(t, path, "rev-parse", "HEAD") != late || !isDir(m.wt) {
						t.Fatal("the copy, or the commit made off its branch, went")
					}

					gitT(t, path, "checkout", "-q", branch)
					gitT(t, path, "merge", "-q", "--ff-only", late)
					if err := do(m); err != nil {
						t.Fatalf("%s, back on its branch: %v", how, err)
					}
					f.runs.Wait()
					if isDir(path) || isDir(m.wt) {
						t.Error("the workspace of the plan stayed")
					}
					if in := gitT(t, f.root, "for-each-ref", "--contains", late, "--format=%(refname:short)"); in != branch {
						t.Errorf("the commit put back on %s is in %q", branch, in)
					}
				})
			}
			t.Run(model+"/"+how+"/a repository git cannot read", func(t *testing.T) {
				m := makePlan(t)
				repo := m.rec.Plan.Run.Worktrees[0].RepoRoot
				if err := os.Rename(repo, repo+".moved"); err != nil {
					t.Fatal(err)
				}
				if err := do(m); err != nil {
					t.Fatalf("%s with the repository gone: %v", how, err)
				}
				m.f.runs.Wait()
			})
		}
	}
}

// completedIn is a completed plan, with its fixture and the plan's
// worktree: file is one the plan changed, as the user's checkout names it.
type completedIn struct {
	f    *buildFixture
	rec  plans.Record
	wt   string
	file string
}

var completedModels = map[string]func(t *testing.T) completedIn{
	"worktree alone": func(t *testing.T) completedIn {
		f := newStepFixture(t)
		rec, wt := f.completeSteps(t, "Conflicto")
		return completedIn{f.buildFixture, rec, wt, filepath.Join("app", "core.go")}
	},
	"steps": func(t *testing.T) completedIn {
		f := newStepFixture(t)
		rec, wt := f.reviewedCopies(t)
		return completedIn{f.buildFixture, rec, wt, "left.txt"}
	},
}

// A conflict between the user's branch and the plan branch stops the
// integration with nothing moved, and the refusal says where it is
// resolved: by hand in the plan's worktree, which it names, and then the
// plan is integrated again. That way is the one that works, whether the
// plan worked in its worktree alone or in copies too.
func TestIntegrationConflictSaysWhereItIsResolved(t *testing.T) {
	for model, makePlan := range completedModels {
		t.Run(model, func(t *testing.T) {
			m := makePlan(t)
			f, planID, branch, wt := m.f, m.rec.Plan.ID, m.rec.Plan.Run.Branch, m.wt
			write(t, filepath.Join(f.root, m.file), "the user's\n")
			gitT(t, f.root, "add", "-A")
			gitT(t, f.root, "commit", "-q", "-m", "the user's")
			user, plan := gitT(t, f.root, "rev-parse", "HEAD"), gitT(t, wt, "rev-parse", "HEAD")

			_, err := f.runs.Integrate(planID)
			f.runs.Wait()
			wantErr(t, err, koewire.RPCErrorCodeConflict, "conflicts in "+filepath.ToSlash(m.file)+" between the user's branch main and the plan branch "+branch+
				": the merge was undone. Resolve them by hand in the plan's worktree "+folderkey.Resolved(wt)+" (merge main there and commit the result), then integrate again")
			// A client is told the same: the files, the two branches and
			// where the conflict is resolved.
			wantDetail(t, err, texts.CodePlanErrorIntegrateConflict, map[string]any{
				"files": filepath.ToSlash(m.file), "base": "main", "branch": branch, "worktree": folderkey.Resolved(wt)})
			if gitT(t, f.root, "rev-parse", "HEAD") != user || gitT(t, wt, "rev-parse", "HEAD") != plan || !gitClean(t, f.root) || !gitClean(t, wt) {
				t.Fatal("the user's checkout or the plan's worktree moved, or was left in the middle of the merge")
			}
			if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
				t.Fatalf("plan %s, want completed", st)
			}

			// What the refusal says to do: merge the user's branch in the
			// plan's worktree, resolve, commit, and integrate again.
			if out, err := gitFails(wt, "merge", "main"); err == nil {
				t.Fatalf("merging the user's branch by hand did not conflict: %s", out)
			}
			write(t, filepath.Join(wt, m.file), "both\n")
			gitT(t, wt, "add", "-A")
			gitT(t, wt, "commit", "-q", "-m", "resolved by hand")
			merged, err := f.runs.Integrate(planID)
			f.runs.Wait()
			if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
				t.Fatalf("integrate, once resolved by hand: %v %s", err, merged.Plan.Status)
			}
			if got := gitT(t, f.root, "show", "HEAD:"+filepath.ToSlash(m.file)); got != "both" {
				t.Errorf("the user's branch has %q, want what was resolved by hand", got)
			}
		})
	}
}

// gitFails runs a git in dir that is expected to fail, and returns what it
// said.
func gitFails(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_EDITOR=true")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// keptNote is what an integrated plan says of the one branch of a working
// copy that stays.
func keptNote(branch string) string {
	return " The branch " + branch + ", of one of its working copies, stays in the repository: what was committed on it was never merged into the plan branch " +
		"(the work of a step that was skipped), so it is not in the user's branch, and the engine does not delete work that was not delivered. " +
		"Delete it when it is not wanted."
}
