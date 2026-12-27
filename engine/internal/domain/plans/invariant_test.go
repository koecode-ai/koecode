// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"path/filepath"

	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/wire/koewire"
)

// An engine killed after ExtendWorkspace made a step's worktree and
// before the plan recorded it leaves that worktree and its branch behind.
// The next ExtendWorkspace for the step removes them and makes it
// again, so the step's worktree is recorded instead of git refusing the
// branch on every try. The worktrees the plan records stay as they are.
func TestExtendWorkspaceAfterAnUnrecordedRun(t *testing.T) {
	for _, tc := range []struct {
		name     string
		separate bool // the new step is in a repository the plan has no worktree in
	}{{"lane", false}, {"new repository", true}} {
		t.Run(tc.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "repo")
			newRepo(t, root, "app", "lib", "tool")
			newDir := filepath.Join(root, "tool")
			if tc.separate {
				newDir = filepath.Join(t.TempDir(), "other")
				newRepo(t, newDir)
			}
			p := &koewire.Plan{ID: "6a1f0c2e-0000-4000-8000-000000000001", Number: 3, Title: "Extend"}
			worktrees := t.TempDir()
			start := plans.NewWorkspaceLayout(p, map[string]string{"c-app": filepath.Join(root, "app"), "c-lib": filepath.Join(root, "lib")}, worktrees)
			start.Lanes = map[string]bool{"c-app": true, "c-lib": true}
			start.LaneSlugs = map[string]string{"c-app": "app", "c-lib": "lib"}
			run, err := plans.CreateWorkspace(start, nil)
			if err != nil {
				t.Fatal(err)
			}
			recorded := len(run.Lanes) + len(run.Worktrees)
			extend := plans.NewWorkspaceLayout(p, map[string]string{"c-new": newDir}, "")
			extend.Lanes = map[string]bool{"c-new": !tc.separate}
			extend.LaneSlugs = map[string]string{"c-new": "new"}
			extend.Base = start.Base

			// The first run makes the worktree; the engine dies before it is
			// recorded.
			lost, err := plans.ExtendWorkspace(&run, extend, nil)
			if err != nil {
				t.Fatal(err)
			}
			lostPath := lost.ComponentWorktrees["c-new"]
			if lostPath == "" || !isDir(lostPath) {
				t.Fatalf("the first run made %+v", lost)
			}

			added, err := plans.ExtendWorkspace(&run, extend, nil)
			if err != nil {
				t.Fatalf("the run after an unrecorded one: %v", err)
			}
			plans.AddWorkspace(&run, added)
			wt := run.ComponentWorktrees["c-new"]
			if wt == "" || len(run.Lanes)+len(run.Worktrees) != recorded+1 {
				t.Fatalf("recorded %+v", run)
			}
			// The repository's checkout, and the plan's worktrees there: the
			// recorded ones and the new one, made once.
			repo, want := root, 1+recorded+1
			if tc.separate {
				repo, want = newDir, 1+1
			}
			// git names the folders with slashes on every system.
			list := gitT(t, repo, "worktree", "list", "--porcelain")
			if n := strings.Count("\n"+list, "\nworktree "); n != want || strings.Count(list+"\n", "worktree "+filepath.ToSlash(folderkey.Resolved(wt))+"\n") != 1 {
				t.Fatalf("%d worktrees, want %d:\n%s", n, want, list)
			}
			if wt != lostPath && isDir(lostPath) {
				t.Fatalf("the unrecorded worktree %s is still there", lostPath)
			}
			if !tc.separate {
				for _, l := range run.Lanes {
					if !isDir(l.Path) || gitT(t, l.Path, "branch", "--show-current") != l.Branch {
						t.Fatalf("lane %+v lost", l)
					}
				}
			}
		})
	}
}
