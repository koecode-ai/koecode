// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The agents of the plans of the serve tests as fakeclaude plays them: each
// case picks the agent by its brief («Do step #n «title»»).

// stepDone writes file (relative to the agent's working copy) with text
// and closes the step with a whole handoff.
func stepDone(out, file, text string) script.PrintScript {
	return script.PrintScript{Steps: []script.PrintStep{
		{Write: &script.PrintWrite{Path: "{{cwd}}/" + file, Text: text}},
		{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{
			{Name: "finish_step", Arguments: map[string]any{"outcome": "done", "done": "Hecho: " + file,
				"deviations": "Ninguna.", "doubts": "Ninguna.", "next": "Nada."}},
		}}},
	}}
}

// stepAsks stops the step with a question for the plan's owner.
func stepAsks(out, question string) script.PrintStep {
	return script.PrintStep{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{
		{Name: "finish_step", Arguments: map[string]any{"outcome": "question", "reason": question}},
	}}}
}

// reviewed closes a review step with its verdict on a contract of one
// criterion: met or not, with evidence, and its blocking findings.
func reviewed(out string, met bool, evidence string, blocking ...string) script.PrintScript {
	findings := []any{}
	for _, f := range blocking {
		findings = append(findings, map[string]any{"kind": "blocking", "text": f})
	}
	return script.PrintScript{Steps: []script.PrintStep{
		{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{
			{Name: "finish_step", Arguments: map[string]any{"outcome": "done", "verdict": map[string]any{
				"criteria": []any{map[string]any{"criterion": 1, "met": met, "evidence": evidence}}, "findings": findings}}},
		}}},
	}}
}

// gitIn runs git in dir with a test identity.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// planRepo makes a repository at dir on main with a README in each folder,
// and an identity shared by its worktrees even on a CI host without one.
func planRepo(t *testing.T, dir string, folders ...string) {
	t.Helper()
	for _, f := range append([]string{"."}, folders...) {
		if err := os.MkdirAll(filepath.Join(dir, f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f, "README.md"), []byte(f+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "config", "user.name", "KoeCode Test")
	gitIn(t, dir, "config", "user.email", "test@koecode.invalid")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")
}

// logAgentCalls logs, when the test fails, the agents' MCP calls recorded
// in out and their answers.
func logAgentCalls(t *testing.T, out string) {
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		for _, x := range readExchanges(t, out) {
			if x.Tool != "" {
				head, _, _ := strings.Cut(x.Prompt, "\n")
				t.Logf("%s (%s): %s %s", x.Tool, head, x.Result, x.Failure)
			}
		}
	})
}

// planRunEnv keeps the worktrees under the test's folder and runs the
// agents with fakeclaude and sc.
func planRunEnv(t *testing.T, data, worktrees string, sc script.Script) func(*serveHooks) {
	t.Helper()
	// The disk check off: a test machine may have less free space than a build needs.
	settings, _ := json.Marshal(plans.Settings{WorktreeRoot: worktrees, AgentTimeoutMinutes: 15, MinFreeDiskGB: -1})
	if err := os.MkdirAll(filepath.Join(data, plans.DirName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, plans.DirName, plans.SettingsFileName), settings, 0o600); err != nil {
		t.Fatal(err)
	}
	printScript := filepath.Join(t.TempDir(), "agents.json")
	if err := sc.Write(printScript); err != nil {
		t.Fatal(err)
	}
	exe := script.Build(t)
	return func(h *serveHooks) {
		h.printExecutable = exe
		h.printShell = "/bin/sh"
		h.printEnv = []string{script.EnvScript + "=" + printScript}
	}
}

func planOf(t *testing.T, c *testclient.KoeWire, planID string) koewire.Plan {
	t.Helper()
	return rpctest.Decode[koewire.PlanGetResult](t, c.Call(koewire.MethodPlanGet, &koewire.PlanGetParams{PlanID: planID})).Plan
}

// stepPlanOf makes, with the engine's plans service, the user's plan
// «Motor» of a new project «Proyecto» at root, made of steps; c reads it. No KoeWire method writes steps.
func stepPlanOf(t *testing.T, r *serveRun, c *testclient.KoeWire, root string, steps []plans.StepInput) koewire.Plan {
	t.Helper()
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	rec, _, err := r.engine.planSvc.CreatePlan(plans.Actor{Kind: plans.ActorUser}, proj.ID,
		plans.PlanFields{Title: ptr("Motor"), Goal: ptr("El motor nuevo."), Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	return planOf(t, c, rec.Plan.ID)
}

// stepByNumber is the plan's step with that number.
func stepByNumber(t *testing.T, plan koewire.Plan, n int64) koewire.PlanStep {
	t.Helper()
	for _, s := range plan.Steps {
		if s.Number == n {
			return s
		}
	}
	t.Fatalf("no step #%d in %s", n, jsonOf(plan.Steps))
	return koewire.PlanStep{}
}

// waitPlanStatus waits for the plan to reach want, failing early when it
// stops on another settled status.
func waitPlanStatus(t *testing.T, c *testclient.KoeWire, planID string, want koewire.PlanStatus, within time.Duration) koewire.Plan {
	t.Helper()
	var plan koewire.Plan
	deadline := time.Now().Add(within)
	for {
		plan = planOf(t, c, planID)
		if plan.Status == want {
			return plan
		}
		if plan.Status == koewire.PlanStatusNeedsAttention || time.Now().After(deadline) {
			b, _ := json.MarshalIndent(plan, "", "  ")
			t.Fatalf("plan %s, want %s:\n%s", plan.Status, want, b)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A plan of steps run unattended by `claude -p` agents (fakeclaude): two
// steps in parallel, each in a lane of its own of the same repository, then
// a step with a contract whose work a review step judges. The first review
// finds what is missing, the engine adds a correction and its review, and
// that review passes. The plan ends completed, is integrated into main with
// a fast-forward and its worktrees, lanes and branch go — in under 2
// minutes.
func TestServePlanRunUnattended(t *testing.T) {
	t.Parallel()
	began := time.Now()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	worktrees := filepath.Join(dir, "worktrees")
	data := t.TempDir()
	planRepo(t, repo, "a", "b")
	out := filepath.Join(dir, "agents-mcp.jsonl")
	logAgentCalls(t, out)
	// A brief no case expects fails the run, so the test sees it.
	sc := script.Script{PrintMode: &script.PrintScript{
		IsError: true, Result: "fakeclaude: no case for this brief", Exit: 1,
		Cases: []script.PrintCase{
			{When: []string{"Do step #2 «Uno»"}, Script: stepDone(out, "a/uno.txt", "uno\n")},
			{When: []string{"Do step #3 «Dos»"}, Script: stepDone(out, "b/dos.txt", "dos\n")},
			{When: []string{"Do step #5 «Escribir»"}, Script: stepDone(out, "a/tres.txt", "v1\n")},
			{When: []string{"Your step is a CORRECTION", "Falta el caso vacío"}, Script: stepDone(out, "a/tres.txt", "v2\n")},
			{When: []string{"You are the reviewer", "This is the review of a CORRECTION"},
				Script: reviewed(out, true, "cat a/tres.txt: trata el caso vacío.")},
			{When: []string{"You are the reviewer"},
				Script: reviewed(out, false, "cat a/tres.txt: no trata el caso vacío.", "Falta el caso vacío: a/tres.txt no lo trata.")},
		},
	}}
	r := startServeAt(t, data, repo, script.Script{}, planRunEnv(t, data, worktrees, sc))
	c := r.dialKoeWire(t)
	plan := stepPlanOf(t, r, c, repo, []plans.StepInput{
		{Title: "Construir", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "Uno", Workspace: true, Brief: "Escribe a/uno.txt."},
			{Title: "Dos", Workspace: true, Brief: "Escribe b/dos.txt."},
		}},
		{Title: "Tres", Contract: &koewire.PlanContract{Criteria: []koewire.PlanCriterion{{Text: "a/tres.txt trata el caso vacío.", Check: "cat a/tres.txt"}}},
			Steps: []plans.StepInput{
				{Title: "Escribir", Brief: "Escribe a/tres.txt."},
				{Title: "Revisión", Kind: koewire.PlanStepKindReview, Brief: "Juzga a/tres.txt contra el contrato."},
			}},
	})
	started := rpctest.Decode[koewire.PlanStartResult](t, c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
	branch := started.Branch
	if !strings.HasPrefix(branch, "plan/1-") {
		t.Fatalf("plan branch %q", branch)
	}

	plan = waitPlanStatus(t, c, plan.ID, koewire.PlanStatusCompleted, 100*time.Second)
	run := plan.Run
	if run == nil || len(run.Lanes) != 2 {
		t.Fatalf("two steps in parallel in one repo, want a lane each: %+v", run)
	}
	// The review loop: two reviews, and between them the one correction
	// the engine added for the first one's blocking finding.
	var reviews, corrections int
	for _, s := range plan.Steps {
		switch {
		case s.Kind == koewire.PlanStepKindReview:
			reviews++
		case s.Auto:
			corrections++
		}
		if s.Mode != koewire.PlanStepModeParallel && (s.FinishedAt == nil || s.SkippedAt != nil) {
			t.Errorf("step #%d «%s» not done: %s", s.Number, s.Title, jsonOf(s))
		}
	}
	if reviews != 2 || corrections != 1 {
		t.Errorf("%d reviews and %d corrections, want 2 and 1: %s", reviews, corrections, jsonOf(plan.Steps))
	}

	// The plan branch holds every step's work, merged from the lanes, each
	// step's commit naming it.
	planWT := run.Worktrees[0].Path
	for _, f := range []string{"a/uno.txt", "b/dos.txt", "a/tres.txt"} {
		gitIn(t, planWT, "cat-file", "-e", branch+":"+f)
	}
	if got := gitIn(t, planWT, "show", branch+":a/tres.txt"); got != "v2" {
		t.Errorf("a/tres.txt on the plan branch %q", got)
	}
	log := gitIn(t, planWT, "log", "--format=%s", branch)
	for _, want := range []string{"Plan 1 " + "#2: Uno", "Plan 1 " + "#3: Dos", "Plan 1 " + "#5: Escribir"} {
		if !strings.Contains(log, want) {
			t.Errorf("plan branch log lacks %q:\n%s", want, log)
		}
	}
	// Nothing touched the user's checkout until integrate.
	if head := gitIn(t, repo, "rev-parse", "--abbrev-ref", "HEAD"); head != "main" || gitIn(t, repo, "log", "--format=%s", "main") != "init" {
		t.Fatalf("the user's checkout moved before integrate: %s", gitIn(t, repo, "log", "--oneline", "main"))
	}

	// integrate: main fast-forwards to the plan branch; merged, the
	// worktrees, lanes and branch go. The steps in parallel were reviewed by
	// nobody: the user accepts that.
	rpctest.Decode[koewire.PlanIntegrateResult](t, c.Call(koewire.MethodPlanIntegrate, &koewire.PlanIntegrateParams{PlanID: plan.ID, AcceptUnreviewed: ptr(true)}))
	waitPlanStatus(t, c, plan.ID, koewire.PlanStatusMerged, 30*time.Second)
	for _, f := range []string{"a/uno.txt", "b/dos.txt", "a/tres.txt"} {
		if _, err := os.Stat(filepath.Join(repo, f)); err != nil {
			t.Errorf("integrated checkout lacks %s: %v", f, err)
		}
	}
	testutil.Eventually(t, "the plan's worktrees and branch removed", 20*time.Second, func() bool {
		return gitIn(t, repo, "branch", "--list", branch) == "" && strings.Count(gitIn(t, repo, "worktree", "list", "--porcelain"), "worktree ") == 1
	})

	if took := time.Since(began); took > 2*time.Minute {
		t.Errorf("the plan run took %s, it should take under 2 min", took)
	} else {
		t.Logf("the plan run took %s", took.Round(time.Millisecond))
	}
}

// The engine stops while the agent of a step is at work. Its shutdown stops
// the agent, and neither closes the step nor spends its relaunch; the next
// start gives the step one agent again, told it is not the first, which
// carries on from what the first left in the working copy, and the plan
// completes with the work of both.
func TestServePlanRunRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	worktrees := filepath.Join(dir, "worktrees")
	data := t.TempDir()
	planRepo(t, repo)
	out := filepath.Join(dir, "agents-mcp.jsonl")
	logAgentCalls(t, out)
	marker := filepath.Join(dir, "first-agent-working")
	sc := script.Script{PrintMode: &script.PrintScript{
		IsError: true, Result: "fakeclaude: no case for this brief", Exit: 1,
		Cases: []script.PrintCase{
			{When: []string{"Do step #1 «Uno»", "You are not the first agent of this step"}, Script: stepDone(out, "fin.txt", "fin\n")},
			{When: []string{"Do step #1 «Uno»"}, Script: script.PrintScript{Steps: []script.PrintStep{
				{Write: &script.PrintWrite{Path: "{{cwd}}/mitad.txt", Text: "a medias\n"}},
				{Write: &script.PrintWrite{Path: marker, Text: "{{pid}}\n"}},
				{SleepMS: 120_000},
			}}},
		},
	}}
	edit := planRunEnv(t, data, worktrees, sc)
	r := startServeAt(t, data, repo, script.Script{}, edit)
	c := r.dialKoeWire(t)
	plan := stepPlanOf(t, r, c, repo, []plans.StepInput{{Title: "Uno", Brief: "Escribe mitad.txt y fin.txt."}})
	rpctest.Decode[koewire.PlanStartResult](t, c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
	testutil.Eventually(t, "the first agent at work", 30*time.Second, func() bool {
		_, err := os.Stat(marker)
		return err == nil
	})

	r.stopServe(t)
	// A run service that took the agent's end as its own would close the
	// step or spend its relaunch in the background, after serve returned:
	// give it the time before reading the plan.
	time.Sleep(time.Second)
	// The agent did not outlive the engine.
	b, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("marker %q", b)
	}
	testutil.Eventually(t, "the first agent stopped with the engine", 10*time.Second, func() bool {
		return !platform.ProcessExists(pid)
	})
	// The shutdown left the step at work: not closed, not stopped, its
	// relaunch unspent.
	if s := stepByNumber(t, readPlanRecord(t, data, plan.ID), 1); s.StartedAt == nil || s.FinishedAt != nil || s.Stop != nil || s.Relaunched != nil {
		t.Fatalf("the shutdown closed or stopped the step: %s", jsonOf(s))
	}

	r = startServeAt(t, data, repo, script.Script{}, edit)
	c = r.dialKoeWire(t)
	plan = waitPlanStatus(t, c, plan.ID, koewire.PlanStatusCompleted, 60*time.Second)
	if s := stepByNumber(t, plan, 1); s.Relaunched != nil {
		t.Errorf("the restart spent the step's relaunch: %s", jsonOf(s))
	}
	wt := plan.Run.Worktrees[0].Path
	for _, f := range []string{"mitad.txt", "fin.txt"} {
		gitIn(t, wt, "cat-file", "-e", "HEAD:"+f)
	}
}

// readPlanRecord reads a plan from the engine's store on disk (the engine
// stopped).
func readPlanRecord(t *testing.T, data, planID string) koewire.Plan {
	t.Helper()
	s, err := plans.Open(plans.Config{Dir: filepath.Join(data, plans.DirName)})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := s.Get(planID)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Plan
}

func jsonOf(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

// The load guard through serve's wiring: with the machine read as busy, a
// started plan launches no agent and records that its agents wait for the
// load; once the reading is idle again, the guard's recheck starts the
// step's agent. The other serve tests read an idle machine (idleMachine).
func TestServePlanWaitsForTheMachinesLoad(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	worktrees := filepath.Join(dir, "worktrees")
	data := t.TempDir()
	planRepo(t, repo)
	marker := filepath.Join(dir, "agent-started")
	sc := script.Script{PrintMode: &script.PrintScript{
		IsError: true, Result: "fakeclaude: no case for this brief", Exit: 1,
		Cases: []script.PrintCase{
			{When: []string{"Do step #1 «Uno»"}, Script: script.PrintScript{Steps: []script.PrintStep{
				{Write: &script.PrintWrite{Path: marker, Text: "{{pid}}\n"}},
				{SleepMS: 120_000},
			}}},
		},
	}}
	var busy atomic.Bool
	busy.Store(true)
	env := planRunEnv(t, data, worktrees, sc)
	r := startServeAt(t, data, repo, script.Script{}, func(h *serveHooks) {
		env(h)
		h.readLoad = func() platform.MachineLoad {
			if busy.Load() {
				return platform.MachineLoad{LoadPerCore: 5, LoadOK: true, CPUBusy: 1, CPUOK: true, PortsOK: true, PortsTotal: 16384}
			}
			return idleMachine()
		}
	})
	c := r.dialKoeWire(t)
	plan := stepPlanOf(t, r, c, repo, []plans.StepInput{{Title: "Uno", Brief: "Haz el trabajo."}})
	rpctest.Decode[koewire.PlanStartResult](t, c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
	testutil.Eventually(t, "the plan waiting for the load", 10*time.Second, func() bool {
		return slices.ContainsFunc(r.engine.runs.RecentEvents(plan.ID), func(e plans.RecentEvent) bool { return e.Kind == plans.RunLoadWait })
	})
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("an agent started on a busy machine")
	}

	busy.Store(false)
	testutil.Eventually(t, "the agent once the load is back", 45*time.Second, func() bool {
		_, err := os.Stat(marker)
		return err == nil
	})
}
func ptr[T any](v T) *T { return &v }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// readExchanges are the MCP exchanges fakeclaude recorded in path.
func readExchanges(t *testing.T, path string) []script.MCPExchange {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	defer f.Close()
	var out []script.MCPExchange
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var x script.MCPExchange
		if json.Unmarshal(sc.Bytes(), &x) == nil {
			out = append(out, x)
		}
	}
	return out
}
