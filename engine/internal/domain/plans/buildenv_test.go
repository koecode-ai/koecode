// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The plans' builds stay in the plan's folder and the agents' own TMPDIRs,
// and no build starts on a disk with too little free space (buildenv.go).

func envOf(j provider.PrintJob, name string) (string, bool) {
	for _, kv := range j.Env {
		if n, v, _ := strings.Cut(kv, "="); n == name {
			return v, true
		}
	}
	return "", false
}

// A plan's agent gets its worktree's build folder as KOECODE_BUILD_DIR and
// a TMPDIR of its own, removed when it ends, and nothing about any build
// tool: no variable for a tool's caches or output, nothing put in PATH.
func TestAgentsBuildIntoThePlan(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "kc-test")
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) { c.AgentTemp = prefix })
	newRepo(t, f.root, "app")
	rec := f.start(t, f.launchableSteps(t, "Disco", "app").Plan.ID)
	b := f.agent(t, 1)

	wt := rec.Plan.Run.Worktrees[0].Path
	build := filepath.Join(*rec.Plan.Run.BuildOutputRoot, filepath.Base(wt))
	if v, _ := envOf(b, "KOECODE_BUILD_DIR"); v != build {
		t.Fatalf("KOECODE_BUILD_DIR %q, want %q", v, build)
	}
	// TMPDIR ends in a separator, as macOS sets it; on Windows it has
	// none, and TMP and TEMP, which Windows' programs read, are the same.
	tmp, _ := envOf(b, "TMPDIR")
	temps, end := []string{"TMPDIR"}, string(filepath.Separator)
	if runtime.GOOS == "windows" {
		temps, end = []string{"TMPDIR", "TMP", "TEMP"}, ""
	}
	if !strings.HasPrefix(tmp, prefix+"-") || !strings.HasSuffix(tmp, end) || !isDir(tmp) {
		t.Fatalf("TMPDIR %q (prefix %q)", tmp, prefix)
	}
	for _, kv := range b.Env {
		name, v, _ := strings.Cut(kv, "=")
		if name != "KOECODE_BUILD_DIR" && !slices.Contains(temps, name) || slices.Contains(temps, name) && v != tmp {
			t.Fatalf("the engine sets %s for a plan agent: only its folders are the engine's", kv)
		}
	}
	if len(b.PathPrepend) != 0 {
		t.Fatalf("PATH first: %q, want nothing of the engine's", b.PathPrepend)
	}
	if !slices.Contains(b.AddDirs, strings.TrimSuffix(tmp, string(filepath.Separator))) {
		t.Fatalf("its TMPDIR is not among its folders: %q", b.AddDirs)
	}
	if !strings.Contains(b.SystemPrompt, "Your build folder is $KOECODE_BUILD_DIR") || !strings.Contains(b.SystemPrompt, "$TMPDIR is yours alone") {
		t.Fatal("the agent is not told where its build output goes")
	}
	if !strings.Contains(b.Prompt, "Build folder ($KOECODE_BUILD_DIR): "+build) {
		t.Fatalf("the brief does not name the build folder: %q", b.Prompt)
	}

	// Its scratch files go with it; the worktree's build folder stays for
	// the next agent.
	write(t, filepath.Join(tmp, "scratch.txt"), "x")
	f.exit(t, b.ID, provider.PrintExit{Failure: "cut off"})
	if isDir(tmp) {
		t.Fatal("the agent's TMPDIR outlived it")
	}
	if !isDir(build) {
		t.Fatal("the worktree's build folder went with one agent")
	}
}

// The prompts of the agents of a plan's steps, the workers and the
// reviewers, name no build tool: how the project builds is its own
// instructions'.
func TestPlanPromptsNameNoBuildTool(t *testing.T) {
	brief := plans.StepBrief{BuildOutputDirectory: "/b/app", WorkingDirectory: "/w/app", WorkingCopy: "/w/app"}
	review := brief
	review.Review = &plans.ReviewBrief{Number: 1, Title: "Build", Criteria: []koewire.PlanCriterion{{Text: "It builds.", Check: "the project's check"}}}
	prompts := map[string]string{
		"worker system":   plans.WorkerSystemPrompt(false, false, ""),
		"worker brief":    plans.WorkerPrompt(brief),
		"reviewer system": plans.ReviewerSystemPrompt(""),
		"reviewer brief":  plans.ReviewerPrompt(review),
	}
	for name, prompt := range prompts {
		for _, tool := range []string{"xcodebuild", "derivedData", "DerivedData", "CODE_SIGNING", "Xcode", "Cargo", "CARGO",
			"npm", "GOPATH", "GOCACHE", "GOMODCACHE", "Gradle", "KOE_BUILD_DIR"} {
			if strings.Contains(prompt, tool) {
				t.Errorf("the %s prompt names %q", name, tool)
			}
		}
	}
	for _, name := range []string{"worker system", "reviewer system"} {
		if !strings.Contains(prompts[name], "with that tool's own option") {
			t.Errorf("the %s prompt lacks the rule for folders named after the worktree", name)
		}
	}
}

// A start sweeps the TMPDIRs this engine's agents left when it stopped,
// and nothing of another engine's.
func TestStartSweepsAgentTemps(t *testing.T) {
	dir := t.TempDir()
	prefix := filepath.Join(dir, "kc-mine")
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) { c.AgentTemp = prefix })
	stale := prefix + "-0badc0de"
	other := filepath.Join(dir, "kc-other-0badc0de")
	for _, d := range []string{filepath.Join(stale, "go", "pkg", "mod", "m@v1"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A module cache is read-only, as Go leaves it.
	write(t, filepath.Join(stale, "go", "pkg", "mod", "m@v1", "go.mod"), "module m\n")
	if err := os.Chmod(filepath.Join(stale, "go", "pkg", "mod", "m@v1"), 0o555); err != nil {
		t.Fatal(err)
	}
	f.runs.ResumeAfterStart()
	f.runs.Wait()
	if isDir(stale) {
		t.Fatal("a stale agent TMPDIR survived the start")
	}
	if !isDir(other) {
		t.Fatal("another engine's agent folder was removed")
	}
}

type fakeDisk struct {
	mu   sync.Mutex
	free uint64
}

func (d *fakeDisk) set(free uint64) { d.mu.Lock(); d.free = free; d.mu.Unlock() }

func (d *fakeDisk) FreeSpace(string) (uint64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.free, nil
}

// With less free disk than the minimum no agent starts: the plan is
// paused, Koe hears why and the user is notified (disk_paused); with room
// again, its resume starts the agent. A negative minimum turns the check
// off.
func TestLowDiskPausesThePlan(t *testing.T) {
	disk := &fakeDisk{free: 5_000_000_000}
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) { c.FreeSpace = disk.FreeSpace })
	newRepo(t, f.root, "app")
	rec := f.start(t, f.launchableSteps(t, "Lleno", "app").Plan.ID)
	if n := len(f.running()); n != 0 {
		t.Fatalf("%d agents started with 5 GB free", n)
	}
	rec = f.get(t, rec.Plan.ID)
	if rec.Plan.Status != koewire.PlanStatusPaused {
		t.Fatalf("plan %s with 5 GB free, want paused", rec.Plan.Status)
	}
	if kinds := f.eventKinds(); !slices.Contains(kinds, plans.RunLowDisk) {
		t.Fatalf("events %v, want low_disk", kinds)
	}
	var ev plans.RunEvent
	f.mu.Lock()
	for _, e := range f.events {
		if e.Kind == plans.RunLowDisk {
			ev = e
		}
	}
	f.mu.Unlock()
	line := plans.RunEventLine(&rec, ev)
	// Its build was never measured: the reason is the reserve alone, and no
	// need is shown.
	for _, want := range []string{"PAUSED for lack of disk space", "5.0 GB free", "under the 20.0 GB kept free", "resume_plan"} {
		if !strings.Contains(line, want) {
			t.Fatalf("Koe's line %q lacks %q", line, want)
		}
	}
	if strings.Contains(line, "about") {
		t.Fatalf("Koe's line %q names a need never measured", line)
	}
	if d := rec.Plan.Run.Disk; d == nil || d.NeedBytes != nil {
		t.Fatalf("plan disk %+v, want no need: never measured", d)
	}
	alerts := f.toldAlerts()
	if len(alerts) == 0 || alerts[len(alerts)-1].Kind != kindDiskPaused {
		t.Fatalf("the user was not notified: %+v", alerts)
	}

	// Still full: the resume pauses it again, without starting anything.
	if _, err := f.runs.ResumePlan(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if n := len(f.running()); n != 0 || f.get(t, rec.Plan.ID).Plan.Status != koewire.PlanStatusPaused {
		t.Fatalf("resumed on a full disk: %d agents, %s", n, f.get(t, rec.Plan.ID).Plan.Status)
	}

	disk.set(50_000_000_000)
	if _, err := f.runs.ResumePlan(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if n := len(f.running()); n != 1 {
		t.Fatalf("%d agents after freeing space, want 1", n)
	}
	if d := f.get(t, rec.Plan.ID).Plan.Run.Disk; d == nil || d.NeedBytes != nil || d.Waiting != nil {
		t.Fatalf("the pause's estimate outlived the resume: %+v", d)
	}

	off := newBuildFixtureWith(t, plans.Settings{MinFreeDiskGB: -1}, func(c *plans.RunConfig) {
		c.FreeSpace = (&fakeDisk{free: 1}).FreeSpace
	})
	newRepo(t, off.root, "app")
	off.start(t, off.launchableSteps(t, "Sin control", "app").Plan.ID)
	if n := len(off.running()); n != 1 {
		t.Fatalf("check off: %d agents, want 1", n)
	}
}

// An aborted plan's build output goes once its agents ended; its worktree
// stays for the user.
func TestAbortRemovesTheBuilds(t *testing.T) {
	f := newBuildFixture(t, plans.Settings{})
	newRepo(t, f.root, "app")
	rec := f.start(t, f.launchableSteps(t, "Abortar", "app").Plan.ID)
	b := f.agent(t, 1)
	root := *rec.Plan.Run.BuildOutputRoot
	wt := rec.Plan.Run.Worktrees[0].Path
	write(t, filepath.Join(root, filepath.Base(wt), "big.o"), "x")

	if _, err := f.runs.Abort(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if !isDir(root) {
		t.Fatal("the build folder went while its agent was still stopping")
	}
	f.exit(t, b.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	if isDir(root) {
		t.Fatal("the aborted plan's build folder outlived its agents")
	}
	if !isDir(wt) {
		t.Fatal("the abort removed the worktree; it stays for the user")
	}
}

// A settings file of an older engine, with build_estimate_gb, loads: the
// value is ignored and the others are kept.
func TestOldBuildEstimateSettingLoads(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, plans.SettingsFileName), `{"min_free_disk_gb": 30, "build_estimate_gb": 8, "agents_total": 4}`)
	s, recovered, err := plans.LoadSettings(dir)
	if err != nil || recovered != "" {
		t.Fatalf("load: %v %q", err, recovered)
	}
	if s.MinFreeDiskGB != 30 || s.AgentsTotal != 4 {
		t.Fatalf("settings %+v", s)
	}
}

func TestMinFreeDiskSetting(t *testing.T) {
	for _, c := range []struct {
		gb   int
		want uint64
	}{{0, 20_000_000_000}, {-1, 0}, {5, 5_000_000_000}, {5000, 1000_000_000_000}} {
		if got := (plans.Settings{MinFreeDiskGB: c.gb}).MinFreeDisk(); got != c.want {
			t.Fatalf("min_free_disk_gb %d: %d, want %d", c.gb, got, c.want)
		}
	}
}

// Each engine's agent folders have their own prefix, short enough for a
// socket path under it.
func TestAgentTempPrefix(t *testing.T) {
	a, b := plans.AgentTempPrefix("/data/one"), plans.AgentTempPrefix("/data/two")
	if a == b || filepath.Dir(a) != filepath.Clean(os.TempDir()) || !strings.HasPrefix(filepath.Base(a), "kc-") || len(filepath.Base(a)) != 11 {
		t.Fatalf("prefixes %q %q", a, b)
	}
	if plans.AgentTempPrefix("/data/one/") != a {
		t.Fatal("the prefix depends on a trailing slash")
	}
}
