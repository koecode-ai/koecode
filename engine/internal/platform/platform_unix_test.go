// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestWriteFileAtomicIn: confined to the root, it keeps the mode of the file
// it replaces, gives a new one perm less the umask, needs the parent and
// leaves no temporary behind.
func TestWriteFileAtomicIn(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "sub", "run.sh")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(exe, 0o751); err != nil { // not touched by the umask
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "away")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := WriteFileAtomicIn(root, "sub/run.sh", []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatalf("content %q", b)
	}
	if fi, _ := os.Stat(exe); fi.Mode().Perm() != 0o751 {
		t.Errorf("existing file mode %v, want 0751", fi.Mode().Perm())
	}

	if err := WriteFileAtomicIn(root, "fresh.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	mask := syscall.Umask(0)
	syscall.Umask(mask)
	if fi, _ := os.Stat(filepath.Join(dir, "fresh.txt")); fi.Mode().Perm() != 0o644&^os.FileMode(mask) {
		t.Errorf("new file mode %v, want 0644 less umask %o", fi.Mode().Perm(), mask)
	}

	if err := WriteFileAtomicIn(root, "missing/f.txt", nil, 0o644); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing parent: err = %v, want ErrNotExist", err)
	}
	if err := WriteFileAtomicIn(root, "away/f.txt", []byte("escape"), 0o644); err == nil {
		t.Error("a write through a symlink out of the root succeeded")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("something was written outside the root: %v", entries)
	}
	for _, d := range []string{dir, filepath.Join(dir, "sub")} {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if strings.Contains(e.Name(), ".tmp-") {
				t.Errorf("temporary left behind: %s", filepath.Join(d, e.Name()))
			}
		}
	}
}

// OpenRegularIn and OpenDirIn open what they are asked for, and refuse the
// rest without blocking: a named pipe with no writer does not hang them.
func TestOpenTypeIn(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("text"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(os.TempDir(), filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// open runs fn with a deadline, so a regression fails instead of
	// hanging the test.
	open := func(fn func(*os.Root, string) (*os.File, error), name string) error {
		t.Helper()
		done := make(chan error, 1)
		go func() {
			f, err := fn(r, name)
			if err == nil {
				f.Close()
			}
			done <- err
		}()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			t.Fatalf("opening %s blocked", name)
			return nil
		}
	}

	f, err := OpenRegularIn(r, "f.txt")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil || string(data) != "text" {
		t.Fatalf("read %q, %v", data, err)
	}
	for _, name := range []string{"pipe", "sub"} {
		if err := open(OpenRegularIn, name); !errors.Is(err, ErrNotRegular) {
			t.Errorf("OpenRegularIn(%s) = %v, want ErrNotRegular", name, err)
		}
	}
	if err := open(OpenDirIn, "sub"); err != nil {
		t.Errorf("OpenDirIn(sub) = %v", err)
	}
	for _, name := range []string{"pipe", "f.txt"} {
		if err := open(OpenDirIn, name); !errors.Is(err, ErrNotDir) {
			t.Errorf("OpenDirIn(%s) = %v, want ErrNotDir", name, err)
		}
	}
	if err := open(OpenRegularIn, "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("OpenRegularIn(missing) = %v, want not exist", err)
	}
	if err := open(OpenDirIn, "out"); !IsRootEscape(err) {
		t.Errorf("OpenDirIn(a link out) = %v, want a root escape", err)
	}

	if data, err := ReadRegularFile(filepath.Join(dir, "f.txt")); err != nil || string(data) != "text" {
		t.Errorf("ReadRegularFile = %q, %v", data, err)
	}
	readPipe := func(r *os.Root, name string) (*os.File, error) {
		_, err := ReadRegularFile(filepath.Join(dir, name))
		return nil, err
	}
	if err := open(readPipe, "pipe"); !errors.Is(err, ErrNotRegular) {
		t.Errorf("ReadRegularFile(pipe) = %v, want ErrNotRegular", err)
	}
}
