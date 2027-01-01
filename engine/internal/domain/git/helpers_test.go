// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/gitexec"
	"koecode.ai/engine/internal/rpc"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/workspacetest"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	sid = "aaaaaaaa-1111-4111-8111-111111111111"
	pid = "bbbbbbbb-2222-4222-8222-222222222222"
)

// hermetic keeps the user's git configuration (signing, hooks, external
// diff) out of the tests, for the git they run and for the runner's.
func hermetic(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
}

// newTest is the area over a session whose folder is dir (and a project
// with the same root).
func newTest(t *testing.T, dir string) *service {
	t.Helper()
	return newService(Deps{Resolver: workspacetest.Resolver{
		Sessions: map[string]koewire.Session{sid: {ID: sid, FullPath: dir}},
		Projects: map[string]koewire.Project{pid: {ID: pid, Name: "p", RootDirectory: &dir}},
	}}, watch.Options{})
}

// call is a call with no result budget on a connection that stays open.
func call(budget int) rpc.Call {
	return rpc.Call{Ctx: context.Background(), ResultBudget: budget}
}

func ptr[T any](v T) *T { return &v }

// gitRun runs git in dir for a test and is its stdout.
func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		stderr := ""
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = string(ee.Stderr)
		}
		t.Fatalf("git %v in %s: %v: %s", args, dir, err, stderr)
	}
	return string(out)
}

// newRepo makes a repository in dir (created) with one commit of f.txt.
func newRepo(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "-q", "-b", "main")
	// Without git's background maintenance, which writes in .git after a commit has returned.
	gitRun(t, dir, "config", "maintenance.auto", "false")
	write(t, filepath.Join(dir, "f.txt"), "one\n")
	gitRun(t, dir, "add", "f.txt")
	gitRun(t, dir, "commit", "-q", "-m", "first")
	return dir
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeGit makes an executable script called git that runs body, and gives
// s a runner of it.
func fakeGit(t *testing.T, s *service, spec fakecli.Spec) string {
	t.Helper()
	dir := t.TempDir()
	path := fakecli.Write(t, filepath.Join(dir, "git"), spec)
	s.git = gitexec.New(gitexec.Options{LookPath: func() (string, error) { return path, nil }})
	return dir
}

// relTo is target relative to the folder dir (for a relative link in dir).
func relTo(t *testing.T, dir, target string) string {
	t.Helper()
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}
