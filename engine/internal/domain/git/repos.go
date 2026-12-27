// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
)

// resolveRepos are the repositories of the folder root (absolute, cleaned):
//  1. root itself, when it has a .git (a folder, or the file of a worktree
//     or a submodule);
//  2. else the first ancestor with a .git;
//  3. else the immediate children that are folders, are not hidden and
//     have a .git, in natural order of their names.
//
// It only looks at the disk: it runs no git. Roots are lexical (derived
// from root, symbolic links not resolved), as the client knows them.
func resolveRepos(root string) []koewire.GitRepo {
	if hasGitMarker(root) {
		return []koewire.GitRepo{repo(root)}
	}
	for dir := filepath.Dir(root); ; dir = filepath.Dir(dir) {
		if hasGitMarker(dir) {
			return []koewire.GitRepo{repo(dir)}
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return []koewire.GitRepo{}
	}
	repos := []koewire.GitRepo{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		child := filepath.Join(root, e.Name())
		// Stat, not the entry's type: a link to a folder counts, as in the
		// app (fileExists(atPath:isDirectory:) follows links).
		if fi, err := os.Stat(child); err != nil || !fi.IsDir() {
			continue
		}
		if hasGitMarker(child) {
			repos = append(repos, repo(child))
		}
	}
	slices.SortFunc(repos, func(a, b koewire.GitRepo) int { return workspace.CompareNatural(a.Name, b.Name) })
	return repos
}

// hasGitMarker reports whether dir has a .git, folder or file.
func hasGitMarker(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func repo(root string) koewire.GitRepo {
	return koewire.GitRepo{Name: filepath.Base(root), Root: root}
}

// checkRepoRoot is the repository a call's repo_root names: one of the
// scope's repositories, compared after cleaning, as is or with symbolic
// links resolved (on macOS /var is /private/var). It is the repository's
// lexical root, the one git runs in. Anything else is ErrRepoRoot.
func checkRepoRoot(sc workspace.Scope, repoRoot string) (string, error) {
	if !filepath.IsAbs(repoRoot) || strings.ContainsRune(repoRoot, 0) {
		return "", fmt.Errorf("%w: %q", ErrRepoRoot, repoRoot)
	}
	want := filepath.Clean(repoRoot)
	repos := resolveRepos(sc.Root)
	for _, r := range repos {
		if r.Root == want {
			return r.Root, nil
		}
	}
	canonical, err := filepath.EvalSymlinks(want)
	if err == nil {
		for _, r := range repos {
			if c, err := filepath.EvalSymlinks(r.Root); err == nil && c == canonical {
				return r.Root, nil
			}
		}
	}
	return "", fmt.Errorf("%w: %q", ErrRepoRoot, repoRoot)
}

// checkPath checks a path or a pathspec relative to the repository: not
// empty, not absolute (nor on a volume of its own), no ".." component (nor a
// NUL, which git cannot take), with "/" or the system's separator. It never
// reaches git as an option: it goes after "--", or after a "<rev>:".
func checkPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || filepath.IsAbs(p) || filepath.VolumeName(p) != "" || strings.ContainsRune(p, 0) {
		return fmt.Errorf("%w: %q", ErrPath, p)
	}
	if slices.Contains(platform.SplitPath(p), "..") {
		return fmt.Errorf("%w: %q", ErrPath, p)
	}
	return nil
}

// checkSha checks a commit: 4 to 64 hexadecimal characters, so it cannot be
// an option nor a revision expression.
func checkSha(sha string) error {
	if len(sha) < 4 || len(sha) > 64 {
		return fmt.Errorf("%w: %q", ErrSha, sha)
	}
	for _, c := range []byte(sha) {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return fmt.Errorf("%w: %q", ErrSha, sha)
		}
	}
	return nil
}
