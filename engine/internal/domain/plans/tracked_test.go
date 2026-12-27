// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// A project whose folder git ignores, or whose files are not committed,
// would have an empty folder in the plan's worktrees: the plan refuses it
// before launch.

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func ignoredText(name, dir, rule string) string {
	return "git ignores the folder of project '" + name + "' (" + dir + ") (" + rule + "): the plan's worktrees start from the last commit and would have it empty." +
		" Stop ignoring it and commit it."
}

func uncommittedText(name, dir string) string {
	return "nothing of the folder of project '" + name + "' (" + dir + ") is in its repository's last commit: the plan's worktrees start from it and would have it empty." +
		" Commit the folder first."
}

func TestUncommittedFolder(t *testing.T) {
	repo := t.TempDir()
	newRepo(t, repo, "app")
	writeFile(t, filepath.Join(repo, ".gitignore"), "tools/marketing/\nstar/*\n")
	gitT(t, repo, "add", ".gitignore")
	gitT(t, repo, "commit", "-q", "-m", "ignore")
	writeFile(t, filepath.Join(repo, "app", "notes.txt"), "not committed\n")
	writeFile(t, filepath.Join(repo, "tools", "marketing", "music", "song.txt"), "la\n")
	writeFile(t, filepath.Join(repo, "star", "b.txt"), "b\n")
	writeFile(t, filepath.Join(repo, "untracked", "c.txt"), "c\n")
	writeFile(t, filepath.Join(repo, "x[1]", "d.txt"), "d\n") // a glob that would match x1
	writeFile(t, filepath.Join(repo, "x1", "e.txt"), "e\n")
	writeFile(t, filepath.Join(repo, ".git", "info", "exclude"), "x1/\n")
	if err := os.MkdirAll(filepath.Join(repo, "new"), 0o755); err != nil {
		t.Fatal(err)
	}
	unborn := t.TempDir()
	gitT(t, unborn, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(unborn, "src", "a.txt"), "a\n")

	at := func(rel string) string { return filepath.Join(repo, rel) }
	for _, c := range []struct {
		name, dir, want string
	}{
		{"committed, with an uncommitted file too", at("app"), ""},
		{"the repository's root", repo, ""},
		{"ignored", at("tools/marketing"), ignoredText("ignored", at("tools/marketing"), ".gitignore:1:tools/marketing/")},
		{"inside an ignored folder", at("tools/marketing/music"), ignoredText("inside an ignored folder", at("tools/marketing/music"), ".gitignore:1:tools/marketing/")},
		{"its files ignored", at("star"), ignoredText("its files ignored", at("star"), ".gitignore:2:star/*")},
		{"untracked", at("untracked"), uncommittedText("untracked", at("untracked"))},
		{"ignored by the repository's own exclude", at("x1"), ignoredText("ignored by the repository's own exclude", at("x1"), ".git/info/exclude:1:x1/")},
		{"a name git would read as a glob", at("x[1]"), uncommittedText("a name git would read as a glob", at("x[1]"))},
		{"new and empty", at("new"), ""},
		{"outside a repository", t.TempDir(), ""},
		{"a repository with no commit", filepath.Join(unborn, "src"), ""},
	} {
		got := ""
		if issue := plans.UncommittedFolder("project '"+c.name+"' ("+c.dir+")", c.dir); issue != nil {
			if issue.Code != koewire.RPCErrorCodeInvalidParams {
				t.Errorf("%s: code %s", c.name, issue.Code)
			}
			got = issue.Message
		}
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}
