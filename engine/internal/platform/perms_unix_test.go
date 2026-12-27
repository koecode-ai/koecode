// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// createdModeErr says how a file the engine created with FileMode does not
// have it.
func createdModeErr(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.Mode().Perm() != FileMode {
		return fmt.Errorf("%s: mode %v, want %v", path, fi.Mode().Perm(), FileMode)
	}
	return nil
}

func TestSecureAndReplaceFile(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "d")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{sub: DirMode, file: FileMode} {
		if err := Secure(p); err != nil {
			t.Fatal(err)
		}
		if fi, _ := os.Stat(p); fi.Mode().Perm() != want {
			t.Errorf("%s: mode %v, want %v", p, fi.Mode().Perm(), want)
		}
	}
	src := filepath.Join(dir, "new")
	if err := os.WriteFile(src, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceFile(src, file); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != "new" {
		t.Errorf("replaced file holds %q", got)
	}
	if IsExecutable(file) || IsExecutable(sub) {
		t.Error("a 0600 file or a folder taken for executable")
	}
	if err := os.Chmod(file, 0o700); err != nil {
		t.Fatal(err)
	}
	if !IsExecutable(file) {
		t.Error("a 0700 file not taken for executable")
	}
}

func TestIsAbsOrHome(t *testing.T) {
	for path, want := range map[string]bool{"/a": true, "~": true, "~/a": true, "~bob/a": true, "a": false, "./a": false, "": false} {
		if got := IsAbsOrHome(path); got != want {
			t.Errorf("IsAbsOrHome(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestLocalAnswersAndSameUser(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "koe-local")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "sock", "s")
	if LocalAnswers(path, time.Second) {
		t.Fatal("answers before listening")
	}
	l, stale, err := ListenLocal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if stale {
		t.Error("a stale socket reported on a new path")
	}
	for p, want := range map[string]os.FileMode{filepath.Dir(path): DirMode, path: FileMode} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want mode %v", p, fi.Mode().Perm(), err, want)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if c, err := l.Accept(); err == nil {
			// LocalAnswers hangs up at once: on macOS the accept may find it
			// gone already (ErrPeerGone), with its uid still read.
			cred, err := PeerCredentials(c)
			if (err != nil && !errors.Is(err, ErrPeerGone)) || !cred.SameUser() {
				t.Errorf("peer %+v %v: not the same user", cred, err)
			}
			c.Close()
		}
	}()
	if !LocalAnswers(path, time.Second) {
		t.Fatal("does not answer while listening")
	}
	<-done
}
