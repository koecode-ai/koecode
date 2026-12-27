// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/textsave"
	"koecode.ai/engine/internal/wire/koewire"
)

func (f openedTest) version(t *testing.T, path string) string {
	t.Helper()
	res, err := f.read(call(koewireBudget), &koewire.FilesReadParams{SessionID: ptr(sid), Path: path})
	if err != nil || res.Version == nil {
		t.Fatalf("read %s = %+v, %v; want a version", path, res, err)
	}
	return *res.Version
}

func (f openedTest) saveIf(path, text, version string) (string, error) {
	res, err := f.write(call(0), &koewire.FilesWriteParams{SessionID: ptr(sid), Path: path, Content: text, IfVersion: &version})
	if err != nil {
		return "", err
	}
	return *res.Version, nil
}

func wantChanged(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, textsave.ErrChanged) || rpc.Code(err) != koewire.RPCErrorCodeConflict {
		t.Fatalf("err = %v (code %q), want ErrChanged (conflict)", err, rpc.Code(err))
	}
	var e *rpc.Error
	if !errors.As(err, &e) || e.Detail == nil || e.Detail.Code != "file_changed" {
		t.Fatalf("%+v, want the detail file_changed", err)
	}
}

// files.write with if_version writes only over what was read, however the
// other program saved, and leaves the file and its folder as they were
// otherwise. The version it answers is good for the next one.
func TestWriteIfVersion(t *testing.T) {
	f := newOpenedTest(t)
	for _, path := range []string{filepath.Join(f.root, "in.md"), f.open(t, f.doc)} {
		v := f.version(t, path)
		v, err := f.saveIf(path, "one", v)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.version(t, path); got != v {
			t.Fatalf("version read %s, written %s", got, v)
		}
		if v, err = f.saveIf(path, "two", v); err != nil {
			t.Fatal(err)
		}
		for _, other := range []func(*testing.T, string, string){write, replace} {
			other(t, path, "by the agent")
			_, err = f.saveIf(path, "mine", v)
			wantChanged(t, err)
			onDisk(t, path, "by the agent")
		}
		if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*tmp*")); len(left) != 0 {
			t.Fatalf("left behind: %v", left)
		}

		// What was read is back, or what is saved is there already.
		write(t, path, "two")
		if _, err = f.saveIf(path, "three", v); err != nil {
			t.Fatal(err)
		}
		if _, err = f.saveIf(path, "three", v); err != nil {
			t.Fatalf("the same text again: %v", err)
		}

		// Without a version it is written, as by a client that knows none.
		write(t, path, "by the agent")
		if err := f.save(path, "over"); err != nil {
			t.Fatal(err)
		}
		onDisk(t, path, "over")
	}
}

// A file that is gone is not made again behind the user's back: inside the
// folder only without a version, and an opened one never.
func TestWriteIfVersionRemoved(t *testing.T) {
	f := newOpenedTest(t)
	in, doc := filepath.Join(f.root, "in.md"), f.open(t, f.doc)
	vIn, vDoc := f.version(t, in), f.version(t, doc)
	for _, path := range []string{in, doc} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	_, err := f.saveIf(in, "mine", vIn)
	wantChanged(t, err)
	if _, err := os.Lstat(in); !os.IsNotExist(err) {
		t.Fatalf("the removed file: %v", err)
	}
	if err := f.save(in, "mine"); err != nil {
		t.Fatal(err)
	}
	onDisk(t, in, "mine")
	_, err = f.saveIf(doc, "mine", vDoc)
	wantCode(t, err, ErrNotFound, koewire.RPCErrorCodeNotFound)
}

// The version is looked at with the new text ready, right before it takes the
// file's place: what another program writes until then is kept.
func TestWriteIfVersionChangedMeanwhile(t *testing.T) {
	f := newOpenedTest(t)
	for _, path := range []string{filepath.Join(f.root, "in.md"), f.open(t, f.doc)} {
		v := f.version(t, path)
		f.saves.ReplaceIf = func(root *os.Root, name string, data []byte, perm fs.FileMode, still func() error) error {
			return platform.WriteFileAtomicIf(root, name, data, perm, func() error {
				beside, err := os.ReadDir(filepath.Dir(path))
				if err != nil || !slices.ContainsFunc(beside, func(e fs.DirEntry) bool {
					got, _ := os.ReadFile(filepath.Join(filepath.Dir(path), e.Name()))
					return string(got) == "mine"
				}) {
					t.Error("the version is looked at before the new text is written")
				}
				replace(t, path, "by the agent")
				return still()
			})
		}
		_, err := f.saveIf(path, "mine", v)
		wantChanged(t, err)
		onDisk(t, path, "by the agent")
	}
}
