// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/wire/koewire"
)

// The start's warning about a branch behind its upstream: the plan starts
// from the local HEAD, as last fetched, and the user is told what it
// leaves out.

// commitFile commits a new file named name in repo.
func commitFile(t *testing.T, repo, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "add", name)
	gitT(t, repo, "commit", "-q", "-m", name)
}

// withOrigin gives repo's main an upstream origin/main, a clone of it with
// ahead more commits, fetched: main is ahead commits behind it.
func withOrigin(t *testing.T, repo string, ahead int) {
	t.Helper()
	origin := filepath.Join(t.TempDir(), "origin")
	gitT(t, filepath.Dir(origin), "clone", "-q", repo, origin)
	for i := range ahead {
		commitFile(t, origin, "upstream-"+itoa(i)+".txt")
	}
	gitT(t, repo, "remote", "add", "origin", origin)
	gitT(t, repo, "fetch", "-q", "origin")
	gitT(t, repo, "branch", "-q", "--set-upstream-to=origin/main", "main")
}

// A branch 2 commits behind its upstream: the plan starts from the local
// HEAD and the warning names the repository, the branch, the upstream and
// the commits; the warning about a completed plan not integrated stays
// beside it.
func TestStartWarnsOfABranchBehindItsUpstream(t *testing.T) {
	f := newRunFixture(t)
	newRepo(t, f.root, "app")
	withOrigin(t, f.root, 2)
	local := gitT(t, f.root, "rev-parse", "main")
	root, _ := plans.GitToplevel(f.root)

	done := f.launchableSteps(t, "Done", "app")
	f.setStatus(t, done.Plan.ID, koewire.PlanStatusCompleted)
	rec := f.launchableSteps(t, "Behind", "app")
	res, err := f.runs.Start(rec.Plan.ID, f.user)
	if err != nil {
		t.Fatal(err)
	}
	unintegrated := "plan " + num(done.Plan.Number) + " «Done» is completed but not integrated and works in " +
		folderkey.Resolved(f.root) + ". Integrating both plans may conflict: tell the user, and integrate that one first if they agree."
	upstream := "Repository " + root + ": branch main is 2 commits behind its upstream origin/main (as last fetched); " +
		"the plan starts from the local main and does not include them: tell the user."
	if want := unintegrated + " " + upstream; res.Warning != want {
		t.Fatalf("warning\n %q\nwant\n %q", res.Warning, want)
	}
	wt := res.Record.Plan.Run.Worktrees[0].Path
	if head := gitT(t, wt, "rev-parse", "HEAD"); head != local {
		t.Fatalf("the plan started from %s, not the local main %s", head, local)
	}
}

// Up to date, ahead, no upstream, a detached HEAD, an upstream gone: no
// warning.
func TestStartWithoutUpstreamWarning(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, repo string){
		"up to date": func(t *testing.T, repo string) { withOrigin(t, repo, 0) },
		"ahead": func(t *testing.T, repo string) {
			withOrigin(t, repo, 0)
			commitFile(t, repo, "local.txt")
		},
		"no upstream": func(t *testing.T, repo string) {},
		"detached": func(t *testing.T, repo string) {
			withOrigin(t, repo, 2)
			gitT(t, repo, "checkout", "-q", "--detach")
		},
		"upstream gone": func(t *testing.T, repo string) {
			withOrigin(t, repo, 2)
			gitT(t, repo, "update-ref", "-d", "refs/remotes/origin/main")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRunFixture(t)
			newRepo(t, f.root, "app")
			setup(t, f.root)
			rec := f.launchableSteps(t, "Plan", "app")
			res, err := f.runs.Start(rec.Plan.ID, f.user)
			if err != nil {
				t.Fatal(err)
			}
			if res.Warning != "" || res.Record.Plan.Status != koewire.PlanStatusRunning {
				t.Fatalf("%s: warning %q", res.Record.Plan.Status, res.Warning)
			}
		})
	}
}

// git fails while comparing with the upstream: the plan starts, and the
// warning says the upstream could not be checked, with git's reason.
func TestStartUpstreamComparisonFails(t *testing.T) {
	f := newRunFixture(t)
	newRepo(t, f.root, "app")
	withOrigin(t, f.root, 2)
	root, _ := plans.GitToplevel(f.root)
	plans.FailGit(t, func(_ string, args []string) bool { return slices.Contains(args, "--count") })

	rec := f.launchableSteps(t, "Plan", "app")
	res, err := f.runs.Start(rec.Plan.ID, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if res.Record.Plan.Status != koewire.PlanStatusRunning {
		t.Fatalf("plan %s", res.Record.Plan.Status)
	}
	want := "Repository " + root + ": could not compare branch main with its upstream: git rev-list --count refs/heads/main..refs/remotes/origin/main: " + plans.GitKilled + "."
	if res.Warning != want {
		t.Fatalf("warning\n %q\nwant\n %q", res.Warning, want)
	}
	if strings.Contains(res.Warning, "behind") {
		t.Fatal("a failed comparison reported as behind")
	}
}
