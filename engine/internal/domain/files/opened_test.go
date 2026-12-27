// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/workspacetest"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

const otherSid = "cccccccc-3333-4333-8333-333333333333"

// openedTest is the area over two sessions of one folder, with a folder
// outside it that holds doc.md and its neighbour.
type openedTest struct {
	*service
	root, out, doc, neighbour string
}

func newOpenedTest(t *testing.T) openedTest {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, out := filepath.Join(base, "root"), filepath.Join(base, "out")
	f := openedTest{root: root, out: out, doc: filepath.Join(out, "doc.md"), neighbour: filepath.Join(out, "neighbour.md")}
	write(t, filepath.Join(root, "in.md"), "in")
	write(t, f.doc, "doc")
	write(t, f.neighbour, "neighbour")
	r := workspacetest.Resolver{
		Sessions: map[string]koewire.Session{sid: {ID: sid, FullPath: root}, otherSid: {ID: otherSid, FullPath: root}},
		Projects: map[string]koewire.Project{pid: {ID: pid, Name: "p", RootDirectory: &root}},
	}
	f.service = newService(Deps{Resolver: r, Opened: NewOpened(r)}, watch.Options{})
	return f
}

func (f openedTest) open(t *testing.T, path string) string {
	t.Helper()
	got, err := f.deps.Opened.Open(strings.ToUpper(sid), path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	return got
}

func (f openedTest) text(t *testing.T, path string) string {
	t.Helper()
	res, err := f.read(call(koewireBudget), &koewire.FilesReadParams{SessionID: ptr(sid), Path: path})
	if err != nil || res.Kind != koewire.FileReadKindText {
		t.Fatalf("read %s = %+v, %v; want its text", path, res, err)
	}
	return *res.Content
}

func (f openedTest) save(path, text string) error {
	_, err := f.write(call(0), &koewire.FilesWriteParams{SessionID: ptr(sid), Path: path, Content: text})
	return err
}

// refused checks that no method of the scope reaches path.
func (f openedTest) refused(t *testing.T, session, project *string, path string) {
	t.Helper()
	_, err := f.read(call(0), &koewire.FilesReadParams{SessionID: session, ProjectID: project, Path: path})
	wantPathErr(t, "read", path, err)
	_, err = f.readRange(call(0), &koewire.FilesReadRangeParams{SessionID: session, ProjectID: project, Path: path, Length: 9})
	wantPathErr(t, "read_range", path, err)
	_, err = f.service.write(call(0), &koewire.FilesWriteParams{SessionID: session, ProjectID: project, Path: path, Content: "pwned"})
	wantPathErr(t, "write", path, err)
	f.notListed(t, session, project, path)
}

func (f openedTest) notListed(t *testing.T, session, project *string, path string) {
	t.Helper()
	_, err := f.list(call(0), &koewire.FilesListParams{SessionID: session, ProjectID: project, Path: path})
	wantPathErr(t, "list", path, err)
}

func onDisk(t *testing.T, path, want string) {
	t.Helper()
	if b, err := os.ReadFile(path); err != nil || string(b) != want {
		t.Errorf("%s = %q, %v; want %q", path, b, err, want)
	}
}

// The file its agent opened outside the session's folder is read and saved,
// again after a save and after another program replaces it, until the
// session is forgotten. Its folder, its neighbour, a new file next to it,
// another session and the project stay out.
func TestOpenedFile(t *testing.T) {
	f := newOpenedTest(t)
	f.refused(t, ptr(sid), nil, f.doc)
	if got := f.open(t, f.doc); got != f.doc {
		t.Fatalf("opened as %s, want %s", got, f.doc)
	}
	if got := f.text(t, f.doc); got != "doc" {
		t.Fatalf("read %q", got)
	}
	for _, text := range []string{"one", "two"} {
		if err := f.save(f.doc, text); err != nil {
			t.Fatal(err)
		}
		if got := f.text(t, f.doc); got != text {
			t.Fatalf("read %q after saving %q", got, text)
		}
	}
	next := filepath.Join(f.out, "next")
	write(t, next, "by the agent")
	if err := os.Rename(next, f.doc); err != nil {
		t.Fatal(err)
	}
	rng, err := f.readRange(call(0), &koewire.FilesReadRangeParams{SessionID: ptr(sid), Path: f.doc, Length: 100})
	if err != nil || string(rng.Data) != "by the agent" {
		t.Fatalf("read_range = %+v, %v", rng, err)
	}

	f.refused(t, ptr(sid), nil, f.neighbour)
	f.refused(t, ptr(sid), nil, filepath.Join(f.out, "new.md"))
	f.refused(t, ptr(otherSid), nil, f.doc)
	f.refused(t, nil, ptr(pid), f.doc)
	f.notListed(t, ptr(sid), nil, f.doc)
	f.notListed(t, ptr(sid), nil, f.out)
	onDisk(t, f.neighbour, "neighbour")
	if entries, err := os.ReadDir(f.out); err != nil || len(entries) != 2 {
		t.Errorf("the folder has %v (%v), want the two files", entries, err)
	}

	f.deps.Opened.Forget(strings.ToUpper(sid))
	f.refused(t, ptr(sid), nil, f.doc)
}

// What takes the place of an opened file is not reached through it: a link
// to its neighbour, also one put there between the check and the open, or
// another folder. A file that is gone is not created again.
func TestOpenedFileReplaced(t *testing.T) {
	t.Run("by a link", func(t *testing.T) {
		f := newOpenedTest(t)
		f.open(t, f.doc)
		tg, _ := f.deps.Opened.target(sid, f.doc)
		r, ok := tg.open()
		if !ok {
			t.Fatal("the folder does not open")
		}
		defer r.Close()
		name, fi, err := tg.stat(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(f.doc); err != nil {
			t.Fatal(err)
		}
		symlink(t, "neighbour.md", f.doc)
		if file, err := tg.openRegular(r, name, fi); !errors.Is(err, ErrPath) {
			t.Errorf("open after the check = %v, %v; want ErrPath", file, err)
		}
		f.refused(t, ptr(sid), nil, f.doc)
		onDisk(t, f.neighbour, "neighbour")
	})
	t.Run("by a folder", func(t *testing.T) {
		f := newOpenedTest(t)
		f.open(t, f.doc)
		if err := os.Remove(f.doc); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(f.doc, "secret.md"), "secret")
		f.notListed(t, ptr(sid), nil, f.doc)
		f.refused(t, ptr(sid), nil, filepath.Join(f.doc, "secret.md"))
		wantCode(t, f.save(f.doc, "pwned"), ErrWrite, koewire.RPCErrorCodeConflict)
		onDisk(t, filepath.Join(f.doc, "secret.md"), "secret")
	})
	t.Run("by a link to a folder", func(t *testing.T) {
		f := newOpenedTest(t)
		f.open(t, f.doc)
		if err := os.Remove(f.doc); err != nil {
			t.Fatal(err)
		}
		symlink(t, f.root, f.doc)
		f.refused(t, ptr(sid), nil, f.doc)
	})
	t.Run("its folder", func(t *testing.T) {
		f := newOpenedTest(t)
		f.open(t, f.doc)
		if err := os.Rename(f.out, f.out+"-moved"); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(filepath.Dir(f.out), "other")
		write(t, filepath.Join(other, "doc.md"), "another")
		symlink(t, other, f.out)
		res, err := f.read(call(0), &koewire.FilesReadParams{SessionID: ptr(sid), Path: f.doc})
		if err != nil || res.Kind != koewire.FileReadKindUnreadable {
			t.Errorf("read = %+v, %v; want unreadable", res, err)
		}
		wantCode(t, f.save(f.doc, "pwned"), ErrNotFound, koewire.RPCErrorCodeNotFound)
		onDisk(t, filepath.Join(other, "doc.md"), "another")
	})
	t.Run("gone", func(t *testing.T) {
		f := newOpenedTest(t)
		f.open(t, f.doc)
		if err := os.Remove(f.doc); err != nil {
			t.Fatal(err)
		}
		wantCode(t, f.save(f.doc, "again"), ErrNotFound, koewire.RPCErrorCodeNotFound)
		if _, err := os.Lstat(f.doc); !os.IsNotExist(err) {
			t.Errorf("the file was created again: %v", err)
		}
	})
}

// An engine that started again has no opened file: the one the user was
// editing is refused, and left as it was, until the agent opens it again.
func TestOpenedFileAfterARestart(t *testing.T) {
	f := newOpenedTest(t)
	f.open(t, f.doc)
	f.service = newService(Deps{Resolver: f.deps.Resolver, Opened: NewOpened(f.deps.Resolver)}, watch.Options{})
	f.refused(t, ptr(sid), nil, f.doc)
	onDisk(t, f.doc, "doc")
	f.open(t, f.doc)
	if err := f.save(f.doc, "edited"); err != nil {
		t.Fatal(err)
	}
	onDisk(t, f.doc, "edited")
}

// Open resolves links once: the clients get the file's real path, and a
// save goes to that file, with the link left as it was. A file inside the
// session's folder keeps its path and adds nothing; what cannot be read is
// an error, and is not opened.
func TestOpen(t *testing.T) {
	f := newOpenedTest(t)
	inside := filepath.Join(f.root, "in.md")
	if got := f.open(t, inside); got != inside || len(f.deps.Opened.files) != 0 {
		t.Errorf("inside: %s, %v; want its path and nothing added", got, f.deps.Opened.files)
	}
	for _, path := range []string{f.out, filepath.Join(f.out, "none.md"), f.root} {
		if got, err := f.deps.Opened.Open(sid, path); err == nil {
			t.Errorf("open %s = %s, want an error", path, got)
		}
	}
	if len(f.deps.Opened.files) != 0 {
		t.Errorf("opened %v after the failures", f.deps.Opened.files)
	}
	link := filepath.Join(f.root, "link.md")
	symlink(t, f.doc, link)
	if got := f.open(t, link); got != f.doc {
		t.Fatalf("the link opened as %s, want %s", got, f.doc)
	}
	if err := f.save(f.doc, "saved"); err != nil {
		t.Fatal(err)
	}
	onDisk(t, f.doc, "saved")
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is no longer one: %v", err)
	}
}
