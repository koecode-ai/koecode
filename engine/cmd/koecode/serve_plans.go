// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"path/filepath"
	"slices"
	"sync"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/builtin"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// buildPlans is the plans' build phase: the plans, the run service that
// carries out the launched plans, and what keeps the machine awake while
// plan agents work. startServices starts their watches and registers their
// closer, "plans", which stops them before the plan agents are closed
// (drain).
func (e *engine) buildPlans(st *starting) error {
	hooks, log := st.hooks, e.log
	e.watchNetwork(hooks.network)
	runOwner := func(id string) host.Owner { return host.Owner{Kind: host.OwnerRun, ID: id} }
	runners := builtin.NewPrintRunners(builtin.PrintOptions{
		Claude: builtin.ClaudePrintOptions{
			EngineTag:  e.engineTag(),
			Executable: hooks.printExecutable,
			Shell:      hooks.printShell,
			Env:        hooks.printEnv,
			StallLimit: hooks.printStall,
			Check:      hooks.printStall / 10,
			Clock:      hooks.printClock,
			Start: func(id string, spec term.Spec) (*term.Piped, error) {
				if err := e.host.Open(runOwner(id)); err != nil {
					return nil, err
				}
				return e.host.StartPiped(runOwner(id), builtin.PrintSlot, spec)
			},
			End: func(id string) {
				if err := e.host.CloseOwner(context.Background(), runOwner(id)); err != nil {
					log.Warn("plan agent owner not closed", "job", id, "err", err)
				}
			},
			PIDFile: filepath.Join(e.dirs.State, plans.DirName, "agents.pids"),
			// Every plan agent's watch reads the engine's network.
			Network: e.network,
			Logger:  e.log,
		},
		// The other agents' plan agents are sessions of their providers,
		// whose processes belong to the owner run/<job>.
		Providers: e.agentProviders,
		Catalog:   e.agents,
		// The plan agents' reports of their subscription go to the meter.
		Subscription: e.meter.Report,
		Spawner: func(id string) (provider.Spawner, error) {
			if err := e.host.Open(runOwner(id)); err != nil {
				return nil, err
			}
			return e.host.For(runOwner(id)), nil
		},
		StateDir: filepath.Join(e.dirs.State, plans.DirName, "agents"),
	})
	// The engine's settings of the plans' agents, read at start.
	e.updateProgress()
	planSettings, recovered, err := plans.LoadSettings(filepath.Join(e.dirs.State, plans.DirName))
	if err != nil {
		return err
	}
	if recovered != "" {
		e.log.Warn("plan settings unreadable, moved aside; the defaults apply", "path", recovered)
	}
	// The Plan tab shows the power source, read only while a client of the
	// user's is connected.
	st.power = newPowerSource(e.srv.Registry(), e.userClientConnected, enginePublisher(e.mgr))
	e.notices = plans.NewNotices(plans.NoticesConfig{
		Queue: e.queuePlanNotice, Withdraw: e.withdrawPlanNotices, Coalesce: hooks.noticeCoalesce,
		// What waits for a session changed: so may the blocks by its plans.
		Changed: e.recomputePlanNeeds,
	})
	if err := e.buildPlanServices(st, runners, planSettings); err != nil {
		// The notices' loop is the one thing built here that runs.
		e.notices.Close()
		return err
	}
	return nil
}

// watchNetwork starts the engine's one reading of the system's network,
// before the plans' agents that read it are built: it calls no service,
// so it starts at once, and it stops after the plans. A test's network
// (serveHooks.network) replaces it.
func (e *engine) watchNetwork(test platform.Network) {
	if test != nil {
		e.network = test
		return
	}
	m := platform.StartNetwork(e.log)
	e.network = m
	e.onStop("network", func(stopping) { m.Close() })
}

// buildPlanServices makes the plans' service and the run
// service, which the notices of buildPlans serve.
func (e *engine) buildPlanServices(st *starting, runners provider.PrintRunners, planSettings plans.Settings) error {
	hooks, log := st.hooks, e.log
	// The knowledge plugins of a project for its plan agents, read at each
	// launch.
	pluginDirs := func(projectID string) []string { return e.know.PluginDirs(projectID) }
	planSvc, err := plans.Register(e.srv.Registry(), plans.Deps{
		Dir: filepath.Join(e.dirs.State, plans.DirName), Publisher: e.mgr, Projects: e.mgr, Log: e.log,
		Catalog: e.agents, AgentSettings: e.agentSettings,
	})
	if err != nil {
		return err
	}
	e.planSvc = planSvc
	readLoad := hooks.readLoad
	if readLoad == nil {
		readLoad = platform.NewLoadReader().Read
	}
	freeSpace := platform.FreeSpace
	if hooks.freeSpace != nil {
		freeSpace = hooks.freeSpace
	}
	runs, err := plans.NewRunService(plans.RunConfig{
		Service: planSvc, Settings: planSettings, Log: e.log, Gate: e.gate,
		Runner: runners, Catalog: e.agents, AgentSettings: e.agentSettings, Jobs: e.jobs, MCP: koecodeMCPServer(e.socket, log),
		Notices:        e.notices,
		IsOrchestrator: e.mgr.IsOrchestrator,
		// Koe gets its plans' messages, and every pause for lack of disk,
		// through the notices as any owner session.
		KoeSession: func() string {
			koe, ok := e.mgr.Orchestrator()
			if !ok {
				return ""
			}
			return koe.ID
		},
		// A plan's owner is a saved session of the plan's project.
		SessionProject: func(id string) (string, bool) {
			s, ok := e.mgr.Session(id)
			if s.ProjectID == nil {
				return "", ok
			}
			return *s.ProjectID, ok
		},
		OwnerChanged: e.logPlanOwner,
		// An agent held for want of a network goes on when it comes back.
		Network: e.network,
		// The block of a session by its plans (blocks.go): the classifier
		// shows it, and the alerts tell it by the session's footprint.
		SetPlanNeeds: e.mgr.SetPlanNeeds,
		Available:    e.sessionAvailable,
		QueueHolds:   e.queueHoldsPlan,
		DraftHoldsNotice: func(id, planID string) bool {
			return e.messages != nil && e.messages.Holds(id, func(m messages.Entry) bool {
				return !m.InFlight && m.Origin.Kind == provenance.KindPlan && slices.Contains(m.Refs, planID)
			}) && e.mgr.CanTakeInput(id).Has(session.HoldInputBox)
		},
		Escalated: func(planID string) bool {
			return e.decisions != nil && e.decisions.OpenOnPlan(planID)
		},
		// Co-authorship off: agents get the «no AI attribution» rule.
		DisableCommitAttribution: e.agentSettings.DisableCommitAttribution,
		// A plan held by the usage limit and resumed has it checked again.
		RecheckUsage: func(agent string) bool { return e.usage.Recheck(agent) },
		// A plan's worktree an open session works in is not removed.
		SessionIn: func(dir string) bool {
			for _, id := range e.mgr.Running() {
				if s, ok := e.mgr.Session(id); ok && platform.Within(dir, s.FullPath) {
					return true
				}
			}
			return false
		},
		PluginDirs: pluginDirs,
		// Plan agents build into the plan's folder, each with a TMPDIR of
		// its own removed when it ends, and none starts whose build would
		// not fit on its disk, measured run by run.
		AgentTemp:   plans.AgentTempPrefix(e.dirs.State),
		FreeSpace:   freeSpace,
		Volume:      platform.VolumeID,
		BuildGrowth: filepath.Join(e.dirs.State, plans.DirName, plans.GrowthFileName),
		ReadLoad:    readLoad,
	})
	if err != nil {
		return err
	}
	e.runs = runs
	runs.Register(e.srv.Registry())
	// The machine stays awake while any plan agent works, and the plans
	// record the sleeps that froze them.
	e.keepAwake = platform.NewKeepAwake(e.log)
	e.jobs.OnLive(func(live int) { e.keepAwake.Set(live > 0) })
	// The watches of the sleeps and the power source (startServices) run
	// until the plans stop.
	e.sleepCtx, e.stopSleepWatch = context.WithCancel(context.Background())
	return nil
}

// stopPlans stops the run service and the plans' notices
// before the plan agents are closed (closePlanAgents; the next start
// relieves the agents), ends the sleep watch and lets the machine sleep.
func (e *engine) stopPlans() {
	e.runs.Stop()
	e.notices.Close()
	e.stopSleepWatch()
	e.keepAwake.Close()
}

// closePlanAgents stops the live plan agents (each its own owner run/<job>) as any agent is stopped: SIGTERM
// to their groups, SIGKILL after the grace. None outlives the engine to
// work on beside the agent that relieves it at the next start.
func (e *engine) closePlanAgents(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	live := e.jobs.Live()
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		for _, j := range live {
			wg.Go(func() {
				if err := e.host.CloseOwner(ctx, host.Owner{Kind: host.OwnerRun, ID: j.ID}); err != nil {
					e.log.Warn("plan agent not stopped cleanly", "job", j.ID, "err", err)
				}
			})
		}
		wg.Wait()
		if len(live) > 0 {
			e.log.Info("plan agents stopped", "agents", len(live))
		}
	}()
	return done
}

// planFate is what became of a plan, for the escalations and plan items
// it causes: going on, or which of its four ends it reached.
func (e *engine) planFate(planID string) (autonomy.PlanFate, bool) {
	rec, err := e.planSvc.Store().Get(planID)
	if err != nil {
		return autonomy.PlanGone, false
	}
	switch rec.Plan.Status {
	case koewire.PlanStatusMerged:
		return autonomy.PlanMerged, true
	case koewire.PlanStatusAborted:
		return autonomy.PlanAborted, true
	case koewire.PlanStatusArchived:
		return autonomy.PlanArchived, true
	}
	return autonomy.PlanGoing, true
}

// planProject is a plan's project, for the autonomy log.
func (e *engine) planProject(planID string) string {
	if rec, err := e.planSvc.Store().Get(planID); err == nil {
		return rec.Plan.ProjectID
	}
	return ""
}

// recomputePlanNeeds works out again which sessions their plans block
// (plans.RunService.RecomputeNeeds), once the run service exists.
func (e *engine) recomputePlanNeeds() {
	if e.runs != nil {
		e.runs.RecomputeNeeds()
	}
}

// sessionAvailable reports whether a session can take a plan's message
// now: Koe by the one definition of Koe being available, any other session
// when it is not stopped (also with its agent ended).
func (e *engine) sessionAvailable(id string) bool {
	if e.mgr.IsOrchestrator(id) {
		return e.mgr.KoeAvailability().Available
	}
	s, ok := e.mgr.Session(id)
	// One the engine's own stop stopped is reopened at the start: it is
	// not stopped by anyone, and its queue waits for it.
	return ok && (s.Status != koewire.SessionStatusStopped || e.mgr.Reopening(id))
}

// queueHoldsPlan reports whether a message of plan planID waits in the
// session's queue (its Refs), also one queued before a restart.
func (e *engine) queueHoldsPlan(id, planID string) bool {
	if e.messages == nil {
		return false
	}
	return e.messages.Holds(id, func(m messages.Entry) bool {
		return m.Origin.Kind == provenance.KindPlan && slices.Contains(m.Refs, planID)
	})
}

// queuePlanNotice hands a plan's [KoeCode] digest for the session that
// asked for the work to its delivery queue, under messageID, with the
// provenance of origin plan: the queue delivers it when the session can
// take input and reports what became of it (reportMessage).
func (e *engine) queuePlanNotice(sessionID, messageID string, d plans.NoticeDigest) plans.Delivery {
	r := e.messages.Post(messages.Entry{ID: messageID, Target: sessionID, Text: d.Text, Kind: messages.KindNotice,
		Origin: provenance.Plan(d.PlanID), Refs: d.PlanIDs})
	if r.Outcome == messages.Rejected {
		return plans.Drop
	}
	return plans.Queued
}

// withdrawPlanNotices takes the plan digests messageIDs out of the
// session's queue, but one in flight (a plan's new owner gets them): none
// when it could not be saved (the queue logs it), as they still go.
func (e *engine) withdrawPlanNotices(sessionID string, messageIDs []string) []string {
	var out []string
	taken, _ := e.messages.Withdraw(sessionID, func(m messages.Entry) bool { return slices.Contains(messageIDs, m.ID) })
	for _, m := range taken {
		out = append(out, m.ID)
	}
	return out
}
