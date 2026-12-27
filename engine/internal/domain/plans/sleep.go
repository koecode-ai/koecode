// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"context"
	"fmt"
	"slices"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// While plans run, the agents' limits and watchdog count awake time, so the
// hours asleep do not count; the plan records them (its time asleep, and
// a line of its recent events in plan_status) and the note of an agent
// cut off then says so. No session is told: a sleep needs no one, like the
// waits for the machine's load or for disk (ownerEvent).

// MinSleep is the shortest sleep recorded.
const MinSleep = time.Minute

// SleepCheck is how often the watcher compares the awake and the wall
// clocks.
const SleepCheck = 15 * time.Second

type sleepSpan struct{ start, end int64 }

// WatchSleep watches the machine's sleeps until ctx ends: every check it
// compares the time awake with the wall-clock time, and a gap of
// MinSleep or more is a sleep that ended now. every is SleepCheck when 0.
func (rs *RunService) WatchSleep(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = SleepCheck
	}
	clock := rs.cfg.Clock
	awake, wall := clock.Awake(), clock.Wall()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a, w := clock.Awake(), clock.Wall()
		if slept := platform.Asleep(awake, a, wall, w); slept >= MinSleep {
			rs.Slept(w.Add(-slept), w)
		}
		awake, wall = a, w
	}
}

// Slept records a sleep of the machine from start to end: every running plan
// with agents working or attempts in flight adds it to its sleep time;
// RunSlept goes to its recent events (plan_status), not to its owner.
func (rs *RunService) Slept(start, end time.Time) {
	span := sleepSpan{start: start.UnixMilli(), end: max(start.UnixMilli(), end.UnixMilli())}
	rs.lock()
	defer rs.unlock()
	rs.sleeps = append(rs.sleeps, span)
	if n := len(rs.sleeps); n > 50 {
		rs.sleeps = rs.sleeps[n-50:]
	}
	d := time.Duration(span.end-span.start) * time.Millisecond
	if d < MinSleep {
		return
	}
	for _, rec := range rs.svc.store.All() {
		if !launchedPlan(&rec) {
			continue
		}
		if rs.agentsOfPlan(rec.Plan.ID) == 0 && !(stepModel{}).working(&rec.Plan) {
			continue
		}
		if _, err := rs.svc.store.Update(rec.Plan.ID, func(r *Record) error {
			r.AddSleep(span.start, span.end)
			return nil
		}); err != nil {
			rs.log.Error("plan's sleep not recorded", "plan", rec.Plan.ID, "err", err)
			continue
		}
		rs.log.Info("the machine slept while the plan ran", "plan", rec.Plan.ID, "minutes", int(d.Minutes()))
		rs.emit(RunEvent{Kind: RunSlept, PlanID: rec.Plan.ID, Slept: d})
	}
}

// sleptSince is how long the machine slept since start (unix ms).
func (rs *RunService) sleptSince(start int64) time.Duration {
	now := rs.now()
	var total int64
	for _, s := range rs.sleeps {
		if lo, hi := max(s.start, start), min(s.end, now); hi > lo {
			total += hi - lo
		}
	}
	return time.Duration(total) * time.Millisecond
}

// KoeDiskFooter is what Koe's notice of a plan paused for lack of disk
// tells it: the machine is Koe's, whoever owns the plan.
const KoeDiskFooter = "The machine is yours, whoever owns the plan: free space (old build output and build caches, finished plans' worktrees) " +
	"and resume the plan with resume_plan, or escalate with post_decision naming the plan and why it is stopped. " +
	"If your turn ends with the plan still paused and nothing escalated, the user is alerted."

// ownerEvent reports whether ev reaches the plan's owner: something of the
// plan stopped and waits for someone,
// the plan finished (completed, needs attention or aborted), a block of it
// was delivered to the plan branch, an agent held and the plan paused for
// lack of disk. The plan's end and a block delivered are news: they leave
// no need of the plan (NeedsOf), so they block nobody. The rest is
// routine progress, waits for the machine's load or for disk however long
// they last included: it reaches no session (plan_status shows it).
func ownerEvent(ev RunEvent) bool {
	switch ev.Kind {
	case RunBlocked, RunFinished, RunDelivered, RunHeld, RunLowDisk:
		return true
	}
	return false
}

// emit hands a run event to Events and, when it is one of the owner's
// events, to the plan's owner (toOwner). Called under rs.mu, it runs once
// the lock is released.
// An owner's event is counted on its way (RecomputeNeeds), so the plan's
// new need does not block anybody before its message is posted.
func (rs *RunService) emit(ev RunEvent) {
	if ownerEvent(ev) {
		rs.blocks.departing(ev.PlanID)
	}
	rs.post(func() { rs.deliverEvent(ev) })
}

func (rs *RunService) deliverEvent(ev RunEvent) {
	if ownerEvent(ev) {
		defer func() {
			rs.blocks.arrived(ev.PlanID)
			rs.RecomputeNeeds()
		}()
	}
	if rs.cfg.Events != nil {
		rs.cfg.Events(ev)
	}
	rec, err := rs.svc.store.Get(ev.PlanID)
	if err != nil {
		return
	}
	rs.remember(&rec, ev)
	rs.toOwner(&rec, ev)
}

// recipient is the session that gets an owner's messages: the owner
// session, Koe's session for Koe, none for the user (the engine's alerts
// show the user's plans).
func (rs *RunService) recipient(o PlanOwner) string {
	switch o.Kind {
	case koewire.PlanOwnerKindSession:
		return o.SessionID
	case koewire.PlanOwnerKindKoe:
		return rs.koeSession()
	}
	return ""
}

// koeSession is Koe's session id, "" when there is none.
func (rs *RunService) koeSession() string {
	if rs.cfg.KoeSession == nil {
		return ""
	}
	return rs.cfg.KoeSession()
}

// toOwner hands an owner's event of the plan to its owner as a `[KoeCode]`
// notice: to the owner session, or to Koe's session as to any owner; the
// user gets none. A pause for lack of disk goes to Koe whoever the owner
// is, and an owner session gets it too, as news.
func (rs *RunService) toOwner(rec *Record, ev RunEvent) {
	if !ownerEvent(ev) || rs.cfg.Notices == nil {
		return
	}
	owner := rs.Owner(rec)
	if ev.Kind == RunLowDisk {
		planID := rec.Plan.ID
		stillPaused := func() bool {
			cur, err := rs.svc.store.Get(planID)
			return err == nil && cur.Plan.Status == koewire.PlanStatusPaused && cur.DiskPausedAt != 0
		}
		if koe := rs.koeSession(); koe != "" {
			n := rs.ownerNotice(rec, ev, RunEventLine(rec, ev))
			n.Footer, n.Relevant = KoeDiskFooter, stillPaused
			rs.cfg.Notices.Post(koe, n)
		}
		if owner.Kind == koewire.PlanOwnerKindSession {
			n := rs.ownerNotice(rec, ev, lowDiskNews(ev))
			n.Relevant = stillPaused
			rs.cfg.Notices.Post(owner.SessionID, n)
		}
		return
	}
	line := RunEventLine(rec, ev)
	to := rs.recipient(owner)
	if line == "" || to == "" {
		return
	}
	rs.cfg.Notices.Post(to, rs.ownerNotice(rec, ev, line))
}

// lowDiskNews is the owner session's line of a pause for lack of disk:
// news, since Koe answers for the disk.
func lowDiskNews(ev RunEvent) string {
	return "plan PAUSED for lack of disk space: " + ev.Reason + ". Koe takes care of it (it frees space and resumes the plan, or tells the user): nothing for you to do."
}

// ownerNotice is the owner's notice of ev.
func (rs *RunService) ownerNotice(rec *Record, ev RunEvent, line string) Notice {
	planID := rec.Plan.ID
	return Notice{
		Header: fmt.Sprintf("Plan %d «%s» (%s)", rec.Plan.Number, provenance.Label(rec.Plan.Title), provenance.Label(rs.svc.projectName(rec.Plan.ProjectID))),
		Line:   line,
		Footer: (stepModel{}).words().footer,
		PlanID: planID,
		Relevant: func() bool {
			_, err := rs.svc.store.Get(planID)
			return err == nil
		},
	}
}

// handOver moves a plan's messages to its new owner (also when the owner
// session was deleted): what the old owner had not received yet of the
// plan leaves its queue and is dropped, and the new owner, a session or Koe,
// gets a message with what the plan needs now that it answers for. The
// user gets none: the engine's alerts show the user's plans. When the old
// owner keeps answering for something of the plan (Koe, for the disk), it
// is told that again. The old owner's block by the plan goes with the next
// RecomputeNeeds, which this runs.
func (rs *RunService) handOver(planID string, fromOwner, toOwner PlanOwner) {
	if rs.cfg.Notices != nil {
		if from := rs.recipient(fromOwner); from != "" && from != rs.recipient(toOwner) {
			if taken := rs.cfg.Notices.Take(from, planID); len(taken) > 0 && fromOwner.Kind == koewire.PlanOwnerKindKoe {
				rs.TellNeeds(planID, KoeOwner)
			}
		}
		rs.tellMoved(planID, fromOwner, toOwner)
	}
	rs.RecomputeNeeds()
}

// tellMoved tells the new owner to what the plan planID needs now that it
// answers for and that the old owner from did not: what moved with the
// change (the disk stays Koe's).
func (rs *RunService) tellMoved(planID string, from, to PlanOwner) {
	dest := rs.recipient(to)
	if dest == "" {
		return
	}
	rec, err := rs.svc.store.Get(planID)
	if err != nil {
		return
	}
	before := NeedsOf(&rec, from).Needs
	for _, n := range NeedsOf(&rec, to).Needs {
		if rs.recipient(n.Responsible) != dest {
			continue
		}
		if slices.ContainsFunc(before, func(b Need) bool { return slices.Equal(b.Key, n.Key) && b.Responsible == n.Responsible }) {
			continue
		}
		rs.cfg.Notices.Post(dest, rs.needNotice(&rec, n))
	}
}

// aborted tells the plan's owner that a launched plan was aborted. The
// app has no such event, so neither Events nor the clients' alert hear of
// it.
func (rs *RunService) aborted(rec *Record) {
	r := *rec
	rs.post(func() {
		ev := RunEvent{Kind: RunFinished, PlanID: r.Plan.ID, Status: koewire.PlanStatusAborted}
		rs.remember(&r, ev)
		rs.toOwner(&r, ev)
	})
}

// RunEventLine is the line of an owner's event (ownerEvent) in the
// `[KoeCode]` digest; "" for the events that reach no session (a step
// done, a relaunch, a wait for disk or for the load,
// a sleep: plan_status shows them). An agent held and a pause for lack of
// disk are worded here for any plan; the rest is the plan's model's
// (planModel.eventLine). What the plan's agents wrote (a question, why an
// agent was held) goes inside the data mark.
func RunEventLine(rec *Record, ev RunEvent) string {
	m := stepModel{}
	w, f := m.words(), factsOf(rec, ev)
	unit := f.unitName(0, w.unit)
	reason := func(s string) string { return provenance.Data(f.source, oneLine(s, 300)) }
	switch ev.Kind {
	case RunHeld:
		agent, why := f.agent, ""
		if h := ev.Hold; h != nil {
			switch h.Cause {
			case koewire.PlanHoldCauseUsageLimit:
				why = " (" + agent + " reached its usage limit; it carries on by itself)"
			case koewire.PlanHoldCauseCredentials:
				why = " (" + agent + " is not signed in or its session expired: the user must sign in to it)"
			}
		}
		if ev.Until.IsZero() {
			return unit + ": " + agent + " is not allowed in plans — " + reason(ev.Reason) +
				". Nothing is counted against the " + w.unit + ": no job of any plan starts on " + agent +
				" (jobs on other agents go on) until the user allows it in plans again or gives its role another agent; then the plan carries on by itself. Tell the user."
		}
		return unit + ": " + agent + " could not work, through no fault of the " + w.unit + why + " — " + reason(ev.Reason) +
			". Nothing is counted against the " + w.unit + ": no job of any plan starts on " + agent + " before " + clock(ev.Until) +
			" (jobs on other agents go on), then the plan carries on by itself. If it is the credentials, tell the user."
	case RunLowDisk:
		return "plan PAUSED for lack of disk space: " + ev.Reason + ". Not even one " + w.agents + " fits " +
			"(a build that fills the disk stops the whole machine); the agents already running finish their step. " +
			"Free space (old build output and caches, finished plans' worktrees) and resume it with resume_plan."
	}
	return m.eventLine(rec, ev, f)
}

// planAbortedLine is the owner's line of a plan aborted, and
// reviewAndIntegrate what follows a plan's completion, whatever it is made
// of and whoever owns it: the user's agreement integrates it, and Koe on
// its own only what its plan rules allow (autonomy.IntegrateRefusal).
const planAbortedLine = "plan aborted: its agents were stopped and nothing more runs"

func reviewAndIntegrate(rec *Record) string {
	branch := ""
	if rec.Plan.Run != nil {
		branch = rec.Plan.Run.Branch
	}
	return "The branch " + branch + " waits for the user's review; integrate it with integrate_plan when they agree, or, Koe on its own, " +
		"when it is a plan Koe may integrate so (it stops on conflicts without touching their checkout)."
}

// AddSleep records a sleep of the machine while the plan ran: its total and
// the last one.
func (r *Record) AddSleep(startedAt, endedAt int64) {
	p := &r.Plan
	p.SleepMs = new(deref(p.SleepMs) + max(0, endedAt-startedAt))
	p.LastSleepStartedAt = new(startedAt)
	p.LastSleepEndedAt = new(endedAt)
}
