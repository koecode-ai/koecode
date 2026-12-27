// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"

	mcptools "koecode.ai/engine/internal/mcp/tools"

	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// The plan agent helper's environment (TestHelperPlanAgent).
const (
	envAgentSocket = "KOECODE_TEST_AGENT_SOCKET"
	envAgentOut    = "KOECODE_TEST_AGENT_OUT"
	// envAgentGo is a file whose existence lets the helper go on to its
	// second part, on the connection it keeps open.
	envAgentGo = "KOECODE_TEST_AGENT_GO"
)

// agentStep is one thing the helper did and what the engine answered.
type agentStep struct {
	Step    string `json:"step"`
	IsError bool   `json:"is_error,omitempty"`
	Text    string `json:"text,omitempty"`
	Err     string `json:"err,omitempty"`
}

// TestHelperPlanAgent is not a test: started by a plan agent's process with
// envAgentSocket set, it calls the engine as an agent would through koecode
// mcp, and writes what each call got to envAgentOut (part 1) and, once
// envAgentGo exists, to envAgentOut.2 (part 2).
func TestHelperPlanAgent(t *testing.T) {
	sock := os.Getenv(envAgentSocket)
	if sock == "" {
		t.Skip("helper process only")
	}
	out := os.Getenv(envAgentOut)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	write := func(path string, steps []agentStep) {
		b, _ := json.Marshal(steps)
		_ = os.WriteFile(path+".tmp", b, 0o600)
		_ = os.Rename(path+".tmp", path)
	}
	var steps []agentStep
	c, err := client.Dial(ctx, client.Options{
		Socket: sock, DeviceName: "koecode mcp", AppVersion: "test",
	})
	if err != nil {
		write(out, []agentStep{{Step: "dial", Err: err.Error()}})
		return
	}
	defer c.Close()
	go func() {
		for {
			if _, err := c.Next(context.Background()); err != nil {
				return
			}
		}
	}()
	call := func(tool string, args map[string]any) agentStep {
		st := agentStep{Step: tool}
		res, err := client.Call(ctx, c, koewire.RPCMcpCall, &koewire.McpCallParams{Tool: tool, Arguments: args})
		switch {
		case err != nil:
			st.Err = err.Error()
		default:
			st.IsError = res.IsError != nil && *res.IsError
			if len(res.Content) > 0 && res.Content[0].Text != nil {
				st.Text = *res.Content[0].Text
			}
		}
		return st
	}
	if os.Getenv(envAgentGo) == "" {
		// A project's process: only the dial matters.
		write(out, []agentStep{{Step: "dial"}})
		return
	}
	steps = append(steps,
		call("finish_step", map[string]any{"outcome": "done", "done": "built", "deviations": "none", "doubts": "none", "next": "none"}),
		call("get_plan", nil),
		call("create_task", map[string]any{"title": "x"}),
		call("update_plan", map[string]any{"title": "Changed"}),
		call("answer_step", map[string]any{"pass": true, "reason": "r"}),
		call("finish_step", map[string]any{"outcome": "done", "done": "again"}),
	)
	// A KoeWire method that is not mcp.call.
	st := agentStep{Step: koewire.MethodPlanList}
	if _, err := client.Call(ctx, c, koewire.RPCPlanList, &koewire.PlanListParams{}); err != nil {
		st.Err = err.Error()
	}
	steps = append(steps, st)
	write(out, steps)

	for {
		if _, err := os.Stat(os.Getenv(envAgentGo)); err == nil {
			break
		}
		if ctx.Err() != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The job has ended: the open connection, and a new one.
	steps = []agentStep{call("get_plan", nil)}
	st = agentStep{Step: "redial"}
	if c2, err := client.Dial(ctx, client.Options{Socket: sock, DeviceName: "koecode mcp", AppVersion: "test"}); err != nil {
		st.Err = err.Error()
	} else {
		c2.Close()
	}
	write(out+".2", append(steps, st))
}

// recordingRuns stands in for the plan run service: it records the
// workers' and reviewers' reports.
type recordingRuns struct {
	mcptools.Steps
	mu     sync.Mutex
	builds []plans.AgentJob
	report []plans.StepReport
}

func (r *recordingRuns) FinishStep(job plans.AgentJob, rep plans.StepReport) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.builds = append(r.builds, job)
	r.report = append(r.report, rep)
	return nil
}

// A grandchild of a worker reaches
// finish_step of its own task, get_plan of its own plan and nothing else:
// no other tool, whatever KOECODE_SESSION_ROLE and KOECODE_PLAN_* say, and
// no KoeWire method but mcp.call. Once its job ends, its open connection is
// refused on the next call and a new one is closed as a project process's.
// A project's process is still refused.
func TestServePlanAgentAdmission(t *testing.T) {
	runs := &recordingRuns{}
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.planSteps = runs })
	root := r.cwd
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	svc := r.engine.planSvc
	user := plans.Actor{Kind: plans.ActorUser}
	title := "Web"
	rec, _, err := svc.CreatePlan(user, proj.ID, plans.PlanFields{Title: &title, Steps: []plans.StepInput{{Title: "Login"}, {Title: "Home"}}})
	if err != nil {
		t.Fatal(err)
	}
	step := rec.Plan.Steps[0]

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := r.engine.host
	// start runs the helper as a grandchild of a process of owner: the
	// leader's child's child.
	start := func(owner host.Owner, out, goFile string) {
		t.Helper()
		if err := h.Open(owner); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.CloseOwner(context.Background(), owner) })
		env := append(os.Environ(),
			envAgentSocket+"="+r.sock, envAgentOut+"="+out, envAgentGo+"="+goFile,
			// They give no authority: the engine reads none of them.
			catalog.RoleEnv+"=orchestrator", "KOECODE_PLAN_ID="+rec.Plan.ID, "KOECODE_PLAN_STEP_ID="+rec.Plan.Steps[1].ID,
		)
		// The leader and its child stay while the helper works, and go
		// with the owner.
		progs := t.TempDir()
		child := fakecli.Write(t, filepath.Join(progs, "child"), fakecli.Spec{Spawn: []string{exe, "-test.run=^TestHelperPlanAgent$"}, HoldMS: 60000})
		leader := fakecli.Write(t, filepath.Join(progs, "leader"), fakecli.Spec{Spawn: []string{child}, HoldMS: 60000})
		p, err := h.StartPiped(owner, "agent", term.Spec{Path: leader, Dir: root, Env: env})
		if err != nil {
			t.Fatal(err)
		}
		go drain(p)
	}
	read := func(out string) []agentStep {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(out); err == nil {
				var steps []agentStep
				if err := json.Unmarshal(b, &steps); err != nil {
					t.Fatalf("%s: %v %s", out, err, b)
				}
				return steps
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s: the helper wrote nothing\n%s", out, r.stderr.String())
		return nil
	}

	// The worker's job, alive.
	job := plans.AgentJob{ID: "0b5e1d3c-0000-4000-8000-0000000000b1", Role: plans.AgentWorker, PlanID: rec.Plan.ID, WorkStepID: step.ID}
	if err := r.engine.jobs.Add(job); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "worker.out")
	goFile := filepath.Join(dir, "worker.go")
	start(host.Owner{Kind: host.OwnerRun, ID: job.ID}, out, goFile)
	steps := read(out)
	byStep := func(steps []agentStep, i int, name string) agentStep {
		t.Helper()
		if i >= len(steps) || steps[i].Step != name {
			t.Fatalf("step %d: %+v, want %s", i, steps, name)
		}
		return steps[i]
	}
	if s := byStep(steps, 0, "finish_step"); s.IsError || s.Err != "" || !strings.Contains(s.Text, "Closed: your handoff goes to the steps after yours.") {
		t.Errorf("finish_step: %+v", s)
	}
	runs.mu.Lock()
	if len(runs.builds) != 1 || runs.builds[0].ID != job.ID || runs.builds[0].WorkStepID != step.ID || runs.report[0].Handoff.Done != "built" {
		t.Errorf("the run service got %+v %+v", runs.builds, runs.report)
	}
	runs.mu.Unlock()
	if s := byStep(steps, 1, "get_plan"); s.IsError || s.Err != "" || !strings.Contains(s.Text, `"id": "`+rec.Plan.ID+`"`) {
		t.Errorf("get_plan: %+v", s)
	}
	for i, tool := range []string{"create_task", "update_plan", "answer_step"} {
		if s := byStep(steps, 2+i, tool); !s.IsError || s.Text != catalog.NotAvailable(tool) {
			t.Errorf("%s: %+v, want %q", tool, s, catalog.NotAvailable(tool))
		}
	}
	if s := byStep(steps, 5, "finish_step"); !s.IsError || s.Text != "finish_step failed: only the agent of a running step can close it, once" {
		t.Errorf("second finish_step: %+v", s)
	}
	if s := byStep(steps, 6, koewire.MethodPlanList); !strings.Contains(s.Err, "unauthorized") {
		t.Errorf("plan.list: %+v", s)
	}
	if _, err := svc.Store().Get(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := svc.Get(rec.Plan.ID); got.Plan.Title != title {
		t.Errorf("update_plan changed the plan: %+v", got.Plan.Title)
	}

	// The job ends.
	if _, reported, ok := r.engine.jobs.Remove(job.ID); !ok || !reported {
		t.Fatalf("remove: reported %v, ok %v", reported, ok)
	}
	if err := os.WriteFile(goFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	steps = read(out + ".2")
	if s := byStep(steps, 0, "get_plan"); !strings.Contains(s.Err, "unauthorized") {
		t.Errorf("get_plan after the job: %+v", s)
	}
	if s := byStep(steps, 1, "redial"); !strings.Contains(s.Err, "project_process") {
		t.Errorf("a new connection after the job: %+v", s)
	}

	// A project's process: refused.
	out = filepath.Join(dir, "project.out")
	start(host.ProjectOwner(proj.ID), out, "")
	if s := read(out); len(s) != 1 || !strings.Contains(s[0].Err, "project_process") {
		t.Errorf("project process: %+v\n%s", s, r.stderr.String())
	}
}

// drain reads p's pipes to the end, as the agents' executor does.
func drain(p *term.Piped) {
	var wg sync.WaitGroup
	for _, rc := range []interface{ Read([]byte) (int, error) }{p.Stdout(), p.Stderr()} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 4096)
			for {
				if _, err := rc.Read(buf); err != nil {
					return
				}
			}
		}()
	}
	wg.Wait()
}
