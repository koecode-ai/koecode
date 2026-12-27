// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"context"
	"os"
	"strings"

	"koecode.ai/engine/internal/gitexec"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// A plan's worktrees start from the last commit of each repository
// (CreateWorkspace), so they hold only what is committed.

// folderState is whether the plan's worktrees would have a folder of the
// user's checkout: they start from the last commit.
type folderState int

const (
	// folderCommitted: its files are committed, or it is empty (a new
	// folder: the worktree makes it), or it is not in a git repository or
	// git cannot tell (start_plan says so).
	folderCommitted folderState = iota
	// folderIgnored: git ignores it, by a rule of its own or of a parent
	// folder.
	folderIgnored
	// folderNotCommitted: it has files, and nothing of it is in its
	// repository's last commit.
	folderNotCommitted
)

// folderInCommit is the state of the folder dir, and the rule that
// ignores it when one does.
func folderInCommit(dir string) (state folderState, rule string) {
	root, ok := gitToplevel(dir)
	if !ok {
		return folderCommitted, ""
	}
	prefix, ok := gitPrefix(dir)
	if !ok || prefix == "" {
		return folderCommitted, ""
	}
	// Committed: the worktree has it, whatever the ignore rules say.
	if code, _, err := gitRead(root, nil, "cat-file", "-e", "HEAD:"+prefix); err != nil || code == 0 {
		return folderCommitted, ""
	}
	if code, _, err := gitRead(root, nil, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil || code != 0 {
		return folderCommitted, "" // no commit yet: start_plan cannot make worktrees and says so
	}
	// check-ignore takes pathnames, not pathspecs, and refuses to run with
	// the runner's GIT_LITERAL_PATHSPECS (it matches its argument as given
	// anyway: tracked_test.go).
	code, out, err := gitRead(root, []string{"GIT_LITERAL_PATHSPECS=0"}, "check-ignore", "--verbose", "--", prefix+"/")
	if err == nil && code == 0 {
		rule, _, _ := strings.Cut(strings.TrimSpace(string(out.Stdout)), "\t")
		return folderIgnored, rule
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return folderNotCommitted, ""
	}
	return folderCommitted, ""
}

// UncommittedFolder is the error about the folder dir, which what names,
// when the plan's worktrees would not have its files (folderInCommit): git
// ignores it, or it has files but nothing of it is in its repository's last commit.
func UncommittedFolder(what, dir string) *rpc.Error {
	switch state, rule := folderInCommit(dir); state {
	case folderIgnored:
		return rpc.New(koewire.RPCErrorCodeInvalidParams,
			"git ignores the folder of "+what+" ("+rule+"): the plan's worktrees start from the last commit and would have it empty."+
				" Stop ignoring it and commit it.")
	case folderNotCommitted:
		return rpc.New(koewire.RPCErrorCodeInvalidParams,
			"nothing of the folder of "+what+" is in its repository's last commit: the plan's worktrees start from it and would have it empty."+
				" Commit the folder first.")
	}
	return nil
}

// gitRead is git's exit status and output for a question that changes
// nothing; the error only for a git that could not be run.
func gitRead(dir string, env []string, args ...string) (int, gitexec.Output, error) {
	out, err := gitRunner.Run(context.Background(), gitexec.Read, dir, 0, env, args...)
	if err != nil {
		return -1, out, err
	}
	return out.Code, out, nil
}
