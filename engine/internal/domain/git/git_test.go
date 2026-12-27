// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/gitexec"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// Without git (none found), every git.* is unavailable, but git.repos
// still works: it only looks at the disk.
func TestGitMissing(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	s.git = gitexec.New(gitexec.Options{LookPath: func() (string, error) { return "", exec.ErrNotFound }})
	sp := ptr(sid)

	if res, err := s.repos(call(0), &koewire.GitReposParams{SessionID: sp}); err != nil || len(res.Repos) != 1 {
		t.Fatalf("repos without git = %+v, %v", res, err)
	}
	for name, do := range map[string]func() error{
		"branch": func() error {
			_, err := s.branch(call(0), &koewire.GitBranchParams{SessionID: sp, RepoRoot: root})
			return err
		},
		"changes": func() error {
			_, err := s.changes(call(0), &koewire.GitChangesParams{SessionID: sp, RepoRoot: root})
			return err
		},
		"status": func() error { _, err := s.status(call(0), &koewire.GitStatusParams{SessionID: sp}); return err },
		"content": func() error {
			_, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "f.txt", Kind: koewire.GitContentKindHead})
			return err
		},
	} {
		err := do()
		if !errors.Is(err, ErrUnavailable) || rpc.Code(err) != koewire.RPCErrorCodeUnavailable {
			t.Errorf("%s without git: %v, want unavailable", name, err)
		}
	}
}

// discard_all on a connection that has already closed does both of its
// steps, every time (a mutation is never cancelled with its call).
func TestGitWriteAfterCloseRuns(t *testing.T) {
	closed, cancel := context.WithCancel(context.Background())
	cancel()
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	c := rpc.Call{Ctx: closed}
	for i := range 8 {
		write(t, filepath.Join(root, "f.txt"), "changed\n")
		write(t, filepath.Join(root, "new.txt"), "untracked\n")
		if _, err := s.action(c, &koewire.GitActionParams{SessionID: ptr(sid), RepoRoot: root, Action: koewire.GitActionKindDiscardAll}); err != nil {
			t.Fatalf("discard_all %d on a closed connection: %v", i, err)
		}
		if st := gitRun(t, root, "status", "--porcelain"); st != "" {
			t.Fatalf("discard_all %d on a closed connection left %q", i, st)
		}
	}
}
