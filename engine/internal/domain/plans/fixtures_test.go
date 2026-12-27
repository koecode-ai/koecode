// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
)

// The fixtures any test of plans uses, whatever its plan is made of: the
// service over a store with fake projects and agents, and the helpers that
// check what it answers.

type fakeProjects map[string]koewire.Project

func (f fakeProjects) Project(id string) (koewire.Project, bool) {
	p, ok := f[id]
	return p, ok
}

// liveProjects are projects a test changes while the plans run.
type liveProjects struct {
	mu  sync.Mutex
	all fakeProjects
}

func (l *liveProjects) Project(id string) (koewire.Project, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.all.Project(id)
}

// setAgent gives the project an agent and a model of its own, "" for none.
func (l *liveProjects) setAgent(id, agent, model string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.all[id]
	p.Agent, p.Model = koewire.OptString(agent), koewire.OptString(model)
	l.all[id] = p
}

type svcFixture struct {
	*fixture
	svc      *plans.Service
	projects *liveProjects
	root     string
	user     plans.Actor
}

func newService(t *testing.T) *svcFixture {
	t.Helper()
	f := newFixture(t)
	root := t.TempDir()
	projects := &liveProjects{all: fakeProjects{
		projA: {ID: projA, Name: "Alpha", RootDirectory: &root},
		projB: {ID: projB, Name: "Beta"},
	}}
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: projects})
	if err != nil {
		t.Fatal(err)
	}
	return &svcFixture{fixture: f, svc: svc, projects: projects, root: root, user: plans.Actor{Kind: plans.ActorSession, SessionID: "s"}}
}

func str(s string) *string { return &s }

func (f *svcFixture) setStatus(t *testing.T, planID string, st koewire.PlanStatus) {
	t.Helper()
	if _, err := f.s.Update(planID, func(r *plans.Record) error { r.Plan.Status = st; return nil }); err != nil {
		t.Fatal(err)
	}
}

func (f *svcFixture) get(t *testing.T, planID string) plans.Record {
	t.Helper()
	r, err := f.s.Get(planID)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// wantErr checks err is an rpc error with text and the rpc code.
func wantErr(t *testing.T, err error, code koewire.RPCErrorCode, text string) {
	t.Helper()
	re, ok := errors.AsType[*rpc.Error](err)
	if !ok {
		t.Fatalf("err = %v, want %q", err, text)
	}
	if re.Message != text || re.Code != code {
		t.Fatalf("err = %s %q,\nwant %s %q", re.Code, re.Message, code, text)
	}
}

// wantDetail checks what a person reads in a client of the refusal err
// (RpcError.detail): the code of the catalogue with those arguments, each a
// string or a whole number, in an English that names no tool.
func wantDetail(t *testing.T, err error, code string, args map[string]any) koewire.Text {
	t.Helper()
	re, ok := errors.AsType[*rpc.Error](err)
	if !ok || re.Detail == nil {
		t.Fatalf("err = %v, want one a client is told with %s", mustJSON(t, err), code)
	}
	sentIs(t, "the refusal", *re.Detail, code, args)
	return *re.Detail
}

// sentIs checks a text a client is sent, of what: the code of the
// catalogue with those arguments (texttest.Differs), in an English with
// nothing of the engine's in it for an agent (texttest.TextForAnAgent).
func sentIs(t *testing.T, what string, text koewire.Text, code string, args map[string]any) {
	t.Helper()
	if text.Code != code {
		t.Fatalf("%s a client is sent is not %s: %s", what, code, mustJSON(t, text))
	}
	if differs := texttest.Differs(text, args); differs != "" {
		t.Errorf("%s a client is sent (%s): %s: %s", what, code, differs, mustJSON(t, text))
	}
	if word := texttest.TextForAnAgent(text); word != "" {
		t.Errorf("%s a client is sent (%s) says what is for an agent (%q): %s", what, code, word, text.Text)
	}
}

// fakeRunner records the agents launched and lets the test end them.
type fakeRunner struct {
	mu        sync.Mutex
	launched  []provider.PrintJob
	exits     map[string]func(provider.PrintExit)
	cancelled []string
	// gate, when set, holds every Launch until it is closed (a slow spawn).
	gate chan struct{}
	// entered, when set, gets a value as each Launch is taken, before it
	// waits at the gate: a buffered channel.
	entered chan struct{}
	// fail, when set, is the error of every Launch.
	fail error
	// none, when set, is the error of For: an agent without an executor.
	none error
	// tries counts the calls to Launch, also those that fail.
	tries int
}

func (r *fakeRunner) Launch(job provider.PrintJob, onExit func(provider.PrintExit)) error {
	r.mu.Lock()
	gate, fail, entered := r.gate, r.fail, r.entered
	r.tries++
	r.mu.Unlock()
	if entered != nil {
		entered <- struct{}{}
	}
	if gate != nil {
		<-gate
	}
	if fail != nil {
		return fail
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.launched = append(r.launched, job)
	r.exits[job.ID] = onExit
	return nil
}

// For makes the fake runner the executor of every agent kind
// (provider.PrintRunners with a single executor).
func (r *fakeRunner) For(koewire.AgentProvider) (provider.PrintRunner, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.none != nil {
		return nil, r.none
	}
	return r, nil
}

func (r *fakeRunner) Cancel(id string) {
	r.mu.Lock()
	r.cancelled = append(r.cancelled, id)
	r.mu.Unlock()
}

// exit ends the agent of job id as the runner would.
func (r *fakeRunner) exit(t *testing.T, id string, e provider.PrintExit) {
	t.Helper()
	r.mu.Lock()
	fn, ok := r.exits[id]
	delete(r.exits, id)
	r.mu.Unlock()
	if !ok {
		t.Fatalf("job %s is not running", id)
	}
	fn(e)
}

func (r *fakeRunner) ids() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.launched))
	for i, j := range r.launched {
		out[i] = j.ID
	}
	return out
}

// buildFixture is the run service over a fake runner of plan agents, with
// a clock of its own and the run events it emitted.
type buildFixture struct {
	*runFixture
	runner *fakeRunner
	jobs   *plans.JobTable

	mu     sync.Mutex
	now    time.Time
	events []plans.RunEvent
	// told are the run events the user hears of (the engine's plans'
	// source reads the state they leave), with the plan's step question when there is one.
	told []toldAlert
	// sessions are the folders an engine session is open in.
	sessions map[string]bool
	// more is what the fixture set of the RunConfig besides the common
	// (newBuildFixtureWith), which an engine started again keeps (restart).
	more func(*plans.RunConfig)
}

func (f *buildFixture) sessionIn(dir string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sessions[dir]
}

func newBuildFixture(t *testing.T, settings plans.Settings) *buildFixture {
	t.Helper()
	return newBuildFixtureWith(t, settings, nil)
}

// newBuildFixtureWith is newBuildFixture with more of the RunConfig set by
// more (nil: nothing).
func newBuildFixtureWith(t *testing.T, settings plans.Settings, more func(*plans.RunConfig)) *buildFixture {
	t.Helper()
	f := &buildFixture{
		runFixture: &runFixture{svcFixture: newService(t), worktrees: t.TempDir()},
		runner:     &fakeRunner{exits: map[string]func(provider.PrintExit){}},
		jobs:       plans.NewJobTable(),
		now:        time.UnixMilli(1_800_000_000_000),
	}
	settings.WorktreeRoot = f.worktrees
	var err error
	cfg := plans.RunConfig{
		Service:  f.svc,
		Settings: settings,
		Runner:   f.runner,
		Jobs:     f.jobs,
		MCP:      &provider.MCPServer{Command: "koecode", Args: []string{"mcp"}},
		Now: func() time.Time {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.now
		},
		Events: func(ev plans.RunEvent) {
			told, ok := f.tell(ev)
			f.mu.Lock()
			f.events = append(f.events, ev)
			if ok {
				f.told = append(f.told, told)
			}
			f.mu.Unlock()
		},
		SessionIn: f.sessionIn,
	}
	if f.more = more; more != nil {
		more(&cfg)
	}
	f.runs, err = plans.NewRunService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// alertKind is what a run event the user hears of says.
type alertKind string

const (
	kindTaskBlocked      alertKind = "task_blocked"
	kindCompleted        alertKind = "completed"
	kindNeedsAttention   alertKind = "needs_attention"
	kindDiskPaused       alertKind = "disk_paused"
	kindDiskWaiting      alertKind = "disk_waiting"
	kindUsageLimit       alertKind = "usage_limit"
	kindAgentCredentials alertKind = "agent_credentials"
	kindUsageWarning     alertKind = "usage_warning"
)

// toldAlert is a run event the user hears of, with the plan as it was
// then.
type toldAlert struct {
	Kind                alertKind
	PlanID              string
	Hold                *koewire.PlanAgentHold
	Warning             *koewire.SubscriptionWarning
	PlanTitle, Question string
}

// tell is ev as the user hears of it; ok false for an event the user does
// not hear of.
func (f *buildFixture) tell(ev plans.RunEvent) (toldAlert, bool) {
	var kind alertKind
	switch {
	case ev.Kind == plans.RunBlocked:
		kind = kindTaskBlocked
	case ev.Kind == plans.RunFinished && ev.Status == koewire.PlanStatusCompleted:
		kind = kindCompleted
	case ev.Kind == plans.RunFinished && ev.Status == koewire.PlanStatusNeedsAttention:
		kind = kindNeedsAttention
	case ev.Kind == plans.RunLowDisk:
		kind = kindDiskPaused
	case ev.Kind == plans.RunDiskWait:
		kind = kindDiskWaiting
	case ev.Kind == plans.RunHeld && ev.Hold != nil && ev.Hold.Cause == koewire.PlanHoldCauseUsageLimit:
		kind = kindUsageLimit
	case ev.Kind == plans.RunHeld && ev.Hold != nil && ev.Hold.Cause == koewire.PlanHoldCauseCredentials:
		kind = kindAgentCredentials
	case ev.Kind == plans.RunUsageWarning && ev.Warning != nil:
		kind = kindUsageWarning
	default:
		return toldAlert{}, false
	}
	told := toldAlert{Kind: kind, PlanID: ev.PlanID, Hold: ev.Hold, Warning: ev.Warning}
	if rec, _, err := f.svc.Get(ev.PlanID); err == nil {
		told.PlanTitle = rec.Plan.Title
	}
	return told, true
}

// toldAlerts are the alerts the run events told so far.
func (f *buildFixture) toldAlerts() []toldAlert {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.told)
}

func (f *buildFixture) advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
}

func (f *buildFixture) eventKinds() []plans.RunEventKind {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []plans.RunEventKind
	for _, e := range f.events {
		out = append(out, e.Kind)
	}
	return out
}

// lastEvent is the last run event, the zero one when none.
func (f *buildFixture) lastEvent() plans.RunEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.events) == 0 {
		return plans.RunEvent{}
	}
	return f.events[len(f.events)-1]
}

// start starts the plan and waits for its first agents.
func (f *buildFixture) start(t *testing.T, planID string) plans.Record {
	t.Helper()
	if _, err := f.runs.Start(planID, f.user); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	return f.get(t, planID)
}

// running are the launched agents still running, in launch order.
func (f *buildFixture) running() []provider.PrintJob {
	f.runner.mu.Lock()
	defer f.runner.mu.Unlock()
	var out []provider.PrintJob
	for _, j := range f.runner.launched {
		if _, ok := f.runner.exits[j.ID]; ok {
			out = append(out, j)
		}
	}
	return out
}

func (f *buildFixture) exit(t *testing.T, id string, e provider.PrintExit) {
	t.Helper()
	f.runner.exit(t, id, e)
	f.runs.Wait()
}

func ptrTo[T any](v T) *T { return &v }

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gitClean: the checkout at dir has nothing to commit.
func gitClean(t *testing.T, dir string) bool {
	t.Helper()
	return gitT(t, dir, "status", "--porcelain") == ""
}

// deref is what p points at, 0 when nil.
func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// slowMerges makes every merge commit of repo wait, once armed, until
// release is called: a pre-merge-commit hook, shared by its worktrees.
// started is closed when a merge is waiting.
func slowMerges(t *testing.T, repo string) (arm func(), started <-chan struct{}, release func()) {
	t.Helper()
	dir := t.TempDir()
	hooks := filepath.Join(dir, "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nd='" + dir + "'\n[ -f \"$d/armed\" ] || exit 0\ntouch \"$d/started\"\n" +
		"i=0\nwhile [ ! -f \"$d/go\" ] && [ $i -lt 400 ]; do sleep 0.05; i=$((i+1)); done\nexit 0\n"
	if err := os.WriteFile(filepath.Join(hooks, "pre-merge-commit"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "config", "core.hooksPath", hooks)
	ch := make(chan struct{})
	arm = func() {
		write(t, filepath.Join(dir, "armed"), "")
		go func() {
			for {
				if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
					close(ch)
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
	}
	return arm, ch, func() { write(t, filepath.Join(dir, "go"), "") }
}

// ptr is a pointer to a copy of v.
func ptr[T any](v T) *T { return &v }

// itoa is n in decimal.
func itoa(n int) string { return strconv.Itoa(n) }

// device is a paired iPad.
func device() *rpc.Principal {
	p := rpctest.Principal(rpc.RoleDevice)
	p.DeviceID = "dev-1"
	p.Client = koewire.ClientInfo{Kind: koewire.ClientKindIpad, DeviceName: "iPad de prueba"}
	return p
}

// dispatch calls method on reg as device() and decodes its result.
func dispatch[R any](t *testing.T, reg *rpc.Registry, method string, params any) R {
	t.Helper()
	return rpctest.Decode[R](t, dispatchRaw(t, reg, method, params))
}

// dispatchRaw calls method on reg as device().
func dispatchRaw(t *testing.T, reg *rpc.Registry, method string, params any) *koewire.RPCResult {
	t.Helper()
	// The generated params map themselves through a pointer.
	v := reflect.New(reflect.TypeOf(params))
	v.Elem().Set(reflect.ValueOf(params))
	m, ok := koewire.ToMap(v.Interface())
	if !ok {
		t.Fatalf("params %T", params)
	}
	return rpctest.Dispatch(t, reg, device(), &koewire.RPC{ID: method, Method: method, Params: m})
}

// wantRPCError checks res is an error of code whose message has text.
func wantRPCError(t *testing.T, name string, res *koewire.RPCResult, code koewire.RPCErrorCode, text string) {
	t.Helper()
	if res.Error == nil || res.Error.Code != code || !strings.Contains(res.Error.Message, text) {
		t.Errorf("%s: error %+v, want %s containing %q", name, res.Error, code, text)
	}
}

// fakeCatalog is an agent catalogue of fixed agents.
type fakeCatalog map[string]provider.AgentInfo

func (c fakeCatalog) List(context.Context) []provider.AgentInfo { return nil }
func (c fakeCatalog) Lookup(_ context.Context, id string) (provider.AgentInfo, bool) {
	info, ok := c[id]
	return info, ok
}
func (c fakeCatalog) Add(context.Context, string, string, []string) (provider.AgentInfo, error) {
	return provider.AgentInfo{}, errors.New("no")
}
func (c fakeCatalog) Remove(context.Context, string) error { return errors.New("no") }

// testCatalog has Claude Code, Codex (with its models) and Gemini, an ACP
// agent.
func testCatalog() fakeCatalog {
	return fakeCatalog{
		"claude_code": {ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Name: "Claude Code", Available: true, ModelChoice: true, InstructionFile: "CLAUDE.md"},
		"codex": {ID: "codex", Kind: koewire.AgentProviderCodex, Name: "Codex", Available: true, ModelChoice: true, InstructionFile: "AGENTS.md",
			Models: []provider.AgentModel{{ID: "gpt-5.1-codex", Name: "GPT-5.1 Codex"}}},
		"gemini": {ID: "gemini", Kind: koewire.AgentProviderAcp, Name: "Gemini CLI", Available: true, ModelChoice: true, InstructionFile: "GEMINI.md"},
	}
}

// rpcCode is the code of the rpc error err, "" for any other.
func rpcCode(err error) koewire.RPCErrorCode {
	var re *rpc.Error
	if errors.As(err, &re) {
		return re.Code
	}
	return ""
}

// working are the numbers of the steps an agent works on, sorted.
func (f *buildFixture) working() []int64 {
	var out []int64
	for _, j := range f.running() {
		var n int64
		fmt.Sscanf(j.Name, "Step #%d", &n)
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// agent is the running agent of the step with that number.
func (f *buildFixture) agent(t *testing.T, number int64) provider.PrintJob {
	t.Helper()
	for _, j := range f.running() {
		if j.Name == fmt.Sprintf("Step #%d", number) {
			return j
		}
	}
	t.Fatalf("no agent works on step #%d; working: %v", number, f.working())
	return provider.PrintJob{}
}

// handoff is a whole handoff that names who wrote it.
func handoff(who string) plans.StepReport {
	return plans.StepReport{Outcome: plans.StepDone, Handoff: koewire.PlanHandoff{
		Done: who + " did its part", Deviations: "none", Doubts: "none", Next: "what " + who + " leaves",
	}}
}

func (f *buildFixture) finish(t *testing.T, number int64, rep plans.StepReport) error {
	t.Helper()
	err := f.runs.FinishStep(plans.AgentJob{ID: f.agent(t, number).ID}, rep)
	f.runs.Wait()
	return err
}

// do is the whole of an agent that does its step: it writes file in its
// working directory, closes the step with its handoff and ends.
func (f *buildFixture) do(t *testing.T, number int64, file string) {
	t.Helper()
	j := f.agent(t, number)
	write(t, filepath.Join(j.Dir, file), file+"\n")
	if err := f.finish(t, number, handoff(fmt.Sprintf("step %d", number))); err != nil {
		t.Fatalf("finish_step of #%d: %v", number, err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
}

// statuses are the plan's steps as «number status», in plan order.
func (f *svcFixture) statuses(t *testing.T, planID string) string {
	t.Helper()
	rec := f.get(t, planID)
	st := plans.StepStatuses(&rec.Plan)
	var out []string
	for _, s := range rec.Plan.Steps {
		out = append(out, fmt.Sprintf("%d %s", s.Number, st[s.ID]))
	}
	return strings.Join(out, ", ")
}

func (f *svcFixture) step(t *testing.T, planID string, number int64) koewire.PlanStep {
	t.Helper()
	rec := f.get(t, planID)
	for _, s := range rec.Plan.Steps {
		if s.Number == number {
			return s
		}
	}
	t.Fatalf("no step #%d", number)
	return koewire.PlanStep{}
}

// closes is the whole of an agent that closes its step having changed no
// file.
func (f *buildFixture) closes(t *testing.T, number int64) {
	t.Helper()
	j := f.agent(t, number)
	if err := f.finish(t, number, handoff(fmt.Sprintf("step %d", number))); err != nil {
		t.Fatalf("finish_step of #%d: %v", number, err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
}

// asks is the whole of an agent that stops its step with a question.
func (f *buildFixture) asks(t *testing.T, number int64) {
	t.Helper()
	j := f.agent(t, number)
	if err := f.finish(t, number, plans.StepReport{Outcome: plans.StepQuestion, Reason: "Which one?"}); err != nil {
		t.Fatalf("finish_step of #%d: %v", number, err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
}

func (f *buildFixture) completed(t *testing.T, planID string) plans.Record {
	t.Helper()
	rec := f.get(t, planID)
	if rec.Plan.Status != koewire.PlanStatusCompleted || len(f.running()) != 0 {
		t.Fatalf("the plan is %s, working %v (%s)", rec.Plan.Status, f.working(), f.statuses(t, planID))
	}
	return rec
}

// answer answers the stopped step ref names and waits for what follows.
func (f *buildFixture) answer(t *testing.T, planID, ref, text string) {
	t.Helper()
	if _, _, err := f.runs.AnswerStep(planID, ref, text); err != nil {
		t.Fatalf("answer_step of %s: %v", ref, err)
	}
	f.runs.Wait()
}
func detailCode(err error) string {
	var re *rpc.Error
	if !errors.As(err, &re) || re.Detail == nil {
		return ""
	}
	return re.Detail.Code
}
