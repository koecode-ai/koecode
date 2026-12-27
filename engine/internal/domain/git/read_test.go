// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// git.repos: a folder that is a repository is its only repository.
func TestReposRootIsRepo(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	res, err := s.repos(call(0), &koewire.GitReposParams{SessionID: ptr(sid)})
	if err != nil {
		t.Fatal(err)
	}
	want := []koewire.GitRepo{{Name: "app", Root: root}}
	if !reflect.DeepEqual(res.Repos, want) {
		t.Fatalf("repos = %+v, want %+v", res.Repos, want)
	}
	// The same through the project.
	res, err = s.repos(call(0), &koewire.GitReposParams{ProjectID: ptr(pid)})
	if err != nil || !reflect.DeepEqual(res.Repos, want) {
		t.Fatalf("project repos = %+v, %v", res, err)
	}
}

// git.repos: a folder inside a repository has the ancestor as its only
// repository.
func TestReposAncestor(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "mono"))
	sub := filepath.Join(root, "pkg", "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := newTest(t, sub).repos(call(0), &koewire.GitReposParams{SessionID: ptr(sid)})
	if err != nil {
		t.Fatal(err)
	}
	want := []koewire.GitRepo{{Name: "mono", Root: root}}
	if !reflect.DeepEqual(res.Repos, want) {
		t.Fatalf("repos = %+v, want %+v", res.Repos, want)
	}
}

// git.repos: an umbrella folder has its children with .git, in natural
// order, without the hidden ones; a .git file (a worktree) counts.
func TestReposUmbrella(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	newRepo(t, filepath.Join(root, "b"))
	newRepo(t, filepath.Join(root, "a"))
	newRepo(t, filepath.Join(root, ".x"))
	write(t, filepath.Join(root, "wt10", ".git"), "gitdir: /elsewhere\n")
	write(t, filepath.Join(root, "wt9", ".git"), "gitdir: /elsewhere\n")
	if err := os.MkdirAll(filepath.Join(root, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "file"), "x")
	res, err := newTest(t, root).repos(call(0), &koewire.GitReposParams{SessionID: ptr(sid)})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range res.Repos {
		names = append(names, r.Name)
		if r.Root != filepath.Join(root, r.Name) {
			t.Errorf("root of %s = %s", r.Name, r.Root)
		}
	}
	if want := []string{"a", "b", "wt9", "wt10"}; !slices.Equal(names, want) {
		t.Fatalf("repos = %v, want %v", names, want)
	}
}

// A folder that is not a repository and has none: no repositories (and
// git.status is empty).
func TestReposNone(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	write(t, filepath.Join(root, "x.txt"), "x")
	s := newTest(t, root)
	res, err := s.repos(call(0), &koewire.GitReposParams{SessionID: ptr(sid)})
	if err != nil || res.Repos == nil || len(res.Repos) != 0 {
		t.Fatalf("repos = %+v, %v; want an empty list", res, err)
	}
	st, err := s.status(call(0), &koewire.GitStatusParams{SessionID: ptr(sid)})
	if err != nil || len(st.Statuses) != 0 {
		t.Fatalf("status = %+v, %v; want an empty map", st, err)
	}
}

// A repository git cannot read (its index is damaged) is an error, not one
// without changes; beside a good one, the good one's files are given.
func TestBrokenRepository(t *testing.T) {
	hermetic(t)
	base := t.TempDir()
	good, bad := newRepo(t, filepath.Join(base, "good")), newRepo(t, filepath.Join(base, "bad"))
	write(t, filepath.Join(good, "new.txt"), "x")
	write(t, filepath.Join(bad, ".git", "index"), "damaged")

	s := newTest(t, base)
	res, err := s.changes(call(0), &koewire.GitChangesParams{SessionID: ptr(sid), RepoRoot: bad})
	if rpc.Code(err) != koewire.RPCErrorCodeInternal || !strings.Contains(err.Error(), "index") {
		t.Errorf("changes = %+v, %v; want git's error", res, err)
	}
	st, err := s.status(call(0), &koewire.GitStatusParams{SessionID: ptr(sid)})
	if err != nil || len(st.Statuses) != 1 {
		t.Errorf("status of both = %+v, %v; want the good one's file", st, err)
	}
	if st, err := newTest(t, bad).status(call(0), &koewire.GitStatusParams{SessionID: ptr(sid)}); rpc.Code(err) != koewire.RPCErrorCodeInternal {
		t.Errorf("status of the broken one = %+v, %v; want an error", st, err)
	}
}

// The scope: none or both ids are invalid_params, an unknown one not_found.
func TestScopeErrors(t *testing.T) {
	hermetic(t)
	s := newTest(t, t.TempDir())
	for _, tc := range []struct {
		name     string
		sid, pid *string
		want     koewire.RPCErrorCode
	}{
		{"none", nil, nil, koewire.RPCErrorCodeInvalidParams},
		{"both", ptr(sid), ptr(pid), koewire.RPCErrorCodeInvalidParams},
		{"unknown session", ptr("cccccccc-3333-4333-8333-333333333333"), nil, koewire.RPCErrorCodeNotFound},
	} {
		_, err := s.changes(call(0), &koewire.GitChangesParams{SessionID: tc.sid, ProjectID: tc.pid, RepoRoot: "/x"})
		if got := rpc.Code(err); got != tc.want {
			t.Errorf("%s: code %q (%v), want %q", tc.name, got, err, tc.want)
		}
	}
	_, err := s.changes(call(0), &koewire.GitChangesParams{SessionID: ptr("cccccccc-3333-4333-8333-333333333333"), RepoRoot: "/x"})
	if !errors.Is(err, workspace.ErrUnknownSession) {
		t.Errorf("unknown session: %v is not ErrUnknownSession", err)
	}
}

// A repo_root that is not one of the scope's, a path that is
// absolute or has .., a sha that is not 4 to 64 hex: invalid_params, and
// no git runs.
func TestInvalidParamsRunNoGit(t *testing.T) {
	hermetic(t)
	base := t.TempDir()
	root := newRepo(t, filepath.Join(base, "app"))
	other := newRepo(t, filepath.Join(base, "other"))
	s := newTest(t, root)
	sp := ptr(sid)

	calls := []struct {
		name string
		want error
		do   func() error
	}{
		{"other repo", ErrRepoRoot, func() error {
			_, err := s.changes(call(0), &koewire.GitChangesParams{SessionID: sp, RepoRoot: other})
			return err
		}},
		{"relative repo", ErrRepoRoot, func() error {
			_, err := s.branch(call(0), &koewire.GitBranchParams{SessionID: sp, RepoRoot: "app"})
			return err
		}},
		{"repo with .. outside", ErrRepoRoot, func() error {
			_, err := s.fingerprint(call(0), &koewire.GitFingerprintParams{SessionID: sp, RepoRoot: root + "/../other"})
			return err
		}},
		{"parent of repo", ErrRepoRoot, func() error {
			_, err := s.changes(call(0), &koewire.GitChangesParams{SessionID: sp, RepoRoot: base})
			return err
		}},
		{"absolute path", ErrPath, func() error {
			_, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "/etc/passwd", Kind: koewire.GitContentKindHead})
			return err
		}},
		{"path with ..", ErrPath, func() error {
			_, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "a/../../x", Kind: koewire.GitContentKindWorking})
			return err
		}},
		{"empty path", ErrPath, func() error {
			_, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "", Kind: koewire.GitContentKindHead})
			return err
		}},
		{"short sha", ErrSha, func() error {
			_, err := s.commitDiff(call(0), &koewire.GitCommitDiffParams{SessionID: sp, RepoRoot: root, Sha: "abc"})
			return err
		}},
		{"option as sha", ErrSha, func() error {
			_, err := s.commitSubject(call(0), &koewire.GitCommitSubjectParams{SessionID: sp, RepoRoot: root, Sha: "--output=/tmp/x"})
			return err
		}},
		{"long sha", ErrSha, func() error {
			_, err := s.commitDiff(call(0), &koewire.GitCommitDiffParams{SessionID: sp, RepoRoot: root, Sha: strings.Repeat("a", 65)})
			return err
		}},
		{"revision expression", ErrSha, func() error {
			_, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "f.txt", Kind: koewire.GitContentKindCommit, Sha: ptr("HEAD~1")})
			return err
		}},
		{"missing sha", ErrSha, func() error {
			_, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "f.txt", Kind: koewire.GitContentKindCommitParent})
			return err
		}},
		{"unknown kind", ErrRequest, func() error {
			_, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "f.txt", Kind: "staged"})
			return err
		}},
	}
	for _, tc := range calls {
		err := tc.do()
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: error %v, want %v", tc.name, err, tc.want)
		}
		if got := rpc.Code(err); got != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("%s: code %q, want invalid_params", tc.name, got)
		}
	}
	if n := s.git.Started(); n != 0 {
		t.Fatalf("%d git processes started for invalid calls, want 0", n)
	}
}

// repo_root is also accepted with symbolic links resolved (macOS: /var is
// /private/var), and cleaned; git runs in the lexical root.
func TestRepoRootCanonical(t *testing.T) {
	hermetic(t)
	base := t.TempDir()
	root := newRepo(t, filepath.Join(base, "app"))
	link := filepath.Join(base, "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	s := newTest(t, root)
	for _, rr := range []string{root + "/", canonical, link} {
		res, err := s.branch(call(0), &koewire.GitBranchParams{SessionID: ptr(sid), RepoRoot: rr})
		if err != nil || res.Branch == nil || *res.Branch != "main" {
			t.Errorf("branch with repo_root %s = %+v, %v", rr, res, err)
		}
	}
}

// git.changes is diff --cached, diff and the untracked files.
func TestChanges(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	write(t, filepath.Join(root, "staged.txt"), "staged\n")
	gitRun(t, root, "add", "staged.txt")
	write(t, filepath.Join(root, "f.txt"), "one\ntwo\n")
	write(t, filepath.Join(root, "new dir", "nuevo é.txt"), "new\n")

	res, err := newTest(t, root).changes(call(0), &koewire.GitChangesParams{SessionID: ptr(sid), RepoRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if want := gitRun(t, root, "diff", "--cached"); res.StagedDiff != want || want == "" {
		t.Errorf("staged_diff = %q, want %q", res.StagedDiff, want)
	}
	if want := gitRun(t, root, "diff"); res.UnstagedDiff != want || want == "" {
		t.Errorf("unstaged_diff = %q, want %q", res.UnstagedDiff, want)
	}
	if want := []string{"new dir/nuevo é.txt"}; !slices.Equal(res.Untracked, want) {
		t.Errorf("untracked = %q, want %q", res.Untracked, want)
	}
	if res.Truncated != nil {
		t.Errorf("truncated = %v", *res.Truncated)
	}
}

// The reads of a commit: commit_diff, commit_subject and the two versions of a file
// in a commit.
func TestCommitReads(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	write(t, filepath.Join(root, "f.txt"), "one\ntwo\n")
	gitRun(t, root, "commit", "-q", "-am", "second line\n\nbody")
	sha := strings.TrimSpace(gitRun(t, root, "rev-parse", "HEAD"))
	s := newTest(t, root)
	sp := ptr(sid)

	diff, err := s.commitDiff(call(0), &koewire.GitCommitDiffParams{SessionID: sp, RepoRoot: root, Sha: sha})
	if err != nil {
		t.Fatal(err)
	}
	if want := gitRun(t, root, "show", "--format=", sha); diff.Diff != want || !strings.Contains(want, "+two") {
		t.Errorf("diff = %q, want %q", diff.Diff, want)
	}
	subj, err := s.commitSubject(call(0), &koewire.GitCommitSubjectParams{SessionID: sp, RepoRoot: root, Sha: sha[:7]})
	if err != nil || subj.Subject == nil || *subj.Subject != "second line" {
		t.Errorf("subject = %+v, %v", subj, err)
	}
	for kind, want := range map[koewire.GitContentKind]string{
		koewire.GitContentKindCommitParent: "one\n",
		koewire.GitContentKindCommit:       "one\ntwo\n",
	} {
		res, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "f.txt", Kind: kind, Sha: ptr(sha)})
		if err != nil || res.Content == nil || *res.Content != want {
			t.Errorf("content %s = %+v, %v; want %q", kind, res, err, want)
		}
	}
	// A commit that does not exist: no data.
	diff, err = s.commitDiff(call(0), &koewire.GitCommitDiffParams{SessionID: sp, RepoRoot: root, Sha: "deadbeef"})
	if err != nil || diff.Diff != "" {
		t.Errorf("unknown commit: %+v, %v", diff, err)
	}
	subj, err = s.commitSubject(call(0), &koewire.GitCommitSubjectParams{SessionID: sp, RepoRoot: root, Sha: "deadbeef"})
	if err != nil || subj.Subject != nil {
		t.Errorf("unknown commit subject: %+v, %v", subj, err)
	}
}

// git.content: a version that does not exist has no content, which is not
// an empty one; the working version is the file on disk.
func TestContentVersions(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	write(t, filepath.Join(root, "new.txt"), "fresh\n")
	write(t, filepath.Join(root, "empty.txt"), "")
	gitRun(t, root, "add", "empty.txt")
	gitRun(t, root, "commit", "-q", "-m", "empty")
	s := newTest(t, root)
	sp := ptr(sid)
	get := func(path string, kind koewire.GitContentKind) *koewire.GitContentResult {
		t.Helper()
		res, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: path, Kind: kind})
		if err != nil {
			t.Fatalf("content %s %s: %v", path, kind, err)
		}
		return res
	}
	if res := get("new.txt", koewire.GitContentKindHead); res.Content != nil || res.TooLarge != nil {
		t.Errorf("head of a new file = %+v, want no content", res)
	}
	if res := get("empty.txt", koewire.GitContentKindHead); res.Content == nil || *res.Content != "" {
		t.Errorf("head of an empty file = %+v, want an empty content", res)
	}
	if res := get("new.txt", koewire.GitContentKindWorking); res.Content == nil || *res.Content != "fresh\n" {
		t.Errorf("working = %+v", res)
	}
	if res := get("gone.txt", koewire.GitContentKindWorking); res.Content != nil {
		t.Errorf("working of a missing file = %+v", res)
	}
	if res := get("f.txt", koewire.GitContentKindHead); res.Content == nil || *res.Content != "one\n" {
		t.Errorf("head = %+v", res)
	}
	// A link in the repository that leads out of it is refused.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	write(t, outside, "SENTINEL-1234")
	if err := os.Symlink(outside, filepath.Join(root, "out.txt")); err != nil {
		t.Fatal(err)
	}
	res, err := s.content(call(0), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "out.txt", Kind: koewire.GitContentKindWorking})
	if !errors.Is(err, ErrPath) || res != nil {
		t.Errorf("working through a link out = %+v, %v; want ErrPath", res, err)
	}
}

// An output larger than any limit (the status of a huge tree of untracked
// files) is not an empty fingerprint: what was read is hashed.
func TestFingerprintOverflow(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	fakeGit(t, s, fakecli.Spec{Stdout: "0123456789\n", Endless: true})
	fp, err := s.fingerprint(call(0), &koewire.GitFingerprintParams{SessionID: ptr(sid), RepoRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(fp.Fingerprint, "sha256:") {
		t.Fatalf("fingerprint of an overflowing status = %.80q, want a sha256", fp.Fingerprint)
	}
}

func TestBranchAndFingerprint(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	sp := ptr(sid)
	gitRun(t, root, "checkout", "-q", "-b", "feature/x")
	b, err := s.branch(call(0), &koewire.GitBranchParams{SessionID: sp, RepoRoot: root})
	if err != nil || b.Branch == nil || *b.Branch != "feature/x" {
		t.Errorf("branch = %+v, %v", b, err)
	}

	// A repository with no commit: no branch, and the fingerprint of its files.
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, empty, "init", "-q")
	s = newTest(t, empty)
	b, err = s.branch(call(0), &koewire.GitBranchParams{SessionID: sp, RepoRoot: empty})
	if err != nil || b.Branch != nil {
		t.Errorf("branch of an empty repo = %+v, %v", b, err)
	}
	last := ""
	for _, text := range []string{"one\n", "three\n"} {
		write(t, filepath.Join(empty, "new.txt"), text)
		fp, err := s.fingerprint(call(0), &koewire.GitFingerprintParams{SessionID: sp, RepoRoot: empty})
		if err != nil || fp.Fingerprint == "" || fp.Fingerprint == last {
			t.Errorf("fingerprint of an empty repo with %q = %+v, %v", text, fp, err)
		}
		last = fp.Fingerprint
	}
}

func readFingerprint(t *testing.T, s *service, root string) string {
	t.Helper()
	fp, err := s.fingerprint(call(0), &koewire.GitFingerprintParams{SessionID: ptr(sid), RepoRoot: root})
	if err != nil || !strings.HasPrefix(fp.Fingerprint, "sha256:") {
		t.Fatalf("fingerprint = %+v, %v", fp, err)
	}
	return fp.Fingerprint
}

func TestFingerprintPartialStage(t *testing.T) {
	for _, tc := range []struct{ name, status string }{
		{"with commit", "MM"}, {"before first commit", "AM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hermetic(t)
			root := t.TempDir()
			if tc.status == "MM" {
				newRepo(t, root)
			} else {
				gitRun(t, root, "init", "-q")
			}
			s := newTest(t, root)
			path := filepath.Join(root, "f.txt")
			// Save the second staged version so we can stage another line
			// without touching the working file, just as git add -p does.
			write(t, path, "one\ntwo\nthree\n")
			blob := strings.TrimSpace(gitRun(t, root, "hash-object", "-w", "f.txt"))
			write(t, path, "one\ntwo\n")
			gitRun(t, root, "add", "f.txt")
			write(t, path, "one\ntwo\nthree\nfour\n")
			check := func() string {
				t.Helper()
				if got := gitRun(t, root, "status", "--porcelain=v1"); got != tc.status+" f.txt\n" {
					t.Fatalf("status = %q", got)
				}
				return readFingerprint(t, s, root)
			}
			before := check()
			gitRun(t, root, "update-index", "--cacheinfo", "100644", blob, "f.txt")
			if check() == before {
				t.Error("staging another line did not change the fingerprint")
			}
		})
	}
}

func TestFingerprintStable(t *testing.T) {
	hermetic(t)
	root := newRepo(t, t.TempDir())
	s := newTest(t, root)
	write(t, filepath.Join(root, "f.txt"), "two\n")
	gitRun(t, root, "add", "f.txt")
	before := readFingerprint(t, s, root)
	// Git can refresh index metadata without changing any staged content.
	index := filepath.Join(root, ".git", "index")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(index, later, later); err != nil {
		t.Fatal(err)
	}
	if readFingerprint(t, s, root) != before {
		t.Error("index timestamp changed the fingerprint")
	}
}

// The clients read the changes, and the file on screen, again only when it
// moves.
func TestFingerprintMovesWithEachChange(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	s := newTest(t, root)
	read := func() string { return readFingerprint(t, s, root) }
	now := time.Now()
	put := func(name, text string) func() {
		return func() {
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, path, text)
			// A clock of its own: two writes may fall in one tick of the disk's.
			now = now.Add(time.Second)
			if err := os.Chtimes(path, now, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	last := read()
	for _, step := range []struct {
		name string
		do   func()
	}{
		{"branch only", func() { gitRun(t, root, "checkout", "-q", "-b", "topic") }},
		{"a tracked file", put("f.txt", "zero\n")},
		{"as many lines", put("f.txt", "two\n")},
		{"a new file", put("ñandú.txt", "one\n")},
		{"its content", put("ñandú.txt", "two\n")},
		{"a new folder", put("new/a.txt", "one\n")},
		{"a file inside it", put("new/a.txt", "two\n")},
		{"staged", func() { gitRun(t, root, "add", "f.txt") }},
		{"renamed", func() { gitRun(t, root, "mv", "f.txt", "g.txt") }},
		{"edited after it", put("g.txt", "three\n")},
		{"deleted", func() { _ = os.Remove(filepath.Join(root, "new", "a.txt")) }},
	} {
		step.do()
		moved := read()
		if moved == last {
			t.Errorf("%s: it did not move", step.name)
		}
		if read() != moved {
			t.Errorf("%s: it moved alone", step.name)
		}
		last = moved
	}
}

// git.status maps each changed file to its state, by absolute path, in
// every repository of the scope.
func TestStatus(t *testing.T) {
	hermetic(t)
	base := t.TempDir()
	a := newRepo(t, filepath.Join(base, "a"))
	b := newRepo(t, filepath.Join(base, "b"))
	write(t, filepath.Join(a, "g.txt"), "g\n")
	gitRun(t, a, "add", "g.txt")
	gitRun(t, a, "commit", "-q", "-m", "g")

	write(t, filepath.Join(a, "f.txt"), "modified\n")            // modified
	write(t, filepath.Join(a, "added.txt"), "added\n")           // added
	gitRun(t, a, "add", "added.txt")                             //
	write(t, filepath.Join(a, "dir", "u.txt"), "u\n")            // untracked folder
	gitRun(t, a, "mv", "g.txt", "renamed é.txt")                 // renamed
	if err := os.Remove(filepath.Join(b, "f.txt")); err != nil { // deleted
		t.Fatal(err)
	}

	res, err := newTest(t, base).status(call(0), &koewire.GitStatusParams{SessionID: ptr(sid)})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]koewire.GitFileStatus{
		filepath.Join(a, "f.txt"):         koewire.GitFileStatusModified,
		filepath.Join(a, "added.txt"):     koewire.GitFileStatusAdded,
		filepath.Join(a, "dir"):           koewire.GitFileStatusUntracked,
		filepath.Join(a, "renamed é.txt"): koewire.GitFileStatusRenamed,
		filepath.Join(b, "f.txt"):         koewire.GitFileStatusDeleted,
	}
	if !reflect.DeepEqual(res.Statuses, want) {
		t.Fatalf("statuses = %v\nwant %v", res.Statuses, want)
	}
}

// The order in which classify picks a file's state.
func TestClassify(t *testing.T) {
	for xy, want := range map[string]koewire.GitFileStatus{
		"UU": koewire.GitFileStatusConflicted, "AU": koewire.GitFileStatusConflicted, "UD": koewire.GitFileStatusConflicted,
		"AA": koewire.GitFileStatusConflicted, "DD": koewire.GitFileStatusConflicted,
		"??": koewire.GitFileStatusUntracked, "!!": koewire.GitFileStatusIgnored,
		" D": koewire.GitFileStatusDeleted, "D ": koewire.GitFileStatusDeleted, "MD": koewire.GitFileStatusDeleted,
		"R ": koewire.GitFileStatusRenamed, "RM": koewire.GitFileStatusRenamed,
		" M": koewire.GitFileStatusModified, "M ": koewire.GitFileStatusModified, "AM": koewire.GitFileStatusModified,
		"A ": koewire.GitFileStatusAdded, " T": koewire.GitFileStatusModified,
	} {
		if got := classify(xy[0], xy[1]); got != want {
			t.Errorf("classify(%q) = %s, want %s", xy, got, want)
		}
	}
	// -z: a rename is followed by its original path, which is not an entry.
	m := map[string]koewire.GitFileStatus{}
	r := testutil.Path("/r")
	parseStatus([]byte("## main\x00R  new.txt\x00old.txt\x00 M x.txt\x00?? d/\x00"), r, m)
	want := map[string]koewire.GitFileStatus{filepath.Join(r, "new.txt"): koewire.GitFileStatusRenamed, filepath.Join(r, "x.txt"): koewire.GitFileStatusModified, filepath.Join(r, "d"): koewire.GitFileStatusUntracked}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("parseStatus = %v, want %v", m, want)
	}
}

// Large diffs: a result that would not fit is cut at the start of a file's
// diff and says so; it never costs more than the budget (in JSON, the
// costliest encoding).
func TestChangesTruncated(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	var paths []string
	for i := range 6 {
		p := filepath.Join(root, "file"+string(rune('a'+i))+".txt")
		write(t, p, strings.Repeat("line <&> \"quoted\"\n", 200))
		paths = append(paths, filepath.Base(p))
	}
	gitRun(t, root, append([]string{"add"}, paths...)...)
	// A huge unstaged diff: more than the budget plus the margin, so git's
	// output overflows and the process is cut.
	write(t, filepath.Join(root, "f.txt"), strings.Repeat("0123456789abcdef\n", 20000))
	for i := range 300 {
		write(t, filepath.Join(root, "untracked", strings.Repeat("u", 40)+strconv.Itoa(1000+i)), "u")
	}
	s := newTest(t, root)
	full, err := s.changes(call(0), &koewire.GitChangesParams{SessionID: ptr(sid), RepoRoot: root})
	if err != nil || full.Truncated != nil {
		t.Fatalf("without budget: truncated %v, %v", full.Truncated, err)
	}

	const budget = 16 << 10
	res, err := s.changes(call(budget), &koewire.GitChangesParams{SessionID: ptr(sid), RepoRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if res.Truncated == nil || !*res.Truncated {
		t.Fatal("truncated is not set")
	}
	enc, _ := json.Marshal(res)
	if len(enc) > budget {
		t.Fatalf("result takes %d bytes in JSON, budget %d", len(enc), budget)
	}
	for name, d := range map[string]string{"staged": res.StagedDiff, "unstaged": res.UnstagedDiff} {
		full := map[string]string{"staged": full.StagedDiff, "unstaged": full.UnstagedDiff}[name]
		if !strings.HasPrefix(full, d) {
			t.Errorf("%s diff is not a prefix of the whole", name)
		}
		if d != "" && (!strings.HasPrefix(d, diffStart) || !strings.HasPrefix(full[len(d):]+diffStart, diffStart)) {
			t.Errorf("%s diff is not cut at a file's diff", name)
		}
	}
	if res.StagedDiff == "" || strings.Count(res.StagedDiff, diffStart) >= 6 {
		t.Errorf("staged diff has %d of 6 files", strings.Count(res.StagedDiff, diffStart))
	}
	if res.UnstagedDiff != "" {
		t.Errorf("the unstaged diff's only file does not fit, yet it is there")
	}
	if len(res.Untracked) == 0 || len(res.Untracked) >= 300 || !slices.Equal(res.Untracked, full.Untracked[:len(res.Untracked)]) {
		t.Errorf("untracked = %d of 300, not a prefix", len(res.Untracked))
	}
}

func TestCommitDiffAndContentTooLarge(t *testing.T) {
	hermetic(t)
	root := newRepo(t, filepath.Join(t.TempDir(), "app"))
	write(t, filepath.Join(root, "small.txt"), "small\n")
	write(t, filepath.Join(root, "zbig.txt"), strings.Repeat("big line\n", 4000))
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-q", "-m", "big")
	sha := strings.TrimSpace(gitRun(t, root, "rev-parse", "HEAD"))
	s := newTest(t, root)
	sp := ptr(sid)

	const budget = 8 << 10
	d, err := s.commitDiff(call(budget), &koewire.GitCommitDiffParams{SessionID: sp, RepoRoot: root, Sha: sha})
	if err != nil {
		t.Fatal(err)
	}
	if d.Truncated == nil || !strings.Contains(d.Diff, "small.txt") || strings.Contains(d.Diff, "zbig.txt") {
		t.Errorf("commit diff over budget = truncated %v, %q", d.Truncated, d.Diff)
	}
	for _, kind := range []koewire.GitContentKind{koewire.GitContentKindCommit, koewire.GitContentKindWorking} {
		res, err := s.content(call(budget), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "zbig.txt", Kind: kind, Sha: ptr(sha)})
		if err != nil || res.Content != nil || res.TooLarge == nil || !*res.TooLarge {
			t.Errorf("content %s over budget = %+v, %v", kind, res, err)
		}
		res, err = s.content(call(budget), &koewire.GitContentParams{SessionID: sp, RepoRoot: root, Path: "small.txt", Kind: kind, Sha: ptr(sha)})
		if err != nil || res.Content == nil || *res.Content != "small\n" {
			t.Errorf("small content %s = %+v, %v", kind, res, err)
		}
	}
}

func TestShare(t *testing.T) {
	for _, tc := range []struct {
		costs []int
		room  int
		want  []int
	}{
		{[]int{10, 10, 10}, 100, []int{10, 10, 10}},
		{[]int{1000, 10, 1000}, 100, []int{45, 10, 45}},
		{[]int{1000, 1000, 1000}, 90, []int{30, 30, 30}},
		{[]int{5, 50, 1000}, 100, []int{5, 47, 47}},
	} {
		if got := share(tc.costs, tc.room); !slices.Equal(got, tc.want) {
			t.Errorf("share(%v, %d) = %v, want %v", tc.costs, tc.room, got, tc.want)
		}
	}
}
