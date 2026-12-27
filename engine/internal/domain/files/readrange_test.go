// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/wire/koewire"
)

// readRange calls files.read_range on s by the session, and fails the
// test on an error.
func readRange(t *testing.T, s *service, budget int, path string, offset, length int64) *koewire.FilesReadRangeResult {
	t.Helper()
	res, err := s.readRange(call(budget), &koewire.FilesReadRangeParams{SessionID: ptr(sid), Path: path, Offset: offset, Length: length})
	if err != nil {
		t.Fatalf("read_range %s [%d, +%d): %v", path, offset, length, err)
	}
	return res
}

// wantRange checks a result of kind file: its bytes, size and end.
func wantRange(t *testing.T, res *koewire.FilesReadRangeResult, data []byte, size int64, eof bool) {
	t.Helper()
	if res.Kind != koewire.FileRangeKindFile || res.Size == nil || res.ModifiedAt == nil || res.Eof == nil {
		t.Fatalf("result = %+v, want a file", res)
	}
	if !bytes.Equal(res.Data, data) || *res.Size != size || *res.Eof != eof {
		t.Fatalf("result = %d bytes, size %d, eof %v; want %d bytes, size %d, eof %v",
			len(res.Data), *res.Size, *res.Eof, len(data), size, eof)
	}
}

// wantNoBytes checks a result of kind that carries nothing else.
func wantNoBytes(t *testing.T, what string, res *koewire.FilesReadRangeResult, kind koewire.FileRangeKind) {
	t.Helper()
	if res.Kind != kind || res.Data != nil || res.Size != nil || res.ModifiedAt != nil || res.Eof != nil {
		t.Fatalf("%s = %+v, want only %s", what, res, kind)
	}
}

func randomFile(t *testing.T, path string, n int) []byte {
	t.Helper()
	data := make([]byte, n)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return data
}

// files.read_range: a file read whole in consecutive ranges, a range in
// the middle, past the end, an empty file, bad ranges, by the project and
// a scope badly given.
func TestReadRange(t *testing.T) {
	root := t.TempDir()
	big := filepath.Join(root, "big.bin")
	data := randomFile(t, big, 3_000_000)
	small := filepath.Join(root, "small.bin")
	smallData := randomFile(t, small, 1000)
	empty := filepath.Join(root, "empty.pdf")
	write(t, empty, "")
	s := newTest(t, root)

	// Consecutive ranges from 0, each from where the last ended, until
	// the end: the same SHA-256, every range carries bytes, and the size
	// and time are the file's all along.
	fi, err := os.Stat(big)
	if err != nil {
		t.Fatal(err)
	}
	var got []byte
	for calls := 0; ; calls++ {
		if calls > 100 {
			t.Fatal("the reading never ended")
		}
		res := readRange(t, s, koewireBudget, big, int64(len(got)), rangeMax)
		if res.Kind != koewire.FileRangeKindFile || len(res.Data) == 0 && !*res.Eof {
			t.Fatalf("range at %d = %+v", len(got), res)
		}
		if *res.Size != fi.Size() || *res.ModifiedAt != fi.ModTime().UnixMilli() {
			t.Fatalf("range at %d: size %d, modified %d; want %d, %d", len(got), *res.Size, *res.ModifiedAt, fi.Size(), fi.ModTime().UnixMilli())
		}
		got = append(got, res.Data...)
		if *res.Eof {
			break
		}
	}
	if sha256.Sum256(got) != sha256.Sum256(data) {
		t.Fatalf("the ranges make %d bytes with another SHA-256", len(got))
	}

	// 1000 bytes from 2 000 000: exactly those.
	res := readRange(t, s, koewireBudget, big, 2_000_000, 1000)
	wantRange(t, res, data[2_000_000:2_001_000], 3_000_000, false)
	if *res.ModifiedAt != fi.ModTime().UnixMilli() {
		t.Fatalf("modified_at %d, want %d", *res.ModifiedAt, fi.ModTime().UnixMilli())
	}
	// The last bytes, asked for with more than is left: the end.
	wantRange(t, readRange(t, s, koewireBudget, big, 2_999_990, 1000), data[2_999_990:], 3_000_000, true)

	// From the size on: no bytes, the size and the end, no error.
	for _, off := range []int64{1000, 1001, 1 << 40} {
		wantRange(t, readRange(t, s, koewireBudget, small, off, 10), nil, 1000, true)
	}
	wantRange(t, readRange(t, s, 0, small, 0, 1<<30), smallData, 1000, true)
	// An empty file: no bytes, size 0, the end.
	wantRange(t, readRange(t, s, koewireBudget, empty, 0, 100), nil, 0, true)

	// A negative offset or a length that is not positive.
	for _, p := range []koewire.FilesReadRangeParams{
		{Offset: -1, Length: 10},
		{Offset: 0, Length: 0},
		{Offset: 0, Length: -5},
	} {
		p.SessionID, p.Path = ptr(sid), small
		if res, err := s.readRange(call(koewireBudget), &p); rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
			t.Fatalf("offset %d, length %d = %+v, %v; want invalid_params", p.Offset, p.Length, res, err)
		}
	}

	// By the project: the same bytes.
	pres, err := s.readRange(call(koewireBudget), &koewire.FilesReadRangeParams{ProjectID: ptr(pid), Path: big, Offset: 2_000_000, Length: 1000})
	if err != nil {
		t.Fatal(err)
	}
	wantRange(t, pres, data[2_000_000:2_001_000], 3_000_000, false)

	// A scope badly given: as files.read.
	_, err = s.readRange(call(0), &koewire.FilesReadRangeParams{Path: small, Length: 1})
	wantCode(t, err, workspace.ErrScope, koewire.RPCErrorCodeInvalidParams)
	_, err = s.readRange(call(0), &koewire.FilesReadRangeParams{SessionID: ptr(sid), ProjectID: ptr(pid), Path: small, Length: 1})
	wantCode(t, err, workspace.ErrScope, koewire.RPCErrorCodeInvalidParams)
	_, err = s.readRange(call(0), &koewire.FilesReadRangeParams{SessionID: ptr("cccccccc-3333-4333-8333-333333333333"), Path: small, Length: 1})
	wantCode(t, err, workspace.ErrUnknownSession, koewire.RPCErrorCodeNotFound)
}

// A range near the end of a sparse file of 5 GiB: offsets over 2³¹ and
// 2³² hold, and only the range is read.
func TestReadRangeSparse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a sparse file needs FSCTL_SET_SPARSE on Windows")
	}
	root := t.TempDir()
	path := filepath.Join(root, "video.mov")
	const size = 5 << 30
	known := []byte("0123456789abcdef")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		f.Close()
		t.Skipf("no sparse file here: %v", err)
	}
	if _, err := f.WriteAt(known, size-16); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	s := newTest(t, root)

	wantRange(t, readRange(t, s, koewireBudget, path, size-16, 16), known, size, true)
	wantRange(t, readRange(t, s, koewireBudget, path, size-20, 8), append([]byte{0, 0, 0, 0}, known[:4]...), size, false)
	wantRange(t, readRange(t, s, koewireBudget, path, 1<<31+5, 4), make([]byte, 4), size, false)
	wantRange(t, readRange(t, s, koewireBudget, path, size, 16), nil, size, true)
}

// A range never makes a frame larger than max_frame_bytes, in MessagePack
// or in JSON, whatever length is asked for; with a small budget it holds
// fewer bytes, never none while bytes are left.
func TestReadRangeBudget(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "doc.pdf")
	data := randomFile(t, path, 3_000_000)
	s := newTest(t, root)

	frames := func(res *koewire.FilesReadRangeResult) (mp, js int) {
		t.Helper()
		f := koewire.NewFrame(koewire.RPCFilesReadRange.NewResult("1", res))
		m, err := koewire.Encode(f)
		if err != nil {
			t.Fatal(err)
		}
		j, err := koewire.EncodeJSON(f)
		if err != nil {
			t.Fatal(err)
		}
		return len(m), len(j)
	}

	// 8 MB asked for at once: fewer bytes, the end not reached, a frame
	// that fits.
	res := readRange(t, s, koewireBudget, path, 0, 8_000_000)
	if n := len(res.Data); n == 0 || n > rangeMax || *res.Eof {
		t.Fatalf("8 MB asked for: %d bytes, eof %v", n, *res.Eof)
	}
	wantRange(t, res, data[:len(res.Data)], 3_000_000, false)
	for _, length := range []int64{1, 1000, rangeMax - 1, rangeMax, rangeMax + 1, 1 << 20, 8_000_000, 1 << 40} {
		for _, off := range []int64{0, 1_500_000, 2_999_999} {
			res := readRange(t, s, koewireBudget, path, off, length)
			if want := min(length, rangeMax, 3_000_000-off); int64(len(res.Data)) != want {
				t.Fatalf("[%d, +%d): %d bytes, want %d", off, length, len(res.Data), want)
			}
			if !bytes.Equal(res.Data, data[off:off+int64(len(res.Data))]) {
				t.Fatalf("[%d, +%d): other bytes", off, length)
			}
			if mp, js := frames(res); mp > 1<<20 || js > 1<<20 {
				t.Fatalf("[%d, +%d): frame of %d (msgpack) / %d (json) bytes", off, length, mp, js)
			}
		}
	}

	// A small budget: what is left of it after the frame of an empty
	// result holds the bytes, in either encoding, and at least one comes.
	emptyMP, emptyJS := frames(&koewire.FilesReadRangeResult{Kind: koewire.FileRangeKindFile, Size: ptr[int64](3_000_000),
		ModifiedAt: ptr(time.Now().UnixMilli()), Eof: ptr(false)})
	for _, budget := range []int{1, 300, 1000, 10_000, 100_000} {
		res := readRange(t, s, budget, path, 100, 1<<20)
		if len(res.Data) == 0 || len(res.Data) >= budget && budget > 1 {
			t.Fatalf("budget %d: %d bytes", budget, len(res.Data))
		}
		wantRange(t, res, data[100:100+len(res.Data)], 3_000_000, false)
		if budget > resultOverhead+8 {
			if mp, js := frames(res); mp > emptyMP+budget || js > emptyJS+budget {
				t.Fatalf("budget %d: frame of %d (msgpack) / %d (json) bytes", budget, mp, js)
			}
		}
	}
}

// The barrier of files.read, the same for files.read_range: a path or a
// link that leads outside is invalid_params with nothing read; a link
// that stays inside reads its target; a folder is not_regular; a missing
// or locked file and a gone folder are unreadable.
func TestReadRangeBarrier(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outDir := filepath.Join(base, "outside")
	const secret = "TOP-SECRET-SENTINEL"
	sentinel := filepath.Join(outDir, "secret.bin")
	write(t, sentinel, secret)
	write(t, filepath.Join(root, "a.bin"), "dentro")
	write(t, filepath.Join(root, "src", "b.bin"), "otro")
	symlink(t, "../outside/secret.bin", filepath.Join(root, "rel-out.bin"))
	symlink(t, sentinel, filepath.Join(root, "abs-out.bin"))
	symlink(t, outDir, filepath.Join(root, "out"))
	symlink(t, "a.bin", filepath.Join(root, "rel-in.bin"))
	symlink(t, filepath.Join(root, "a.bin"), filepath.Join(root, "abs-in.bin"))
	symlink(t, filepath.Join(root, "src"), filepath.Join(root, "abs-dir"))
	s := newTest(t, root)

	outside := []string{
		sentinel,
		filepath.Join(root, "..", "outside", "secret.bin"),
		"a.bin", // relative
		filepath.Join(root, "rel-out.bin"),
		filepath.Join(root, "abs-out.bin"),
		filepath.Join(root, "out", "secret.bin"),
	}
	if runtime.GOOS != "windows" {
		outside = append(outside, "/etc/hosts")
	}
	for _, path := range outside {
		res, err := s.readRange(call(koewireBudget), &koewire.FilesReadRangeParams{SessionID: ptr(sid), Path: path, Length: 100})
		if res != nil || rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
			t.Fatalf("%s = %+v, %v; want invalid_params", path, res, err)
		}
	}

	for _, l := range []string{"rel-in.bin", "abs-in.bin"} {
		wantRange(t, readRange(t, s, koewireBudget, filepath.Join(root, l), 0, 100), []byte("dentro"), 6, true)
	}
	wantRange(t, readRange(t, s, koewireBudget, filepath.Join(root, "abs-dir", "b.bin"), 1, 2), []byte("tr"), 4, false)

	for _, d := range []string{root, filepath.Join(root, "src"), filepath.Join(root, "abs-dir")} {
		wantNoBytes(t, d, readRange(t, s, koewireBudget, d, 0, 100), koewire.FileRangeKindNotRegular)
	}
	for _, p := range []string{"nope.pdf", "src/nope/deeper.pdf"} {
		wantNoBytes(t, p, readRange(t, s, koewireBudget, filepath.Join(root, p), 0, 100), koewire.FileRangeKindUnreadable)
	}
	locked := filepath.Join(root, "locked.bin")
	write(t, locked, "x")
	denied.Reads(t, locked)
	wantNoBytes(t, "locked", readRange(t, s, koewireBudget, locked, 0, 100), koewire.FileRangeKindUnreadable)

	// The scope's folder is gone.
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	wantNoBytes(t, "gone folder", readRange(t, s, koewireBudget, filepath.Join(root, "a.bin"), 0, 100), koewire.FileRangeKindUnreadable)

	if b, err := os.ReadFile(sentinel); err != nil || string(b) != secret {
		t.Fatalf("sentinel = %q, %v", b, err)
	}
}

// The size and modification time say whether the file changed between two
// ranges: new ones after a rewrite, the same while it does not change.
func TestReadRangeChanged(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "slides.key")
	randomFile(t, path, 200_000)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	s := newTest(t, root)

	first := readRange(t, s, koewireBudget, path, 0, 50_000)
	if *first.Size != 200_000 || *first.ModifiedAt != old.UnixMilli() {
		t.Fatalf("first range: size %d, modified %d", *first.Size, *first.ModifiedAt)
	}
	for off := int64(50_000); off < 200_000; off += 50_000 {
		r := readRange(t, s, koewireBudget, path, off, 50_000)
		if *r.Size != *first.Size || *r.ModifiedAt != *first.ModifiedAt {
			t.Fatalf("range at %d: size %d, modified %d; want those of the first", off, *r.Size, *r.ModifiedAt)
		}
	}

	randomFile(t, path, 150_000)
	newer := old.Add(30 * time.Minute)
	if err := os.Chtimes(path, newer, newer); err != nil {
		t.Fatal(err)
	}
	next := readRange(t, s, koewireBudget, path, 50_000, 50_000)
	if *next.Size != 150_000 || *next.ModifiedAt != newer.UnixMilli() || *next.ModifiedAt == *first.ModifiedAt {
		t.Fatalf("after the rewrite: size %d, modified %d; want 150000, %d", *next.Size, *next.ModifiedAt, newer.UnixMilli())
	}
}
