// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// Git and files of a project against a real engine: a paired device asks
// `koecode serve` over TCP+mTLS (git.repos, git.changes, git.watch and its
// git.changed after a commit made outside the engine,
// files.list/read/write), first by the project and then by a session, as the
// iPhone's session screens do (also git.status of a folder).

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// changedTimeout is how long a git.changed may take after a commit (the
// engine aims at 2 s; the e2e leaves room for a loaded machine).
const changedTimeout = 5 * time.Second

// gitIn runs git in dir as a person would in a terminal of their own, with
// nothing of the user's configuration.
func gitIn(t *testing.T, e *engine, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(e.env(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=e2e", "GIT_AUTHOR_EMAIL=e2e@example.invalid",
		"GIT_COMMITTER_NAME=e2e", "GIT_COMMITTER_EMAIL=e2e@example.invalid")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// initRepo makes the engine's project folder a repository with one commit,
// a folder, a hidden file, and then a change and an untracked file.
func initRepo(t *testing.T, e *engine) {
	t.Helper()
	gitIn(t, e, e.cwd, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(e.cwd, "a.txt"), "uno\n")
	writeFile(t, filepath.Join(e.cwd, "src", "main.go"), "package main\n")
	writeFile(t, filepath.Join(e.cwd, ".oculto"), "x\n")
	gitIn(t, e, e.cwd, "add", "-A")
	gitIn(t, e, e.cwd, "commit", "-q", "-m", "inicial")
	writeFile(t, filepath.Join(e.cwd, "a.txt"), "uno\ndos\n")
	writeFile(t, filepath.Join(e.cwd, "nuevo.txt"), "nuevo\n")
}

// sameDir says whether two paths name the same folder (/var and
// /private/var on macOS).
func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

// commitOutside commits every change from outside the engine.
func commitOutside(t *testing.T, e *engine, msg string) {
	t.Helper()
	gitIn(t, e, e.cwd, "add", "-A")
	gitIn(t, e, e.cwd, "commit", "-q", "-m", msg)
}

// waitGitChanged waits for the git.changed of root on c.
func waitGitChanged(t *testing.T, e *engine, c *client.Conn, root string) *koewire.GitChanged {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), changedTimeout)
	defer cancel()
	for {
		f, err := c.Next(ctx)
		if err != nil {
			t.Fatalf("no git.changed for %s within %v: %v\n%s", root, changedTimeout, err, e.logs())
		}
		if m, ok := f.Msg.(*koewire.GitChanged); ok && m.RepoRoot == root {
			return m
		}
	}
}

func TestE2EKoeWireGitAndFiles(t *testing.T) {
	e := startEngineTCP(t, script.Script{})
	initRepo(t, e)
	d := newKoeWireDevice(t, "android de prueba")
	eng := d.pairPIN(t, e)
	cert, err := d.cfg.Identity(d.name)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.Dial(koewirectx(t), client.Options{Engine: &eng, Certificate: &cert, DeviceName: d.name, AppVersion: "e2e"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	pid := call(t, c, koewire.RPCProjectCreate,
		&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: e.cwd}).Project.ID

	// git.repos: the project folder is the repository.
	repos := call(t, c, koewire.RPCGitRepos, &koewire.GitReposParams{ProjectID: &pid}).Repos
	if len(repos) != 1 || repos[0].Name != "proyecto" || !sameDir(t, repos[0].Root, e.cwd) {
		t.Fatalf("git.repos %+v (project in %s)", repos, e.cwd)
	}
	root := repos[0].Root

	// git.changes: the change to a.txt and the untracked file.
	ch := call(t, c, koewire.RPCGitChanges,
		&koewire.GitChangesParams{ProjectID: &pid, RepoRoot: root})
	if !strings.Contains(ch.UnstagedDiff, "+dos") || ch.StagedDiff != "" || !slices.Contains(ch.Untracked, "nuevo.txt") {
		t.Fatalf("git.changes %+v", ch)
	}

	// git.watch, then a commit made outside the engine: git.changed.
	call(t, c, koewire.RPCGitWatch, &koewire.GitWatchParams{ProjectID: &pid, RepoRoot: root})
	time.Sleep(700 * time.Millisecond) // the observer registers in the background
	commitOutside(t, e, "fuera del motor")
	m := waitGitChanged(t, e, c, root)
	if client.Deref(m.ProjectID) != pid || m.SessionID != nil {
		t.Fatalf("git.changed %+v, want project %s", m, pid)
	}
	ch = call(t, c, koewire.RPCGitChanges,
		&koewire.GitChangesParams{ProjectID: &pid, RepoRoot: root})
	if ch.UnstagedDiff != "" || ch.StagedDiff != "" || len(ch.Untracked) != 0 {
		t.Fatalf("git.changes after the commit %+v", ch)
	}

	// files.list: folders first, no hidden files.
	list := call(t, c, koewire.RPCFilesList, &koewire.FilesListParams{ProjectID: &pid, Path: root})
	want := []koewire.FileEntry{{Name: "src", IsDir: true}, {Name: "a.txt"}, {Name: "nuevo.txt"}}
	if !slices.Equal(list.Entries, want) {
		t.Fatalf("files.list %+v, want %+v", list.Entries, want)
	}

	// files.write then files.read, and the commit shows in git.changed.
	path := filepath.Join(root, "src", "notas.md")
	call(t, c, koewire.RPCFilesWrite,
		&koewire.FilesWriteParams{ProjectID: &pid, Path: path, Content: "# Notas\nñandú\n"})
	if b, err := os.ReadFile(filepath.Join(e.cwd, "src", "notas.md")); err != nil || string(b) != "# Notas\nñandú\n" {
		t.Fatalf("written file %q %v", b, err)
	}
	rd := call(t, c, koewire.RPCFilesRead, &koewire.FilesReadParams{ProjectID: &pid, Path: path})
	if rd.Kind != koewire.FileReadKindText || client.Deref(rd.Content) != "# Notas\nñandú\n" {
		t.Fatalf("files.read %+v", rd)
	}
	waitGitChanged(t, e, c, root)

	// Outside the project: refused, nothing read.
	var re *koewire.RPCError
	_, err = client.Call(koewirectx(t), c, koewire.RPCFilesRead,
		&koewire.FilesReadParams{ProjectID: &pid, Path: filepath.Join(e.home, ".profile")})
	if !errors.As(err, &re) || re.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("files.read outside the project: %v", err)
	}
}

// The same by a session (session_id instead of project_id): the iPhone's
// session screens.
func TestE2EKoeWireGitAndFilesBySession(t *testing.T) {
	e := startEngineTCP(t, script.Script{})
	initRepo(t, e)
	d := newKoeWireDevice(t, "iphone de prueba")
	c := d.dial(t, d.pairPIN(t, e))
	s := createSession(t, e, c, "Repo")
	sid := &s.ID

	// repos
	repos := call(t, c, koewire.RPCGitRepos, &koewire.GitReposParams{SessionID: sid}).Repos
	if len(repos) != 1 || repos[0].Name != "proyecto" || !sameDir(t, repos[0].Root, e.cwd) {
		t.Fatalf("git.repos %+v", repos)
	}
	root := repos[0].Root

	// changes
	ch := call(t, c, koewire.RPCGitChanges, &koewire.GitChangesParams{SessionID: sid, RepoRoot: root})
	if !strings.Contains(ch.UnstagedDiff, "+dos") || !slices.Contains(ch.Untracked, "nuevo.txt") {
		t.Fatalf("git.changes %+v", ch)
	}

	// watch, a commit outside the engine, git.changed of the session.
	call(t, c, koewire.RPCGitWatch, &koewire.GitWatchParams{SessionID: sid, RepoRoot: root})
	time.Sleep(700 * time.Millisecond) // the observer registers in the background
	commitOutside(t, e, "fuera del motor")
	changed := func() {
		t.Helper()
		if m := waitGitChanged(t, e, c, root); client.Deref(m.SessionID) != s.ID {
			t.Fatalf("git.changed %+v, want session %s", m, s.ID)
		}
	}
	changed()

	// list, write, read; the write shows in git.changed and in the git
	// status of the folder.
	list := call(t, c, koewire.RPCFilesList, &koewire.FilesListParams{SessionID: sid, Path: root})
	want := []koewire.FileEntry{{Name: "src", IsDir: true}, {Name: "a.txt"}, {Name: "nuevo.txt"}}
	if !slices.Equal(list.Entries, want) {
		t.Fatalf("files.list %+v, want %+v", list.Entries, want)
	}
	path, content := filepath.Join(root, "src", "notas.md"), "# Notas\nñandú\n"
	call(t, c, koewire.RPCFilesWrite, &koewire.FilesWriteParams{SessionID: sid, Path: path, Content: content})
	rd := call(t, c, koewire.RPCFilesRead, &koewire.FilesReadParams{SessionID: sid, Path: path})
	if rd.Kind != koewire.FileReadKindText || client.Deref(rd.Content) != content {
		t.Fatalf("files.read %+v", rd)
	}
	changed()
	st := call(t, c, koewire.RPCGitStatus, &koewire.GitStatusParams{SessionID: sid})
	if len(st.Statuses) == 0 {
		t.Fatalf("git.status %+v", st)
	}

	// Outside the session's folder: refused, nothing read.
	var re *koewire.RPCError
	_, err := client.Call(koewirectx(t), c, koewire.RPCFilesRead,
		&koewire.FilesReadParams{SessionID: sid, Path: filepath.Join(e.home, ".profile")})
	if !errors.As(err, &re) || re.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("files.read outside the session's folder: %v", err)
	}
}
