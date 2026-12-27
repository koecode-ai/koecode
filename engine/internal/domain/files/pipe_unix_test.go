// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package files

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// A named pipe with no writer neither lists nor reads (read_range: not
// regular), and does not block:
// an open for reading of one waits for a writer forever. readFile, which
// opens after read's stat, refuses one too (a file replaced by a pipe in
// between).
func TestNamedPipe(t *testing.T) {
	root := t.TempDir()
	pipe := filepath.Join(root, "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTest(t, root)
	endsWithin(t, 5*time.Second, "files.list of a pipe", func() {
		res, err := s.list(call(0), &koewire.FilesListParams{SessionID: ptr(sid), Path: pipe})
		if err != nil || res.Entries == nil || len(res.Entries) != 0 {
			t.Errorf("list of a pipe = %+v, %v; want nothing", res, err)
		}
	})
	endsWithin(t, 5*time.Second, "files.read of a pipe", func() {
		res, err := s.read(call(0), &koewire.FilesReadParams{SessionID: ptr(sid), Path: pipe})
		if err != nil || res.Kind != koewire.FileReadKindUnreadable {
			t.Errorf("read of a pipe = %+v, %v; want unreadable", res, err)
		}
	})
	endsWithin(t, 5*time.Second, "files.read_range of a pipe", func() {
		res, err := s.readRange(call(0), &koewire.FilesReadRangeParams{SessionID: ptr(sid), Path: pipe, Length: 100})
		if err != nil || res.Kind != koewire.FileRangeKindNotRegular || res.Data != nil {
			t.Errorf("read_range of a pipe = %+v, %v; want not_regular", res, err)
		}
	})
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	endsWithin(t, 5*time.Second, "readFile of a pipe", func() {
		if data, err := (target{}).readFile(r, "pipe", nil, textLimit); err == nil {
			t.Errorf("readFile of a pipe = %q, want an error", data)
		}
	})
}

// A named pipe that took the place of an opened file neither reads, nor is
// written, nor blocks, and the agent cannot open it.
func TestOpenedFileReplacedByAPipe(t *testing.T) {
	f := newOpenedTest(t)
	f.open(t, f.doc)
	if err := os.Remove(f.doc); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(f.doc, 0o644); err != nil {
		t.Fatal(err)
	}
	endsWithin(t, 5*time.Second, "the calls on the pipe", func() {
		res, err := f.read(call(0), &koewire.FilesReadParams{SessionID: ptr(sid), Path: f.doc})
		if err != nil || res.Kind != koewire.FileReadKindUnreadable {
			t.Errorf("read = %+v, %v; want unreadable", res, err)
		}
		rng, err := f.readRange(call(0), &koewire.FilesReadRangeParams{SessionID: ptr(sid), Path: f.doc, Length: 100})
		if err != nil || rng.Kind != koewire.FileRangeKindNotRegular || rng.Data != nil {
			t.Errorf("read_range = %+v, %v; want not_regular", rng, err)
		}
		if err := f.save(f.doc, "text"); !errors.Is(err, ErrWrite) {
			t.Errorf("write = %v, want ErrWrite", err)
		}
		if got, err := f.deps.Opened.Open(sid, f.doc); err == nil {
			t.Errorf("open = %s, want an error", got)
		}
	})
	if fi, err := os.Lstat(f.doc); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Errorf("the pipe was replaced: %v, %v", fi, err)
	}
}
