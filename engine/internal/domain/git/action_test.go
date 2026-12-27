// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// porcelain is the repository's state as git status --porcelain, one entry
// per line (untracked folders listed file by file).
func porcelain(t *testing.T, dir string) string {
	t.Helper()
	return gitRun(t, dir, "status", "--porcelain", "--untracked-files=all")
}

// act runs git.action and fails the test when it fails.
func act(t *testing.T, s *service, root string, kind koewire.GitActionKind, path, pathspec *string) {
	t.Helper()
	if _, err := s.action(call(0), &koewire.GitActionParams{SessionID: ptr(sid), RepoRoot: root, Action: kind, Path: path, Pathspec: pathspec}); err != nil {
		t.Fatalf("git.action %s: %v", kind, err)
	}
}

func wantPorcelain(t *testing.T, dir, want string) {
	t.Helper()
	if got := porcelain(t, dir); got != want {
		t.Fatalf("git status --porcelain:\n%s\nwant:\n%s", got, want)
	}
}

// The file actions: stage, unstage and discard a modified file, and
// remove an untracked one.
func TestActionFile(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	write(t, filepath.Join(root, "f.txt"), "two\n")

	act(t, s, root, koewire.GitActionKindStage, ptr("f.txt"), nil)
	wantPorcelain(t, root, "M  f.txt\n")
	act(t, s, root, koewire.GitActionKindUnstage, ptr("f.txt"), nil)
	wantPorcelain(t, root, " M f.txt\n")
	act(t, s, root, koewire.GitActionKindDiscard, ptr("f.txt"), nil)
	wantPorcelain(t, root, "")
	if b, _ := os.ReadFile(filepath.Join(root, "f.txt")); string(b) != "one\n" {
		t.Fatalf("f.txt after discard = %q, want HEAD's", b)
	}

	// A deleted file comes back.
	if err := os.Remove(filepath.Join(root, "f.txt")); err != nil {
		t.Fatal(err)
	}
	act(t, s, root, koewire.GitActionKindDiscard, ptr("f.txt"), nil)
	wantPorcelain(t, root, "")

	write(t, filepath.Join(root, "new file.txt"), "x\n")
	act(t, s, root, koewire.GitActionKindRemoveUntracked, ptr("new file.txt"), nil)
	if _, err := os.Stat(filepath.Join(root, "new file.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("untracked file after remove_untracked: %v", err)
	}
	wantPorcelain(t, root, "")
}

// stage_all with a pathspec stages only that folder;
// unstage_all without one unstages everything; discard_all leaves the tree
// clean, untracked files and folders included.
func TestActionAll(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	write(t, filepath.Join(root, "a", "x.txt"), "a\n")
	write(t, filepath.Join(root, "b", "y.txt"), "b\n")
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-q", "-m", "folders")
	s := newTest(t, root)

	change := func() {
		write(t, filepath.Join(root, "a", "x.txt"), "a2\n")
		write(t, filepath.Join(root, "a", "new.txt"), "n\n")
		write(t, filepath.Join(root, "b", "y.txt"), "b2\n")
		write(t, filepath.Join(root, "b", "dir", "z.txt"), "z\n")
	}
	change()

	act(t, s, root, koewire.GitActionKindStageAll, nil, ptr("a"))
	wantPorcelain(t, root, "A  a/new.txt\nM  a/x.txt\n M b/y.txt\n?? b/dir/z.txt\n")

	act(t, s, root, koewire.GitActionKindStageAll, nil, nil)
	wantPorcelain(t, root, "A  a/new.txt\nM  a/x.txt\nA  b/dir/z.txt\nM  b/y.txt\n")

	act(t, s, root, koewire.GitActionKindUnstageAll, nil, ptr("b"))
	wantPorcelain(t, root, "A  a/new.txt\nM  a/x.txt\n M b/y.txt\n?? b/dir/z.txt\n")

	act(t, s, root, koewire.GitActionKindUnstageAll, nil, nil)
	wantPorcelain(t, root, " M a/x.txt\n M b/y.txt\n?? a/new.txt\n?? b/dir/z.txt\n")

	act(t, s, root, koewire.GitActionKindDiscardAll, nil, ptr("b"))
	wantPorcelain(t, root, " M a/x.txt\n?? a/new.txt\n")

	change()
	act(t, s, root, koewire.GitActionKindDiscardAll, nil, nil)
	wantPorcelain(t, root, "")
	if _, err := os.Stat(filepath.Join(root, "b", "dir")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("untracked folder after discard_all: %v", err)
	}
}

// A commit of what is staged gives the new HEAD;
// with nothing staged git fails, and the call with it (conflict, git's
// message).
func TestCommit(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	write(t, filepath.Join(root, "f.txt"), "two\n")
	act(t, s, root, koewire.GitActionKindStage, ptr("f.txt"), nil)

	msg := "Second: «acentos» y -m --amend"
	res, err := s.commit(call(0), &koewire.GitCommitParams{SessionID: ptr(sid), RepoRoot: root, Message: msg})
	if err != nil {
		t.Fatal(err)
	}
	if head := strings.TrimSpace(gitRun(t, root, "rev-parse", "HEAD")); res.Sha != head {
		t.Fatalf("sha %q, HEAD %q", res.Sha, head)
	}
	if subject := strings.TrimSpace(gitRun(t, root, "log", "-1", "--format=%s")); subject != msg {
		t.Fatalf("message %q, want %q", subject, msg)
	}
	if n := strings.Count(gitRun(t, root, "log", "--oneline"), "\n"); n != 2 {
		t.Fatalf("%d commits, want 2 (no amend)", n)
	}
	wantPorcelain(t, root, "")

	_, err = s.commit(call(0), &koewire.GitCommitParams{SessionID: ptr(sid), RepoRoot: root, Message: "nothing"})
	if !errors.Is(err, ErrFailed) || rpc.Code(err) != koewire.RPCErrorCodeConflict {
		t.Fatalf("commit with nothing staged: %v (code %q), want ErrFailed/conflict", err, rpc.Code(err))
	}
	if !strings.Contains(err.Error(), "nothing to commit") {
		t.Fatalf("error %q does not carry git's message", err)
	}
	if head := strings.TrimSpace(gitRun(t, root, "rev-parse", "HEAD")); head != res.Sha {
		t.Fatalf("HEAD moved to %s", head)
	}
}

// An action git refuses is git's error too (conflict).
func TestActionGitFails(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	_, err := s.action(call(0), &koewire.GitActionParams{SessionID: ptr(sid), RepoRoot: root, Action: koewire.GitActionKindStage, Path: ptr("missing.txt")})
	if !errors.Is(err, ErrFailed) || rpc.Code(err) != koewire.RPCErrorCodeConflict {
		t.Fatalf("stage of a missing file: %v, want ErrFailed/conflict", err)
	}
	if !strings.Contains(err.Error(), "missing.txt") {
		t.Fatalf("error %q does not carry git's message", err)
	}
}

// git.save writes the file of the working tree; it keeps the
// mode of a file that exists, and a missing folder is not_found.
func TestSave(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	save := func(path, content string) error {
		_, err := s.save(call(0), &koewire.GitSaveParams{SessionID: ptr(sid), RepoRoot: root, Path: path, Content: content})
		return err
	}

	if err := os.Chmod(filepath.Join(root, "f.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := save("f.txt", "edited ñ\n"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "f.txt")); string(b) != "edited ñ\n" {
		t.Fatalf("f.txt = %q", b)
	}
	// Windows keeps no mode bits: there is none to keep.
	if fi, _ := os.Stat(filepath.Join(root, "f.txt")); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v, want 0755 kept", fi.Mode().Perm())
	}

	write(t, filepath.Join(root, "sub", "keep"), "")
	if err := save("sub/new.txt", "new\n"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "sub", "new.txt")); string(b) != "new\n" {
		t.Fatalf("sub/new.txt = %q", b)
	}

	long := strings.Repeat("n", 250)
	if err := save(long, "long\n"); err != nil {
		t.Fatalf("save a file with a long name: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, long)); string(b) != "long\n" {
		t.Fatalf("the file with a long name = %q", b)
	}

	err := save("nowhere/x.txt", "x")
	if !errors.Is(err, ErrNotFound) || rpc.Code(err) != koewire.RPCErrorCodeNotFound {
		t.Fatalf("save into a missing folder: %v, want ErrNotFound/not_found", err)
	}

	// A link in the file's place that leads outside the repository is
	// refused and stays a link (as files.write); one that stays inside,
	// relative or absolute, is replaced by the file.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	write(t, outside, "secret\n")
	for name, target := range map[string]string{
		"out-abs.txt":      outside,
		"out-rel.txt":      relTo(t, root, outside),
		"out-dangling.txt": filepath.Join(filepath.Dir(outside), "missing.txt"),
	} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		err := save(name, "overwritten\n")
		if !errors.Is(err, ErrPath) || rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
			t.Fatalf("save over %s -> %s: %v, want ErrPath/invalid_params", name, target, err)
		}
		if fi, err := os.Lstat(filepath.Join(root, name)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s is no longer the link: %v %v", name, fi, err)
		}
	}
	if b, _ := os.ReadFile(outside); string(b) != "secret\n" {
		t.Fatalf("the file outside changed: %q", b)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(outside), "missing.txt")); !os.IsNotExist(err) {
		t.Fatalf("a file was created outside: %v", err)
	}
	for name, target := range map[string]string{
		"in-rel.txt": "sub/new.txt",
		"in-abs.txt": filepath.Join(root, "sub", "keep"),
	} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		if err := save(name, "inside\n"); err != nil {
			t.Fatalf("save over %s -> %s: %v", name, target, err)
		}
		if b, _ := os.ReadFile(filepath.Join(root, name)); string(b) != "inside\n" {
			t.Fatalf("%s = %q", name, b)
		}
	}
	if n := s.git.Started(); n != 0 {
		t.Fatalf("git.save started %d git processes", n)
	}
}

// A path or a pathspec that is absolute, empty or has ".."
// is invalid_params, and runs no git; so is an action without what it
// needs.
func TestActionInvalid(t *testing.T) {
	hermetic(t)
	base := t.TempDir()
	root := newRepo(t, filepath.Join(base, "app"))
	s := newTest(t, root)
	sp := ptr(sid)

	cases := []struct {
		name string
		want error
		p    koewire.GitActionParams
	}{
		{"absolute path", ErrPath, koewire.GitActionParams{Action: koewire.GitActionKindStage, Path: ptr("/etc/passwd")}},
		{"path with ..", ErrPath, koewire.GitActionParams{Action: koewire.GitActionKindDiscard, Path: ptr("a/../../x")}},
		{"path ..", ErrPath, koewire.GitActionParams{Action: koewire.GitActionKindRemoveUntracked, Path: ptr("..")}},
		{"empty path", ErrPath, koewire.GitActionParams{Action: koewire.GitActionKindUnstage, Path: ptr("")}},
		{"absolute pathspec", ErrPath, koewire.GitActionParams{Action: koewire.GitActionKindStageAll, Pathspec: ptr(base)}},
		{"pathspec with ..", ErrPath, koewire.GitActionParams{Action: koewire.GitActionKindDiscardAll, Pathspec: ptr("../other")}},
		{"empty pathspec", ErrPath, koewire.GitActionParams{Action: koewire.GitActionKindUnstageAll, Pathspec: ptr("")}},
		{"option as path", ErrPath, koewire.GitActionParams{Action: koewire.GitActionKindStage, Path: ptr("a/../../--all")}},
		{"no path", ErrRequest, koewire.GitActionParams{Action: koewire.GitActionKindStage}},
		{"unknown action", ErrRequest, koewire.GitActionParams{Action: "push", Path: ptr("f.txt")}},
		{"other repo", ErrRepoRoot, koewire.GitActionParams{Action: koewire.GitActionKindStageAll, RepoRoot: base}},
	}
	for _, tc := range cases {
		p := tc.p
		p.SessionID = sp
		if p.RepoRoot == "" {
			p.RepoRoot = root
		}
		_, err := s.action(call(0), &p)
		if !errors.Is(err, tc.want) || rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("%s: %v (code %q), want %v/invalid_params", tc.name, err, rpc.Code(err), tc.want)
		}
	}
	for _, path := range []string{"/tmp/x", "../x", ""} {
		_, err := s.save(call(0), &koewire.GitSaveParams{SessionID: sp, RepoRoot: root, Path: path, Content: "x"})
		if !errors.Is(err, ErrPath) {
			t.Errorf("save %q: %v, want ErrPath", path, err)
		}
	}
	if _, err := s.commit(call(0), &koewire.GitCommitParams{SessionID: sp, RepoRoot: base, Message: "m"}); !errors.Is(err, ErrRepoRoot) {
		t.Errorf("commit in another folder: %v, want ErrRepoRoot", err)
	}
	if n := s.git.Started(); n != 0 {
		t.Fatalf("%d git processes started for invalid calls, want 0", n)
	}
	wantPorcelain(t, root, "")
}

// The confinement of git.*: no call reads or writes a sentinel outside the root,
// whether it is named with "..", with an absolute path or through a
// symbolic link inside the repository.
func TestSentinelOutsideRoot(t *testing.T) {
	hermetic(t)
	base := t.TempDir()
	root := newRepo(t, filepath.Join(base, "app"))
	outDir := filepath.Join(base, "outside")
	sentinel := filepath.Join(outDir, "secret.txt")
	const secret = "SENTINEL-5f1c9e-OUTSIDE"
	write(t, sentinel, secret+"\n")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(sentinel, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outDir, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sentinel, filepath.Join(root, "secret-link.txt")); err != nil {
		t.Fatal(err)
	}
	s := newTest(t, root)
	sp := ptr(sid)

	// Through the link out of the repository: refused before git runs.
	for _, kind := range []koewire.GitActionKind{koewire.GitActionKindStage, koewire.GitActionKindRemoveUntracked} {
		_, err := s.action(call(0), &koewire.GitActionParams{SessionID: sp, RepoRoot: root, Action: kind, Path: ptr("out/secret.txt")})
		if !errors.Is(err, ErrPath) || rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
			t.Fatalf("%s through a link out: %v, want ErrPath", kind, err)
		}
	}
	if _, err := s.save(call(0), &koewire.GitSaveParams{SessionID: sp, RepoRoot: root, Path: "out/secret.txt", Content: "x"}); !errors.Is(err, ErrPath) {
		t.Fatalf("save through a link out: %v, want ErrPath", err)
	}
	if n := s.git.Started(); n != 0 {
		t.Fatalf("%d git processes started for paths through a link out", n)
	}

	var results []any
	keep := func(res any, err error) {
		if err == nil {
			results = append(results, res)
		} else {
			results = append(results, err.Error())
		}
	}
	paths := []string{"out/secret.txt", "../outside/secret.txt", sentinel, "out"}
	for _, path := range paths {
		for _, kind := range []koewire.GitActionKind{koewire.GitActionKindStage, koewire.GitActionKindUnstage, koewire.GitActionKindDiscard, koewire.GitActionKindRemoveUntracked} {
			res, err := s.action(call(0), &koewire.GitActionParams{SessionID: sp, RepoRoot: root, Action: kind, Path: ptr(path)})
			keep(res, err)
		}
		for _, kind := range []koewire.GitActionKind{koewire.GitActionKindStageAll, koewire.GitActionKindUnstageAll, koewire.GitActionKindDiscardAll} {
			res, err := s.action(call(0), &koewire.GitActionParams{SessionID: sp, RepoRoot: root, Action: kind, Pathspec: ptr(path)})
			keep(res, err)
		}
		res, err := s.save(call(0), &koewire.GitSaveParams{SessionID: sp, RepoRoot: root, Path: path, Content: "overwritten"})
		keep(res, err)
		for _, kind := range []koewire.GitContentKind{koewire.GitContentKindWorking, koewire.GitContentKindHead} {
			r, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: path, Kind: kind})
			keep(r, err)
		}
	}
	// The repository's own link: git sees a link, and saving through it
	// replaces the link, never the file it points at.
	keep(s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "secret-link.txt", Kind: koewire.GitContentKindWorking}))
	act(t, s, root, koewire.GitActionKindStageAll, nil, nil)
	keep(s.changes(call(0), &koewire.GitChangesParams{SessionID: sp, RepoRoot: root}))
	keep(s.status(call(0), &koewire.GitStatusParams{SessionID: sp}))
	keep(s.commit(call(0), &koewire.GitCommitParams{SessionID: sp, RepoRoot: root, Message: "links"}))
	keep(s.save(call(0), &koewire.GitSaveParams{SessionID: sp, RepoRoot: root, Path: "secret-link.txt", Content: "overwritten"}))
	act(t, s, root, koewire.GitActionKindDiscardAll, nil, nil)
	keep(s.changes(call(0), &koewire.GitChangesParams{SessionID: sp, RepoRoot: root}))

	for _, r := range results {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(secret)) {
			t.Fatalf("a result carries the sentinel: %s", b)
		}
	}
	b, err := os.ReadFile(sentinel)
	if err != nil || string(b) != secret+"\n" {
		t.Fatalf("sentinel = %q, %v", b, err)
	}
	if fi, err := os.Stat(sentinel); err != nil || !fi.ModTime().Equal(old) {
		t.Fatalf("sentinel touched: %v, %v", fi.ModTime(), err)
	}
	if entries, _ := os.ReadDir(outDir); len(entries) != 1 {
		t.Fatalf("outside folder has %d entries, want only the sentinel", len(entries))
	}
}

// git.save with if_version writes only over the text git.content gave: what
// another program saved until the last moment is kept and the client is told.
func TestSaveIfVersion(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	path := filepath.Join(root, "f.txt")
	read := func() string {
		t.Helper()
		res, err := s.content(call(0), &koewire.GitContentParams{SessionID: ptr(sid), RepoRoot: root, Path: "f.txt", Kind: koewire.GitContentKindWorking})
		if err != nil || res.Version == nil {
			t.Fatalf("content = %+v, %v; want a version", res, err)
		}
		return *res.Version
	}
	save := func(text, version string) (string, error) {
		res, err := s.save(call(0), &koewire.GitSaveParams{SessionID: ptr(sid), RepoRoot: root, Path: "f.txt", Content: text, IfVersion: &version})
		if err != nil {
			return "", err
		}
		return *res.Version, nil
	}
	refused := func(err error, onDisk string) {
		t.Helper()
		var e *rpc.Error
		if !errors.As(err, &e) || rpc.Code(err) != koewire.RPCErrorCodeConflict || e.Detail == nil || e.Detail.Code != "file_changed" {
			t.Fatalf("err = %v, want conflict with the detail file_changed", err)
		}
		if b, _ := os.ReadFile(path); string(b) != onDisk {
			t.Fatalf("f.txt = %q, want %q", b, onDisk)
		}
	}

	v, err := save("one", read())
	if err != nil {
		t.Fatal(err)
	}
	if got := read(); got != v {
		t.Fatalf("version read %s, written %s", got, v)
	}
	write(t, path, "by the agent")
	_, err = save("mine", v)
	refused(err, "by the agent")

	v = read()
	s.saves.ReplaceIf = func(r *os.Root, name string, data []byte, perm fs.FileMode, still func() error) error {
		return platform.WriteFileAtomicIf(r, name, data, perm, func() error {
			write(t, path, "at the last moment")
			return still()
		})
	}
	_, err = save("mine", v)
	refused(err, "at the last moment")
	s.saves.ReplaceIf = nil

	v = read()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	_, err = save("mine", v)
	refused(err, "")
}
