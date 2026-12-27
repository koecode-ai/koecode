// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRepo copies the guide's source and illustrations into a repository with an empty folder per app.
func fakeRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	real := filepath.Join("..", "..", "..", "..")
	for _, dir := range []string{"assets/guide/source", "apple/Shared/Assets.xcassets/Guide"} {
		copyDir(t, filepath.Join(real, dir), filepath.Join(repo, dir))
	}
	for _, app := range []string{"android", "desktop"} {
		if err := os.MkdirAll(filepath.Join(repo, app), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// copyDir copies a folder tree (os.CopyFS needs a newer Go than the module's).
func copyDir(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func runGuide(args ...string) (int, string) {
	var out bytes.Buffer
	code := run(args, &out, &out)
	return code, out.String()
}

func TestGenerateThenCheck(t *testing.T) {
	repo := fakeRepo(t)
	for _, target := range []string{"apple", "android", "desktop", "full", "motor"} {
		dir := filepath.Join(t.TempDir(), target)
		if code, out := runGuide("generate", "-repo", repo, "-target", target, "-out", dir); code != 0 {
			t.Fatalf("generate %s: %d %s", target, code, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "guide-index.json")); err != nil {
			t.Fatal(err)
		}
		if code, out := runGuide("check", "-repo", repo, "-target", target, "-out", dir); code != 0 {
			t.Fatalf("check %s: %d %s", target, code, out)
		}
		if err := os.WriteFile(filepath.Join(dir, "guide-voice.en.md"), []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if code, out := runGuide("check", "-repo", repo, "-target", target, "-out", dir); code != 1 ||
			!strings.Contains(out, "page `voice` in `en` is stale") {
			t.Errorf("check %s of a stale output: %d %s", target, code, out)
		}
	}
}

func TestCheckFailsOnAStrayPage(t *testing.T) {
	repo := fakeRepo(t)
	stray := filepath.Join(repo, "android", "app", "src", "main", "assets", "guide", "guide-foo.en.md")
	if err := os.MkdirAll(filepath.Dir(stray), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stray, []byte("# Foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := runGuide("check", "-repo", repo, "-target", "android")
	if code != 1 || !strings.Contains(out, "target android") || !strings.Contains(out, "`foo`") {
		t.Errorf("check android with a stray page: %d %s", code, out)
	}
	if code, out := runGuide("check", "-repo", repo, "-target", "apple"); code != 0 {
		t.Errorf("check apple: %d %s", code, out)
	}
}

func TestCheckFailsOnABrokenSource(t *testing.T) {
	repo := fakeRepo(t)
	if err := os.Remove(filepath.Join(repo, "assets", "guide", "source", "plans.es.md")); err != nil {
		t.Fatal(err)
	}
	code, out := runGuide("check", "-repo", repo)
	if code != 1 || !strings.Contains(out, "plans.es.md") {
		t.Errorf("check with a missing language: %d %s", code, out)
	}
	if code, _ := runGuide("generate", "-repo", repo, "-target", "apple", "-out", t.TempDir()); code != 1 {
		t.Errorf("generate of a broken source exits %d", code)
	}
}

func TestUsageMistakes(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"build"},
		{"generate", "-target", "apple"},
		{"generate", "-out", "x"},
		{"generate", "-target", "web", "-out", "x"},
		{"check", "-out", "x"},
		{"check", "extra"},
	} {
		if code, out := runGuide(args...); code != 2 {
			t.Errorf("%q exits %d: %s", args, code, out)
		}
	}
}
