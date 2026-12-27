// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"koecode.ai/engine/internal/testutil/private"
)

// createdModeErr has nothing to check on Windows, where a file has no mode:
// it is as private as the folder whose DACL it inherits (Secure).
func createdModeErr(path string) error {
	_, err := os.Stat(path)
	return err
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
	for _, p := range []string{sub, file} {
		if err := private.OwnErr(p); err == nil {
			t.Fatalf("%s is private before Secure: the test proves nothing", p)
		}
		if err := Secure(p); err != nil {
			t.Fatal(err)
		}
		if err := private.OwnErr(p); err != nil {
			t.Error(err)
		}
	}
	// What is created in a private folder is private by inheritance.
	inside := filepath.Join(sub, "new")
	if err := os.WriteFile(inside, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := private.Err(inside); err != nil {
		t.Error(err)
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
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("the replacement is still at its old name: %v", err)
	}

	if IsExecutable(file) || IsExecutable(sub) {
		t.Error("a file without an extension of PATHEXT, or a folder, taken for executable")
	}
	exe := filepath.Join(dir, "tool.EXE")
	if err := os.WriteFile(exe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !IsExecutable(exe) {
		t.Error("a .EXE file not taken for executable")
	}
}

// A reader that opened the file sharing its deletion keeps reading the old
// file while ReplaceFile puts the new one in its place.
func TestReplaceFileUnderASharingReader(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "f")
	if err := os.WriteFile(dst, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, _ := windows.UTF16PtrFromString(dst)
	h, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	r := os.NewFile(uintptr(h), dst)
	defer r.Close()
	src := filepath.Join(dir, "tmp")
	if err := os.WriteFile(src, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceFile(src, dst); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	n, _ := r.Read(buf)
	if string(buf[:n]) != "old" {
		t.Errorf("the open reader read %q, want the old file", buf[:n])
	}
	if got, _ := os.ReadFile(dst); string(got) != "new" {
		t.Errorf("the path holds %q, want the new file", got)
	}
}

func TestLocalAppData(t *testing.T) {
	p := localAppData()
	if p == "" || !filepath.IsAbs(p) {
		t.Fatalf("local application data folder %q", p)
	}
	d, err := DefaultDirs("")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(p, "KoeCode", "engine"); d.Config != want || d.State != want {
		t.Errorf("DefaultDirs = %+v, want both %s", d, want)
	}
}
