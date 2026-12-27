// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/testutil/workspacetest"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	sid = "aaaaaaaa-1111-4111-8111-111111111111"
	pid = "bbbbbbbb-2222-4222-8222-222222222222"
)

// koewireBudget is a KoeWire call's result budget: max_frame_bytes (1 MiB) less the
// envelope (server.KoeWireMaxFrameBytes - koewireEnvelope, with a generous margin).
const koewireBudget = 1<<20 - 1024

// newTest is the area over a session whose folder is dir (and a project
// with the same root).
func newTest(t *testing.T, dir string) *service {
	t.Helper()
	return newService(Deps{Resolver: workspacetest.Resolver{
		Sessions: map[string]koewire.Session{sid: {ID: sid, FullPath: dir}},
		Projects: map[string]koewire.Project{pid: {ID: pid, Name: "p", RootDirectory: &dir}},
	}}, watch.Options{})
}

func call(budget int) rpc.Call {
	return rpc.Call{Ctx: context.Background(), ResultBudget: budget}
}

func ptr[T any](v T) *T { return &v }

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func wantCode(t *testing.T, err error, sentinel error, code koewire.RPCErrorCode) {
	t.Helper()
	if !errors.Is(err, sentinel) || rpc.Code(err) != code {
		t.Fatalf("err = %v (code %q), want %v (%q)", err, rpc.Code(err), sentinel, code)
	}
}

// files.list: folders first, then files, in natural order without case;
// no hidden entries, no symbolic links, no skipped folders.
func TestList(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "b.txt"), "b")
	write(t, filepath.Join(root, "file10"), "10")
	write(t, filepath.Join(root, "file2"), "2")
	write(t, filepath.Join(root, "A.md"), "a")
	write(t, filepath.Join(root, ".env"), "SECRET=1")
	write(t, filepath.Join(root, "src", "main.go"), "package main")
	write(t, filepath.Join(root, "Docs", "x.md"), "x")
	write(t, filepath.Join(root, "node_modules", "m", "index.js"), "")
	write(t, filepath.Join(root, ".github", "ci.yml"), "")
	if err := os.Mkdir(filepath.Join(root, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "build.txt"), "") // a file called like a skipped folder stays
	symlink(t, filepath.Join(root, "b.txt"), filepath.Join(root, "link.txt"))
	symlink(t, filepath.Join(root, "src"), filepath.Join(root, "linkdir"))
	s := newTest(t, root)

	res, err := s.list(call(koewireBudget), &koewire.FilesListParams{SessionID: ptr(sid), Path: root})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range res.Entries {
		n := e.Name
		if e.IsDir {
			n += "/"
		}
		got = append(got, n)
	}
	want := "Docs/ src/ A.md b.txt build.txt file2 file10"
	if strings.Join(got, " ") != want {
		t.Fatalf("entries = %v, want %s", got, want)
	}

	// A subfolder, by the project; and the root's canonical form (on macOS
	// the temporary folder is under /var, which is /private/var).
	res, err = s.list(call(0), &koewire.FilesListParams{ProjectID: ptr(pid), Path: filepath.Join(root, "src") + "/"})
	if err != nil || len(res.Entries) != 1 || res.Entries[0] != (koewire.FileEntry{Name: "main.go"}) {
		t.Fatalf("src = %+v, %v", res, err)
	}
	canon, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	res, err = s.list(call(0), &koewire.FilesListParams{SessionID: ptr(sid), Path: filepath.Join(canon, "src")})
	if err != nil || len(res.Entries) != 1 {
		t.Fatalf("canonical src = %+v, %v", res, err)
	}

	// A file, or a path that does not exist, lists nothing.
	for _, p := range []string{filepath.Join(root, "b.txt"), filepath.Join(root, "nope")} {
		res, err := s.list(call(0), &koewire.FilesListParams{SessionID: ptr(sid), Path: p})
		if err != nil || res.Entries == nil || len(res.Entries) != 0 {
			t.Fatalf("list %s = %+v, %v", p, res, err)
		}
	}
	// A link to a folder inside the root is followed when named, absolute
	// (os.Root refuses those: resolved and retried) or relative.
	symlink(t, "src", filepath.Join(root, "rellinkdir"))
	for _, l := range []string{"linkdir", "rellinkdir"} {
		res, err = s.list(call(0), &koewire.FilesListParams{SessionID: ptr(sid), Path: filepath.Join(root, l)})
		if err != nil || len(res.Entries) != 1 {
			t.Fatalf("%s = %+v, %v", l, res, err)
		}
	}
}

// endsWithin runs fn and fails the test when it does not end in d (it is left
// running: what it blocks on is the bug).
func endsWithin(t *testing.T, d time.Duration, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s blocked for %v", what, d)
	}
}

// files.read: each kind of path.
func TestRead(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "a.txt"), "hola, ñandú\n")
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	if err := os.WriteFile(filepath.Join(root, "pic.PNG"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "blob.bin"), []byte{0xff, 0xfe, 0x00, 0x81}, 0o644); err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("a"), textLimit+1)
	if err := os.WriteFile(filepath.Join(root, "big.txt"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	bigImage := bytes.Repeat([]byte{0}, imageLimit+1)
	if err := os.WriteFile(filepath.Join(root, "big.jpg"), bigImage, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "src", "x.go"), "package x")
	symlink(t, "a.txt", filepath.Join(root, "inside-link.txt"))
	symlink(t, filepath.Join(root, "a.txt"), filepath.Join(root, "abs-link.txt"))
	symlink(t, filepath.Join(root, "src"), filepath.Join(root, "abs-dir"))
	s := newTest(t, root)

	read := func(budget int, rel string) *koewire.FilesReadResult {
		t.Helper()
		res, err := s.read(call(budget), &koewire.FilesReadParams{SessionID: ptr(sid), Path: filepath.Join(root, rel)})
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		return res
	}

	if r := read(koewireBudget, "a.txt"); r.Kind != koewire.FileReadKindText || r.Content == nil || *r.Content != "hola, ñandú\n" || r.Bytes != nil {
		t.Fatalf("text = %+v", r)
	}
	for _, l := range []string{"inside-link.txt", "abs-link.txt"} {
		if r := read(koewireBudget, l); r.Kind != koewire.FileReadKindText || *r.Content != "hola, ñandú\n" {
			t.Fatalf("%s = %+v", l, r)
		}
	}
	if r := read(koewireBudget, "abs-dir/x.go"); r.Kind != koewire.FileReadKindText || *r.Content != "package x" {
		t.Fatalf("through abs-dir = %+v", r)
	}
	if r := read(koewireBudget, "abs-dir"); r.Kind != koewire.FileReadKindDirectory {
		t.Fatalf("abs-dir = %+v", r)
	}
	if r := read(koewireBudget, "pic.PNG"); r.Kind != koewire.FileReadKindImage || !bytes.Equal(r.Data, png) || r.Bytes == nil || *r.Bytes != int64(len(png)) {
		t.Fatalf("image = %+v", r)
	}
	if r := read(koewireBudget, "blob.bin"); r.Kind != koewire.FileReadKindBinary || r.Bytes == nil || *r.Bytes != 4 || r.Content != nil {
		t.Fatalf("binary = %+v", r)
	}
	// Over the files' own limits, even with a large budget (16 MiB).
	if r := read(16<<20, "big.txt"); r.Kind != koewire.FileReadKindTooLarge || *r.Bytes != textLimit+1 {
		t.Fatalf("big text = %+v", r)
	}
	if r := read(0, "big.jpg"); r.Kind != koewire.FileReadKindTooLarge || *r.Bytes != imageLimit+1 || r.Data != nil {
		t.Fatalf("big image = %+v", r)
	}
	if r := read(koewireBudget, "src"); r.Kind != koewire.FileReadKindDirectory || r.Bytes != nil {
		t.Fatalf("directory = %+v", r)
	}
	if r := read(koewireBudget, "."); r.Kind != koewire.FileReadKindDirectory {
		t.Fatalf("root = %+v", r)
	}
	if r := read(koewireBudget, "nope.txt"); r.Kind != koewire.FileReadKindUnreadable {
		t.Fatalf("missing = %+v", r)
	}
	if r := read(koewireBudget, "src/nope/deeper.txt"); r.Kind != koewire.FileReadKindUnreadable {
		t.Fatalf("missing deeper = %+v", r)
	}
	locked := filepath.Join(root, "locked.txt")
	write(t, locked, "x")
	denied.Reads(t, locked)
	if r := read(koewireBudget, "locked.txt"); r.Kind != koewire.FileReadKindUnreadable {
		t.Fatalf("locked = %+v", r)
	}
}

// A result that would not fit in a KoeWire frame is too_large, and
// what is answered always fits: the text (with its escapes) and the image
// (in base64) are measured in the costliest encoding.
func TestReadBudget(t *testing.T) {
	root := t.TempDir()
	// 2 MB of text: under the text limit of 5 MB, over a KoeWire frame.
	if err := os.WriteFile(filepath.Join(root, "two.txt"), bytes.Repeat([]byte("a"), 2_000_000), 0o644); err != nil {
		t.Fatal(err)
	}
	// 900 KB of quotes: 900 KB as bytes, 1.8 MB escaped in JSON.
	if err := os.WriteFile(filepath.Join(root, "quotes.txt"), bytes.Repeat([]byte(`"`), 900_000), 0o644); err != nil {
		t.Fatal(err)
	}
	// 900 KB image: fits as bytes, not in base64 (1.2 MB).
	if err := os.WriteFile(filepath.Join(root, "pic.png"), bytes.Repeat([]byte{1}, 900_000), 0o644); err != nil {
		t.Fatal(err)
	}
	// 700 KB image: fits even in base64 (933 KB).
	if err := os.WriteFile(filepath.Join(root, "small.png"), bytes.Repeat([]byte{1}, 700_000), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTest(t, root)
	for _, tc := range []struct {
		name string
		want koewire.FileReadKind
	}{
		{"two.txt", koewire.FileReadKindTooLarge},
		{"quotes.txt", koewire.FileReadKindTooLarge},
		{"pic.png", koewire.FileReadKindTooLarge},
		{"small.png", koewire.FileReadKindImage},
	} {
		res, err := s.read(call(koewireBudget), &koewire.FilesReadParams{SessionID: ptr(sid), Path: filepath.Join(root, tc.name)})
		if err != nil {
			t.Fatal(err)
		}
		if res.Kind != tc.want || res.Bytes == nil {
			t.Fatalf("%s = %s (bytes %v), want %s", tc.name, res.Kind, res.Bytes, tc.want)
		}
		// What is answered fits the frame, encoded either way.
		f := koewire.NewFrame(koewire.RPCFilesRead.NewResult("1", res))
		mp, err := koewire.Encode(f)
		if err != nil {
			t.Fatal(err)
		}
		js, err := koewire.EncodeJSON(f)
		if err != nil {
			t.Fatal(err)
		}
		if len(mp) > 1<<20 || len(js) > 1<<20 {
			t.Fatalf("%s: frame of %d (msgpack) / %d (json) bytes", tc.name, len(mp), len(js))
		}
	}
	// Under a budget of 16 MiB, the 2 MB text is read.
	res, err := s.read(call(16<<20), &koewire.FilesReadParams{SessionID: ptr(sid), Path: filepath.Join(root, "two.txt")})
	if err != nil || res.Kind != koewire.FileReadKindText || len(*res.Content) != 2_000_000 {
		t.Fatalf("two.txt under 16 MiB = %s, %v", res.Kind, err)
	}
}

// files.write: the file ends with exactly the content; a file that exists
// keeps its mode; a new one gets 0644 less the umask; a missing parent is
// not_found.
func TestWrite(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "run.sh"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(root, "run.sh"), 0o750); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "real.txt"), "real")
	symlink(t, "real.txt", filepath.Join(root, "inside-link.txt"))
	s := newTest(t, root)
	do := func(rel, content string) error {
		_, err := s.write(call(koewireBudget), &koewire.FilesWriteParams{SessionID: ptr(sid), Path: filepath.Join(root, rel), Content: content})
		return err
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	if err := do("new.txt", "nuevo ñ\n"); err != nil {
		t.Fatal(err)
	}
	if got := read("new.txt"); got != "nuevo ñ\n" {
		t.Fatalf("new.txt = %q", got)
	}
	// Windows has no mode bits: a new file takes its folder's DACL.
	if fi, _ := os.Stat(filepath.Join(root, "new.txt")); runtime.GOOS != "windows" && (fi.Mode().Perm()&^0o644 != 0 || fi.Mode().Perm()&0o600 != 0o600) {
		t.Fatalf("new file mode = %v", fi.Mode())
	}
	if err := do("run.sh", "#!/bin/sh\necho hi\n"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(root, "run.sh")); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o750 || read("run.sh") != "#!/bin/sh\necho hi\n" {
		t.Fatalf("run.sh mode = %v, text %q", fi.Mode(), read("run.sh"))
	}
	if err := do("empty.txt", ""); err != nil || read("empty.txt") != "" {
		t.Fatalf("empty: %v", err)
	}
	// A link inside the folder is replaced by the file (an atomic write); its
	// target stays as it was.
	if err := do("inside-link.txt", "replaced"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(filepath.Join(root, "inside-link.txt")); !fi.Mode().IsRegular() || read("inside-link.txt") != "replaced" || read("real.txt") != "real" {
		t.Fatalf("inside link: %v, %q, %q", fi.Mode(), read("inside-link.txt"), read("real.txt"))
	}

	// Absolute links inside: on the way to the file (followed) and in its
	// place (replaced).
	if err := os.Mkdir(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(root, "src"), filepath.Join(root, "abs-dir"))
	if err := do("abs-dir/new.go", "package src\n"); err != nil || read("src/new.go") != "package src\n" {
		t.Fatalf("through abs-dir: %v", err)
	}
	symlink(t, filepath.Join(root, "real.txt"), filepath.Join(root, "abs-link.txt"))
	if err := do("abs-link.txt", "abs"); err != nil || read("abs-link.txt") != "abs" || read("real.txt") != "real" {
		t.Fatalf("abs link in place: %v", err)
	}

	wantCode(t, do("missing/dir/f.txt", "x"), ErrNotFound, koewire.RPCErrorCodeNotFound)
	if _, err := os.Stat(filepath.Join(root, "missing")); !os.IsNotExist(err) {
		t.Fatalf("missing folder was created: %v", err)
	}
	if err := os.Mkdir(filepath.Join(root, "adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantCode(t, do("adir", "x"), ErrWrite, koewire.RPCErrorCodeConflict)
	wantCode(t, do(".", "x"), ErrWrite, koewire.RPCErrorCodeConflict)

	// No temporary is left behind.
	ents, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("temporary left: %s", e.Name())
		}
	}
}

// files.write: a concurrent reader never sees half a file. On Windows a
// file another program holds open cannot be replaced (a rename over it is
// refused, whatever the reader shares), nor opened while it is replaced:
// there a write may fail while the reader reads, with ErrWrite and the
// file whole, a read may be refused, and once the reader is gone the next
// write succeeds.
func TestWriteAtomic(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "f.txt")
	texts := []string{strings.Repeat("a", 256<<10), strings.Repeat("b", 300<<10)}
	write(t, path, texts[0])
	s := newTest(t, root)

	var stop atomic.Bool
	var wg sync.WaitGroup
	var reads atomic.Int64
	errs := make(chan error, 1)
	wg.Go(func() {
		for !stop.Load() {
			b, err := os.ReadFile(path)
			if openRefused(err) {
				continue
			}
			if err != nil {
				errs <- err
				return
			}
			if string(b) != texts[0] && string(b) != texts[1] {
				errs <- fmt.Errorf("a reader saw %d bytes starting %q", len(b), b[:min(len(b), 8)])
				return
			}
			reads.Add(1)
		}
	})
	for i := range 200 {
		if _, err := s.write(call(0), &koewire.FilesWriteParams{SessionID: ptr(sid), Path: path, Content: texts[i%2]}); err != nil {
			if runtime.GOOS == "windows" && errors.Is(err, ErrWrite) {
				continue
			}
			stop.Store(true)
			wg.Wait()
			t.Fatal(err)
		}
	}
	stop.Store(true)
	wg.Wait()
	select {
	case err := <-errs:
		t.Fatal(err)
	default:
	}
	if reads.Load() == 0 {
		t.Fatal("the reader never read")
	}
	if _, err := s.write(call(0), &koewire.FilesWriteParams{SessionID: ptr(sid), Path: path, Content: texts[1]}); err != nil {
		t.Fatalf("a write with no reader: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != texts[1] {
		t.Fatalf("after the last write: %d bytes, %v", len(b), err)
	}
}

// Scope errors come from workspace.
func TestScope(t *testing.T) {
	root := t.TempDir()
	s := newTest(t, root)
	_, err := s.list(call(0), &koewire.FilesListParams{Path: root})
	wantCode(t, err, workspace.ErrScope, koewire.RPCErrorCodeInvalidParams)
	_, err = s.read(call(0), &koewire.FilesReadParams{SessionID: ptr(sid), ProjectID: ptr(pid), Path: root})
	wantCode(t, err, workspace.ErrScope, koewire.RPCErrorCodeInvalidParams)
	_, err = s.write(call(0), &koewire.FilesWriteParams{SessionID: ptr("cccccccc-3333-4333-8333-333333333333"), Path: filepath.Join(root, "x"), Content: "x"})
	wantCode(t, err, workspace.ErrUnknownSession, koewire.RPCErrorCodeNotFound)
	// The id in upper case (as protocol 2 sent it) is the same session.
	if _, err := s.list(call(0), &koewire.FilesListParams{SessionID: ptr(strings.ToUpper(sid)), Path: root}); err != nil {
		t.Fatal(err)
	}
}

// within: by the text, root itself and inside only.
func TestWithin(t *testing.T) {
	for _, tc := range []struct {
		root, path, rel string
		ok              bool
	}{
		{testutil.Path("/r/p"), testutil.Path("/r/p"), ".", true},
		{testutil.Path("/r/p"), testutil.Path("/r/p/"), ".", true},
		{testutil.Path("/r/p"), testutil.Path("/r/p/a/b.txt"), testutil.Path("a/b.txt"), true},
		{testutil.Path("/r/p"), testutil.Path("/r/p/a/../b.txt"), testutil.Path("b.txt"), true},
		{testutil.Path("/r/p"), testutil.Path("/r/p/../p/x"), testutil.Path("x"), true},
		{testutil.Path("/r/p"), testutil.Path("/r/px/a"), "", false},
		{testutil.Path("/r/p"), testutil.Path("/r/p/../q"), "", false},
		{testutil.Path("/r/p"), testutil.Path("/r"), "", false},
		{testutil.Path("/r/p"), "a/b", "", false},
		{testutil.Path("/r/p"), "", "", false},
		{testutil.Path("/r/p"), testutil.Path("/r/p/a\x00b"), "", false},
		{testutil.Path("/"), testutil.Path("/etc/hosts"), testutil.Path("etc/hosts"), true},
	} {
		rel, err := within(tc.root, tc.path)
		if tc.ok != (err == nil) || rel != tc.rel {
			t.Errorf("within(%q, %q) = %q, %v", tc.root, tc.path, rel, err)
		}
		if err != nil {
			wantCode(t, err, ErrPath, koewire.RPCErrorCodeInvalidParams)
		}
	}
}

// The confinement of files.*: no call reads or writes a sentinel
// outside the root, through an absolute path, a "..", a link to it or a
// link to its folder; each is invalid_params, and the result never
// carries the sentinel's text.
func TestSentinelOutsideRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outDir := filepath.Join(base, "outside")
	const secret = "TOP-SECRET-SENTINEL"
	sentinel := filepath.Join(outDir, "secret.txt")
	write(t, sentinel, secret+"\n")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(sentinel, old, old); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "ok.txt"), "ok")
	symlink(t, sentinel, filepath.Join(root, "secret-link.txt"))
	symlink(t, "../outside/secret.txt", filepath.Join(root, "relative-link.txt"))
	symlink(t, outDir, filepath.Join(root, "out"))
	symlink(t, filepath.Join(outDir, "new.txt"), filepath.Join(root, "dangling-out.txt"))
	s := newTest(t, root)

	paths := []string{
		sentinel, // an absolute path elsewhere
		filepath.Join(root, "..", "outside", "secret.txt"), // ".." out of the root
		root + "/../outside/secret.txt",
		filepath.Join(root, "secret-link.txt"),   // a link to the sentinel
		filepath.Join(root, "relative-link.txt"), // a relative one
		filepath.Join(root, "out", "secret.txt"), // through a link to its folder
		filepath.Join(root, "out"),
		filepath.Join(root, "out", "new.txt"),
		filepath.Join(root, "dangling-out.txt"), // a link to a file that does not exist yet
		outDir,
		base,
	}
	var results []any
	for _, path := range paths {
		lres, err := s.list(call(koewireBudget), &koewire.FilesListParams{SessionID: ptr(sid), Path: path})
		wantPathErr(t, "list", path, err)
		rres, err := s.read(call(koewireBudget), &koewire.FilesReadParams{SessionID: ptr(sid), Path: path})
		wantPathErr(t, "read", path, err)
		gres, err := s.readRange(call(koewireBudget), &koewire.FilesReadRangeParams{SessionID: ptr(sid), Path: path, Length: 1 << 20})
		wantPathErr(t, "read_range", path, err)
		_, err = s.write(call(koewireBudget), &koewire.FilesWriteParams{SessionID: ptr(sid), Path: path, Content: "pwned"})
		wantPathErr(t, "write", path, err)
		results = append(results, lres, rres, gres)
	}
	if b := fmt.Sprintf("%+v", results); strings.Contains(b, secret) {
		t.Fatalf("a result carries the sentinel: %s", b)
	}

	b, err := os.ReadFile(sentinel)
	if err != nil || string(b) != secret+"\n" {
		t.Fatalf("sentinel = %q, %v", b, err)
	}
	if fi, err := os.Stat(sentinel); err != nil || !fi.ModTime().Equal(old) {
		t.Fatalf("sentinel touched: %v, %v", fi.ModTime(), err)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("outside folder has %d entries, want only the sentinel (%v)", len(entries), err)
	}
	// The links themselves are still links: nothing replaced them.
	for _, l := range []string{"secret-link.txt", "relative-link.txt", "out", "dangling-out.txt"} {
		if fi, err := os.Lstat(filepath.Join(root, l)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s is no longer a link: %v", l, err)
		}
	}
}

func wantPathErr(t *testing.T, op, path string, err error) {
	t.Helper()
	if !errors.Is(err, ErrPath) || rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("%s %s: err = %v (code %q), want ErrPath", op, path, err, rpc.Code(err))
	}
}
