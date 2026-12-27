// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package builtin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/printrun"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/term"
	acpscript "koecode.ai/engine/internal/testutil/fakeacp/script"
	claudescript "koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testbin"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestMain removes the test doubles the tests built (testbin).
func TestMain(m *testing.M) { testbin.Main(m) }

// The limits of the scenarios, on the injected awake clock.
const (
	scenarioStall = 10 * time.Minute
	scenarioLimit = time.Hour
)

// agentScript is what the scripted agent of a scenario does.
type agentScript int

const (
	// agentEnds answers «All done» and ends its turn.
	agentEnds agentScript = iota
	// agentFails exits with an error before its turn ended.
	agentFails
	// agentSilent writes something, then waits for its model, which
	// never answers.
	agentSilent
	// agentInTool starts a tool call that never finishes.
	agentInTool
)

// scenarioRun is one job of a driver's rig, made and not yet launched.
type scenarioRun struct {
	runner *printrun.Runner
	job    provider.PrintJob
	// output blocks until the runner read the agent's last output before
	// it went quiet (agentSilent, agentInTool).
	output func(t *testing.T)
	// started counts the agents started (processes, sessions).
	started *atomic.Int32
	// usage checks the usage of an agent that ended (agentEnds).
	usage func(t *testing.T, u koewire.AgentUsage)
}

// driverRig makes the jobs of one driver.
type driverRig struct {
	name string
	make func(t *testing.T, a agentScript, ready func(context.Context, string) error, clock *providertest.Clock) scenarioRun
}

// claudeRig is Claude Code's driver (the piped `claude -p`) against
// fakeclaude.
var claudeRig = driverRig{name: "claude", make: func(t *testing.T, a agentScript, ready func(context.Context, string) error, clock *providertest.Clock) scenarioRun {
	rig := providertest.NewRig(t)
	const marker = "agent-went-quiet"
	var ps claudescript.PrintScript
	switch a {
	case agentEnds:
		ps = claudescript.PrintScript{Steps: []claudescript.PrintStep{{Text: "working"}}, Result: "All done",
			Usage: map[string]int{"input_tokens": 10, "output_tokens": 45}, Turns: 3, DurationMS: 4321}
	case agentFails:
		ps = claudescript.PrintScript{NoResult: true, Stderr: "boom\n", Exit: 3}
	case agentSilent:
		// The raw line after the text is written to the log only once the
		// text was parsed (lines are read in order) and is no event.
		ps = claudescript.PrintScript{Steps: []claudescript.PrintStep{{Text: "thinking"}, {Raw: marker}, {SleepMS: 600_000}}}
	case agentInTool:
		ps = claudescript.PrintScript{Steps: []claudescript.PrintStep{
			{Tool: &claudescript.PrintTool{Name: "Bash", Input: map[string]any{"command": "make"}, Pending: true}},
			{Raw: marker}, {SleepMS: 600_000}}}
	}
	scriptPath := filepath.Join(rig.Base, "claude-script.json")
	if err := (claudescript.Script{PrintMode: &ps}).Write(scriptPath); err != nil {
		t.Fatal(err)
	}
	started := &atomic.Int32{}
	owner := func(id string) host.Owner { return host.Owner{Kind: host.OwnerRun, ID: id} }
	runner := claudecode.NewPrintRunner(claudecode.PrintOptions{
		Executable: claudescript.Build(t), Shell: "/bin/sh",
		Env:   []string{claudescript.EnvScript + "=" + scriptPath},
		Ready: ready, Clock: clock, StallLimit: scenarioStall, Check: time.Millisecond,
		KillGrace: 300 * time.Millisecond,
		Start: func(id string, spec term.Spec) (*term.Piped, error) {
			started.Add(1)
			if err := rig.Procs.Open(owner(id)); err != nil {
				return nil, err
			}
			return rig.Procs.StartPiped(owner(id), claudecode.PrintSlot, spec)
		},
		End: func(id string) { _ = rig.Procs.CloseOwner(context.Background(), owner(id)) },
	})
	job := provider.PrintJob{
		ID: "job-1", Role: "worker", Dir: rig.Cwd, Prompt: "build it", Timeout: scenarioLimit,
		MCP:     &provider.MCPServer{Command: "/bin/true"},
		LogFile: filepath.Join(rig.Base, "logs", "builder.jsonl"),
	}
	return scenarioRun{
		runner: runner.Runner, job: job, started: started,
		output: func(t *testing.T) {
			t.Helper()
			if !platform.PollUntil(time.Now().Add(20*time.Second), 10*time.Millisecond, func() bool {
				log, _ := os.ReadFile(job.LogFile)
				return strings.Contains(string(log), marker)
			}) {
				t.Fatal("the agent's output never came")
			}
		},
		usage: func(t *testing.T, u koewire.AgentUsage) {
			t.Helper()
			if u.Turns != 3 || u.InputTokens != 10 || u.OutputTokens != 45 || u.WallClockMs != 4321 {
				t.Errorf("usage %+v, want the result line's", u)
			}
		},
	}
}}

// acpRig is agentkit's driver (a provider session) against the fake ACP
// agent, on the providers' rig (providertest.Rig.PrintRunner).
var acpRig = driverRig{name: "agentkit", make: func(t *testing.T, a agentScript, ready func(context.Context, string) error, clock *providertest.Clock) scenarioRun {
	rig := providertest.NewRig(t)
	exit3 := 3
	var turn acpscript.Turn
	quiet := provider.EventKind(0)
	switch a {
	case agentEnds:
		turn = acpscript.Turn{Steps: []acpscript.Step{{Text: "All done"}}}
	case agentFails:
		turn = acpscript.Turn{Steps: []acpscript.Step{{Text: "working"}, {Exit: &exit3}}}
	case agentSilent:
		turn = acpscript.Turn{Steps: []acpscript.Step{
			{ToolCall: &acpscript.ToolCall{ID: "t1", Kind: "execute", Status: "in_progress"}},
			{ToolUpdate: &acpscript.ToolCall{ID: "t1", Status: "completed"}},
			{WaitCancel: true}}}
		quiet = provider.EvToolFinished
	case agentInTool:
		turn = acpscript.Turn{Steps: []acpscript.Step{
			{ToolCall: &acpscript.ToolCall{ID: "t1", Kind: "execute", Status: "in_progress"}},
			{WaitCancel: true}}}
		quiet = provider.EvToolStarted
	}
	env, _ := acpscript.Env(t, rig.Base, acpscript.Script{Turns: []acpscript.Turn{turn}})
	exe := acpscript.Build(t)
	p := acp.New(acp.Options{
		Agents: func(_ context.Context, id string) (acp.Agent, error) {
			return acp.Agent{ID: id, Name: "Fake", Command: exe, Args: []string{"--acp"}}, nil
		},
		Shell: "/bin/sh", Env: env, StartTimeout: 10 * time.Second,
	})
	t.Cleanup(func() { _ = p.Close() })
	tap := providertest.NewTap(p)
	var seen <-chan struct{}
	if quiet != 0 {
		seen = tap.Handled(quiet)
	}
	started := &atomic.Int32{}
	runner := rig.PrintRunner(tap, func(o *agentkit.PrintOptions) {
		o.Ready, o.Clock, o.StallLimit, o.Check = ready, clock, scenarioStall, time.Millisecond
		spawner := o.Spawner
		o.Spawner = func(id string) (provider.Spawner, error) {
			started.Add(1)
			return spawner(id)
		}
	})
	return scenarioRun{
		runner: runner, started: started,
		job: provider.PrintJob{ID: "job-1", Role: "worker", Dir: rig.Cwd, Prompt: "build it", Agent: "fake", Timeout: scenarioLimit},
		output: func(t *testing.T) {
			t.Helper()
			select {
			case <-seen:
			case <-time.After(20 * time.Second):
				t.Fatal("the agent's output never came")
			}
		},
		usage: func(t *testing.T, u koewire.AgentUsage) {
			t.Helper()
			// The fake reports no token counts; the job's awake time is the
			// injected clock's, which did not move.
			if u.WallClockMs != 0 || u.Turns != 0 {
				t.Errorf("usage %+v, want the awake time of the job only", u)
			}
		},
	}
}}

// TestPrintScenariosOnBothDrivers runs the same jobs through the one
// runner core with each driver, Claude Code's piped process against
// fakeclaude and agentkit's provider session against the fake ACP agent,
// and each gives the same outcome: the core's. The limits count an
// injected awake clock; the test waits on the agent's output and the
// clock's reads, never on a sleep that makes a limit pass. In every case
// onExit comes exactly once and the job no longer runs after it.
func TestPrintScenariosOnBothDrivers(t *testing.T) {
	notReady := errors.New("the agent is not ready")
	scenarios := []struct {
		name  string
		agent agentScript
		ready error
		// during runs between the launch and the exit; nil waits for the
		// agent to end by itself.
		during func(t *testing.T, r scenarioRun, clock *providertest.Clock)
		check  func(t *testing.T, r scenarioRun, e provider.PrintExit)
	}{
		{name: "a not ready", agent: agentEnds, ready: notReady},
		{name: "b ends", agent: agentEnds, check: func(t *testing.T, r scenarioRun, e provider.PrintExit) {
			if e.Failure != "" || !strings.Contains(e.ResultText, "All done") {
				t.Errorf("exit %+v, want the reply and no failure", e)
			}
			r.usage(t, e.Usage)
		}},
		{name: "c cancel", agent: agentSilent,
			during: func(t *testing.T, r scenarioRun, _ *providertest.Clock) {
				r.output(t)
				r.runner.Cancel(r.job.ID)
			},
			check: func(t *testing.T, _ scenarioRun, e provider.PrintExit) {
				if e.Failure != provider.FailureCancelled || e.External {
					t.Errorf("exit %+v, want cancelled", e)
				}
			}},
		{name: "d time limit", agent: agentInTool,
			during: func(t *testing.T, r scenarioRun, clock *providertest.Clock) {
				r.output(t)
				// Twice the stall limit with a tool in progress is no stall:
				// two more reads, and the watch decided so.
				clock.Advance(2 * scenarioStall)
				clock.WaitReads(clock.Reads() + 2)
				if !r.runner.Running(r.job.ID) {
					t.Error("a tool in progress was taken for a stall")
				}
				clock.Advance(scenarioLimit)
			},
			check: func(t *testing.T, _ scenarioRun, e provider.PrintExit) {
				if e.Failure != "timed out after 60 min of work" || e.External {
					t.Errorf("exit %+v, want the time limit", e)
				}
			}},
		{name: "e stall", agent: agentSilent,
			during: func(t *testing.T, r scenarioRun, clock *providertest.Clock) {
				r.output(t)
				clock.Advance(scenarioStall + time.Minute)
			},
			check: func(t *testing.T, _ scenarioRun, e provider.PrintExit) {
				if e.Failure != "stalled: no answer from the model for 10 min" || e.External {
					t.Errorf("exit %+v, want stalled", e)
				}
			}},
		{name: "f exits with an error", agent: agentFails, check: func(t *testing.T, _ scenarioRun, e provider.PrintExit) {
			if e.Failure == "" {
				t.Errorf("exit %+v, want a failure", e)
			}
		}},
		{name: "g second launch", agent: agentSilent,
			during: func(t *testing.T, r scenarioRun, _ *providertest.Clock) {
				r.output(t)
				err := r.runner.Launch(r.job, func(e provider.PrintExit) { t.Errorf("onExit of the refused launch: %+v", e) })
				if err == nil || !strings.Contains(err.Error(), "already running") {
					t.Errorf("second launch: %v, want already running", err)
				}
				if n := r.started.Load(); n != 1 || !r.runner.Running(r.job.ID) {
					t.Errorf("after the refused launch: %d started, running %v", n, r.runner.Running(r.job.ID))
				}
				r.runner.Cancel(r.job.ID)
			},
			check: func(t *testing.T, _ scenarioRun, e provider.PrintExit) {
				if e.Failure != provider.FailureCancelled {
					t.Errorf("exit %+v, want the first job cancelled", e)
				}
			}},
	}
	for _, d := range []driverRig{claudeRig, acpRig} {
		t.Run(d.name, func(t *testing.T) {
			for _, sc := range scenarios {
				t.Run(sc.name, func(t *testing.T) {
					clock := providertest.NewClock()
					ready := func(context.Context, string) error { return sc.ready }
					r := d.make(t, sc.agent, ready, clock)
					exits := make(chan provider.PrintExit, 2)
					t.Cleanup(func() {
						if len(exits) > 0 {
							t.Errorf("onExit came again: %+v", <-exits)
						}
					})
					err := r.runner.Launch(r.job, func(e provider.PrintExit) { exits <- e })
					if sc.ready != nil {
						if !errors.Is(err, sc.ready) {
							t.Fatalf("launch: %v, want Ready's error", err)
						}
						if n := r.started.Load(); n != 0 || r.runner.Running(r.job.ID) {
							t.Fatalf("an agent not ready: %d started, running %v", n, r.runner.Running(r.job.ID))
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					if sc.during != nil {
						sc.during(t, r, clock)
					}
					var e provider.PrintExit
					select {
					case e = <-exits:
					case <-time.After(30 * time.Second):
						t.Fatal("the job never ended")
					}
					if r.runner.Running(r.job.ID) {
						t.Error("the job still runs after its exit")
					}
					sc.check(t, r, e)
				})
			}
		})
	}
}

// fakeCatalog is a catalogue with Claude Code's entry as the test sets it.
type fakeCatalog struct{ claude provider.AgentInfo }

func (c fakeCatalog) List(context.Context) []provider.AgentInfo {
	return []provider.AgentInfo{c.claude}
}
func (c fakeCatalog) Lookup(_ context.Context, id string) (provider.AgentInfo, bool) {
	return c.claude, id == c.claude.ID
}
func (fakeCatalog) Add(context.Context, string, string, []string) (provider.AgentInfo, error) {
	return provider.AgentInfo{}, errors.New("not in this test")
}
func (fakeCatalog) Remove(context.Context, string) error { return errors.New("not in this test") }

// A Claude Code plan job whose agent the catalogue reports as not
// installed, or as asking to sign in, fails at Launch with the
// catalogue's error, as every other agent's, and no process starts: the plan
// holds it as unavailable or credentials.
func TestClaudePrintJobsAskTheCatalogue(t *testing.T) {
	info := provider.AgentInfo{ID: string(koewire.AgentProviderClaudeCode), Kind: koewire.AgentProviderClaudeCode, Name: claudecode.Name, Available: true}
	notInstalled := info
	notInstalled.Available, notInstalled.Unavailable = false, provider.AgentNotInstalled
	signedOut := info
	signedOut.Login = provider.AgentLoginRequired
	cases := []struct {
		name string
		info provider.AgentInfo
		want error
	}{
		{"not installed", notInstalled, provider.ErrAgentNotInstalled},
		{"not signed in", signedOut, provider.ErrAgentNotSignedIn},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var started atomic.Int32
			runners := NewPrintRunners(PrintOptions{
				Claude: ClaudePrintOptions{
					Executable: claudescript.Build(t), Shell: "/bin/sh",
					Start: func(string, term.Spec) (*term.Piped, error) {
						started.Add(1)
						return nil, errors.New("no process may start")
					},
				},
				Catalog: fakeCatalog{claude: c.info},
			})
			pr, err := runners.For(koewire.AgentProviderClaudeCode)
			if err != nil {
				t.Fatal(err)
			}
			job := provider.PrintJob{ID: "job-1", Dir: t.TempDir(), Prompt: "build it", MCP: &provider.MCPServer{Command: "/bin/true"}}
			err = pr.Launch(job, func(e provider.PrintExit) { t.Errorf("onExit of a job that never started: %+v", e) })
			if !errors.Is(err, c.want) {
				t.Fatalf("launch: %v, want %v", err, c.want)
			}
			running := pr.(interface{ Running(string) bool }).Running(job.ID)
			if n := started.Load(); n != 0 || running {
				t.Fatalf("%d processes started, running %v", n, running)
			}
		})
	}
}
