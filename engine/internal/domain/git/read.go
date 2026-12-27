// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/gitexec"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/textsave"
	"koecode.ai/engine/internal/wire/koewire"
)

// The reads pass --no-ext-diff and --no-color to diff and show (a user's
// diff.external or color.ui=always never changes the raw text). A git that
// is missing or hangs is ErrUnavailable. The changes and the state of a
// repository git cannot read are an error (failed), never those of a clean
// one; any other read that git fails is "no data" (a revision, a branch or a
// file that does not exist).

// failed is the error of a repository whose read git failed.
func failed(out gitexec.Output) error {
	return rpc.Errorf(koewire.RPCErrorCodeInternal, "git: %s", out.Message())
}

// scope is the scope a call names.
func (s *service) scope(sid, pid *string) (workspace.Scope, error) {
	return workspace.Resolve(s.deps.Resolver, sid, pid)
}

// repoRoot is the repository a call names, checked against its scope.
func (s *service) repoRoot(sid, pid *string, repoRoot string) (string, error) {
	sc, err := s.scope(sid, pid)
	if err != nil {
		return "", err
	}
	return checkRepoRoot(sc, repoRoot)
}

// outputMargin is read past a call's budget: enough to tell that the
// output did not fit.
const outputMargin = 64 << 10

// outLimit is how much of git's stdout a call with budget reads: its room
// and a margin (enough to tell it did not fit).
func outLimit(budget int) int {
	r := rpc.Room(budget, resultOverhead)
	if r == rpc.Unlimited {
		return 0
	}
	return r + outputMargin
}

// git.repos: the scope's repositories; it only looks at the disk.
func (s *service) repos(c rpc.Call, p *koewire.GitReposParams) (*koewire.GitReposResult, error) {
	sc, err := s.scope(p.SessionID, p.ProjectID)
	if err != nil {
		return nil, err
	}
	return &koewire.GitReposResult{Repos: resolveRepos(sc.Root)}, nil
}

// git.branch: rev-parse --abbrev-ref HEAD, absent when it fails.
func (s *service) branch(c rpc.Call, p *koewire.GitBranchParams) (*koewire.GitBranchResult, error) {
	root, err := s.repoRoot(p.SessionID, p.ProjectID, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	out, err := s.git.Run(c.Ctx, gitexec.Read, root, 4<<10, nil, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return nil, err
	}
	res := &koewire.GitBranchResult{}
	if b := strings.TrimSpace(clean(out.Stdout)); out.Code == 0 && b != "" {
		res.Branch = &b
	}
	return res, nil
}

// git.changes: diff --cached, diff and ls-files --others
// --exclude-standard. Untracked paths are read with -z, so a name with
// accents comes as is and not quoted by core.quotepath. Cut to the budget,
// at a file's diff and at an entry.
func (s *service) changes(c rpc.Call, p *koewire.GitChangesParams) (*koewire.GitChangesResult, error) {
	root, err := s.repoRoot(p.SessionID, p.ProjectID, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	lim := outLimit(c.ResultBudget)
	staged, err := s.git.Run(c.Ctx, gitexec.Read, root, lim, nil, "diff", "--cached", "--no-ext-diff", "--no-color")
	if err != nil {
		return nil, err
	}
	unstaged, err := s.git.Run(c.Ctx, gitexec.Read, root, lim, nil, "diff", "--no-ext-diff", "--no-color")
	if err != nil {
		return nil, err
	}
	others, err := s.git.Run(c.Ctx, gitexec.Read, root, lim, nil, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	res := &koewire.GitChangesResult{Untracked: []string{}}
	for _, out := range []gitexec.Output{staged, unstaged, others} {
		if !out.OK() {
			return nil, failed(out)
		}
	}

	cut := staged.Overflow || unstaged.Overflow || others.Overflow
	res.StagedDiff = diffText(staged)
	res.UnstagedDiff = diffText(unstaged)
	res.Untracked = nulList(others)

	costs := []int{rpc.TextCost(res.StagedDiff), rpc.TextCost(res.UnstagedDiff), listCost(res.Untracked)}
	if r := rpc.Room(c.ResultBudget, resultOverhead); costs[0]+costs[1]+costs[2] > r {
		shares := share(costs, r)
		var c1, c2, c3 bool
		res.StagedDiff, c1 = fitDiff(res.StagedDiff, shares[0])
		res.UnstagedDiff, c2 = fitDiff(res.UnstagedDiff, shares[1])
		res.Untracked, c3 = fitList(res.Untracked, shares[2])
		cut = cut || c1 || c2 || c3
	}
	if cut {
		res.Truncated = new(true)
	}
	return res, nil
}

// diffText is a diff git wrote, as text, without the last file when git
// did not finish.
func diffText(o gitexec.Output) string {
	d := clean(o.Stdout)
	if o.Overflow {
		d = wholeFiles(d)
	}
	return d
}

// nulList is a list git wrote with -z, without the last entry when git did
// not finish.
func nulList(o gitexec.Output) []string {
	list := []string{}
	fields := bytes.Split(o.Stdout, []byte{0})
	if o.Overflow || len(fields[len(fields)-1]) == 0 {
		fields = fields[:len(fields)-1] // cut, or empty after the last NUL
	}
	for _, f := range fields {
		if len(f) > 0 {
			list = append(list, clean(f))
		}
	}
	return list
}

// git.fingerprint includes the branch even when switching leaves files
// untouched. File metadata covers untracked files and same-line-count edits.
// Staging another hunk can leave all of that and the HEAD numstat unchanged,
// so include Git's raw staged blob IDs even before the first commit.
func (s *service) fingerprint(c rpc.Call, p *koewire.GitFingerprintParams) (*koewire.GitFingerprintResult, error) {
	root, err := s.repoRoot(p.SessionID, p.ProjectID, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	status, err := s.git.Run(c.Ctx, gitexec.Read, root, 0, nil, "status", "--porcelain=v1", "--branch", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	res := &koewire.GitFingerprintResult{}
	if !status.OK() {
		return res, nil
	}
	staged, err := s.git.Run(c.Ctx, gitexec.Read, root, 0, nil, "diff", "--cached", "--raw", "--no-abbrev", "-z", "--no-ext-diff", "--no-color")
	if err != nil {
		return nil, err
	}
	if !staged.OK() {
		return res, nil
	}
	// HEAD may not exist yet. The staged diff still works in that case.
	numstat, err := s.git.Run(c.Ctx, gitexec.Read, root, 0, nil, "diff", "HEAD", "--numstat", "--no-ext-diff", "--no-color")
	if err != nil {
		return nil, err
	}
	sum := sha256.New()
	sum.Write(staged.Stdout)
	sum.Write(status.Stdout)
	sum.Write(numstat.Stdout)
	files := map[string]koewire.GitFileStatus{}
	parseStatus(status.Stdout, root, files)
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if err := c.Ctx.Err(); err != nil {
			return nil, err
		}
		if info, err := os.Lstat(path); err == nil {
			fmt.Fprintf(sum, "%s\x00%d %d\x00", path, info.Size(), info.ModTime().UnixNano())
		}
	}
	res.Fingerprint = "sha256:" + hex.EncodeToString(sum.Sum(nil))
	return res, nil
}

// git.commit_diff: show --format= <sha>, "" when it fails.
func (s *service) commitDiff(c rpc.Call, p *koewire.GitCommitDiffParams) (*koewire.GitCommitDiffResult, error) {
	root, err := s.repoRoot(p.SessionID, p.ProjectID, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	if err := checkSha(p.Sha); err != nil {
		return nil, err
	}
	out, err := s.git.Run(c.Ctx, gitexec.Read, root, outLimit(c.ResultBudget), nil, "show", "--format=", "--no-ext-diff", "--no-color", p.Sha, "--")
	if err != nil {
		return nil, err
	}
	res := &koewire.GitCommitDiffResult{}
	if !out.OK() {
		return res, nil
	}
	diff, cut := fitDiff(diffText(out), rpc.Room(c.ResultBudget, resultOverhead))
	res.Diff = diff
	if cut || out.Overflow {
		res.Truncated = new(true)
	}
	return res, nil
}

// git.commit_subject: log -1 --format=%s <sha>, absent when it fails.
func (s *service) commitSubject(c rpc.Call, p *koewire.GitCommitSubjectParams) (*koewire.GitCommitSubjectResult, error) {
	root, err := s.repoRoot(p.SessionID, p.ProjectID, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	if err := checkSha(p.Sha); err != nil {
		return nil, err
	}
	out, err := s.git.Run(c.Ctx, gitexec.Read, root, outLimit(c.ResultBudget), nil, "log", "-1", "--format=%s", p.Sha, "--")
	if err != nil {
		return nil, err
	}
	res := &koewire.GitCommitSubjectResult{}
	if subject := strings.TrimSpace(clean(out.Stdout)); out.Code == 0 && subject != "" && rpc.TextCost(subject) <= rpc.Room(c.ResultBudget, resultOverhead) {
		res.Subject = &subject
	}
	return res, nil
}

// git.content: one version of a file. head, commit_parent and commit are
// show <rev>:<path>; working is the file on disk, read through an os.Root
// of the repository (a link that leads out of it is ErrPath). No content
// when that version does not exist; too_large when it does not fit.
func (s *service) content(c rpc.Call, p *koewire.GitContentParams) (*koewire.GitContentResult, error) {
	root, err := s.repoRoot(p.SessionID, p.ProjectID, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	if err := checkPath(p.Path); err != nil {
		return nil, err
	}
	var rev string
	switch p.Kind {
	case koewire.GitContentKindHead:
		rev = "HEAD"
	case koewire.GitContentKindWorking:
		return workingContent(root, p.Path, rpc.Room(c.ResultBudget, resultOverhead))
	case koewire.GitContentKindCommitParent, koewire.GitContentKindCommit:
		if p.Sha == nil {
			return nil, fmt.Errorf("%w: %s needs a sha", ErrSha, p.Kind)
		}
		if err := checkSha(*p.Sha); err != nil {
			return nil, err
		}
		rev = *p.Sha
		if p.Kind == koewire.GitContentKindCommitParent {
			rev += "^"
		}
	default:
		return nil, fmt.Errorf("%w: unknown kind %q", ErrRequest, p.Kind)
	}

	out, err := s.git.Run(c.Ctx, gitexec.Read, root, outLimit(c.ResultBudget), nil, "show", rev+":"+p.Path)
	if err != nil {
		return nil, err
	}
	res := &koewire.GitContentResult{}
	if !out.OK() {
		return res, nil // that version does not exist
	}
	text := clean(out.Stdout)
	if out.Overflow || rpc.TextCost(text) > rpc.Room(c.ResultBudget, resultOverhead) {
		res.TooLarge = new(true)
		return res, nil
	}
	res.Content = &text
	return res, nil
}

// workingContent is the file at path in the repository's working tree: no
// content when it does not exist, is not a file or is not UTF-8 (the
// app's String(contentsOf:encoding: .utf8) fails); too_large when it costs
// more than room.
func workingContent(repoRoot, path string, room int) (*koewire.GitContentResult, error) {
	res := &koewire.GitContentResult{}
	r, err := os.OpenRoot(repoRoot)
	if err != nil {
		return res, nil
	}
	defer r.Close()
	f, err := openWorking(r, path)
	if errors.Is(err, ErrPath) {
		return nil, err
	}
	if err != nil {
		return res, nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return res, nil
	}
	// A call with no budget still reads no more than a git would write.
	limit := int64(min(room, gitexec.MaxOutput))
	if fi.Size() > limit {
		res.TooLarge = new(true)
		return res, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return res, nil
	}
	if !utf8.Valid(data) {
		return res, nil
	}
	if int64(len(data)) > limit || rpc.TextCost(string(data)) > room {
		res.TooLarge = new(true)
		return res, nil
	}
	text, version := string(data), textsave.Version(data)
	res.Content, res.Version = &text, &version
	return res, nil
}

// openWorking opens the file at path in the repository r is the root of; a
// link that leads out of it is ErrPath. Only a regular file is opened: a
// named pipe would block the open.
func openWorking(r *os.Root, path string) (*os.File, error) {
	f, err := platform.OpenRegularIn(r, path)
	if platform.IsRootEscape(err) {
		return nil, fmt.Errorf("%w: %q leads outside the repository", ErrPath, path)
	}
	return f, err
}
