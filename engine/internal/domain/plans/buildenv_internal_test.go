// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil"
)

func TestJobTempDir(t *testing.T) {
	prefix := testutil.Path("/t/kc-12345678")
	a, b := jobTempDir(prefix, "0190a1b2-0000-7000-8000-000000000001"), jobTempDir(prefix, "0190a1b2-0000-7000-8000-000000000002")
	if a == b || !strings.HasPrefix(a, prefix+"-") || len(filepath.Base(a)) != len("kc-12345678-")+8 {
		t.Fatalf("ids alike at the start: %q %q", a, b)
	}
	if got := jobTempDir(testutil.Path("/t/kc-x"), "../.."); strings.Contains(filepath.Base(got), ".") || filepath.Dir(got) != testutil.Path("/t") {
		t.Fatalf("an id that is a path: %q", got)
	}
}

// A worktree's footprint is its regular files and its build folder's; links
// are not followed, and a folder that does not exist takes nothing.
func TestFootprint(t *testing.T) {
	base := t.TempDir()
	put := func(rel string, n int) {
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("repo/src/main.go", 100)
	put("build/repo/target/debug/a.rlib", 1000)
	put("build/repo/x.o", 10)
	put("build/repo-app/y.o", 5)
	outside := filepath.Join(t.TempDir(), "huge")
	if err := os.WriteFile(outside, make([]byte, 50_000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "repo", "link")); err != nil {
		t.Fatal(err)
	}
	if n := footprint(filepath.Join(base, "repo"), filepath.Join(base, "build", "repo")); n != 1110 {
		t.Fatalf("footprint %d, want 1110", n)
	}
	if n := footprint(filepath.Join(base, "repo"), filepath.Join(base, "build", "none")); n != 100 {
		t.Fatalf("footprint without a build folder %d, want 100", n)
	}
	if n := treeSize(base); n != 1115 {
		t.Fatalf("the plan's folder %d, want 1115", n)
	}
}

// The first runs' growths: one entry per repository, worktree name and
// role, the newest replacing an earlier plan's, kept in their file between
// engines, and at most maxGrowthEntries of them, the oldest going first.
func TestGrowthStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plans", GrowthFileName)
	g, recovered, err := openGrowths(path)
	if err != nil || recovered != "" {
		t.Fatalf("open: %v %q", err, recovered)
	}
	if _, ok := g.get("/r", "app", AgentWorker); ok {
		t.Fatal("an empty store has an entry")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(g.put("/r", "/w/plan-1-aaaa/app", AgentWorker, 10, 1))
	must(g.put("/r", "/w/plan-1-aaaa/app", AgentReviewer, 3, 2))
	must(g.put("/r", "/w/plan-2-bbbb/app", AgentWorker, 12, 3))
	if e, ok := g.get("/r", "app", AgentWorker); !ok || e.Bytes != 12 || e.Path != "/w/plan-2-bbbb/app" {
		t.Fatalf("worker's entry %+v %v, want the newest plan's", e, ok)
	}
	if e, ok := g.get("/r", "app", AgentReviewer); !ok || e.Bytes != 3 {
		t.Fatalf("reviewer's entry %+v %v", e, ok)
	}
	if _, ok := g.get("/other", "app", AgentWorker); ok {
		t.Fatal("another repository's worktree of the same name shares the entry")
	}

	again, _, err := openGrowths(path)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := again.get("/r", "app", AgentWorker); !ok || e.Bytes != 12 {
		t.Fatalf("after reopening: %+v %v", e, ok)
	}

	for i := range maxGrowthEntries {
		must(again.put("/r", filepath.Join("/w/plan-3-cccc", "c"+strings.Repeat("x", i)), AgentWorker, uint64(i), int64(10+i)))
	}
	var n int
	again.view(func(v *buildGrowths) { n = len(v.Entries) })
	if n != maxGrowthEntries {
		t.Fatalf("%d entries, want %d", n, maxGrowthEntries)
	}
	if _, ok := again.get("/r", "app", AgentWorker); ok {
		t.Fatal("the oldest entry outlived the limit")
	}

	// An unreadable file is moved aside and measured again.
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken, recovered, err := openGrowths(path)
	if err != nil || recovered == "" {
		t.Fatalf("corrupt file: %v %q", err, recovered)
	}
	if _, ok := broken.get("/r", "c", AgentWorker); ok {
		t.Fatal("a corrupt file's entries survived")
	}

	mem, _, _ := openGrowths("")
	must(mem.put("/r", "/w/p/app", AgentReviewer, 7, 1))
	if e, ok := mem.get("/r", "app", AgentReviewer); !ok || e.Bytes != 7 {
		t.Fatalf("in memory: %+v %v", e, ok)
	}
}
