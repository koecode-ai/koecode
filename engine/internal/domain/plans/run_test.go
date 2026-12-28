// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// Start of a plan on temporary repositories.

// gitT runs git in dir for a test.
func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newRepo makes a repository at dir on main with one commit holding a
// file in each of folders.
func newRepo(t *testing.T, dir string, folders ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "init", "-q", "-b", "main")
	for _, f := range append([]string{"."}, folders...) {
		if err := os.MkdirAll(filepath.Join(dir, f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f, "README.md"), []byte(f+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "init")
}

type runFixture struct {
	*svcFixture
	runs      *plans.RunService
	worktrees string
	started   []string
}

func newRunFixture(t *testing.T) *runFixture {
	t.Helper()
	f := &runFixture{svcFixture: newService(t), worktrees: t.TempDir()}
	var err error
	f.runs, err = plans.NewRunService(plans.RunConfig{
		Service:  f.svc,
		Settings: plans.Settings{WorktreeRoot: f.worktrees},
		Started:  func(id string) { f.started = append(f.started, id) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// launchableSteps makes a plan of steps titled title that can be launched,
// with a step of work per folder of the project (relative to its root),
// the plan of the tests of what any plan has: for one folder a step that
// works in the plan's worktree; for several, a parallel step holding one
// step per folder, each in a working copy of its own. Their agents work at
// the root of their copy. workSteps are those steps.
func (f *runFixture) launchableSteps(t *testing.T, title string, folders ...string) plans.Record {
	t.Helper()
	work := func(i int) plans.StepInput {
		name := filepath.Base(folders[i])
		if name == "." {
			name = "root"
		}
		if slices.Contains(folders[:i], folders[i]) {
			name += "-" + strconv.Itoa(i)
		}
		return plans.StepInput{Title: "Step " + name, Brief: "Change " + folders[i] + "."}
	}
	var steps []plans.StepInput
	switch len(folders) {
	case 0:
		t.Fatal("a plan of steps needs a step")
	case 1:
		steps = []plans.StepInput{work(0)}
	default:
		parallel := plans.StepInput{Title: "Folders", Mode: koewire.PlanStepModeParallel}
		for i := range folders {
			s := work(i)
			s.Workspace = true
			parallel.Steps = append(parallel.Steps, s)
		}
		steps = []plans.StepInput{parallel}
	}
	rec, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str(title), Goal: str("Change the folders."), Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// workSteps are the steps of work of a plan of launchableSteps, one per
// folder, in their order.
func workSteps(rec plans.Record) []koewire.PlanStep {
	var out []koewire.PlanStep
	for _, s := range rec.Plan.Steps {
		if s.Mode != koewire.PlanStepModeParallel {
			out = append(out, s)
		}
	}
	return out
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func worktreeCount(t *testing.T, repo string) int {
	t.Helper()
	return strings.Count(gitT(t, repo, "worktree", "list", "--porcelain"), "worktree ")
}

func TestSettings(t *testing.T) {
	var s plans.Settings
	if s.MaxAgentsPerProject() != 3 || s.MaxAgentsTotal() != 6 || s.AgentTimeoutMinutesFor(nil) != 60 {
		t.Fatalf("defaults: %d %d %d", s.MaxAgentsPerProject(), s.MaxAgentsTotal(), s.AgentTimeoutMinutesFor(nil))
	}
	s = plans.Settings{AgentsPerProject: 9, AgentsTotal: -4, AgentTimeoutMinutes: 5}
	if s.MaxAgentsPerProject() != 6 || s.MaxAgentsTotal() != 1 || s.AgentTimeoutMinutesFor(nil) != 15 {
		t.Fatalf("clamped: %d %d %d", s.MaxAgentsPerProject(), s.MaxAgentsTotal(), s.AgentTimeoutMinutesFor(nil))
	}
	s = plans.Settings{AgentTimeoutMinutes: 9999}
	if s.AgentTimeoutMinutesFor(nil) != 720 {
		t.Fatal("timeout not clamped to 12 h")
	}
	own := int64(30)
	if s.AgentTimeoutMinutesFor(&koewire.Plan{AgentTimeoutMinutes: &own}) != 30 || s.AgentTimeoutFor(&koewire.Plan{AgentTimeoutMinutes: &own}).Minutes() != 30 {
		t.Fatal("the plan's own limit")
	}
	home, _ := os.UserHomeDir()
	for root, want := range map[string]string{
		"":                        filepath.Join(home, "KoeCode/Worktrees"),
		"relative/dir":            filepath.Join(home, "KoeCode/Worktrees"),
		"~/WT":                    filepath.Join(home, "WT"),
		testutil.Path("/srv/wt/"): testutil.Path("/srv/wt"),
	} {
		if got := (plans.Settings{WorktreeRoot: root}).Worktrees(); got != want {
			t.Errorf("Worktrees(%q) = %q, want %q", root, got, want)
		}
	}

	dir := t.TempDir()
	if s, _, err := plans.LoadSettings(dir); err != nil || s != (plans.Settings{}) {
		t.Fatalf("missing file: %+v %v", s, err)
	}
	wt, _ := json.Marshal(testutil.Path("/wt"))
	if err := os.WriteFile(filepath.Join(dir, plans.SettingsFileName), []byte(`{"agents_per_project":2,"agents_total":4,"agent_timeout_minutes":90,"worktree_root":`+string(wt)+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _, err := plans.LoadSettings(dir)
	if err != nil || s.MaxAgentsPerProject() != 2 || s.MaxAgentsTotal() != 4 || s.AgentTimeoutMinutesFor(nil) != 90 || s.Worktrees() != testutil.Path("/wt") {
		t.Fatalf("file: %+v %v", s, err)
	}
	if err := os.WriteFile(filepath.Join(dir, plans.SettingsFileName), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, recovered, err := plans.LoadSettings(dir); err != nil || recovered == "" || s != (plans.Settings{}) {
		t.Fatalf("corrupt file: %+v %q %v", s, recovered, err)
	}
}

func TestSlugAndBranchCandidates(t *testing.T) {
	for in, want := range map[string]string{
		"Weather API v2: sincronización":     "weather-api-v2-sincronizacion",
		"  Añadir   la sección de PAGOS ya!": "anadir-la-seccion-de-pagos",
		"¿?":                                 "",
	} {
		if got := plans.Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
	got := plans.BranchCandidates("plan/1-x", "abcd1234")
	if len(got) != 21 || got[0] != "plan/1-x" || got[1] != "plan/1-x-abcd1234" || got[2] != "plan/1-x-abcd1234-2" || got[20] != "plan/1-x-abcd1234-20" {
		t.Fatalf("candidates: %v", got)
	}
}

// A worktree of the project's repository on the plan's branch, a lane for
// each step with a working copy of its own, branched from the plan branch
// and merged into that worktree, the build folder; the user's checkout as
// it was.
func TestStartCreatesWorktreesAndLanes(t *testing.T) {
	f := newRunFixture(t)
	newRepo(t, f.root, "app")
	userHead, userStatus := gitT(t, f.root, "rev-parse", "HEAD"), gitT(t, f.root, "status", "--porcelain")

	rec := f.launchableSteps(t, "Weather API v2: sincronización", "app", "web")
	res, err := f.runs.Start(rec.Plan.ID, f.user)
	if err != nil {
		t.Fatal(err)
	}
	p := res.Record.Plan
	if p.Status != koewire.PlanStatusRunning || p.StartedAt == nil || p.Run == nil || res.Warning != "" {
		t.Fatalf("plan: %s %v %v %q", p.Status, p.StartedAt, p.Run, res.Warning)
	}
	if !slices.Equal(f.started, []string{rec.Plan.ID}) {
		t.Fatalf("started: %v", f.started)
	}
	run := p.Run
	branch := "plan/" + num(p.Number) + "-weather-api-v2-sincronizacion"
	base := filepath.Join(f.worktrees, "plan-"+num(p.Number)+"-"+p.ID[:8])
	if run.Branch != branch || run.StartedBy == nil || *run.StartedBy != "s" || run.Owner == nil || *run.Owner != koewire.PlanOwnerKindSession {
		t.Fatalf("branch %q, started by %v, owner %v", run.Branch, run.StartedBy, run.Owner)
	}
	if run.BuildOutputRoot == nil || *run.BuildOutputRoot != filepath.Join(base, "build") || !isDir(*run.BuildOutputRoot) {
		t.Fatalf("build folder: %v", run.BuildOutputRoot)
	}
	root, _ := plans.GitToplevel(f.root)
	repoWT := filepath.Join(base, filepath.Base(root))
	if len(run.Worktrees) != 1 {
		t.Fatalf("worktrees: %+v", run.Worktrees)
	}
	if w := run.Worktrees[0]; w.BaseBranch == nil || *w.BaseBranch != "main" || w.Path != repoWT || plans.GitCurrentBranch(w.Path) != branch {
		t.Errorf("worktree %+v on %q, want %s", w, plans.GitCurrentBranch(w.Path), repoWT)
	}
	if run.ComponentWorktrees[p.ID] != repoWT {
		t.Errorf("the plan's own copy: %q", run.ComponentWorktrees[p.ID])
	}
	// Two steps with a working copy of their own: a lane each, branched
	// from the plan branch, merged into its worktree.
	if len(run.Lanes) != 2 {
		t.Fatalf("lanes: %+v", run.Lanes)
	}
	for _, s := range workSteps(res.Record) {
		i := slices.IndexFunc(run.Lanes, func(l koewire.PlanLane) bool { return l.ComponentID == s.ID })
		if i < 0 {
			t.Errorf("step #%d has no lane", s.Number)
			continue
		}
		l, slug := run.Lanes[i], "step-"+num(s.Number)
		if l.RepoRoot != root || l.IntegrationPath != repoWT || l.Branch != branch+"-"+slug ||
			l.Path != filepath.Join(base, filepath.Base(root)+"-"+slug) || plans.GitCurrentBranch(l.Path) != l.Branch {
			t.Errorf("lane of #%d: %+v", s.Number, l)
		}
		if run.ComponentWorktrees[s.ID] != l.Path || run.ComponentDirectories[s.ID] != l.Path {
			t.Errorf("step #%d: %q %q", s.Number, run.ComponentWorktrees[s.ID], run.ComponentDirectories[s.ID])
		}
	}
	// The user's checkout is untouched.
	if plans.GitCurrentBranch(f.root) != "main" || gitT(t, f.root, "rev-parse", "HEAD") != userHead || gitT(t, f.root, "status", "--porcelain") != userStatus {
		t.Error("the user's checkout changed")
	}
	// The stored plan is the one returned; a second start is refused.
	if got := f.get(t, rec.Plan.ID); got.Plan.Run == nil || got.Plan.Run.Branch != branch {
		t.Fatal("not saved")
	}
	_, err = f.runs.Start(rec.Plan.ID, f.user)
	wantErr(t, err, koewire.RPCErrorCodeConflict, "plan "+num(p.Number)+" is running; only a plan being defined can be started")
}

// A taken branch name takes the plan's id, then a number; a lane's
// branch taken counts too.
func TestStartBranchTaken(t *testing.T) {
	f := newRunFixture(t)
	newRepo(t, f.root, "app", "web")
	rec := f.launchableSteps(t, "Pagos", "app")
	branch := "plan/" + num(rec.Plan.Number) + "-pagos"
	gitT(t, f.root, "branch", branch)
	gitT(t, f.root, "branch", branch+"-"+rec.Plan.ID[:8])
	res, err := f.runs.Start(rec.Plan.ID, plans.Actor{Kind: plans.ActorUser})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Record.Plan.Run.Branch; got != branch+"-"+rec.Plan.ID[:8]+"-2" {
		t.Fatalf("branch %q", got)
	}
	if run := res.Record.Plan.Run; run.StartedBy != nil || run.Owner == nil || *run.Owner != koewire.PlanOwnerKindUser {
		t.Fatalf("a user's start is the user's, with no session: %v %v", run.StartedBy, run.Owner)
	}

	// Lanes: plan/<n>-<slug>-<lane> taken makes plan/<n>-<slug> taken.
	g := newRunFixture(t)
	newRepo(t, g.root, "app", "web")
	r := g.launchableSteps(t, "Lanes", "app", "web")
	lb := "plan/" + num(r.Plan.Number) + "-lanes"
	gitT(t, g.root, "branch", lb+"-step-"+num(workSteps(r)[1].Number))
	res, err = g.runs.Start(r.Plan.ID, g.user)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Record.Plan.Run.Branch; got != lb+"-"+r.Plan.ID[:8] {
		t.Fatalf("lane taken: branch %q", got)
	}
}

// A start that fails half-way removes what it created (worktrees,
// branches, the plan's folder); the plan stays being defined and a second
// start begins from scratch.
func TestStartUndoesHalfway(t *testing.T) {
	f := newRunFixture(t)
	newRepo(t, f.root)
	rec := f.launchableSteps(t, "Half", "a", "b")
	// The second step's copy cannot be made: the plan's worktree and the
	// first copy were.
	second := "-step-" + num(workSteps(rec)[1].Number)
	restore := plans.FailGit(t, func(_ string, args []string) bool {
		return len(args) > 2 && args[0] == "worktree" && args[1] == "add" && slices.ContainsFunc(args, func(a string) bool { return strings.HasSuffix(a, second) })
	})
	_, err := f.runs.Start(rec.Plan.ID, f.user)
	pe, ok := err.(*rpc.Error)
	if !ok || pe.Code != koewire.RPCErrorCodeConflict || !strings.HasPrefix(pe.Message, "could not create the plan's worktrees: git worktree add") {
		t.Fatalf("err = %#v", err)
	}
	branch := "plan/" + num(rec.Plan.Number) + "-half"
	base := filepath.Join(f.worktrees, "plan-"+num(rec.Plan.Number)+"-"+rec.Plan.ID[:8])
	branches := gitT(t, f.root, "branch", "--list", branch+"*")
	if branches != "" || worktreeCount(t, f.root) != 1 || isDir(base) {
		t.Fatalf("left behind: branches %q, worktrees %d, folder %v", branches, worktreeCount(t, f.root), isDir(base))
	}
	if got := f.get(t, rec.Plan.ID); got.Plan.Status != koewire.PlanStatusDrafting || got.Plan.Run != nil || f.runs.Starting(rec.Plan.ID) {
		t.Fatalf("plan: %s %v", got.Plan.Status, got.Plan.Run)
	}
	if len(f.started) != 0 {
		t.Fatal("told the scheduler")
	}

	// What an earlier start left without undoing (the engine stopped
	// half-way) does not stand in the way.
	root, _ := plans.GitToplevel(f.root)
	if err := os.MkdirAll(filepath.Join(base, filepath.Base(root)), 0o755); err != nil {
		t.Fatal(err)
	}
	restore()
	res, err := f.runs.Start(rec.Plan.ID, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if res.Record.Plan.Run.Branch != branch || len(res.Record.Plan.Run.Worktrees) != 1 || len(res.Record.Plan.Run.Lanes) != 2 {
		t.Fatalf("second start: %+v", res.Record.Plan.Run)
	}
}

// The plan must be launchable, with the text for the agent and the user's.
func TestStartRefusals(t *testing.T) {
	f := newRunFixture(t)
	newRepo(t, f.root, "app")

	// Its model's reasons: a plan of steps with a review that has no
	// contract to judge against.
	undefined := f.stepPlan(t, sampleSteps())
	_, err := f.runs.Start(undefined.Plan.ID, f.user)
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "plan "+num(undefined.Plan.Number)+" cannot be started: "+sampleStepsRefusal)

	// Folders overlapping those of a launched plan of the project.
	running := f.launchableSteps(t, "Running", "app")
	f.setStatus(t, running.Plan.ID, koewire.PlanStatusRunning)
	mine := f.launchableSteps(t, "Mine", ".")
	_, err = f.runs.Start(mine.Plan.ID, f.user)
	rootDir := folderkey.Resolved(f.root)
	wantErr(t, err, koewire.RPCErrorCodeConflict, "plan "+num(running.Plan.Number)+" «Running» (running) works in "+rootDir+
		". Plans of a project run at the same time only in separate folders: start plan "+num(mine.Plan.Number)+" when that one closes.")
	f.setStatus(t, running.Plan.ID, koewire.PlanStatusCompleted)

	// Not drafting.
	f.setStatus(t, mine.Plan.ID, koewire.PlanStatusPaused)
	_, err = f.runs.Start(mine.Plan.ID, f.user)
	wantErr(t, err, koewire.RPCErrorCodeConflict, "plan "+num(mine.Plan.Number)+" is paused; only a plan being defined can be started")
	f.setStatus(t, mine.Plan.ID, koewire.PlanStatusDrafting)

	// A completed plan not integrated in the same folders: a warning.
	res, err := f.runs.Start(mine.Plan.ID, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if want := "plan " + num(running.Plan.Number) + " «Running» is completed but not integrated and works in " + rootDir +
		". Integrating both plans may conflict: tell the user, and integrate that one first if they agree."; res.Warning != want {
		t.Fatalf("warning %q", res.Warning)
	}

	// A folder outside any repository.
	g := newRunFixture(t)
	loose := g.launchableSteps(t, "Loose", ".")
	_, err = g.runs.Start(loose.Plan.ID, g.user)
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "the folder of project 'Alpha' ("+g.root+") is not in a git repository: a plan made of steps works in one")
}

func num(n int64) string { return strconv.FormatInt(n, 10) }

// plan.start through the registry: the user's start (no session), its result,
// and a refusal's text as the rpc error.
func TestRegisterPlanStart(t *testing.T) {
	f := newRunFixture(t)
	newRepo(t, f.root, "app")
	reg := rpc.NewRegistry(nil)
	f.runs.Register(reg)
	wantRPCError(t, "not a uuid", dispatchRaw(t, reg, koewire.MethodPlanStart, koewire.PlanStartParams{PlanID: "1"}), koewire.RPCErrorCodeInvalidParams, "not a UUID")
	undefined := f.stepPlan(t, sampleSteps())
	wantRPCError(t, "not launchable", dispatchRaw(t, reg, koewire.MethodPlanStart, koewire.PlanStartParams{PlanID: undefined.Plan.ID}),
		koewire.RPCErrorCodeInvalidParams, "plan "+num(undefined.Plan.Number)+" cannot be started: "+sampleStepsRefusal)

	rec := f.launchableSteps(t, "Por KoeWire", "app")
	res := dispatch[koewire.PlanStartResult](t, reg, koewire.MethodPlanStart, koewire.PlanStartParams{PlanID: rec.Plan.ID})
	if res.Plan.ID != rec.Plan.ID || res.Plan.Status != koewire.PlanStatusRunning || res.Branch != "plan/"+num(rec.Plan.Number)+"-por-koewire" ||
		len(res.Worktrees) != 1 || res.Warning != nil {
		t.Fatalf("plan.start: %+v", res)
	}
	if run := f.get(t, rec.Plan.ID).Plan.Run; run.StartedBy != nil || run.Owner == nil || *run.Owner != koewire.PlanOwnerKindUser {
		t.Fatalf("a client's start is the user's, with no session: %v %v", run.StartedBy, run.Owner)
	}
}

func TestReadyStepAgentLimit(t *testing.T) {
	for _, tc := range []struct {
		settings plans.Settings
		want     koewire.PlanReadyReason
	}{
		{plans.Settings{AgentsPerProject: 1}, koewire.PlanReadyReasonProject},
		{plans.Settings{AgentsTotal: 1}, koewire.PlanReadyReasonTotal},
	} {
		t.Run(string(tc.want), func(t *testing.T) {
			f := newBuildFixture(t, tc.settings)
			newRepo(t, f.root, "app", "web")
			rec := f.launchableSteps(t, "Parallel", "app", "web")
			f.start(t, rec.Plan.ID)
			r := f.get(t, rec.Plan.ID)
			wantReadyReason(t, &r, tc.want)
		})
	}
}

func wantReadyReason(t *testing.T, r *plans.Record, want koewire.PlanReadyReason) {
	t.Helper()
	waiting := 0
	for _, s := range plans.Board(r).Steps {
		if s.ReadyReason != nil {
			waiting++
			if *s.ReadyReason != want {
				t.Errorf("step %d waits for %s", s.Number, *s.ReadyReason)
			}
		}
	}
	if waiting != 1 {
		t.Fatalf("want one waiting step, got %d", waiting)
	}
}
