// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/gitexec"
)

// The few git operations a running plan needs. Agents work in a worktree per
// repository on the plan's own branch, so the user's checkout and branch are
// never touched and the result is reviewed and merged by the user: only
// gitFastForward, from integrate_plan, writes there.
//
// Every function runs git synchronously: never call one inside
// Store.Update.

// gitError is a git command that failed: its arguments and output.
type gitError struct{ Message string }

func (e *gitError) Error() string { return e.Message }

// MergeConflict is a merge undone because it stopped on conflicts in Files.
type MergeConflict struct{ Files []string }

func (e *MergeConflict) Error() string { return conflictsIn(e.Files) }

// gitRunner is the plans' own git runner (a limit of processes at once, a
// deadline that kills the tree, a bounded output): a slow plan never takes
// the slots the clients' git waits for.
var gitRunner = gitexec.New(gitexec.Options{})

// gitFault is set only by the tests: a git command for which it returns an
// error fails with it, as one past its deadline or behind a lock would.
var gitFault atomic.Pointer[func(dir string, args []string) error]

// gitStatus is git's exit status and its output (stdout, or what it said
// on failure); the error is only for a git that could not be run (not
// installed, a folder missing, past its deadline). It runs as a mutation:
// up to the write deadline, never cancelled half done.
func gitStatus(dir string, env []string, args ...string) (int, gitexec.Output, error) {
	if fault := gitFault.Load(); fault != nil {
		if err := (*fault)(dir, args); err != nil {
			return -1, gitexec.Output{}, err
		}
	}
	out, err := gitRunner.Run(context.Background(), gitexec.Write, dir, 0, env, args...)
	if err != nil {
		return -1, out, err
	}
	return out.Code, out, nil
}

// gitRun is git that must succeed: its output, or a gitError with the
// command and what git said.
func gitRun(dir string, env []string, args ...string) (string, error) {
	code, out, err := gitStatus(dir, env, args...)
	return gitOutput(args, code, out, err)
}

// gitOutput is what a git that must succeed printed, given what gitStatus
// returned of it, or a gitError with the command and what git said.
func gitOutput(args []string, code int, out gitexec.Output, err error) (string, error) {
	if err != nil {
		return "", &gitError{Message: "git " + strings.Join(args, " ") + ": " + err.Error()}
	}
	if code != 0 {
		return "", &gitError{Message: "git " + strings.Join(args, " ") + ": " + out.Message()}
	}
	return string(out.Stdout), nil
}

func git(dir string, args ...string) (string, error) { return gitRun(dir, nil, args...) }

// gitPath is a folder git names in its output as a path of this system:
// git writes them with slashes also on Windows (C:/Users/…), which the
// engine compares with, joins to and shows as the paths it made itself.
func gitPath(p string) string { return filepath.FromSlash(p) }

// gitToplevel is the root of the repository containing dir; false when it
// is not in one.
func gitToplevel(dir string) (string, bool) {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false
	}
	return gitPath(strings.TrimSpace(out)), true
}

// gitPrefix is dir's path relative to the root of its repository ("" at the
// root), as git sees it: symlinks in either path do not matter.
func gitPrefix(dir string) (string, bool) {
	out, err := git(dir, "rev-parse", "--show-prefix")
	if err != nil {
		return "", false
	}
	return strings.Trim(strings.TrimSpace(out), "/"), true
}

// gitBranchState says whether branch exists; known is false when git could
// not tell (a disk not mounted, a folder no longer a repository): a
// missing branch must not be mistaken for an integrated one.
func gitBranchState(branch, repo string) (exists, known bool) {
	code, out, err := gitStatus(repo, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	switch {
	case err != nil:
		return false, false
	case code == 0:
		return true, true
	case code == 1 && len(bytes.TrimSpace(out.Stdout)) == 0 && len(bytes.TrimSpace(out.Stderr)) == 0:
		// --verify --quiet exits 1, silently, only for a ref that is not there.
		return false, true
	}
	return false, false
}

// gitBranchExists: branch is there for sure.
func gitBranchExists(branch, repo string) bool {
	exists, known := gitBranchState(branch, repo)
	return exists && known
}

// gitAddWorktree checks out a new branch from startPoint ("" is the
// repository's HEAD) at path, with long paths on where git needs it
// (gitLongPaths).
func gitAddWorktree(repo, path, branch, startPoint string) error {
	if startPoint == "" {
		startPoint = "HEAD"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // the parent of a worktree of the user's project
		return err
	}
	if _, err := git(repo, "worktree", "add", "-b", branch, path, startPoint); err != nil {
		return err
	}
	return gitLongPaths(path)
}

// gitLongPaths writes core.longpaths=true into the configuration the
// worktree at path reads, where git keeps to MAX_PATH without it (gitexec.
// LongPaths: Windows). The engine's own git passes it on every command;
// this is for the agents' git, which runs in the worktree. It goes into
// the repository's configuration (--local), which all its worktrees read:
// a worktree has a file of its own only with extensions.worktreeConfig,
// which changes how git reads the repository and is not the engine's to
// turn on. A value already there, the user's, stays.
func gitLongPaths(path string) error {
	if !gitexec.LongPaths {
		return nil
	}
	args := []string{"config", "--local", "--get", "core.longpaths"}
	code, out, err := gitStatus(path, nil, args...)
	switch {
	case err == nil && code == 0:
		return nil
	case err == nil && code == 1: // git config --get: the key is not set
		_, err = git(path, "config", "--local", "core.longpaths", "true")
		return err
	}
	_, err = gitOutput(args, code, out, err)
	return err
}

// gitHead is the commit checked out in dir. A git that fails (a deadline,
// a lock, a folder no longer a repository) is an error, never "no commit".
func gitHead(dir string) (string, error) {
	out, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// gitHasChanges: dir has something uncommitted (untracked files too). A
// git that fails (a deadline, a lock) is an error, never "nothing".
func gitHasChanges(dir string) (bool, error) {
	out, err := git(dir, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// gitOnBranch is the one rule of a working copy and its branch: the engine
// commits and merges in a copy, and starts an agent in it, only while the
// copy has its branch checked out. An agent may leave its copy on another
// commit (a detached HEAD) or on another branch; what is committed or merged
// there from then follows that, and never reaches the branch of the copy,
// which is what is delivered. It is nil when branch is checked out at dir,
// and otherwise an error that names the copy and says where it is, or that
// git could not read it. Nothing is moved: which of the commits made off
// the branch are to keep is not the engine's to guess.
func gitOnBranch(dir, branch string) error {
	code, out, err := gitStatus(dir, nil, "symbolic-ref", "-q", "HEAD")
	on := strings.TrimSpace(string(out.Stdout))
	where, other, commit := "", "", ""
	// unread is a copy git could not tell the branch of: it is not known to
	// be on it, and whoever reads the error is told which copy.
	unread := func(why string) error {
		return &gitError{Message: dir + " could not be read (git symbolic-ref -q HEAD: " + why + ")"}
	}
	switch {
	case err != nil:
		return unread(err.Error())
	case code == 0 && on == "refs/heads/"+branch:
		return nil
	case code == 0:
		other = strings.TrimPrefix(on, "refs/heads/")
		where = "it is on " + other
	case code == 1 && on == "" && len(bytes.TrimSpace(out.Stderr)) == 0:
		// -q exits 1, silently, only for a HEAD that is not on a branch.
		where = "its HEAD is detached"
		if head, err := gitHead(dir); err == nil {
			commit = shortSHA(head)
			where += " at " + commit
		}
	default:
		return unread(out.Message())
	}
	return &offBranchError{gitError: gitError{Message: dir + " is not on its branch " + branch + ": " + where + ". Nothing is committed or merged there: put it back on " +
		branch + ", with the commits made off it that are to keep, and try again"}, Dir: dir, Branch: branch, Other: other, Commit: commit}
}

// offBranchError is a working copy that is not on its branch (gitOnBranch):
// a git failure that whoever stops for it can tell from the others, to say
// how to go on. It keeps what its message says, for whoever words it for
// another reader (offBranchText): the copy at Dir is not on Branch but on
// the branch Other, or, with none, on a detached HEAD at Commit ("" when
// git could not read it).
type offBranchError struct {
	gitError
	Dir, Branch, Other, Commit string
}

// gitCommitPending commits uncommitted work in a copy on its branch. A merge
// in progress is something to commit even when it left the files as HEAD
// has them (every conflict resolved keeping this side): its commit is what
// records that the other branch is in, and without it the same merge would
// be met again.
func gitCommitPending(dir, message string) error {
	pending, err := gitHasChanges(dir)
	if err == nil && !pending {
		pending, err = gitMergeInProgress(dir)
	}
	if err != nil || !pending {
		return err
	}
	_, err = gitCommitAll(dir, message)
	return err
}

// gitCommitAll commits whatever an agent left uncommitted and returns the
// new HEAD. The working copy belongs to the plan, its agents work in it one
// at a time and what one leaves without delivering is set aside before the
// next starts, so `add -A` cannot sweep up someone else's work.
func gitCommitAll(dir, message string) (string, error) {
	if _, err := git(dir, "add", "-A"); err != nil {
		return "", err
	}
	if _, err := git(dir, "commit", "-m", message); err != nil {
		return "", err
	}
	return gitHead(dir)
}

// gitDiscardChanges drops everything uncommitted in dir, untracked files
// too: what an agent that must leave the code as it found it changed. It
// also ends a merge left in progress. Ignored files (a build) stay.
func gitDiscardChanges(dir string) error {
	if err := gitResetTo(dir, "HEAD", "--hard"); err != nil {
		return err
	}
	_, err := git(dir, "clean", "-fd")
	return err
}

// gitRestore leaves dir on branch at commit, as it was when an agent that
// must leave nothing started there: the copy is put back on its branch
// wherever that agent left it (on another commit, on another branch), the
// branch is back at that commit, so whatever was committed on it since goes
// too, and nothing uncommitted nor untracked is left (gitDiscardChanges).
// The copy is cleaned once it is back at that commit, never before: which
// files are ignored, and so stay, is what that commit's .gitignore says,
// not the one of wherever the agent left the copy. A file the agent left
// while on a commit that ignored it would otherwise outlive the cleaning,
// untracked, and the next step would commit it.
// A branch that agent made stays in the repository, and is not the copy's.
func gitRestore(dir, branch, commit string) error {
	if _, err := git(dir, "checkout", "-q", "-f", "-B", branch, commit); err != nil {
		return err
	}
	return gitDiscardChanges(dir)
}

// gitOwnChanges are the files the branch checked out at dir changed that
// base, a branch merged into it, does not have: what it changed of its
// own since it left base, whatever of base it brought in since. They are
// those under dir, as paths from it; a file moved counts where it was and
// where it is.
func gitOwnChanges(dir, base string) ([]string, error) {
	out, err := git(dir, "diff", "--name-only", "--no-renames", "--relative", "-z", "refs/heads/"+base+"...HEAD")
	if err != nil {
		return nil, err
	}
	var files []string
	for f := range strings.SplitSeq(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// gitPark sets aside everything uncommitted (tracked and untracked files,
// not ignored ones) as a commit on top of HEAD kept under ref, without
// touching the branch, the index or the files; `git cherry-pick
// --no-commit <sha>` brings it back. "" when there is nothing to keep.
func gitPark(dir, ref, message string) (string, error) {
	if changed, err := gitHasChanges(dir); err != nil || !changed {
		return "", err
	}
	// A private index, so the real one (and a merge in progress) stays as it is.
	index := filepath.Join(os.TempDir(), "koecode-park-"+randomHex(8)+".index")
	defer func() { _ = os.Remove(index) }() // a temporary file; git may not have created it
	env := []string{"GIT_INDEX_FILE=" + index}
	// A plan worktree always has a commit checked out: one git cannot read
	// fails the park, never makes a commit without a parent.
	parent, err := gitHead(dir)
	if err != nil {
		return "", err
	}
	if _, err := gitRun(dir, env, "read-tree", "HEAD"); err != nil {
		return "", err
	}
	if _, err := gitRun(dir, env, "add", "-A"); err != nil {
		return "", err
	}
	tree, err := gitRun(dir, env, "write-tree")
	if err != nil {
		return "", err
	}
	out, err := git(dir, "commit-tree", strings.TrimSpace(tree), "-m", message, "-p", parent)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(out)
	if _, err := git(dir, "update-ref", ref, sha); err != nil {
		return "", err
	}
	return sha, nil
}

// gitSetAside parks whatever is uncommitted in dir under ref (gitPark) and
// leaves dir clean. It returns the commit it kept, "" when there was
// nothing; an error says what it could not do, the park or the cleaning.
func gitSetAside(dir, ref, message string) (string, error) {
	parked, err := gitPark(dir, ref, message)
	if err == nil && parked != "" {
		if err = gitDiscardChanges(dir); err != nil {
			err = fmt.Errorf("parked as %s, but the worktree could not be cleared: %w", shortSHA(parked), err)
		}
	}
	return parked, err
}

// commitLeftWork commits what an agent that ended before its work was
// closed left in wt, with message, and reads the head: the one rule of
// whoever starts another agent there, whatever the plan is made of. The
// copy must be on branch, its own (gitOnBranch): in one that is not,
// nothing is committed. A merge it had resolved without committing is
// concluded by that commit, with all it had staged, also when resolving it
// changed no file (gitCommitPending). A merge still in conflict is not
// committed (that would commit the conflict markers): it stays in progress
// for the next agent to resolve, and conflicts are its files.
func commitLeftWork(wt, branch, message string) (head string, conflicts []string, err error) {
	if err := gitOnBranch(wt, branch); err != nil {
		return "", nil, err
	}
	conflicts, err = gitConflicts(wt)
	if err != nil {
		return "", nil, err
	}
	if len(conflicts) == 0 {
		if err := gitCommitPending(wt, message); err != nil {
			return "", nil, err
		}
	}
	head, err = gitHead(wt)
	return head, conflicts, err
}

// gitBringIn brings branch, the plan's, into the lane at worktree before an
// agent starts there. On conflict the merge is left in progress for that
// agent to resolve, and the conflicted files are returned; none when the
// lane is clean. The lane must be on own, its branch (gitOnBranch): nothing
// is merged into one that is not. A lane with no commit of its own is moved
// to the plan branch with no commit made (--ff, whatever merge.ff says in
// the user's repository): a merge commit there would be one the plan branch
// lacks, and a lane that did nothing would count as having work to deliver
// (gitMergeLane). A merge
// that fails otherwise (a dirty tree), or a git that cannot tell, is an
// error: the merge is undone first, and an undo that fails is part of it.
func gitBringIn(branch, worktree, own string) ([]string, error) {
	if err := gitOnBranch(worktree, own); err != nil {
		return nil, err
	}
	inProgress, err := gitMergeInProgress(worktree)
	if err != nil {
		return nil, err
	}
	var mergeErr error
	if !inProgress {
		_, mergeErr = git(worktree, "merge", "--ff", "--no-edit", "-m", "Merge "+branch+" into the lane", branch)
		if mergeErr == nil {
			return nil, nil
		}
	}
	files, err := gitConflicts(worktree)
	if err != nil {
		return nil, errors.Join(mergeErr, err)
	}
	if len(files) > 0 {
		return files, nil
	}
	// Nothing in conflict: a merge in progress is not worth handing over.
	if err := gitAbortMerge(worktree); err != nil {
		return nil, errors.Join(mergeErr, err)
	}
	return nil, mergeErr
}

// gitMergeInProgress: a merge in dir waits to be concluded (MERGE_HEAD).
func gitMergeInProgress(dir string) (bool, error) {
	code, out, err := gitStatus(dir, nil, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	switch {
	case err != nil:
		return false, &gitError{Message: "git rev-parse -q --verify MERGE_HEAD: " + err.Error()}
	case code == 0:
		return true, nil
	case code == 1 && len(bytes.TrimSpace(out.Stdout)) == 0 && len(bytes.TrimSpace(out.Stderr)) == 0:
		// --verify -q exits 1, silently, only for a ref that is not there.
		return false, nil
	}
	return false, &gitError{Message: "git rev-parse -q --verify MERGE_HEAD: " + out.Message()}
}

// gitAbortMerge undoes the merge in progress in dir, if any: a merge git
// refused before starting it (a dirty tree) leaves none.
func gitAbortMerge(dir string) error {
	inProgress, err := gitMergeInProgress(dir)
	if err != nil || !inProgress {
		return err
	}
	_, err = git(dir, "merge", "--abort")
	return err
}

// gitDeleteBranchIfIntegrated deletes a lane branch only when its work is
// already in target.
func gitDeleteBranchIfIntegrated(branch, target, repo string) {
	if gitIsIntegrated(branch, target, repo) {
		_, _ = git(repo, "branch", "-D", branch)
	}
}

// gitCurrentBranch is the branch checked out in dir; "" when detached or
// unreadable.
func gitCurrentBranch(dir string) string {
	out, err := git(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if name := strings.TrimSpace(out); err == nil && name != "HEAD" {
		return name
	}
	return ""
}

// gitBehindUpstream is how many commits branch's upstream, as last fetched
// (never fetched here: the user decides when to go to the network), has
// that branch lacks, and the upstream's short name. 0 and "" when branch
// tracks nothing or its upstream is gone; an error when git could not
// tell.
func gitBehindUpstream(branch, repo string) (int, string, error) {
	out, err := git(repo, "for-each-ref", "--format=%(upstream)%00%(upstream:short)%00%(upstream:track)", "refs/heads/"+branch)
	if err != nil {
		return 0, "", err
	}
	fields := strings.Split(strings.TrimRight(out, "\n"), "\x00")
	if len(fields) != 3 || fields[0] == "" || fields[2] == "[gone]" {
		return 0, "", nil
	}
	count, err := git(repo, "rev-list", "--count", "refs/heads/"+branch+".."+fields[0])
	if err != nil {
		return 0, fields[1], err
	}
	n, err := strconv.Atoi(strings.TrimSpace(count))
	if err != nil {
		return 0, fields[1], fmt.Errorf("git rev-list --count: %q is not a count", strings.TrimSpace(count))
	}
	return n, fields[1], nil
}

// gitIsIntegrated: every commit of branch is already in base. A git that
// could not tell says no: nothing is taken for integrated without it.
func gitIsIntegrated(branch, base, repo string) bool {
	in, err := gitIsIn(branch, base, repo)
	return err == nil && in
}

// gitIsIn says whether every commit of branch is in base, and an error when
// git could not tell (a branch missing, a deadline): a branch with nothing
// to bring is never mistaken for one git could not read.
func gitIsIn(branch, base, repo string) (bool, error) {
	args := []string{"merge-base", "--is-ancestor", "refs/heads/" + branch, "refs/heads/" + base}
	code, out, err := gitStatus(repo, nil, args...)
	switch {
	case err != nil:
		return false, &gitError{Message: "git " + strings.Join(args, " ") + ": " + err.Error()}
	case code == 0:
		return true, nil
	case code == 1 && len(bytes.TrimSpace(out.Stdout)) == 0 && len(bytes.TrimSpace(out.Stderr)) == 0:
		// --is-ancestor exits 1, silently, only when it is not an ancestor.
		return false, nil
	}
	return false, &gitError{Message: "git " + strings.Join(args, " ") + ": " + out.Message()}
}

// gitInABranch says whether commit is in a branch of repo, reachable from one
// of its local branches, and an error when git could not tell (a commit it
// does not have, a deadline). git is asked for one branch that contains it,
// and the answer is whether it named one: nothing git says in words is read.
func gitInABranch(commit, repo string) (bool, error) {
	out, err := git(repo, "for-each-ref", "--count=1", "--contains", commit, "--format=%(refname)", "refs/heads/")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// gitMergeLane merges a lane whose work is done into the plan branch with a
// merge commit of its own (--no-ff), so what each lane delivers stays
// visible in the plan branch even when nothing else moved it. The plan
// worktree must be on into, the plan branch (gitOnBranch): a merge made
// anywhere else would not be in it. On conflict the merge is undone, like
// GitMerge. brought says the lane had commits the plan branch lacked, read
// from git before the merge: a lane nothing was committed in, or one merged
// already, delivers nothing, and the merge moves nothing.
func gitMergeLane(branch, worktree, into string) (brought bool, err error) {
	if err := gitOnBranch(worktree, into); err != nil {
		return false, err
	}
	in, err := gitIsIn(branch, into, worktree)
	if err != nil {
		return false, err
	}
	return !in, gitMerge(branch, worktree, "--no-ff")
}

func gitMerge(branch, worktree string, flags ...string) error {
	args := append([]string{"merge", "--no-edit"}, flags...)
	_, err := git(worktree, append(args, "-m", "Merge "+branch+" into the plan branch", branch)...)
	if err == nil {
		return nil
	}
	files, cerr := gitConflicts(worktree)
	if aerr := gitAbortMerge(worktree); aerr != nil || cerr != nil {
		return errors.Join(err, cerr, aerr)
	}
	if len(files) > 0 {
		return &MergeConflict{Files: files}
	}
	return err
}

// gitConflicts are the files of dir left in conflict by a merge in
// progress; none when there is none. A git that fails is an error, never
// "no conflicts".
func gitConflicts(dir string) ([]string, error) {
	out, err := git(dir, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil, err
	}
	return lines(out), nil
}

// gitFastForward moves the user's checked-out branch forward to branch. It
// refuses, and changes nothing, when that is not a fast-forward or would
// overwrite the user's uncommitted changes, or a file git ignores there (by
// default git takes an ignored file as expendable).
func gitFastForward(checkout, branch string) error {
	_, err := git(checkout, "merge", "--ff-only", "--no-overwrite-ignore", branch)
	return err
}

// gitRemoveWorktree removes repo's worktree at path, whatever it holds, or
// returns git's error. A worktree whose folder is gone already is forgotten,
// and that one alone: git is asked to remove it by the folder it lists it at
// (gitWorktrees, worktreeAt), which it takes for a worktree whose folder is
// gone too. `git worktree prune` would forget every such worktree of the
// repository, another plan's and the user's own with it, and what one of
// them detached at a commit was the only thing to hold. One git no longer
// lists is no worktree: there is nothing to remove.
func gitRemoveWorktree(repo, path string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		listed, err := gitWorktrees(repo)
		if err != nil {
			return err
		}
		e := worktreeAt(listed, path)
		if e == nil {
			return nil
		}
		path = e.path
	}
	_, err := git(repo, "worktree", "remove", "--force", path)
	return err
}

// gitWorktreesIn are repo's worktrees whose folder is under base (or is
// base), named under base as given (git lists them with their links
// resolved).
func gitWorktreesIn(repo, base string) ([]string, error) {
	entries, err := gitWorktreeEntriesIn(repo, base)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.path)
	}
	return paths, nil
}

// worktreeEntry is a worktree git lists: its folder, the branch checked out
// there ("" when detached) and the commit its HEAD is at, as git keeps them.
// prunable: git says it has no working copy there any more (its folder went
// without git, whatever was put where it was since), and keeps the entry,
// with the branch and commit it had, only until it is pruned. The commit is
// read so a prunable worktree detached from any branch can be named, with
// what it holds, before a prune forgets it.
type worktreeEntry struct {
	path, branch, head string
	prunable           bool
}

// worktreeAt is the worktree among listed, a repository's (gitWorktrees),
// whose folder is path, nil when git lists none there. The folder may be
// gone: git names it with its links resolved, as it was while it was there
// (folderkey.Resolved).
func worktreeAt(listed []worktreeEntry, path string) *worktreeEntry {
	resolved := folderkey.Resolved(path)
	i := slices.IndexFunc(listed, func(e worktreeEntry) bool { return folderkey.Resolved(e.path) == resolved })
	if i < 0 {
		return nil
	}
	return &listed[i]
}

// gitUsage is the status git exits with for an option it does not know.
const gitUsage = 129

// gitWorktrees are the worktrees git has for the repository dir is in, its
// main checkout too, each at the folder git names (with its links
// resolved): the one reading of `git worktree list`. One whose folder was
// removed without git is still listed, as prunable, until it is pruned.
//
// The list is asked for with -z, each line ended by a NUL, so a folder with
// a line break in its name is read whole. A git that does not know the
// option (before 2.36) says so by its status, and is asked without it: its
// lines are then read the same way, ended by a line break, and such a
// folder is not told from the lines after it.
func gitWorktrees(dir string) ([]worktreeEntry, error) {
	args, end := []string{"worktree", "list", "--porcelain", "-z"}, "\x00"
	code, out, err := gitStatus(dir, nil, args...)
	if err == nil && code == gitUsage {
		args, end = args[:len(args)-1], "\n"
		code, out, err = gitStatus(dir, nil, args...)
	}
	list, err := gitOutput(args, code, out, err)
	if err != nil {
		return nil, err
	}
	var entries []worktreeEntry
	for line := range strings.SplitSeq(list, end) {
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			entries = append(entries, worktreeEntry{path: gitPath(path)})
			continue
		}
		if len(entries) == 0 {
			continue
		}
		last := &entries[len(entries)-1]
		if head, ok := strings.CutPrefix(line, "HEAD "); ok {
			last.head = head
		} else if branch, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			last.branch = branch
		} else if line == "prunable" || strings.HasPrefix(line, "prunable ") {
			last.prunable = true
		}
	}
	return entries, nil
}

// gitWorktreeEntriesIn is gitWorktreesIn with each worktree's branch.
func gitWorktreeEntriesIn(repo, base string) ([]worktreeEntry, error) {
	all, err := gitWorktrees(repo)
	if err != nil {
		return nil, err
	}
	under := folderkey.Resolved(base)
	var entries []worktreeEntry
	for _, e := range all {
		rel, err := filepath.Rel(under, folderkey.Resolved(e.path))
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			entries = append(entries, worktreeEntry{path: filepath.Join(base, rel), branch: e.branch, head: e.head, prunable: e.prunable})
		}
	}
	return entries, nil
}

// gitDeleteIntegratedBranch deletes branch only when it is integrated
// (`-d`): unmerged work is never lost.
func gitDeleteIntegratedBranch(branch, repo string) {
	_, _ = git(repo, "branch", "-d", branch)
}

// gitDeleteNewBranch deletes a branch the engine has just created and
// nothing has worked on (a start that failed half-way).
func gitDeleteNewBranch(branch, repo string) error {
	_, err := git(repo, "branch", "-D", branch)
	return err
}

func lines(s string) []string {
	var out []string
	for l := range strings.SplitSeq(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprint("plans: random: ", err))
	}
	return hex.EncodeToString(b)
}

// shortSHA is a commit's first 12 characters, for a message.
func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
