// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

// The watcher of the git viewer: git.watch and git.unwatch, and
// git.changed when a watched repository changes. The counts, the observers
// and the grouping are internal/watch's: a repository is one target, by its
// canonical root, and its name in a scope is the repo_root it was watched
// as. A scope that watches one repository under two repo_roots (a link to it
// among its children) gets one git.changed for each.
//
// Here is what a repository's observer reads and what of it is relevant:
// inside .git only HEAD, index, MERGE_HEAD, packed-refs, info/exclude and
// refs/**, and a worktree's .git file; outside it, everything but the skipped
// folders.
//
// The watcher never runs git.

import (
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/fswatch"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

// Bus is what the watcher needs of the engine's events (session.Manager):
// it publishes git.changed, and reads session.removed and project.removed
// to drop the watches of a scope that is gone.
type Bus interface {
	session.Publisher
	watch.Bus
}

// newWatches are the area's watches: opts has the tests' own clock and file
// watcher.
func newWatches(deps Deps, opts watch.Options) *watch.Watches {
	opts.Log, opts.Resolver = deps.Log, deps.Resolver
	if bus := deps.Events; bus != nil {
		opts.Bus = bus
		opts.Changed = func(c watch.Change) {
			ev := &koewire.GitChanged{RepoRoot: c.Name}
			if c.Scope.SessionID != "" {
				ev.SessionID = &c.Scope.SessionID
			} else {
				ev.ProjectID = &c.Scope.ProjectID
			}
			bus.Publish(session.Event{Topic: c.Scope.Topic, Frame: ev, Time: c.Time})
		}
	}
	return watch.New(opts)
}

// canonical is root with its symbolic links resolved (root itself when it
// cannot be resolved): the key of the repository's observer.
func canonical(root string) string {
	if c, err := filepath.EvalSymlinks(root); err == nil {
		return c
	}
	return filepath.Clean(root)
}

// repoPaths are the folders of one repository's observer, all canonical:
// root is the working tree; gitDir its git folder (root/.git, or the
// folder a worktree's or a submodule's .git file names); common the folder
// with the shared refs (gitDir's commondir, gitDir itself when it has
// none).
type repoPaths struct {
	root, gitDir, common string
	// gitFile: root/.git is a file (a worktree, a submodule).
	gitFile bool
}

func repoPathsOf(root string) repoPaths {
	p := repoPaths{root: root, gitDir: filepath.Join(root, ".git")}
	if fi, err := os.Lstat(p.gitDir); err == nil && !fi.IsDir() {
		p.gitFile = true
		if dir, ok := readGitFile(root, p.gitDir); ok {
			p.gitDir = dir
		}
	}
	p.gitDir = canonical(p.gitDir)
	p.common = p.gitDir
	if data, err := platform.ReadRegularFile(filepath.Join(p.gitDir, "commondir")); err == nil {
		dir := strings.TrimSpace(string(data))
		if dir != "" {
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(p.gitDir, dir)
			}
			p.common = canonical(dir)
		}
	}
	return p
}

// readGitFile is the folder a .git file names ("gitdir: <path>", relative
// to the working tree when not absolute). Only a regular file is read: a
// named pipe called .git would block the read with the watchers' lock held.
func readGitFile(root, file string) (string, bool) {
	data, err := platform.ReadRegularFile(file)
	if err != nil {
		return "", false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	dir, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
	dir = strings.TrimSpace(dir)
	if !ok || dir == "" {
		return "", false
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	return filepath.Clean(dir), true
}

// shared reports whether the refs live in another folder (a worktree).
func (p repoPaths) shared() bool { return p.common != p.gitDir }

// spec is what fswatch observes: the git folders first (they are what must
// register when the system limit is short), then the working tree. The
// polling mode compares git's state files.
func (p repoPaths) spec() fswatch.Spec {
	roots := []string{p.gitDir}
	if p.shared() {
		roots = append(roots, p.common)
	}
	essential := len(roots)
	roots = append(roots, p.root)
	poll := []string{
		filepath.Join(p.gitDir, "HEAD"),
		filepath.Join(p.gitDir, "index"),
		filepath.Join(p.gitDir, "MERGE_HEAD"),
		filepath.Join(p.common, "packed-refs"),
		filepath.Join(p.common, "info", "exclude"),
		filepath.Join(p.common, "refs"),
	}
	if p.gitFile {
		poll = append(poll, filepath.Join(p.root, ".git"))
	}
	return fswatch.Spec{Roots: roots, Essential: essential, Skip: p.skip, Poll: poll}
}

// skip is fswatch's predicate: what is never relevant, so that the walk
// does not descend into it (objects/, logs/, node_modules/…) and its events
// are dropped early. relevant decides the rest.
func (p repoPaths) skip(path string) bool {
	if rel, ok := relUnder(path, p.gitDir); ok {
		return rel != "" && !gitEntry(rel, true) && rel != "info"
	}
	if p.shared() {
		if rel, ok := relUnder(path, p.common); ok {
			return rel != "" && !sharedEntry(rel) && rel != "info"
		}
	}
	if rel, ok := relUnder(path, p.root); ok {
		if rel == ".git" {
			return false
		}
		return skippedRel(rel)
	}
	return false
}

// relevant reports whether one changed path matters: inside the git folder
// only git's state entries, the .git file of a worktree, and anything else of
// the working tree outside the skipped folders.
func (p repoPaths) relevant(path string) bool {
	if rel, ok := relUnder(path, p.gitDir); ok {
		return rel != "" && gitEntry(rel, !p.shared())
	}
	if p.shared() {
		if rel, ok := relUnder(path, p.common); ok {
			return rel != "" && sharedEntry(rel)
		}
	}
	rel, ok := relUnder(path, p.root)
	if !ok {
		return false
	}
	if rel == ".git" {
		// The .git folder only changes through its contents; a worktree's
		// .git file is relevant.
		fi, err := os.Lstat(path)
		return err != nil || !fi.IsDir()
	}
	return !skippedRel(rel)
}

// gitEntry reports whether a git folder's entry matters: rel is a path inside
// a git folder. withShared adds the entries a worktree keeps in its common
// folder (refs, packed-refs, info/exclude). refs itself counts too: the
// polling mode reports the folder.
func gitEntry(rel string, withShared bool) bool {
	switch rel {
	case "HEAD", "index", "MERGE_HEAD":
		return true
	}
	return withShared && sharedEntry(rel)
}

func sharedEntry(rel string) bool {
	switch rel {
	case "packed-refs", "info/exclude", "refs":
		return true
	}
	return strings.HasPrefix(rel, "refs/")
}

// skippedRel reports whether a path of the working tree goes through a
// skipped folder (node_modules, .git of a nested repository…).
func skippedRel(rel string) bool {
	for part := range strings.SplitSeq(rel, "/") {
		if workspace.SkippedDirectory(part) {
			return true
		}
	}
	return false
}

// relUnder is path relative to base ("" for base itself), with "/".
func relUnder(path, base string) (string, bool) {
	if path == base {
		return "", true
	}
	if rest, ok := strings.CutPrefix(path, base+string(filepath.Separator)); ok {
		return filepath.ToSlash(rest), true
	}
	return "", false
}

// gitWatch is git.watch: one more count of (connection, scope, repo_root).
// It answers once the watch is counted; the observer registers in the
// background.
func (s *service) gitWatch(c rpc.Call, p *koewire.GitWatchParams) (*koewire.GitWatchResult, error) {
	sc, err := s.scope(p.SessionID, p.ProjectID)
	if err != nil {
		return nil, err
	}
	root, err := checkRepoRoot(sc, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	canon := canonical(root)
	if _, err := s.watches.Watch(c, sc, root, canon, func() (watch.Target, error) {
		paths := repoPathsOf(canon)
		return watch.Target{Spec: paths.spec(), Relevant: paths.relevant}, nil
	}); err != nil {
		return nil, err
	}
	return &koewire.GitWatchResult{}, nil
}

// gitUnwatch is git.unwatch: one count less. Without a watch it does
// nothing; a repository that is no longer there is still released.
func (s *service) gitUnwatch(c rpc.Call, p *koewire.GitUnwatchParams) (*koewire.GitUnwatchResult, error) {
	sc, err := s.scope(p.SessionID, p.ProjectID)
	if err != nil {
		return nil, err
	}
	root, err := checkRepoRoot(sc, p.RepoRoot)
	if err != nil {
		if !filepath.IsAbs(p.RepoRoot) || strings.ContainsRune(p.RepoRoot, 0) {
			return nil, err
		}
		root = filepath.Clean(p.RepoRoot)
	}
	s.watches.Unwatch(c, sc, root, canonical(root))
	return &koewire.GitUnwatchResult{}, nil
}
