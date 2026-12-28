// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"context"
	"errors"
	"slices"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The provider classifies every failure of a plan agent, and the plans act
// on that alone, never on a count of failures:
//   - service-side (provider.PrintExit.External: a usage limit, the
//     credentials, the model's service overloaded or unreachable): the
//     agent is held, below;
//   - unavailable (not installed, not signed in, unknown, not allowed in
//     plans: agentUnavailable): held too, until the user fixes it;
//   - cannot run (provider.ErrCannotRun, provider.ErrNoPrintRunner,
//     PrintExit.CannotRun: its binary refuses to execute, or its CLI
//     rejects the engine's arguments): launching again cannot help, so the
//     step waits for the user at once, with the agent's
//     error;
//   - anything else (an exit with no recognised reason, an untyped launch
//     error) is the agent's own failure.
//
// Service-side and unavailable agents say nothing of the step, so none of
// them is counted,
// however often they repeat. They are the agent's, not the plan's: no job
// of any plan is launched on that agent until it may answer again (the
// reset time the message gave, or a backoff), while the jobs on other
// agents go on. Every plan waiting for it shows the hold in its state
// (PlanRunInfo.holds) until it ends, and hears of it once per episode: Koe,
// and the engine's alerts through the plan's state.
// A weekly usage limit once blocked three plans in seconds, every agent
// failing at once and its successor launched straight away.
//
// An agent that got no answer from its service (provider.ExternalNetwork)
// is held with the backoff too, which stays its longest wait. When the
// machine had no network then (RunConfig.Network read offline), the
// network's return wakes it earlier: the engine's watch of the network
// (watchNetwork) ends the hold at once. It never waits for the network
// alone: an agent whose model runs on this machine or the local network
// does not need the internet, and its failure, taken for the network's
// while the internet was down, is tried again at the backoff's end.

// The backoff of a failure that gives no reset time, and the margin after
// one that does.
const (
	heldBackoffFirst = time.Minute
	heldBackoffMax   = 30 * time.Minute
	heldMargin       = time.Minute
)

// agentHold is the hold of one agent's launches; under rs.mu.
type agentHold struct {
	// until: none of its jobs is launched before then.
	until time.Time
	// resetsAt is the reset time the agent gave for until; zero: unknown.
	resetsAt time.Time
	// backoff is the next hold without a reset time.
	backoff time.Duration
	// cause and reason are the latest failure's.
	cause  koewire.PlanHoldCause
	reason koewire.Text
	// told are the plans told of this episode; plans are those whose state
	// shows the hold.
	told, plans map[string]bool
	timer       *time.Timer
	// notInPlans: the user does not allow the agent in plans (the agent
	// settings). It is held, with no time, until they allow it again: the
	// hold ends from AgentSettingsChanged, the only event that changes the
	// answer.
	notInPlans bool
	// awaitsNetwork: every failure that holds it now was for want of a
	// network, while the machine had none. The network's return ends the
	// hold before its time (networkBack); a hold any other cause took
	// part in waits for its time.
	awaitsNetwork bool
}

// heldState is the hold of the launches, by agent id; under rs.mu.
type heldState struct {
	agents map[string]*agentHold
}

// heldWhy is an external failure of an agent: its cause, its reason for
// the user and the reset time it gave (zero: unknown).
type heldWhy struct {
	cause   koewire.PlanHoldCause
	reason  koewire.Text
	retryAt time.Time
}

// exitWhy is the hold of an agent that ended with exit, failed for reason:
// its cause in KoeWire (provider.ExternalCause.HoldCause), the service's
// when its provider named none it knows.
func exitWhy(exit provider.PrintExit, reason koewire.Text) heldWhy {
	cause := exit.Cause.HoldCause()
	if cause == "" {
		cause = koewire.PlanHoldCauseService
	}
	return heldWhy{cause: cause, reason: reason, retryAt: exit.RetryAt}
}

// unavailableWhy is the hold of an agent that could not be launched
// because it is unavailable (agentUnavailable: err): not signed in, or not
// installed or no longer in the catalogue.
func unavailableWhy(err error, reason koewire.Text) heldWhy {
	cause := koewire.PlanHoldCauseUnavailable
	if errors.Is(err, provider.ErrAgentNotSignedIn) {
		cause = koewire.PlanHoldCauseCredentials
	}
	return heldWhy{cause: cause, reason: reason}
}

// heldAgent says no job may be launched on agent now: the user does not
// allow it in plans, or its hold lasts until a time to come. The caller
// holds rs.mu.
func (rs *RunService) heldAgent(agent string) bool {
	h := rs.held.agents[agent]
	return h != nil && (h.notInPlans || rs.cfg.Now().Before(h.until))
}

// waitsFor says no job may be launched on agent now: it is held, or the
// user does not allow it in plans, which holds it. The caller holds rs.mu.
func (rs *RunService) waitsFor(agent string) bool {
	if rs.agents.notInPlans(agent) {
		rs.holdNotInPlans(agent)
		return true
	}
	return rs.heldAgent(agent)
}

// holdNotInPlans holds agent's launches while the user does not allow it
// in plans. Its running jobs finish; nothing is counted against any step.
// The hold has no time: the plans waiting for it go on when it is allowed
// again (AgentSettingsChanged). The caller holds rs.mu.
func (rs *RunService) holdNotInPlans(agent string) {
	if rs.held.agents == nil {
		rs.held.agents = map[string]*agentHold{}
	}
	h := rs.held.agents[agent]
	if h == nil {
		h = &agentHold{told: map[string]bool{}, plans: map[string]bool{}}
		rs.held.agents[agent] = h
	}
	if h.notInPlans {
		return
	}
	rs.log.Info("plan agent held: the user does not allow it in plans", "agent", agent)
	h.notInPlans = true
	h.cause, h.reason = koewire.PlanHoldCauseUnavailable, texts.PlanHoldNotAllowed(provider.AgentName(context.Background(), rs.agents.catalog, agent))
	h.resetsAt, h.until = time.Time{}, time.Time{}
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
}

// AgentSettingsChanged: the user's agent settings changed. An agent allowed
// in plans again is no longer held, and the plans waiting for it go on; one
// no longer allowed is held at the next launch of its jobs. Every launched
// plan is scheduled again, so the default agent of plans and the holds
// apply at once. The steps that have not started say what they would be
// launched with now.
func (rs *RunService) AgentSettingsChanged() {
	rs.svc.store.refreshLaunches("")
	if rs.cfg.Runner == nil {
		return
	}
	rs.lock()
	for agent, h := range rs.held.agents {
		if h.notInPlans && !rs.agents.notInPlans(agent) {
			rs.log.Info("plan agent allowed in plans again: its jobs go on", "agent", agent)
			h.notInPlans = false
			h.until, h.resetsAt = time.Time{}, time.Time{}
			if h.timer != nil {
				h.timer.Stop()
				h.timer = nil
			}
		}
	}
	rs.unlock()
	rs.Pump("")
}

// ProjectAgentChanged: the project's own agent or its model
// (Project.agent, Project.model) is another one now, or the project has
// none any more; was is the agent it had, "" for none. The steps that have
// not started say what they would be launched with now. The agents that work go on with theirs. Its launched plans are
// scheduled again at once, so one that waited for the agent it had goes on
// with the new one instead of waiting for that hold to end: the hold leaves
// its state first, and comes back only if something of the plan still waits
// for it.
func (rs *RunService) ProjectAgentChanged(projectID, was string) {
	rs.svc.store.refreshLaunches(projectID)
	if rs.cfg.Runner == nil {
		return
	}
	projectID = ids.Norm(projectID)
	if was == deref(rs.agents.project(projectID).Agent) {
		return // another model: no plan waits for it
	}
	rs.lock()
	// The one that worked before: the project's, or the default of plans
	// where that one was passed over.
	left := []string{was, planAgent(rs.agents.settings)}
	for _, rec := range rs.svc.store.Launched() {
		if rec.Plan.ProjectID == projectID {
			rs.leaveHolds(&rec, left)
		}
	}
	rs.unlock()
	rs.Pump("")
}

// leaveHolds takes the holds of agents out of the plan's state; the holds
// themselves stay for whoever waits for those agents. The caller holds
// rs.mu.
func (rs *RunService) leaveHolds(rec *Record, agents []string) {
	for _, agent := range agents {
		if h := rs.held.agents[agent]; h != nil {
			delete(h.plans, rec.Plan.ID)
		}
	}
	rs.dropHolds(rec, func(x koewire.PlanAgentHold) bool { return slices.Contains(agents, x.Agent) })
}

// jobAgent is the catalogue id of the agent of j: the one it was launched
// on, or the one its role resolves to now when it never started. The
// caller holds rs.mu.
func (rs *RunService) jobAgent(j *runJob) string {
	if j.job.AgentID != "" {
		return j.job.AgentID
	}
	if rec, err := rs.svc.store.Get(j.job.PlanID); err == nil {
		return j.planner.agentOf(&rec, j.job, rs.agents.planAgent(rec.Plan.ProjectID))
	}
	return rs.agents.planAgent(j.projectID)
}

// holdAgent: an agent of the unit unitID of the plan
// failed through no fault of its own (why). The caller holds rs.mu.
func (rs *RunService) holdAgent(planID, unitID, agent string, why heldWhy) {
	now := rs.cfg.Now()
	if rs.held.agents == nil {
		rs.held.agents = map[string]*agentHold{}
	}
	h := rs.held.agents[agent]
	if h == nil {
		h = &agentHold{told: map[string]bool{}, plans: map[string]bool{}}
		rs.held.agents[agent] = h
	}
	held := now.Before(h.until)
	until := why.retryAt.Add(heldMargin)
	if why.retryAt.IsZero() {
		if h.backoff <= 0 {
			h.backoff = heldBackoffFirst
		}
		until = now.Add(h.backoff)
		// Agents that were already running fail too: they do not
		// lengthen the wait.
		if !held {
			h.backoff = min(2*h.backoff, heldBackoffMax)
		}
	}
	h.cause, h.reason = why.cause, why.reason
	// The network's return ends only a hold of the network's alone: a
	// usage limit or the service's failure, before or after it, still
	// holds the agent for its own time.
	h.awaitsNetwork = why.cause == koewire.PlanHoldCauseNetwork && rs.networkState() == platform.NetOffline && (h.awaitsNetwork || !held)
	if until.After(h.until) {
		h.until = until
		h.resetsAt = why.retryAt
		if h.timer != nil {
			h.timer.Stop()
		}
		h.timer = time.AfterFunc(until.Sub(now)+time.Second, func() { rs.holdOver(agent) })
	}
	rs.log.Warn("plan agent held: it could not work", "agent", agent, "plan", planID, "unit", unitID,
		"until", h.until, "cause", h.cause, "awaits_network", h.awaitsNetwork, "reason", why.reason.Text)
	for p := range h.plans {
		if p != planID {
			rs.showHold(p, "", agent)
		}
	}
	rs.showHold(planID, unitID, agent)
}

// holdExternal: the job's agent ended through no fault of its own
// (exit.External), failed for reason: it is held (holdAgent), and nothing
// is counted against its plan. The caller holds rs.mu.
func (rs *RunService) holdExternal(j *runJob, exit provider.PrintExit, reason koewire.Text) {
	rs.holdAgent(j.job.PlanID, j.job.Unit(), rs.jobAgent(j), exitWhy(exit, reason))
}

// holdUnavailable: the job's agent could not be launched because it is
// unavailable (agentUnavailable: err). It is held, as the scheduler would
// have held one not allowed in plans since it was scheduled, and its plan
// waits for it; it returns the plan's notice, which names the agent and
// what is missing. The caller holds rs.mu.
func (rs *RunService) holdUnavailable(j *runJob, err error) koewire.Text {
	reason := rs.agentWaitingText(j, err)
	agent := rs.jobAgent(j)
	if errors.Is(err, provider.ErrAgentNotInPlans) {
		rs.holdNotInPlans(agent)
		rs.showHold(j.job.PlanID, j.job.Unit(), agent)
	} else {
		rs.holdAgent(j.job.PlanID, j.job.Unit(), agent, unavailableWhy(err, reason))
	}
	return reason
}

// showHold: the plan waits for agent, held (the unit unitID of it failed on
// it, or its next launch is on it). Its state shows the hold, and it hears
// of it once per episode. The caller holds rs.mu.
func (rs *RunService) showHold(planID, unitID, agent string) koewire.PlanHoldCause {
	h := rs.held.agents[agent]
	if h == nil {
		return ""
	}
	h.plans[planID] = true
	hold := rs.holdInfo(agent, h)
	rec, err := rs.svc.store.Get(planID)
	if err == nil && rec.Plan.Run != nil && slices.ContainsFunc(rec.Plan.Run.Holds,
		func(x koewire.PlanAgentHold) bool {
			return x.Agent == agent && x.Cause == hold.Cause && equalPtr(x.RetryAt, hold.RetryAt)
		}) {
		// Shown already.
	} else if _, err := rs.svc.store.Update(planID, func(r *Record) error {
		if r.Plan.Run == nil {
			return nil
		}
		same := slices.ContainsFunc(r.Plan.Run.Holds, func(x koewire.PlanAgentHold) bool { return x.Agent == agent && x.Cause == hold.Cause })
		if _, known := r.HoldsSince[agent]; !same || !known {
			if r.HoldsSince == nil {
				r.HoldsSince = map[string]int64{}
			}
			r.HoldsSince[agent] = rs.cfg.Now().UnixMilli()
		}
		holds := slices.DeleteFunc(slices.Clone(r.Plan.Run.Holds), func(x koewire.PlanAgentHold) bool { return x.Agent == agent })
		r.Plan.Run.Holds = append(holds, hold)
		return nil
	}); err != nil {
		rs.log.Error("plan's agent hold not recorded", "plan", planID, "agent", agent, "err", err)
	}
	if !h.told[planID] {
		h.told[planID] = true
		rs.emit((stepModel{}).about(RunEvent{Kind: RunHeld, PlanID: planID, Reason: h.reason.Text, Until: h.until, Hold: &hold}, unitID))
	}
	return hold.Cause
}

// equalPtr says a and b are both nil, or point to equal values.
func equalPtr[T comparable](a, b *T) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

// holdInfo is agent's hold as the plans show it. A hold with a time
// carries it (retry_at); the not-allowed hold has none: it ends when the
// user allows the agent.
func (rs *RunService) holdInfo(agent string, h *agentHold) koewire.PlanAgentHold {
	name := provider.AgentName(context.Background(), rs.agents.catalog, agent)
	if h.notInPlans {
		return koewire.PlanAgentHold{Agent: agent, Cause: koewire.PlanHoldCauseUnavailable, Text: texts.PlanHoldNotAllowed(name)}
	}
	retryAt := h.until.UnixMilli()
	hold := koewire.PlanAgentHold{Agent: agent, Cause: h.cause, RetryAt: &retryAt}
	switch {
	case h.cause == koewire.PlanHoldCauseUsageLimit && !h.resetsAt.IsZero():
		ms := h.resetsAt.UnixMilli()
		hold.ResetsAt = &ms
		hold.Text = texts.PlanHoldUsageLimit(name, h.resetsAt)
	case h.cause == koewire.PlanHoldCauseUsageLimit:
		hold.Text = texts.PlanHoldUsageLimitUnknown(name, h.until)
	case h.cause == koewire.PlanHoldCauseCredentials:
		hold.Text = texts.PlanHoldCredentials(name, h.until)
	default:
		if !h.resetsAt.IsZero() {
			ms := h.resetsAt.UnixMilli()
			hold.ResetsAt = &ms
		}
		hold.Text = texts.PlanHoldOther(name, h.reason, h.until)
	}
	return hold
}

// refreshHolds drops from the plan's state the holds that ended. The
// caller holds rs.mu.
func (rs *RunService) refreshHolds(rec *Record) {
	run := rec.Plan.Run
	if run == nil || len(run.Holds) == 0 {
		return
	}
	over := func(x koewire.PlanAgentHold) bool { return !rs.heldAgent(x.Agent) }
	if !slices.ContainsFunc(run.Holds, over) {
		return
	}
	for _, x := range run.Holds {
		if h := rs.held.agents[x.Agent]; h != nil && over(x) {
			delete(h.plans, rec.Plan.ID)
		}
	}
	rs.dropHolds(rec, over)
}

// dropHolds takes out of the plan's state the holds drop names, with when
// each began; rec is the plan as saved. The caller holds rs.mu.
func (rs *RunService) dropHolds(rec *Record, drop func(koewire.PlanAgentHold) bool) {
	if run := rec.Plan.Run; run == nil || !slices.ContainsFunc(run.Holds, drop) {
		return
	}
	saved, err := rs.svc.store.Update(rec.Plan.ID, func(r *Record) error {
		if r.Plan.Run != nil {
			r.Plan.Run.Holds = slices.DeleteFunc(r.Plan.Run.Holds, drop)
			if len(r.Plan.Run.Holds) == 0 {
				r.Plan.Run.Holds = nil
			}
			for agent := range r.HoldsSince {
				if !slices.ContainsFunc(r.Plan.Run.Holds, func(x koewire.PlanAgentHold) bool { return x.Agent == agent }) {
					delete(r.HoldsSince, agent)
				}
			}
			if len(r.HoldsSince) == 0 {
				r.HoldsSince = nil
			}
		}
		return nil
	})
	if err != nil {
		rs.log.Error("plan's agent holds not cleared", "plan", rec.Plan.ID, "err", err)
		return
	}
	*rec = saved
}

// holdOver: agent's hold may have ended; the plans waiting for it go on.
func (rs *RunService) holdOver(agent string) {
	rs.lock()
	var waiting []string
	if h := rs.held.agents[agent]; h != nil && !h.notInPlans {
		h.awaitsNetwork = false
		for p := range h.plans {
			waiting = append(waiting, p)
		}
	}
	rs.unlock()
	for _, p := range waiting {
		rs.Pump(p)
	}
}

// networkState is the system's network now; unknown when not watched.
func (rs *RunService) networkState() platform.NetState {
	if rs.cfg.Network == nil {
		return platform.NetUnknown
	}
	s, _ := rs.cfg.Network.State()
	return s
}

// watchNetwork follows the system's network until life ends: each time it
// is no longer offline, the holds that wait for it end (networkBack).
func (rs *RunService) watchNetwork(life context.Context) {
	for {
		state, changed := rs.cfg.Network.State()
		if state != platform.NetOffline {
			rs.networkBack()
		}
		select {
		case <-life.Done():
			return
		case <-changed:
		}
	}
}

// networkBack: the system's network is no longer offline. The holds of
// failures for want of it alone (awaitsNetwork) end before their time,
// with their backoff, and the plans waiting for them go on at once; a hold
// another cause took part in waits for its time.
func (rs *RunService) networkBack() {
	rs.lock()
	var waiting []string
	now := rs.cfg.Now()
	for agent, h := range rs.held.agents {
		if !h.awaitsNetwork {
			continue
		}
		h.awaitsNetwork = false
		if !h.resetsAt.IsZero() || !now.Before(h.until) {
			continue
		}
		rs.log.Info("plan agent's hold over: the network came back", "agent", agent)
		h.until, h.backoff = now, 0
		if h.timer != nil {
			h.timer.Stop()
			h.timer = nil
		}
		if !h.notInPlans {
			for p := range h.plans {
				waiting = append(waiting, p)
			}
		}
	}
	rs.unlock()
	for _, p := range waiting {
		rs.Pump(p)
	}
}

// agentWorked: an agent ended after doing real work on agent, so its
// service answers: once the agent's hold is over, its episode ends
// (backoff and notices start over). The caller holds rs.mu.
func (rs *RunService) agentWorked(agent string, exit provider.PrintExit) {
	if exit.External || (exit.Usage.Turns <= 1 && exit.Usage.InputTokens == 0) {
		return
	}
	h := rs.held.agents[agent]
	if h == nil || rs.heldAgent(agent) {
		return
	}
	h.backoff = 0
	clear(h.told)
}

// stopHold stops the holds' timers (Stop).
func (rs *RunService) stopHold() {
	for _, h := range rs.held.agents {
		if h.timer != nil {
			h.timer.Stop()
		}
	}
}

// SubscriptionWarned: the engine's meter warned that agent's subscription
// is close to its limit. Each launched plan with a job running on that
// agent, or waiting for it, gets a usage_warning alert and its owner hears it, Koe included.
func (rs *RunService) SubscriptionWarned(w koewire.SubscriptionWarning) {
	if rs.cfg.Runner == nil || w.AgentID == "" {
		return
	}
	rs.lock()
	seen := map[string]bool{}
	for _, j := range rs.runs {
		if seen[j.job.PlanID] || rs.jobAgent(j) != w.AgentID {
			continue
		}
		seen[j.job.PlanID] = true
		warning := w
		rs.emit(RunEvent{Kind: RunUsageWarning, PlanID: j.job.PlanID, Warning: &warning})
	}
	rs.unlock()
}

// cannotRun: the agent of a job cannot run at all: its provider
// cannot run plan agents, its binary refuses to execute, or its CLI
// rejects the engine's arguments.
func cannotRun(err error) bool {
	return errors.Is(err, provider.ErrNoPrintRunner) || errors.Is(err, provider.ErrCannotRun)
}
