// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The git viewer and the file explorer through the server: git.* and
// files.* against an engine whose session is a git repository, answered to
// the caller only. What each op does is tested in
// internal/domain/git and internal/domain/files.

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/files"
	"koecode.ai/engine/internal/domain/git"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// opsFixture is an engine with the git and files areas, a session whose
// folder is a repository (one commit of f.txt) and a KoeWire client.
type opsFixture struct {
	*dispatchFixture
	area  *git.Area
	files *files.Area
	c     *testclient.KoeWire
	sid   string
	dir   string // the session's folder
}

func newOpsFixture(t *testing.T) *opsFixture {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	f := newDispatchFixture(t, script.Script{})
	area := git.Register(f.srv.Registry(), git.Deps{Resolver: f.m, Events: f.m})
	area.FollowRemovals()
	t.Cleanup(area.Close)
	open := files.Register(f.srv.Registry(), files.Deps{Resolver: f.m, Events: f.m})
	open.FollowRemovals()
	t.Cleanup(open.Close)
	gitIn(t, f.cwd, "init", "-q", "-b", "main")
	writeIn(t, filepath.Join(f.cwd, "f.txt"), "one\n")
	gitIn(t, f.cwd, "add", "f.txt")
	gitIn(t, f.cwd, "commit", "-q", "-m", "first")

	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))
	s, ok := f.m.Session(id)
	if !ok {
		t.Fatalf("no session %s", id)
	}
	return &opsFixture{dispatchFixture: f, area: area, files: open, c: c, sid: id, dir: s.FullPath}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

func writeIn(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// callOK calls method on c and fails the test when the call fails.
func callOK(t *testing.T, c *testclient.KoeWire, method string, params any) *koewire.RPCResult {
	t.Helper()
	res := c.Call(method, params)
	if res.Error != nil {
		t.Fatalf("%s: %+v", method, res.Error)
	}
	return res
}

// noResults fails if c gets an rpc_result within d: the answers go to the
// caller only.
func noResults(t *testing.T, c *testclient.KoeWire, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for {
		fr, _, err := c.Frame(ctx)
		if err != nil {
			return
		}
		if _, ok := fr.Msg.(*koewire.RPCResult); ok {
			t.Fatalf("an answer to another client's call: %+v", fr.Msg)
		}
	}
}

// The git viewer's and the file explorer's ops by session, answered to the
// connection that asked only.
func TestKoeWireGitAndFileOps(t *testing.T) {
	o := newOpsFixture(t)
	other := testclient.ConnectKoeWire(t, o.dialLocal(t), true)
	sid := &o.sid

	repos, err := koewire.RPCGitRepos.ParseResult(callOK(t, o.c, koewire.MethodGitRepos, &koewire.GitReposParams{SessionID: sid}))
	if err != nil || len(repos.Repos) != 1 || repos.Repos[0].Root != o.dir || repos.Repos[0].Name != filepath.Base(o.dir) {
		t.Fatalf("git.repos: %+v %v, want the session's folder %s", repos, err, o.dir)
	}
	root := repos.Repos[0].Root

	writeIn(t, filepath.Join(o.dir, "f.txt"), "one\ntwo\n")
	writeIn(t, filepath.Join(o.dir, "staged.txt"), "s\n")
	gitIn(t, o.dir, "add", "staged.txt")
	writeIn(t, filepath.Join(o.dir, "new.txt"), "n\n")
	changes, err := koewire.RPCGitChanges.ParseResult(callOK(t, o.c, koewire.MethodGitChanges, &koewire.GitChangesParams{SessionID: sid, RepoRoot: root}))
	if err != nil || !strings.Contains(changes.StagedDiff, "staged.txt") || !strings.Contains(changes.UnstagedDiff, "+two") ||
		!slices.Equal(changes.Untracked, []string{"new.txt"}) {
		t.Fatalf("git.changes: %+v %v", changes, err)
	}
	branch, err := koewire.RPCGitBranch.ParseResult(callOK(t, o.c, koewire.MethodGitBranch, &koewire.GitBranchParams{SessionID: sid, RepoRoot: root}))
	if err != nil || branch.Branch == nil || *branch.Branch != "main" {
		t.Fatalf("git.branch: %+v %v", branch, err)
	}
	head := strings.TrimSpace(gitIn(t, o.dir, "rev-parse", "HEAD"))
	subject, err := koewire.RPCGitCommitSubject.ParseResult(callOK(t, o.c, koewire.MethodGitCommitSubject, &koewire.GitCommitSubjectParams{SessionID: sid, RepoRoot: root, Sha: head}))
	if err != nil || subject.Subject == nil || *subject.Subject != "first" {
		t.Fatalf("git.commit_subject: %+v %v", subject, err)
	}
	content, err := koewire.RPCGitContent.ParseResult(callOK(t, o.c, koewire.MethodGitContent, &koewire.GitContentParams{SessionID: sid, RepoRoot: root, Path: "f.txt", Kind: koewire.GitContentKindHead}))
	if err != nil || content.Content == nil || *content.Content != "one\n" {
		t.Fatalf("git.content head: %+v %v", content, err)
	}

	// save and action.
	callOK(t, o.c, koewire.MethodGitSave, &koewire.GitSaveParams{SessionID: sid, RepoRoot: root, Path: "f.txt", Content: "saved\n"})
	if b, _ := os.ReadFile(filepath.Join(o.dir, "f.txt")); string(b) != "saved\n" {
		t.Fatalf("git.save: file %q", b)
	}
	callOK(t, o.c, koewire.MethodGitAction, &koewire.GitActionParams{SessionID: sid, RepoRoot: root, Action: koewire.GitActionKindStage, Path: ptr("f.txt")})
	if st := gitIn(t, o.dir, "status", "--porcelain", "--", "f.txt"); !strings.HasPrefix(st, "M ") {
		t.Fatalf("git.action stage: status %q", st)
	}
	// Only the connection that asked got the answers.
	noResults(t, other, 300*time.Millisecond)

	// The file explorer.
	writeIn(t, filepath.Join(o.dir, "src", "file10.go"), "package a\n")
	writeIn(t, filepath.Join(o.dir, "src", "file2.go"), "package a\n")
	writeIn(t, filepath.Join(o.dir, "src", "server", "s.go"), "package s\n")
	list, err := koewire.RPCFilesList.ParseResult(callOK(t, o.c, koewire.MethodFilesList, &koewire.FilesListParams{SessionID: sid, Path: filepath.Join(o.dir, "src")}))
	if want := []koewire.FileEntry{{Name: "server", IsDir: true}, {Name: "file2.go"}, {Name: "file10.go"}}; err != nil || !slices.Equal(list.Entries, want) {
		t.Fatalf("files.list: %+v %v, want %+v", list, err, want)
	}
	png := []byte("\x89PNG\r\n\x1a\n")
	if err := os.WriteFile(filepath.Join(o.dir, "logo.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	img, err := koewire.RPCFilesRead.ParseResult(callOK(t, o.c, koewire.MethodFilesRead, &koewire.FilesReadParams{SessionID: sid, Path: filepath.Join(o.dir, "logo.png")}))
	if err != nil || img.Kind != koewire.FileReadKindImage || !bytes.Equal(img.Data, png) {
		t.Fatalf("files.read image: %+v %v", img, err)
	}
	path := filepath.Join(o.dir, "notes.txt")
	callOK(t, o.c, koewire.MethodFilesWrite, &koewire.FilesWriteParams{SessionID: sid, Path: path, Content: "Buy milk\n"})
	text, err := koewire.RPCFilesRead.ParseResult(callOK(t, o.c, koewire.MethodFilesRead, &koewire.FilesReadParams{SessionID: sid, Path: path}))
	if err != nil || text.Kind != koewire.FileReadKindText || text.Content == nil || *text.Content != "Buy milk\n" {
		t.Fatalf("files.read text: %+v %v", text, err)
	}
	status, err := koewire.RPCGitStatus.ParseResult(callOK(t, o.c, koewire.MethodGitStatus, &koewire.GitStatusParams{SessionID: sid}))
	if err != nil || status.Statuses[path] != koewire.GitFileStatusUntracked {
		t.Fatalf("git.status: %+v %v", status, err)
	}
	noResults(t, other, 100*time.Millisecond)
}

// A session the engine does not know is not_found, and nothing is written;
// a path outside the session's folder is refused.
func TestKoeWireOpErrors(t *testing.T) {
	o := newOpsFixture(t)
	unknown := "6f9619ff-8b86-d011-b42d-00c04fc964ff"
	for method, params := range map[string]any{
		koewire.MethodGitRepos:   &koewire.GitReposParams{SessionID: &unknown},
		koewire.MethodGitChanges: &koewire.GitChangesParams{SessionID: &unknown, RepoRoot: o.dir},
		koewire.MethodGitSave:    &koewire.GitSaveParams{SessionID: &unknown, RepoRoot: o.dir, Path: "f.txt", Content: "x"},
		koewire.MethodFilesList:  &koewire.FilesListParams{SessionID: &unknown, Path: o.dir},
		koewire.MethodFilesWrite: &koewire.FilesWriteParams{SessionID: &unknown, Path: filepath.Join(o.dir, "f.txt"), Content: "x"},
	} {
		if res := o.c.Call(method, params); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
			t.Errorf("%s with an unknown session: %+v, want not_found", method, res)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(o.dir, "f.txt")); string(b) != "one\n" {
		t.Fatalf("f.txt written by a call of an unknown session: %q", b)
	}
	outside := t.TempDir()
	if res := o.c.Call(koewire.MethodFilesRead, &koewire.FilesReadParams{SessionID: &o.sid, Path: filepath.Join(outside, "x")}); res.Error == nil {
		t.Errorf("files.read outside the session's folder: %+v", res)
	}
	if res := o.c.Call(koewire.MethodGitChanges, &koewire.GitChangesParams{SessionID: &o.sid, RepoRoot: outside}); res.Error == nil {
		t.Errorf("git.changes of a repository outside the session's folder: %+v", res)
	}
}
