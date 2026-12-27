// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/gitexec"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/textsave"
	"koecode.ai/engine/internal/wire/koewire"
)

// The mutations pass the client's path or pathspec always after "--". They
// run with the write deadline (300 s) and are not cancelled when the client
// goes away: a discard_all half done is worse than one nobody waits for. A
// git that fails is ErrFailed with git's message (conflict).

// git.action: one of the 7 actions of the git viewer.
func (s *service) action(c rpc.Call, p *koewire.GitActionParams) (*koewire.GitActionResult, error) {
	root, err := s.repoRoot(p.SessionID, p.ProjectID, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	steps, err := actionSteps(root, p)
	if err != nil {
		return nil, err
	}
	for _, args := range steps {
		if err := s.mutate(c, root, args...); err != nil {
			return nil, err
		}
	}
	return &koewire.GitActionResult{}, nil
}

// actionSteps are the git commands of an action, in order, with its path
// or pathspec checked: those of a file need path, those of the repository
// take an optional pathspec.
func actionSteps(root string, p *koewire.GitActionParams) ([][]string, error) {
	switch p.Action {
	case koewire.GitActionKindStage, koewire.GitActionKindUnstage, koewire.GitActionKindDiscard, koewire.GitActionKindRemoveUntracked:
		if p.Path == nil {
			return nil, fmt.Errorf("%w: %s needs a path", ErrRequest, p.Action)
		}
		path := *p.Path
		if err := checkPath(path); err != nil {
			return nil, err
		}
		if err := confined(root, path); err != nil {
			return nil, err
		}
		switch p.Action {
		case koewire.GitActionKindStage:
			return [][]string{{"add", "--", path}}, nil
		case koewire.GitActionKindUnstage:
			return [][]string{{"reset", "HEAD", "--", path}}, nil
		case koewire.GitActionKindDiscard:
			return [][]string{{"checkout", "--", path}}, nil
		default: // remove_untracked
			return [][]string{{"clean", "-f", "--", path}}, nil
		}

	case koewire.GitActionKindStageAll, koewire.GitActionKindUnstageAll, koewire.GitActionKindDiscardAll:
		var spec []string // the whole repository
		if p.Pathspec != nil {
			if err := checkPath(*p.Pathspec); err != nil {
				return nil, err
			}
			if err := confined(root, *p.Pathspec); err != nil {
				return nil, err
			}
			spec = []string{"--", *p.Pathspec}
		}
		switch p.Action {
		case koewire.GitActionKindStageAll:
			return [][]string{append([]string{"add", "-A"}, spec...)}, nil
		case koewire.GitActionKindUnstageAll:
			return [][]string{append([]string{"reset", "HEAD"}, spec...)}, nil
		default: // discard_all: the tracked files, then the untracked ones
			target := []string{"--", "."}
			if spec != nil {
				target = spec
			}
			return [][]string{
				append([]string{"checkout"}, target...),
				append([]string{"clean", "-fd"}, spec...),
			}, nil
		}
	}
	return nil, fmt.Errorf("%w: unknown action %q", ErrRequest, p.Action)
}

// confined checks that path, relative to the repository, does not lead out
// of it through a symbolic link (git would not follow one either; this is
// so no client value even reaches git with one). A path that does not
// exist is fine: discard brings a deleted file back.
func confined(root, path string) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil // git will say what is wrong with the repository
	}
	defer r.Close()
	if _, err := r.Lstat(strings.TrimSuffix(path, "/")); platform.IsRootEscape(err) {
		return fmt.Errorf("%w: %q leads outside the repository", ErrPath, path)
	}
	return nil
}

// mutate runs a git that changes the repository and fails with ErrFailed
// when git does.
func (s *service) mutate(c rpc.Call, root string, args ...string) error {
	out, err := s.git.Run(c.Ctx, gitexec.Write, root, 0, nil, args...)
	if err != nil {
		return err
	}
	if out.Code != 0 {
		return fmt.Errorf("%w: %s", ErrFailed, out.Message())
	}
	return nil
}

// git.commit: commit -m <message>, and the sha of the new HEAD. Nothing
// staged (or a hook that refuses) is git failing: ErrFailed.
func (s *service) commit(c rpc.Call, p *koewire.GitCommitParams) (*koewire.GitCommitResult, error) {
	root, err := s.repoRoot(p.SessionID, p.ProjectID, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	if strings.ContainsRune(p.Message, 0) {
		return nil, fmt.Errorf("%w: the message has a NUL", ErrRequest)
	}
	// The message is the value of -m: git never reads it as an option.
	if err := s.mutate(c, root, "commit", "-m", p.Message); err != nil {
		return nil, err
	}
	out, err := s.git.Run(c.Ctx, gitexec.Write, root, 4<<10, nil, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	sha := strings.TrimSpace(clean(out.Stdout))
	if out.Code != 0 || checkSha(sha) != nil {
		return nil, fmt.Errorf("%w: %s", ErrFailed, out.Message())
	}
	return &koewire.GitCommitResult{Sha: sha}, nil
}

// git.save: the file's new text, written atomically through an os.Root of
// the repository (a link that leads out of it is ErrPath, also when it is
// the file itself: nothing is written, as files.write). A file that exists
// keeps its mode; a missing folder is ErrNotFound. With if_version the file
// is only replaced while it holds what the client read (textsave.Saves).
func (s *service) save(c rpc.Call, p *koewire.GitSaveParams) (*koewire.GitSaveResult, error) {
	root, err := s.repoRoot(p.SessionID, p.ProjectID, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	if err := checkPath(p.Path); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	defer r.Close()
	if linkLeadsOut(r, root, p.Path) {
		return nil, fmt.Errorf("%w: %q leads outside the repository", ErrPath, p.Path)
	}
	version, err := s.saves.Write(r, p.Path, p.Content, p.IfVersion, func() ([]byte, error) { return workingText(r, p.Path) })
	if err != nil {
		switch {
		case errors.Is(err, ErrPath), errors.Is(err, textsave.ErrChanged):
			return nil, err
		case platform.IsRootEscape(err):
			return nil, fmt.Errorf("%w: %q leads outside the repository", ErrPath, p.Path)
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("%w: %q", ErrNotFound, p.Path)
		}
		return nil, fmt.Errorf("%w: %v", ErrWrite, err)
	}
	return &koewire.GitSaveResult{Version: &version}, nil
}

// workingText is the text the file at path holds, through r. One that is
// gone or cannot be read now is not the one the client read (ErrChanged).
func workingText(r *os.Root, path string) ([]byte, error) {
	f, err := openWorking(r, path)
	if errors.Is(err, ErrPath) {
		return nil, err
	}
	if err != nil {
		return nil, textsave.ErrChanged
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, gitexec.MaxOutput+1))
	if err != nil {
		return nil, textsave.ErrChanged
	}
	return data, nil
}

// linkLeadsOut reports whether name, in the repository root (r is its
// os.Root), is a symbolic link that leads outside it: the atomic write
// would replace the link with a file, so the client meant a file that is
// not the repository's. An absolute link that stays inside is fine (os.Root
// refuses every absolute link, so it is resolved by its path); a dangling
// link that would stay inside is fine too.
func linkLeadsOut(r *os.Root, root, name string) bool {
	fi, err := r.Lstat(name)
	if err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		return false // not a link; a link on the way is the write's ErrPath
	}
	if _, err := r.Stat(name); !platform.IsRootEscape(err) {
		return false
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return true
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return true
	}
	rel, err := filepath.Rel(canonical, target)
	return err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
