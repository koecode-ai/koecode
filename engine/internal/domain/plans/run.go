// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/turngate"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The run service carries out launched plans. This file is its start: the
// checks with their texts, the workspace and the plan marked running.

// RunConfig is what the run service needs.
type RunConfig struct {
	// Service is the plans' service (required).
	Service *Service
	// Settings are the engine's settings of the plans' agents.
	Settings Settings
	// Started is told of every plan started, after it is saved (the
	// scheduler pumps it); nil is nobody.
	Started func(planID string)
	// Now dates the start and the attempts; time.Now when nil.
	Now func() time.Time
	Log *slog.Logger
	// RecheckUsage asks the agent's usage of its vendor again, for a plan
	// held by its usage limit and resumed; the answer comes to
	// UsageChecked. It reports whether it can for that agent; nil can for
	// none. It must not block: it is called with the service locked.
	RecheckUsage func(agent string) bool

	// Step agents. Without a Runner
	// the service only starts plans and never schedules an agent.
	//
	// Runner gives the executor of the agents by agent kind.
	Runner provider.PrintRunners
	// Catalog resolves the agent of each role; nil: every agent id is its kind.
	Catalog provider.AgentCatalog
	// AgentSettings are the user's agent settings: the default agent of
	// plans and the agents plans may use (AgentSettingsChanged); nil:
	// Claude Code and every agent.
	AgentSettings AgentSettings
	// Gate is the engine's turn gate, which every launch goes through
	// (nil: none).
	Gate *turngate.Gate
	// Jobs is the table of live plan agents the MCP admission reads
	// (required with Runner).
	Jobs *JobTable
	// MCP is the engine's `koecode mcp` server; each agent gets a copy
	// with its role and step in Env.
	MCP *provider.MCPServer
	// PluginDirs are the knowledge plugin folders of a project (nil: none).
	PluginDirs func(projectID string) []string
	// Notices takes the plan's events for its owner session (nil: none).
	Notices *Notices
	// Events is told of every event of a launched plan (nil: nobody).
	Events func(RunEvent)
	// IsOrchestrator reports whether a session is Koe (nil: no session
	// is).
	IsOrchestrator func(sessionID string) bool
	// KoeSession is Koe's session id, "" when there is none (nil: none).
	// Koe gets a plan's messages through Notices as any owner session.
	KoeSession func() string
	// SessionProject is the project of a saved session of this engine, ok
	// false when there is none: a plan's owner must exist, and be in the
	// plan's project to be given it (nil: every session exists).
	SessionProject func(sessionID string) (projectID string, ok bool)
	// OwnerChanged is told of every change of a plan's owner, saved
	// (owner.go): the autonomy log writes it (nil: nobody).
	OwnerChanged func(OwnerChange)
	// SetPlanNeeds says which plans session sessionID answers for leave it
	// blocked, and since when (unix ms), each time that changes
	// (RecomputeNeeds; nil: no session is ever blocked by its plans).
	SetPlanNeeds func(sessionID string, planIDs []string, since int64)
	// Available reports whether a session can take a plan's message now:
	// for Koe, the one definition of Koe being available; for any other
	// session, that it is not stopped (nil: every session is).
	Available func(sessionID string) bool
	// QueueHolds reports whether a message of plan planID waits in the
	// session's delivery queue, also one queued before a restart (nil:
	// none).
	QueueHolds func(sessionID, planID string) bool
	// DraftHoldsNotice reports a completion notice still queued behind a
	// draft. A later draft must not resurface news already delivered.
	DraftHoldsNotice func(sessionID, planID string) bool
	// Escalated reports whether one of Koe's escalations about plan planID
	// is open (nil: none).
	Escalated func(planID string) bool
	// DisableCommitAttribution adds the «no AI attribution» rule to the
	// agents' system prompt (nil: never).
	DisableCommitAttribution func() bool
	// Clock measures the machine's sleeps; platform.AwakeClock when nil.
	Clock platform.Clock
	// Network is the system's network (platform.Network): an agent held
	// for want of a network while it reads offline goes on when it comes
	// back (held.go). Nil: not watched, as platform.UnknownNetwork.
	Network platform.Network
	// SessionIn says an engine session is open in dir or below it: such a
	// worktree is not removed (nil: none is).
	SessionIn func(dir string) bool
	// AgentTemp is the start of the agents' own TMPDIRs
	// (AgentTempPrefix); "" leaves them the engine's (buildenv.go).
	AgentTemp string
	// FreeSpace reads the free space of the disk holding a path
	// (platform.FreeSpace); nil never checks it.
	FreeSpace func(path string) (uint64, error)
	// Volume names the disk holding a path (platform.VolumeID): the disk
	// guard sums the agents writing on the same one. Nil, or a path it
	// cannot read, counts as one disk for all.
	Volume func(path string) (string, error)
	// BuildGrowth is the file of what each worktree's first run of a role
	// left on the disk, kept between plans (disk.go); "" keeps it in
	// memory only.
	BuildGrowth string
	// AfterFunc runs fn after d, as time.AfterFunc (nil), and returns what
	// stops it: the tests run the disk guard's checks by hand.
	AfterFunc func(d time.Duration, fn func()) (stop func() bool)
	// ReadLoad reads how busy the machine is (platform.LoadReader.Read)
	// for the load guard (load.go); nil never holds an agent back.
	ReadLoad func() platform.MachineLoad
}

// RunService runs the launched plans. It is safe for concurrent use.
type RunService struct {
	cfg RunConfig
	svc *Service
	log *slog.Logger
	// agents launches the plan agents (launcher.go).
	agents agentLauncher
	steps  *stepPlanner
	// endLife ends the launches held by the turn gate (Stop).
	endLife context.CancelFunc

	// startMu guards starting, alone: Starting is asked under the store's
	// lock (archive and delete check it there), while the scheduler holds
	// mu when it reads the store, so it must not wait for mu. It is taken
	// last, never held while taking another lock.
	startMu sync.Mutex
	// starting are the plans between the launch check and being marked
	// running (git runs in between): their folders count as taken. Written
	// under mu and startMu, read under either.
	starting map[string]bool
	// integrating are the plans being integrated (under startMu alone).
	integrating map[string]bool

	// mu is the run lock (planner.go, «Locks»): it guards what follows, down
	// to load, and what the planner keeps. git and the agents run outside
	// it.
	mu sync.Mutex

	// runs are the live plan agents, by job id.
	runs map[string]*runJob
	// busy are worktrees with git work in flight between two agents
	// (commit after a report, cleanup after a review, lane merges),
	// counted: nothing else may start there.
	busy map[string]int
	// preparing are worktrees an agent is about to start in (git runs
	// first), with their project: each takes an agent slot (reserve).
	preparing map[string]string
	// providing are the plans whose missing working copies are being made
	// (extendWorkspace): git work that keeps the plan moving.
	providing map[string]bool
	// mergeLocks serialise the lane merges into each plan worktree.
	mergeLocks map[string]*sync.Mutex
	// merging are the steps whose lane is being merged into the
	// plan branch (outside mu), with their plan; mergeDone (on mu) is
	// signalled when one is recorded. A skip or an abort waits for them
	// (mergeLane).
	merging   map[string]string
	mergeDone *sync.Cond
	// recent are each plan's last events, for plan_status (status.go).
	recent recentEvents
	// sleeps are the machine's recent sleeps (wall-clock ms).
	sleeps []sleepSpan
	// wg counts the goroutines doing git between two agents (Wait).
	wg sync.WaitGroup
	// ends counts the launched agents whose end has not run (WaitAgentEnds).
	ends agentEnds
	// stopping: the engine is shutting down (Stop).
	stopping bool
	// held holds the launches after a failure that was not the agents'
	// (held.go).
	held heldState
	// disk is the disk accounting: the runs' growths, what the running
	// agents may still write and the plans waiting for disk (disk.go).
	disk diskState
	// growths are the first runs' growths, kept between plans (growth.go).
	growths *growthStore
	load    loadState

	// outbox are the calls out of the plans made under mu (the events for
	// the clients, the notices and Koe's wake), run in order once mu is
	// released (unlock), by one goroutine at a time (deliverMu).
	outboxMu  sync.Mutex
	outbox    []func()
	deliverMu sync.Mutex

	// blocks is what RecomputeNeeds keeps (blocks.go).
	blocks blockState
}

// lock takes the scheduler's lock.
func (rs *RunService) lock() { rs.mu.Lock() }

// unlock releases it and then delivers what was posted under it: Koe's
// wake may be busy typing its digest, and nothing else of the plans must
// wait for that.
func (rs *RunService) unlock() {
	rs.mu.Unlock()
	rs.deliver()
}

// post queues a call out of the plans for after the lock.
func (rs *RunService) post(fn func()) {
	rs.outboxMu.Lock()
	rs.outbox = append(rs.outbox, fn)
	rs.outboxMu.Unlock()
}

// deliver runs the posted calls in order. Whoever delivers drains the
// queue; a call posted meanwhile is taken by it, or by the loop's next turn
// once it lets go.
func (rs *RunService) deliver() {
	for {
		if !rs.deliverMu.TryLock() {
			return
		}
		for {
			rs.outboxMu.Lock()
			if len(rs.outbox) == 0 {
				rs.outboxMu.Unlock()
				break
			}
			fn := rs.outbox[0]
			rs.outbox = rs.outbox[1:]
			rs.outboxMu.Unlock()
			fn()
		}
		rs.deliverMu.Unlock()
		rs.outboxMu.Lock()
		empty := len(rs.outbox) == 0
		rs.outboxMu.Unlock()
		if empty {
			return
		}
	}
}

// NewRunService returns the run service.
func NewRunService(cfg RunConfig) (*RunService, error) {
	if cfg.Service == nil {
		return nil, errors.New("plans: the run service needs the Service")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.Runner != nil && cfg.Jobs == nil {
		return nil, errors.New("plans: the run service's agents need the job table")
	}
	if cfg.Clock == nil {
		cfg.Clock = platform.AwakeClock
	}
	life, endLife := context.WithCancel(context.Background())
	rs := &RunService{
		cfg: cfg, svc: cfg.Service, log: log, starting: map[string]bool{},
		agents: agentLauncher{runners: cfg.Runner, jobs: cfg.Jobs, mcp: cfg.MCP, plugins: cfg.PluginDirs, now: cfg.Now,
			agentChooser: agentChooser{catalog: cfg.Catalog, settings: cfg.AgentSettings, projects: cfg.Service.projects}, gate: cfg.Gate, life: life},
		endLife: endLife,
		runs:    map[string]*runJob{}, busy: map[string]int{}, preparing: map[string]string{},
		providing:  map[string]bool{},
		mergeLocks: map[string]*sync.Mutex{}, merging: map[string]string{},
	}
	growths, recovered, err := openGrowths(cfg.BuildGrowth)
	if err != nil {
		endLife()
		return nil, fmt.Errorf("plans: the builds' growths: %w", err)
	}
	if recovered != "" {
		log.Warn("the builds' growths could not be read: moved aside, measured again", "path", recovered)
	}
	rs.growths = growths
	rs.mergeDone = sync.NewCond(&rs.mu)
	rs.integrating = map[string]bool{}
	rs.steps = newStepPlanner(rs)
	cfg.Service.integrating = rs.Integrating
	cfg.Service.retired = rs.retired
	cfg.Service.stepsEdited = rs.stepsEdited
	cfg.Service.starting = rs.Starting
	if cfg.Runner != nil && cfg.Network != nil {
		go rs.watchNetwork(life)
	}
	return rs, nil
}

// Settings are the settings the service runs with.
func (rs *RunService) Settings() Settings { return rs.cfg.Settings }

// Starting says the plan is being started. Such a plan cannot be archived or deleted.
func (rs *RunService) Starting(planID string) bool {
	rs.startMu.Lock()
	defer rs.startMu.Unlock()
	return rs.starting[ids.Norm(planID)]
}

// Integrating says the plan is being integrated (asked under the store's
// lock, like Starting).
func (rs *RunService) Integrating(planID string) bool {
	rs.startMu.Lock()
	defer rs.startMu.Unlock()
	return rs.integrating[ids.Norm(planID)]
}

// startIntegrating marks the plan as being integrated, so archiving or
// deleting it waits (retireProblem, errIntegrating) and no second removal of
// its workspace runs beside this one: it is the one mark the engine's
// integration (integrateWith) and the removal it does at its start
// (detectIntegrated) both take. ok is false when the plan is already being
// integrated, and then done is a no-op; otherwise done releases the mark.
func (rs *RunService) startIntegrating(planID string) (ok bool, done func()) {
	planID = ids.Norm(planID)
	rs.startMu.Lock()
	defer rs.startMu.Unlock()
	if rs.integrating[planID] {
		return false, func() {}
	}
	rs.integrating[planID] = true
	return true, func() {
		rs.startMu.Lock()
		delete(rs.integrating, planID)
		rs.startMu.Unlock()
	}
}

// setStarting marks or unmarks the plan as being started; the caller holds
// rs.mu.
func (rs *RunService) setStarting(planID string, on bool) {
	rs.startMu.Lock()
	defer rs.startMu.Unlock()
	if on {
		rs.starting[planID] = true
	} else {
		delete(rs.starting, planID)
	}
}

// blockingPlans are the plans that keep r from launching: launched (or
// launching) in overlapping folders. The caller holds rs.mu.
func (rs *RunService) blockingPlans(r *Record) []koewire.PlanFolderOverlap {
	return rs.svc.Overlaps(r, func(o *koewire.Plan) bool { return HoldsFolders(o.Status) || rs.starting[o.ID] })
}

// launchConflict is the refusal to launch p next to blocking; nil without
// one.
func launchConflict(p *koewire.Plan, blocking []koewire.PlanFolderOverlap) *rpc.Error {
	if len(blocking) == 0 {
		return nil
	}
	list := make([]string, len(blocking))
	for i, b := range blocking {
		list[i] = "plan " + itoa(b.Number) + " «" + b.Title + "» (" + AppStatus(b.Status) + ") works in " + strings.Join(b.Folders, ", ")
	}
	return rpc.New(koewire.RPCErrorCodeConflict,
		strings.Join(list, "; ")+". Plans of a project run at the same time only in separate folders: start plan "+
			itoa(p.Number)+" when that one closes.")
}

// StartResult is a started plan and start_plan's warning: completed plans
// not integrated yet that work in the same folders, and repositories whose
// branch is behind its upstream (or could not be compared with it).
type StartResult struct {
	Record  Record
	Warning string
}

// launchIssue is why the plan p cannot be launched, nil when it can: its
// model's reasons (planner.launchIssue). Called without the run lock, and
// again under the store's lock: it only reads p.
func (rs *RunService) launchIssue(p *koewire.Plan) *rpc.Error {
	if p.Status == koewire.PlanStatusDrafting && !HasSteps(p) {
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "plan "+itoa(p.Number)+" has no steps: add them (add_steps) before starting it",
			texts.PlanErrorNoSteps())
	}
	return rs.steps.launchIssue(p)
}

// Start launches the plan: it checks it can be launched, makes its workspace
// (a worktree per repository on a new branch, a lane for each step with its
// own working copy, the build folder) and marks it running. A failure undoes
// what it created; the user's checkout is only read. actor's session, if any,
// started it and gets its notices.
func (rs *RunService) Start(planID string, actor Actor) (StartResult, error) {
	planID = ids.Norm(planID)
	rec, err := rs.svc.store.Get(planID)
	if err != nil {
		return StartResult{}, err
	}
	p := &rec.Plan
	if issue := rs.launchIssue(p); issue != nil {
		return StartResult{}, issue
	}
	project, ok := rs.svc.projects.Project(p.ProjectID)
	rs.lock()
	if rs.starting[planID] {
		rs.unlock()
		return StartResult{}, rpc.New(koewire.RPCErrorCodeConflict, "plan "+itoa(p.Number)+" is being started; wait for it")
	}
	if c := launchConflict(p, rs.blockingPlans(&rec)); c != nil {
		rs.unlock()
		return StartResult{}, c
	}
	if !ok {
		rs.unlock()
		return StartResult{}, rpc.New(koewire.RPCErrorCodeNotFound, "the plan's project no longer exists")
	}
	// Until the plan is saved running, a hold of its project (the app's
	// import) sees it being launched; a project held refuses it.
	launched, err := rs.svc.beginLaunch(planID, p.ProjectID)
	if err != nil {
		rs.unlock()
		return StartResult{}, err
	}
	defer launched()
	rs.setStarting(planID, true)
	rs.unlock()
	defer func() {
		rs.lock()
		rs.setStarting(planID, false)
		rs.unlock()
	}()

	layout, err := rs.steps.layout(p, project, rs.cfg.Settings.Worktrees())
	if err != nil {
		return StartResult{}, err
	}
	run, err := CreateWorkspace(layout, rs.log.With("plan", planID))
	if err != nil {
		if pe, ok := errors.AsType[*rpc.Error](err); ok {
			return StartResult{}, pe
		}
		return StartResult{}, rpc.New(koewire.RPCErrorCodeConflict, "could not create the plan's worktrees: "+saidBy(err))
	}
	setOwner(&Record{Plan: koewire.Plan{Run: &run}}, rs.ownerOf(actor))
	started := rs.cfg.Now().UnixMilli()
	saved, err := rs.svc.store.Update(planID, func(r *Record) error {
		// Edited meanwhile: it must still be launchable.
		if issue := rs.launchIssue(&r.Plan); issue != nil {
			return issue
		}
		r.Plan.Run = &run
		r.Plan.Status = koewire.PlanStatusRunning
		r.Plan.StartedAt = &started
		rs.steps.launched(r)
		return nil
	})
	if err != nil {
		logLeftovers(rs.log, "unrecorded start: left in place", UndoWorkspace(run), "plan", planID)
		return StartResult{}, err
	}
	rs.log.Info("plan started", "plan", planID, "number", saved.Plan.Number, "branch", run.Branch)
	if rs.cfg.Started != nil {
		rs.cfg.Started(planID)
	}
	rs.Pump(planID)
	warnings := []string{}
	if w := rs.unintegratedWarning(&saved); w != "" {
		warnings = append(warnings, w)
	}
	warnings = append(warnings, upstreamWarnings(run.Worktrees)...)
	return StartResult{Record: saved, Warning: strings.Join(warnings, " ")}, nil
}

// upstreamWarnings tells, per repository, that the branch the plan started
// from is behind its upstream as last fetched: the plan starts from the
// local branch and does not include those commits. A comparison git could
// not make is told with git's reason; neither stops the start. A detached
// HEAD, a branch with no upstream, up to date or ahead tell nothing.
func upstreamWarnings(worktrees []koewire.PlanWorktree) []string {
	var out []string
	for _, w := range worktrees {
		if w.BaseBranch == nil {
			continue
		}
		branch := *w.BaseBranch
		behind, upstream, err := gitBehindUpstream(branch, w.RepoRoot)
		switch {
		case err != nil:
			out = append(out, "Repository "+w.RepoRoot+": could not compare branch "+branch+" with its upstream: "+saidBy(err)+".")
		case behind > 0:
			commits := "commits"
			if behind == 1 {
				commits = "commit"
			}
			out = append(out, "Repository "+w.RepoRoot+": branch "+branch+" is "+itoa(int64(behind))+" "+commits+" behind its upstream "+upstream+
				" (as last fetched); the plan starts from the local "+branch+" and does not include them: tell the user.")
		}
	}
	return out
}

// unintegratedWarning is start_plan's warning about completed plans, not
// integrated yet, that work in the same folders; "" when none.
func (rs *RunService) unintegratedWarning(r *Record) string {
	overlaps := rs.svc.Overlaps(r, func(o *koewire.Plan) bool { return o.Status == koewire.PlanStatusCompleted })
	if len(overlaps) == 0 {
		return ""
	}
	list := make([]string, len(overlaps))
	for i, o := range overlaps {
		list[i] = "plan " + itoa(o.Number) + " «" + o.Title + "» is completed but not integrated and works in " + strings.Join(o.Folders, ", ")
	}
	return strings.Join(list, "; ") + ". Integrating both plans may conflict: tell the user, and integrate that one first if they agree."
}

// Register serves the run service's methods on reg: plan.start, the
// lifecycle, the owner's reassignment, the steps' (registerSteps).
// Every call is the user's: Actor{user} with the caller's
// device.
func (rs *RunService) Register(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCPlanPause, func(c rpc.Call, p *koewire.PlanPauseParams) (*koewire.PlanPauseResult, error) {
		rec, err := rs.onPlan(p.PlanID, rs.Pause)
		if err != nil {
			return nil, err
		}
		return &koewire.PlanPauseResult{Plan: Summary(&rec)}, nil
	})
	rpc.Handle(reg, koewire.RPCPlanResume, func(c rpc.Call, p *koewire.PlanResumeParams) (*koewire.PlanResumeResult, error) {
		rec, err := rs.onPlan(p.PlanID, func(id string) (Record, error) { return rs.ResumeAs(id, UserActor(c.Principal)) })
		if err != nil {
			return nil, err
		}
		return &koewire.PlanResumeResult{Plan: Summary(&rec)}, nil
	})
	rpc.Handle(reg, koewire.RPCPlanAbort, func(c rpc.Call, p *koewire.PlanAbortParams) (*koewire.PlanAbortResult, error) {
		rec, err := rs.onPlan(p.PlanID, func(id string) (Record, error) { return rs.AbortAs(id, UserActor(c.Principal)) })
		if err != nil {
			return nil, err
		}
		return &koewire.PlanAbortResult{Plan: Summary(&rec)}, nil
	})
	rpc.Handle(reg, koewire.RPCPlanIntegrate, func(c rpc.Call, p *koewire.PlanIntegrateParams) (*koewire.PlanIntegrateResult, error) {
		rec, err := rs.onPlan(p.PlanID, func(id string) (Record, error) {
			return rs.IntegrateAs(id, UserActor(c.Principal), deref(p.AcceptUnreviewed))
		})
		if err != nil {
			return nil, err
		}
		return &koewire.PlanIntegrateResult{Plan: Summary(&rec)}, nil
	})
	rs.registerSteps(reg)
	rpc.Handle(reg, koewire.RPCPlanStart, func(c rpc.Call, p *koewire.PlanStartParams) (*koewire.PlanStartResult, error) {
		if err := uuidParam("plan_id", p.PlanID); err != nil {
			return nil, err
		}
		res, err := rs.Start(p.PlanID, UserActor(c.Principal))
		if err != nil {
			return nil, err
		}
		out := &koewire.PlanStartResult{Plan: Summary(&res.Record), Worktrees: []string{}}
		if run := res.Record.Plan.Run; run != nil {
			out.Branch = run.Branch
			for _, w := range run.Worktrees {
				out.Worktrees = append(out.Worktrees, w.Path)
			}
		}
		if res.Warning != "" {
			out.Warning = &res.Warning
		}
		return out, nil
	})
}

// onPlan checks the plan id and acts on the plan.
func (rs *RunService) onPlan(planID string, act func(string) (Record, error)) (Record, error) {
	if err := uuidParam("plan_id", planID); err != nil {
		return Record{}, err
	}
	return act(planID)
}
