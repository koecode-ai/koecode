// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Integrating a completed plan into the user's branches, and marking merged
// one the user integrated by hand. It is the same for every plan, whatever it
// is made of: what is integrated is the plan branch, where every working copy
// of the plan delivered its work.

// Integrate brings the user's branch up to the plan branch: the base
// branch goes into the plan branch first, inside the worktree, so the
// user's side is a plain fast-forward. It is all or nothing across the
// plan's repositories: every one is checked before anything changes (a
// checkout on another branch, uncommitted changes in the way), and a merge
// or fast-forward that still fails undoes what the others did; the plan
// then stays completed. Integrated, the plan is merged and its worktrees,
// builds and branch are removed. Git runs outside the service's lock.
func (rs *RunService) Integrate(planID string) (Record, error) {
	return rs.IntegrateAs(planID, Actor{}, false)
}

// IntegrateAs is Integrate by actor, who closes every inbox item of the
// plan. A plan with changes that no review covers (Plan.unreviewed) is
// integrated only with acceptUnreviewed: without it nothing is integrated,
// and the refusal says which steps they are (Record.notIntegrated). The
// engine keeps nobody from integrating such a plan; it has them say so
// first, and keeps that, with who said it, among what was decided of the
// plan.
func (rs *RunService) IntegrateAs(planID string, actor Actor, acceptUnreviewed bool) (Record, error) {
	return rs.integrateWith(planID, actor, integration{how: IntegratedByEngine, git: integrateRun, acceptUnreviewed: acceptUnreviewed})
}

// MarkIntegratedAs marks merged a completed plan the user integrated by
// hand, however (a squash, a cherry-pick, a merge of their own): nothing of
// the user's checkouts is touched. Its worktrees and builds go as on
// Integrate, what they held uncommitted is parked first, and the plan
// branch is kept wherever its commits are not in the user's branch
// (RemoveWorkspace). A worktree of the plan that is off the plan branch
// stops it as it stops Integrate (copiesOnBranch): what was committed there
// would go with the worktree. The engine integrates nothing, so it asks
// nobody to accept what no review covers.
func (rs *RunService) MarkIntegratedAs(planID string, actor Actor) (Record, error) {
	return rs.integrateWith(planID, actor, integration{how: IntegratedByHand})
}

// integration is how a completed plan is integrated.
type integration struct {
	// how is what the plan's file keeps of it (Record.Integrated).
	how IntegratedHow
	// git is the git that integrates it, which says the repositories it
	// integrated nothing in, since the plan branch was gone from them; nil
	// when the user integrated it by hand, and the engine integrates nothing.
	git func(*koewire.PlanRunInfo) (gone []string, err error)
	// acceptUnreviewed: whoever asks accepts to integrate what no review
	// covers.
	acceptUnreviewed bool
}

// errNotCompleted refuses to integrate a plan that is not completed.
func errNotCompleted() *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, "only a completed plan can be integrated", texts.PlanErrorNotCompleted())
}

// integrateWith runs git (integrateRun, or nothing) on a completed plan, one
// integration at a time, and marks it merged when git succeeds. Before any
// git, a plan with changes that no review covers is refused unless whoever
// asks accepted them, and that acceptance is saved. Before any git that
// changes something, every working copy of the plan must be on the plan
// branch (copiesOnBranch), however the plan is integrated: the workspace
// goes with it.
func (rs *RunService) integrateWith(planID string, actor Actor, how integration) (Record, error) {
	planID = ids.Norm(planID)
	rec, err := rs.svc.store.Get(planID)
	if err != nil {
		return Record{}, err
	}
	run := rec.Plan.Run
	if rec.Plan.Status != koewire.PlanStatusCompleted || run == nil {
		return Record{}, errNotCompleted()
	}
	by := rs.decider(&rec, actor)
	unreviewed := how.git != nil && rec.unreviewed()
	if unreviewed && !how.acceptUnreviewed {
		return Record{}, rec.notIntegrated()
	}
	// One integration at a time: its git runs in the plan's worktrees and
	// the user's checkout, and archiving or deleting the plan waits too. The
	// removal the engine does at its start takes the same mark.
	ok, done := rs.startIntegrating(planID)
	if !ok {
		return Record{}, errIntegrating(&rec.Plan)
	}
	defer done()
	if unreviewed {
		if err := rs.acceptUnreviewed(planID, by); err != nil {
			return Record{}, err
		}
	}
	if err := copiesOnBranch(run); err != nil {
		return Record{}, err
	}
	// Where the plan branch was gone the engine integrated nothing and did
	// not see its work in the user's branch: the git that integrates says
	// where, from the one reading it decided what to integrate with, so the
	// note does not claim work it did not bring in, and no second reading
	// can fail and leave them out.
	var gone []string
	if how.git != nil {
		var err error
		if gone, err = how.git(run); err != nil {
			if pe, ok := errors.AsType[*rpc.Error](err); ok {
				return Record{}, pe
			}
			return Record{}, integrateFailed(saidBy(err), err)
		}
	}
	return rs.markIntegrated(planID, Integrated{How: how.how, By: by, Kept: undelivered(run), Gone: gone})
}

// integrateFailed refuses to integrate a plan for a failure of git that has
// no refusal of its own: message for whoever reads the tools, and what git
// said, failure, for a person in a client.
func integrateFailed(message string, failure error) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, said(message), texts.PlanErrorIntegrateFailed(saidBy(failure)))
}

// integrateNotUndone refuses when a step of the integration failed, err,
// and undoing what the earlier steps had done failed too, leaving left:
// both are cut to their limit (saidBy, said) so neither travels whole.
func integrateNotUndone(err error, left []string) *rpc.Error {
	failed, undone := saidBy(err), said(strings.Join(left, "; "))
	return rpc.Fail(koewire.RPCErrorCodeConflict, failed+"; what was already done could not be undone: "+undone,
		texts.PlanErrorIntegrateNotUndone(failed, undone))
}

// errNoBranch refuses to integrate into a checkout of the user's that is
// on no branch.
func errNoBranch(repo string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, repo+" is not on a branch", texts.PlanErrorIntegrateNoBranch(repo))
}

// acceptUnreviewed saves that by, who integrates the completed plan,
// accepted the changes of it that no review covers, before any git: an
// integration that then stops, or an engine that does, keeps it.
func (rs *RunService) acceptUnreviewed(planID string, by *Decider) error {
	rs.lock()
	defer rs.unlock()
	_, err := rs.svc.store.Update(planID, func(r *Record) error {
		if r.Plan.Status != koewire.PlanStatusCompleted {
			return errNotCompleted()
		}
		r.acceptedUnreviewed(by, rs.now())
		return nil
	})
	return err
}

// repoIntegration is one repository of a plan's integration.
type repoIntegration struct {
	// repo is the repository's root, the user's checkout.
	repo string
	// base is the branch the plan branch goes into.
	base string
	// worktree is the plan's worktree on the plan branch in repo; "" when
	// there is none any more.
	worktree string
	// done: the plan branch is already in base, or gone.
	done bool
	// gone: repo has no plan branch any more. Whether its commits are in
	// base is then not known: a branch deleted before it was merged takes
	// them with it.
	gone bool
}

// integrations reads, changing nothing, where each repository of run is
// integrated. A repository counts once, whatever number of the run's
// worktrees name it: a folder that was a repository of its own when the
// plan started and is now a folder of another (a monorepo) goes into that
// repository's branch, not into the one it was on then. The base is the
// one recorded for the repository's own root and, with none recorded, the
// branch its checkout is on.
func integrations(run *koewire.PlanRunInfo) ([]repoIntegration, error) {
	var out []repoIntegration
	for _, w := range run.Worktrees {
		top, ok := gitToplevel(w.RepoRoot)
		if !ok {
			return nil, unreadable(w.RepoRoot)
		}
		i := slices.IndexFunc(out, func(r repoIntegration) bool { return r.repo == top })
		if i < 0 {
			out = append(out, repoIntegration{repo: top})
			i = len(out) - 1
		}
		if w.RepoRoot == top && w.BaseBranch != nil && *w.BaseBranch != "" {
			out[i].base = *w.BaseBranch
		}
	}
	for i := range out {
		r := &out[i]
		exists, known := gitBranchState(run.Branch, r.repo)
		switch {
		case !known:
			return nil, unreadable(r.repo)
		case !exists:
			r.done, r.gone = true, true
			continue
		}
		if r.base == "" {
			if r.base = gitCurrentBranch(r.repo); r.base == "" {
				return nil, errNoBranch(r.repo)
			}
		}
		r.done = gitIsIntegrated(run.Branch, r.base, r.repo)
		worktrees, err := gitWorktrees(r.repo)
		if err != nil {
			return nil, unreadable(r.repo)
		}
		r.worktree = worktreeOn(worktrees, run.Branch)
	}
	return out, nil
}

// copiesOnBranch is the rule of a working copy and its branch (gitOnBranch)
// for a completed plan, asked before it is integrated and before its
// workspace is removed, whoever integrated it: every working copy of the
// plan that is still one must be on its branch, the plan's worktree on the
// plan branch and the copy of each step (run.Lanes) on its own.
// What was committed in one that is not is in no branch: integrating the
// plan branch alone would leave it out, and removing the copy would lose
// it. So with one off its branch nothing is integrated and nothing is
// removed, the error says which copy and where it is, and the plan stays
// completed until its owner puts it back.
//
// Which folders are working copies is what git lists for the repository
// (gitWorktrees). A folder the run names that git does not list is not one,
// whatever is in it: the worktree of a repository that has since become a
// folder of another is nobody's working copy, and nothing is asked of it.
// Nor of one whose folder is gone. One git lists whose folder is there and
// cannot be read is refused, and the refusal says how to go on when git
// lists it as prunable (prunableWayOut).
func copiesOnBranch(run *koewire.PlanRunInfo) error { return copiesAsked(run, true) }

// copiesNotOff is copiesOnBranch for a plan that is archived or deleted,
// whose workspace goes with nothing integrated: a working copy git says is
// off its branch stops it the same way, since what was committed there
// would go with the copy. A repository or a copy git cannot read does not:
// nothing can be asked of it, its removal parks and removes nothing either
// (RemoveWorkspace leaves what git cannot park or remove), and a plan whose
// repository is gone is still to be archived or deleted.
func copiesNotOff(run *koewire.PlanRunInfo) error { return copiesAsked(run, false) }

// copiesAsked asks the rule of every working copy of run. unread says
// whether a repository or a copy git cannot read stops it too.
func copiesAsked(run *koewire.PlanRunInfo, unread bool) error {
	// listed is what git lists for each repository, read once, or why not.
	type listing struct {
		worktrees []worktreeEntry
		err       error
	}
	listed := map[string]listing{}
	// on asks it of the copy of repo at path, which is to be on branch;
	// what is how the refusal names it.
	on := func(what, repo, path, branch string) error {
		l, read := listed[repo]
		if !read {
			l.worktrees, l.err = gitWorktrees(repo)
			listed[repo] = l
		}
		if l.err != nil {
			if unread {
				return unreadable(repo)
			}
			return nil
		}
		e := worktreeAt(l.worktrees, path)
		if e == nil {
			return nil
		}
		if _, serr := os.Stat(path); serr != nil {
			// The folder is gone, but git still lists its worktree, as prunable.
			// Detached from any branch it may be at a commit that is in none,
			// which a prune would forget: git says whether one has it
			// (gitInABranch), and with none this refuses and gives the commit,
			// so its owner can put it on a branch. In a branch, as on its own,
			// a prune loses nothing there, and nothing is asked of it. A git
			// that cannot tell is not taken for either: it is refused too,
			// saying that, since the removal that follows would forget it.
			if e.prunable && e.branch == "" && e.head != "" {
				commit := shortSHA(e.head)
				gone := what + " " + path + " is gone, but git still lists its worktree at the commit " + commit
				way := "(git -C " + repo + " branch <name> " + commit + ") and try again; nothing was changed"
				switch kept, err := gitInABranch(e.head, repo); {
				case err != nil:
					message := gone + ", and could not tell whether it is in a branch (" + saidBy(err) + "): put it on one if it is in none " + way
					return integrateFailed(message, &gitError{Message: message})
				case !kept:
					message := gone + ", which is on no branch and a prune would forget: put it on a branch " + way
					return integrateFailed(message, &gitError{Message: message})
				}
			}
			return nil
		}
		err := gitOnBranch(path, branch)
		if err == nil {
			return nil
		}
		_, off := errors.AsType[*offBranchError](err)
		if !off && !unread {
			return nil
		}
		// The error names the copy, whatever it is.
		message := what + " " + saidBy(err) + "; nothing was changed"
		if detail, ok := offBranchText(err); ok {
			return rpc.Fail(koewire.RPCErrorCodeConflict, message, detail)
		}
		if !off {
			message += prunableWayOut(*e, repo, branch)
		}
		return integrateFailed(message, err)
	}
	for _, w := range run.Worktrees {
		if err := on("the plan's worktree", w.RepoRoot, w.Path, run.Branch); err != nil {
			return err
		}
	}
	for _, l := range run.Lanes {
		if err := on("the plan's working copy", l.RepoRoot, l.Path, l.Branch); err != nil {
			return err
		}
	}
	return nil
}

// prunableWayOut is what the refusal of a working copy git cannot read
// adds when git lists it, e, as prunable: what is there now, a folder
// made again where the worktree was or a checkout that lost its link to
// the repository, is no working copy, and git keeps the entry until it is
// pruned, which nothing says by itself. It says how to go on, and what goes with
// it when git had the copy off its branch, where what was committed is in
// no branch. "" for an entry that is not prunable.
func prunableWayOut(e worktreeEntry, repo, branch string) string {
	if !e.prunable {
		return ""
	}
	listed := ". Git lists it as prunable, a worktree it has no working copy in any more"
	if e.branch != branch {
		return listed + ", and not on its branch " + branch + ": `git worktree prune` in " + repo +
			" forgets it, with whatever was committed there off the branch"
	}
	return listed + ", and on its branch: with nothing of that folder to keep, forget it with `git worktree prune` in " + repo + " and try again"
}

// unreadable refuses what was asked of a plan whose repository git cannot
// read.
func unreadable(repo string) error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, "could not read the repository "+repo+" (is its disk mounted?); nothing was changed",
		texts.PlanErrorRepoUnreadable(repo))
}

// integrateRun is the git of Integrate: the checks of every repository,
// then the merges of each base into the plan's worktrees, then the
// fast-forwards of the user's checkouts; a step that fails undoes the ones
// before it. Its caller has checked that every working copy of the plan is
// on the plan branch (copiesOnBranch). gone are the repositories it
// integrated nothing in, since they had no plan branch any more: it says so
// from the reading it decided with, which is the only one there is.
func integrateRun(run *koewire.PlanRunInfo) (gone []string, err error) {
	repos, err := integrations(run)
	if err != nil {
		return nil, err
	}
	for _, r := range repos {
		if r.done {
			continue
		}
		current := gitCurrentBranch(r.repo)
		if current == "" {
			return nil, errNoBranch(r.repo)
		}
		if current != r.base {
			return nil, rpc.Fail(koewire.RPCErrorCodeConflict,
				r.repo+" is on branch "+current+", not "+r.base+": switch to "+r.base+" or integrate "+run.Branch+" by hand",
				texts.PlanErrorIntegrateWrongBranch(r.repo, current, r.base))
		}
		if r.worktree != "" {
			if dirty, err := gitHasChanges(r.worktree); err != nil || dirty {
				return nil, rpc.Fail(koewire.RPCErrorCodeConflict,
					"the plan's worktree "+r.worktree+" has uncommitted changes: commit or discard them, then integrate again; nothing was changed",
					texts.PlanErrorIntegrateWorktreeUncommitted(r.worktree))
			}
		}
		uncommitted, ignored := gitInTheWay(r.repo, r.base, run.Branch)
		if files := uncommitted; len(files) > 0 {
			list, more := filesNamed(files)
			detail := texts.PlanErrorIntegrateUncommitted(r.repo, list)
			if more > 0 {
				detail = texts.PlanErrorIntegrateUncommittedMore(r.repo, list, more)
			}
			return nil, rpc.Fail(koewire.RPCErrorCodeConflict,
				r.repo+" has uncommitted changes in files the plan changes ("+filesTold(files)+"): commit or stash them, then integrate again; nothing was changed",
				detail)
		}
		// Neither a commit nor a stash takes these.
		if files := ignored; len(files) > 0 {
			list, more := filesNamed(files)
			detail := texts.PlanErrorIntegrateIgnored(r.repo, list)
			if more > 0 {
				detail = texts.PlanErrorIntegrateIgnoredMore(r.repo, list, more)
			}
			return nil, rpc.Fail(koewire.RPCErrorCodeConflict,
				r.repo+" has files git ignores that the plan adds ("+filesTold(files)+"): move or delete them, then integrate again; nothing was changed",
				detail)
		}
	}
	var undo []func() error
	fail := func(err error) error {
		var left []string
		for i := len(undo) - 1; i >= 0; i-- {
			if uerr := undo[i](); uerr != nil {
				left = append(left, saidBy(uerr))
			}
		}
		if len(left) > 0 {
			return integrateNotUndone(err, left)
		}
		return err
	}
	for _, r := range repos {
		if r.done || r.worktree == "" {
			continue
		}
		// Without the head before it, the merge could not be undone.
		before, err := gitHead(r.worktree)
		if err != nil {
			return nil, fail(err)
		}
		if err := gitMerge(r.base, r.worktree); err != nil {
			return nil, fail(baseConflict(err, r, run.Branch))
		}
		// The worktree is clean (checked above): back at before is the
		// same worktree whether the merge moved it or not.
		wt := r.worktree
		undo = append(undo, func() error { return gitResetTo(wt, before, "--hard") })
	}
	for _, r := range repos {
		if r.done {
			continue
		}
		before, err := gitHead(r.repo)
		if err != nil {
			return nil, fail(err)
		}
		if err := gitFastForward(r.repo, run.Branch); err != nil {
			return nil, fail(err)
		}
		// --keep: the user's uncommitted changes stay, or nothing moves.
		repo := r.repo
		undo = append(undo, func() error { return gitResetTo(repo, before, "--keep") })
	}
	return goneIn(repos), nil
}

// baseConflict is err, the failure of the merge of the user's branch into
// the plan branch in the plan's worktree, saying where it is resolved when
// it is a conflict: by hand in that worktree, which the engine leaves as it
// was (the merge is undone), and then the plan is integrated again. It is
// the one way: the engine resolves no conflict with the user's branch, and
// has no agent of the completed plan to do it.
func baseConflict(err error, r repoIntegration, branch string) error {
	conflict, ok := errors.AsType[*MergeConflict](err)
	if !ok {
		return err
	}
	list, more := filesNamed(conflict.Files)
	detail := texts.PlanErrorIntegrateConflict(list, r.base, branch, r.worktree)
	if more > 0 {
		detail = texts.PlanErrorIntegrateConflictMore(list, r.base, branch, r.worktree, more)
	}
	return rpc.Fail(koewire.RPCErrorCodeConflict, conflictsIn(conflict.Files)+" between the user's branch "+r.base+" and the plan branch "+branch+
		": the merge was undone. Resolve them by hand in the plan's worktree "+r.worktree+" (merge "+r.base+
		" there and commit the result), then integrate again",
		detail)
}

// runFound says every repository of the run has the plan branch in its
// base branch, or no plan branch any more (integrations), and names those
// that have none (gone): where the branch is gone the engine did not see
// its work in the user's branch. A repository git cannot read does not
// count as integrated.
func runFound(run *koewire.PlanRunInfo) (found bool, gone []string) {
	repos, err := integrations(run)
	if err != nil {
		return false, nil
	}
	if slices.ContainsFunc(repos, func(r repoIntegration) bool { return !r.done }) {
		return false, nil
	}
	return true, goneIn(repos)
}

// goneIn are the repositories among repos that have no plan branch any
// more: where the engine brings none of the plan's work into the user's
// branch and does not see it there (Integrated.Gone).
func goneIn(repos []repoIntegration) (gone []string) {
	for _, r := range repos {
		if r.gone {
			gone = append(gone, r.repo)
		}
	}
	return gone
}

// worktreeOn is the worktree among listed, a repository's, that has branch
// checked out; "" when none has, or its folder is gone.
func worktreeOn(listed []worktreeEntry, branch string) string {
	for _, e := range listed {
		if e.branch != branch {
			continue
		}
		if _, err := os.Stat(e.path); err == nil {
			return e.path
		}
	}
	return ""
}

// gitInTheWay are the files in checkout that the fast-forward from base to
// branch would write over, for which git would refuse it (gitFastForward):
// those with uncommitted changes (untracked ones too), and those git ignores
// there, which it may hold the only copy of.
func gitInTheWay(checkout, base, branch string) (uncommitted, ignored []string) {
	changed, err := git(checkout, "diff", "--name-only", "-z", "refs/heads/"+base+"...refs/heads/"+branch)
	if err != nil {
		return nil, nil
	}
	modified, _ := git(checkout, "diff", "--name-only", "-z", "HEAD")
	untracked, _ := git(checkout, "ls-files", "--others", "--exclude-standard", "-z")
	// A folder that is ignored whole, or a repository of its own, is listed
	// as itself, with a slash.
	skipped, _ := git(checkout, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
	mine, unseen := strings.Split(modified+untracked, "\x00"), strings.Split(skipped, "\x00")
	has := func(listed []string, f string) bool {
		if slices.Contains(listed, f) {
			return true
		}
		if !slices.ContainsFunc(listed, func(m string) bool { return strings.HasSuffix(m, "/") && strings.HasPrefix(f+"/", m) }) {
			return false
		}
		_, err := os.Lstat(filepath.Join(checkout, filepath.FromSlash(f)))
		return err == nil
	}
	for f := range strings.SplitSeq(changed, "\x00") {
		switch {
		case f == "":
		case has(mine, f):
			uncommitted = append(uncommitted, f)
		case has(unseen, f):
			ignored = append(ignored, f)
		}
	}
	slices.Sort(uncommitted)
	slices.Sort(ignored)
	return slices.Compact(uncommitted), slices.Compact(ignored)
}

// gitResetTo moves what dir has checked out, its branch or a detached HEAD,
// to commit (mode --hard or --keep): it undoes an integration step, and it
// is how a working copy drops what is uncommitted in it (gitDiscardChanges,
// to its own HEAD). It never changes which branch is checked out.
func gitResetTo(dir, commit, mode string) error {
	if _, err := git(dir, "reset", "-q", mode, commit); err != nil {
		return errors.New(dir + " is not back at " + commit + ": " + err.Error())
	}
	return nil
}
