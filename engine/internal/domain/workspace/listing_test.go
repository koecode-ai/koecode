// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package workspace_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/wire/koewire"
)

// ListDir lists a folder as files.list does: no hidden entries, no links,
// no skipped folders, folders first; a folder it cannot read lists nothing.
func TestListDir(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"daemon", "desktop", ".github", "node_modules", "build"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"README.md", ".env"} {
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "daemon"), filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	want := []koewire.FileEntry{{Name: "daemon", IsDir: true}, {Name: "desktop", IsDir: true}, {Name: "README.md"}}
	if got := workspace.ListDir(root); !reflect.DeepEqual(got, want) {
		t.Fatalf("ListDir = %+v, want %+v", got, want)
	}
	if got := workspace.ListDir(filepath.Join(root, "missing")); got == nil || len(got) != 0 {
		t.Fatalf("a missing folder lists %+v, want none", got)
	}
	if got := workspace.ListDir(filepath.Join(root, "README.md")); len(got) != 0 {
		t.Fatalf("a file lists %+v, want none", got)
	}
}
