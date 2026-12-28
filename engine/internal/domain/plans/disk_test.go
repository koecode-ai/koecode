// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The disk guard (disk.go): an agent starts when its need, the growth an
// earlier run measured, fits over the reserve next to what the agents
// running on the same disk may still write; a build never measured starts
// alone on its disk.

const gb = 1_000_000_000

func runEvent(f *buildFixture, kind plans.RunEventKind) (plans.RunEvent, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.events) - 1; i >= 0; i-- {
		if f.events[i].Kind == kind {
			return f.events[i], true
		}
	}
	return plans.RunEvent{}, false
}

func alertKinds(f *buildFixture) []alertKind {
	var out []alertKind
	for _, a := range f.toldAlerts() {
		out = append(out, a.Kind)
	}
	return out
}

func countAlerts(f *buildFixture, kind alertKind) int {
	n := 0
	for _, k := range alertKinds(f) {
		if k == kind {
			n++
		}
	}
	return n
}

// diskTimers are the disk guard's rechecks (RunConfig.AfterFunc), fired by
// the test.
type diskTimers struct {
	mu  sync.Mutex
	fns []func()
}

func (d *diskTimers) after(_ time.Duration, fn func()) func() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	i := len(d.fns)
	d.fns = append(d.fns, fn)
	return func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		stopped := d.fns[i] != nil
		d.fns[i] = nil
		return stopped
	}
}

func (d *diskTimers) pending() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, fn := range d.fns {
		if fn != nil {
			n++
		}
	}
	return n
}

// fire runs the rechecks pending, as their time came, and waits for what
// they started.
func (d *diskTimers) fire(f *buildFixture) {
	d.mu.Lock()
	var due []func()
	for i, fn := range d.fns {
		if fn != nil {
			due = append(due, fn)
			d.fns[i] = nil
		}
	}
	d.mu.Unlock()
	for _, fn := range due {
		fn()
	}
	f.runs.Wait()
}

type diskFixture struct {
	*buildFixture
	disk   *fakeDisk
	timers *diskTimers
	// growth is the first runs' file.
	growth string
	more   func(*plans.RunConfig)
}

// newDiskFixture is a build fixture whose disk has free bytes free, with
// its first runs' file and the rechecks in the test's hands; more sets
// more of the RunConfig (nil: nothing).
func newDiskFixture(t *testing.T, free uint64, more func(*plans.RunConfig)) *diskFixture {
	t.Helper()
	d := &diskFixture{disk: &fakeDisk{free: free}, timers: &diskTimers{}, growth: filepath.Join(t.TempDir(), plans.GrowthFileName), more: more}
	d.buildFixture = newBuildFixtureWith(t, plans.Settings{}, d.config)
	return d
}

func (d *diskFixture) config(c *plans.RunConfig) {
	c.FreeSpace = d.disk.FreeSpace
	c.BuildGrowth = d.growth
	c.AfterFunc = d.timers.after
	if d.more != nil {
		d.more(c)
	}
}

// restart is the engine starting again on the same plans and the same
// first runs' file: what it measured of the last runs is gone.
func (d *diskFixture) restart(t *testing.T) {
	t.Helper()
	d.runner = &fakeRunner{exits: map[string]func(provider.PrintExit){}}
	d.jobs = plans.NewJobTable()
	cfg := plans.RunConfig{
		Service:   d.svc,
		Settings:  d.runs.Settings(),
		Runner:    d.runner,
		Jobs:      d.jobs,
		MCP:       &provider.MCPServer{Command: "koecode", Args: []string{"mcp"}},
		Now:       func() time.Time { return d.clock() },
		SessionIn: d.sessionIn,
	}
	d.config(&cfg)
	var err error
	if d.runs, err = plans.NewRunService(cfg); err != nil {
		t.Fatal(err)
	}
	d.runs.ResumeAfterStart()
	d.runs.Wait()
}

// grow leaves n bytes more in agent j's build folder (a sparse file).
func grow(t *testing.T, j provider.PrintJob, n int64) {
	t.Helper()
	build, _ := envOf(j, "KOECODE_BUILD_DIR")
	if err := os.MkdirAll(build, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(build, "out-*.o")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := out.Truncate(n); err != nil {
		t.Fatal(err)
	}
}

// cutOff ends agent j without a report.
func (f *buildFixture) cutOff(t *testing.T, j provider.PrintJob) {
	t.Helper()
	f.exit(t, j.ID, provider.PrintExit{Failure: "cut off"})
}

// endAll ends every agent still running, cancelled.
func (f *buildFixture) endAll(t *testing.T) {
	t.Helper()
	for _, j := range f.running() {
		f.exit(t, j.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	}
}

// firstPlan runs the first builds of the steps of app and web, each in its
// own copy and leaving 10 GB, and aborts the plan: the next plan's agents
// of app and web start from 10 GB. It returns the copies' names.
func (d *diskFixture) firstPlan(t *testing.T) []string {
	t.Helper()
	newRepo(t, d.root, "app", "web")
	rec := d.start(t, d.launchableSteps(t, "Primero", "app", "web").Plan.ID)
	steps := workSteps(rec)
	app, web := steps[0], steps[1]
	b := d.agent(t, app.Number)
	grow(t, b, 10*gb)
	d.cutOff(t, b)
	b = d.agent(t, web.Number)
	grow(t, b, 10*gb)
	d.cutOff(t, b)
	if _, err := d.runs.Abort(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	d.runs.Wait()
	d.endAll(t)
	run := rec.Plan.Run
	return []string{filepath.Base(run.ComponentWorktrees[app.ID]), filepath.Base(run.ComponentWorktrees[web.ID])}
}

// secondPlan launches a plan of app and web whose copies have the first
// plan's names.
func (d *diskFixture) secondPlan(t *testing.T, names []string) plans.Record {
	t.Helper()
	rec := d.start(t, d.launchableSteps(t, "Segundo", "app", "web").Plan.ID)
	run := rec.Plan.Run
	for i, s := range workSteps(rec) {
		if got := filepath.Base(run.ComponentWorktrees[s.ID]); got != names[i] {
			t.Fatalf("the second plan's copy %q, want the first plan's name %q", got, names[i])
		}
	}
	return rec
}

// Two copies never built: the first starts, the other waits for it, with
// no need shown, and the user is told once. The first one's end measures
// its growth: its next agent starts from it, and the other copy's first
// build may start next to it.
func TestDiskFirstBuildsStartOneAtATime(t *testing.T) {
	f := newDiskFixture(t, 100*gb, nil)
	newRepo(t, f.root, "app", "web")
	rec := f.start(t, f.launchableSteps(t, "Espera", "app", "web").Plan.ID)
	if n := len(f.running()); n != 1 {
		t.Fatalf("%d agents of two builds never measured, want 1", n)
	}
	rec = f.get(t, rec.Plan.ID)
	if rec.Plan.Status != koewire.PlanStatusRunning {
		t.Fatalf("plan %s while it waits for disk, want running", rec.Plan.Status)
	}
	wantReadyReason(t, &rec, koewire.PlanReadyReasonDisk)
	d := rec.Plan.Run.Disk
	if d == nil || d.Waiting == nil || !*d.Waiting || d.NeedBytes != nil || d.MinFreeBytes != 20*gb || d.FreeBytes != 100*gb {
		t.Fatalf("plan disk %+v, want waiting, with no need, 100 GB free and 20 kept", d)
	}
	ev, ok := runEvent(f.buildFixture, plans.RunDiskWait)
	if !ok {
		t.Fatalf("events %v, want disk_wait", f.eventKinds())
	}
	// The wait reaches no session, however long it lasts (plan_status
	// shows it).
	if line := plans.RunEventLine(&rec, ev); line != "" {
		t.Fatalf("the wait's line %q: it reaches no session", line)
	}
	f.runs.Pump(rec.Plan.ID)
	f.runs.Pump(rec.Plan.ID)
	if n := countAlerts(f.buildFixture, kindDiskWaiting); n != 1 {
		t.Fatalf("%d disk_waiting alerts, want 1", n)
	}

	b := f.running()[0]
	grow(t, b, 10*gb)
	f.cutOff(t, b)
	if n := len(f.running()); n != 2 {
		t.Fatalf("%d agents once the first build was measured, want 2: its next agent and the other's first", n)
	}
	d = f.get(t, rec.Plan.ID).Plan.Run.Disk
	if d.Waiting != nil || d.NeedBytes != nil {
		t.Fatalf("still waiting: %+v", d)
	}
	if d.UsedBytes < 10*gb || d.MeasuredAt == nil {
		t.Fatalf("plan's use %d (measured %v), want its 10 GB build counted", d.UsedBytes, d.MeasuredAt)
	}
}

// An agent's need is what the last run of its role left in its worktree,
// with nothing added: with 36 GB free and 20 kept, an agent after a run
// that grew 10 GB starts, one after a run that grew 3 GB starts from 3, and
// one after a run that grew 17 GB pauses the plan, with that figure. The
// runs are those of the steps of a plan, one after the other in its
// worktree.
func TestDiskNeedIsTheLastRunsGrowth(t *testing.T) {
	f := newDiskFixture(t, 36*gb, nil)
	newRepo(t, f.root, "app")
	rec := f.start(t, f.stepPlan(t, many(4)).Plan.ID)
	for i, growth := range []int64{10 * gb, 3 * gb} {
		n := int64(i + 1)
		grow(t, f.agent(t, n), growth)
		f.closes(t, n)
		if n := len(f.running()); n != 1 {
			t.Fatalf("run %d grew %d: %d agents, want the next step's", i+1, growth, n)
		}
		if d := f.get(t, rec.Plan.ID).Plan.Run.Disk; d.Waiting != nil || d.NeedBytes != nil {
			t.Fatalf("run %d: plan disk %+v", i+1, d)
		}
	}
	grow(t, f.agent(t, 3), 17*gb)
	f.closes(t, 3)
	if n := len(f.running()); n != 0 {
		t.Fatalf("%d agents after a build of 17 GB with 16 GB over the reserve, want none", n)
	}
	rec = f.get(t, rec.Plan.ID)
	if rec.Plan.Status != koewire.PlanStatusPaused {
		t.Fatalf("plan %s, want paused", rec.Plan.Status)
	}
	if d := rec.Plan.Run.Disk; d == nil || d.NeedBytes == nil || *d.NeedBytes != 17*gb || d.FreeBytes != 36*gb {
		t.Fatalf("plan disk %+v, want a need of 17 GB", d)
	}
	// When it paused is saved with the plan: the engine's alert of the
	// pause carries it in its id.
	if rec.DiskPausedAt != f.clock().UnixMilli() {
		t.Fatalf("paused for disk at %d, want %d", rec.DiskPausedAt, f.clock().UnixMilli())
	}
	if k := alertKinds(f.buildFixture); len(k) == 0 || k[len(k)-1] != kindDiskPaused {
		t.Fatalf("alerts %v, want disk_paused", k)
	}
	ev, _ := runEvent(f.buildFixture, plans.RunLowDisk)
	if line := plans.RunEventLine(&rec, ev); !strings.Contains(line, "about 17.0 GB") || !strings.Contains(line, "resume_plan") {
		t.Fatalf("the owner's line %q", line)
	}
}

// A plan that waits for an agent of another plan is checked again every
// minute: space freed meanwhile starts its agent, though no agent ended.
func TestDiskWaitIsCheckedAgain(t *testing.T) {
	f := newDiskFixture(t, 100*gb, nil)
	names := f.firstPlan(t)
	f.disk.set(35 * gb)
	rec := f.secondPlan(t, names)
	if n := len(f.running()); n != 1 {
		t.Fatalf("%d agents with 15 GB over the reserve and two builds of 10, want 1", n)
	}
	d := f.get(t, rec.Plan.ID).Plan.Run.Disk
	if d == nil || d.Waiting == nil || d.NeedBytes == nil || *d.NeedBytes != 10*gb {
		t.Fatalf("plan disk %+v, want waiting for 10 GB, the first plan's first build", d)
	}
	if f.timers.pending() == 0 {
		t.Fatal("nothing checks the disk again while the plan waits")
	}

	// The user frees space; no agent ends.
	f.disk.set(50 * gb)
	f.timers.fire(f.buildFixture)
	if n := len(f.running()); n != 2 {
		t.Fatalf("%d agents once 30 GB are over the reserve, want 2", n)
	}
	if d := f.get(t, rec.Plan.ID).Plan.Run.Disk; d.Waiting != nil || d.NeedBytes != nil {
		t.Fatalf("still waiting: %+v", d)
	}
}

// A running agent counts what it may still write: its need less what it
// has written, measured at most once a minute.
func TestDiskCountsWhatRunningAgentsWrote(t *testing.T) {
	f := newDiskFixture(t, 100*gb, nil)
	names := f.firstPlan(t)
	f.disk.set(35 * gb)
	rec := f.secondPlan(t, names)
	if n := len(f.running()); n != 1 {
		t.Fatalf("%d agents, want 1", n)
	}
	app := f.agent(t, workSteps(rec)[0].Number)
	grow(t, app, 4*gb)
	f.timers.fire(f.buildFixture)
	if n := len(f.running()); n != 1 {
		t.Fatalf("%d agents with 6 GB still to write and 10 to start, want 1", n)
	}
	grow(t, app, 4*gb)
	f.timers.fire(f.buildFixture)
	if n := len(f.running()); n != 1 {
		t.Fatalf("%d agents: what it wrote was measured again within the minute", n)
	}
	f.advance(time.Minute)
	f.timers.fire(f.buildFixture)
	if n := len(f.running()); n != 2 {
		t.Fatalf("%d agents once 8 of its 10 GB are written, want 2", n)
	}
}

// Plans on different disks do not hold each other back: a build never
// measured waits only for another one on its own disk. The plans are of
// two projects, each with a repository of its own: plans of one project
// run at the same time only in separate folders, and a plan of steps works
// in its project's whole folder.
func TestDiskOtherDisksDoNotHoldBack(t *testing.T) {
	byPlan := func(path string) (string, error) {
		for _, part := range strings.Split(path, string(filepath.Separator)) {
			if strings.HasPrefix(part, "plan-") {
				return part, nil
			}
		}
		return "", fmt.Errorf("no plan in %s", path)
	}
	for _, c := range []struct {
		name   string
		volume func(string) (string, error)
		want   int
	}{{"one disk", nil, 1}, {"a disk per plan", byPlan, 2}} {
		t.Run(c.name, func(t *testing.T) {
			rootA, rootB := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
			newRepo(t, rootA, "app")
			newRepo(t, rootB, "lib")
			var svc *plans.Service
			f := newDiskFixture(t, 100*gb, func(cfg *plans.RunConfig) {
				cfg.Volume = c.volume
				var err error
				svc, err = plans.NewService(plans.ServiceDeps{Store: cfg.Service.Store(), Projects: fakeProjects{
					projA: {ID: projA, Name: "Alpha", RootDirectory: &rootA},
					projB: {ID: projB, Name: "Beta", RootDirectory: &rootB},
				}})
				if err != nil {
					t.Fatal(err)
				}
				cfg.Service = svc
			})
			// The first plan of projA and the second of projB: the folders
			// of plans of the same number would have the same name.
			for _, project := range []string{projA, projB, projB} {
				rec, _, err := svc.CreatePlan(f.user, project, plans.PlanFields{Title: str("Build"), Goal: str("Build it."),
					Steps: []plans.StepInput{{Title: "Build", Brief: "Build it."}}})
				if err != nil {
					t.Fatal(err)
				}
				if rec.Plan.Number == 2 || project == projA {
					f.start(t, rec.Plan.ID)
				}
			}
			if n := len(f.running()); n != c.want {
				t.Fatalf("%d agents of two first builds, want %d", n, c.want)
			}
		})
	}
}

// The first run of a role in a worktree is what the next plan's worktree
// of that name starts from: a later run, also after an engine restart, does
// not replace it.
func TestDiskFirstRunIsKeptAcrossPlans(t *testing.T) {
	f := newDiskFixture(t, 100*gb, nil)
	newRepo(t, f.root, "app")
	rec := f.start(t, f.stepPlan(t, many(3)).Plan.ID)
	grow(t, f.agent(t, 1), 10*gb)
	f.closes(t, 1)
	grow(t, f.agent(t, 2), 3*gb)
	f.restart(t)
	grow(t, f.agent(t, 2), 2*gb)
	f.closes(t, 2)

	data, err := os.ReadFile(f.growth)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Entries []struct {
			Worktree string `json:"worktree"`
			Role     string `json:"role"`
			Bytes    uint64 `json:"bytes"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	name := filepath.Base(rec.Plan.Run.Worktrees[0].Path)
	i := slices.IndexFunc(file.Entries, func(e struct {
		Worktree string `json:"worktree"`
		Role     string `json:"role"`
		Bytes    uint64 `json:"bytes"`
	}) bool {
		return e.Worktree == name && e.Role == string(plans.AgentWorker)
	})
	if i < 0 || file.Entries[i].Bytes != 10*gb || len(file.Entries) != 1 {
		t.Fatalf("first runs %s, want the worker's 10 GB of %s alone", data, name)
	}
}
