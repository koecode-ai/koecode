// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"fmt"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
)

// The load guard: while the machine is
// overloaded, no new agent of any plan
// starts; the agents running go on, and nothing is paused or counted. It
// is scheduling only: it spreads agent starts over time on a busy
// machine. It does not make a flaky test pass, and a test that fails
// under load is still a failed check.
//
// The thresholds keep a plan from starting agents while other work, such as
// several test suites at once, already takes the cores or leaves most of the
// ephemeral ports in TIME_WAIT. The load's are looser than the ports': one
// Xcode or Rust build of the plan itself reaches 2 per core, and a plan's
// parallel steps must not be serialised by their own builds. Resuming below
// lower values keeps the guard from flapping.
//
// The load average alone does not say the CPU is short: macOS counts in it
// threads blocked in the kernel (Spotlight reindexing, hundreds of waiting
// services), so it can reach 15 per core with the CPU 53% idle. So the CPU
// stops agents only when the CPU is also busy, as the system's own counters
// of time spent idle and working say (platform.LoadReader): the load average
// tells how many threads want a core, the CPU's busy share whether they are
// getting one. Where the system has no load average (Windows), the busy share
// decides alone.
const (
	// loadStopPerCore: no agent starts above this 1-minute load average
	// per logical core...
	loadStopPerCore = 3.0
	// loadResumePerCore: ...until it is below this one.
	loadResumePerCore = 2.0
	// cpuStopBusy: ...and with the CPU busy this share of its time or
	// more since the previous reading...
	cpuStopBusy = 0.90
	// cpuResumeBusy: ...until it is below this one.
	cpuResumeBusy = 0.75
	// portsStopShare: no agent starts with this share of the ephemeral
	// ports or more in use (TIME_WAIT included)...
	portsStopShare = 0.75
	// portsResumeShare: ...until it is below this one.
	portsResumeShare = 0.60
)

const (
	// loadReadEvery: a reading is reused this long.
	loadReadEvery = 10 * time.Second
	// loadRecheck: while a plan waits, it is scheduled again this often,
	// as the load may be other sessions' and no agent's end would wake it.
	loadRecheck = 30 * time.Second
)

// loadStale: a reading older than this does not carry its hysteresis:
// with nothing asking for a while, the next reading starts afresh.
const loadStale = 2 * time.Minute

// loadState is the guard's state, under rs.mu.
type loadState struct {
	reading platform.MachineLoad
	readAt  time.Time
	// overCPU, overPorts: each signal is over its stop thresholds, or
	// still over its resume ones; each has its own hysteresis, so a stop
	// for the ports does not keep the plan waiting on its own builds' load.
	overCPU, overPorts bool
	// waiting are the plans with an agent to start held back, since when.
	// A wait reaches no session however long it lasts.
	waiting map[string]time.Time
	timer   *time.Timer
}

// overloaded reports whether the machine is too busy to start an agent,
// reading it at most every loadReadEvery. The caller holds rs.mu.
func (rs *RunService) overloaded() bool {
	if rs.cfg.ReadLoad == nil {
		return false
	}
	now := rs.cfg.Now()
	l := &rs.load
	if l.readAt.IsZero() || now.Sub(l.readAt) >= loadReadEvery || now.Before(l.readAt) {
		if !l.readAt.IsZero() && (now.Sub(l.readAt) >= loadStale || now.Before(l.readAt)) {
			l.overCPU, l.overPorts = false, false
		}
		was := l.overCPU || l.overPorts
		l.reading, l.readAt = rs.cfg.ReadLoad(), now
		m := l.reading
		l.overCPU = cpuOver(l.overCPU, m)
		l.overPorts = m.PortsOK && (l.overPorts && m.PortsShare() >= portsResumeShare || !l.overPorts && m.PortsShare() >= portsStopShare)
		if over := l.overCPU || l.overPorts; over != was {
			rs.log.Info("machine load guard", "overloaded", over, "load_per_core", fmt.Sprintf("%.2f", m.LoadPerCore),
				"cpu_busy", fmt.Sprintf("%.2f", m.CPUBusy), "ports_used", m.PortsUsed, "ports_total", m.PortsTotal)
		}
	}
	return l.overCPU || l.overPorts
}

// cpuOver is the CPU's signal, given whether it was over: the CPU is busy
// and, where the system has a load average, more threads want a core
// than there are. A busy share that could not be read stops nothing,
// whatever the load average says.
func cpuOver(was bool, m platform.MachineLoad) bool {
	if !m.CPUOK {
		return false
	}
	if was {
		return m.CPUBusy >= cpuResumeBusy && (!m.LoadOK || m.LoadPerCore >= loadResumePerCore)
	}
	return m.CPUBusy >= cpuStopBusy && (!m.LoadOK || m.LoadPerCore > loadStopPerCore)
}

// loadReason is the wait's reason, in the notices' words: the signals
// that hold the agents back.
func (rs *RunService) loadReason() string {
	m, l := rs.load.reading, &rs.load
	var why []string
	if l.overCPU {
		if m.LoadOK {
			why = append(why, fmt.Sprintf("load %.1f per core with the CPU %.0f%% busy (agents start again below %.1f per core or %.0f%% busy)",
				m.LoadPerCore, 100*m.CPUBusy, loadResumePerCore, 100*cpuResumeBusy))
		} else {
			why = append(why, fmt.Sprintf("the CPU %.0f%% busy (agents start again below %.0f%%)", 100*m.CPUBusy, 100*cpuResumeBusy))
		}
	}
	if l.overPorts {
		why = append(why, fmt.Sprintf("%d of %d ephemeral ports in use, %.0f%% (agents start again below %.0f%%)",
			m.PortsUsed, m.PortsTotal, 100*m.PortsShare(), 100*portsResumeShare))
	}
	if len(why) == 0 {
		return "the machine is overloaded"
	}
	return "the machine is overloaded: " + strings.Join(why, ", ")
}

// LoadWait is the plan's wait for the machine's load, for plan_status:
// since when and why; false when it does not wait.
func (rs *RunService) LoadWait(planID string) (time.Time, string, bool) {
	rs.lock()
	defer rs.unlock()
	since, ok := rs.load.waiting[ids.Norm(planID)]
	if !ok {
		return time.Time{}, "", false
	}
	return since, rs.loadReason(), true
}

// loadCheck is schedule's view of the load for one plan: read when its
// first agent is about to start.
type loadCheck struct {
	rs     *RunService
	planID string
	asked  bool
	held   bool
}

// busy says whether the agent about to start must wait for the load.
func (c *loadCheck) busy() bool {
	if !c.asked {
		c.asked = true
		c.held = c.rs.overloaded()
	}
	return c.held
}

// done records whether the plan waits for the load once schedule went
// through it. The caller holds rs.mu.
func (c *loadCheck) done() {
	rs := c.rs
	if !c.asked {
		// Nothing to start this time (a hold, no slot, a busy worktree):
		// the next pass that asks decides.
		return
	}
	if rs.load.waiting == nil {
		rs.load.waiting = map[string]time.Time{}
	}
	since, was := rs.load.waiting[c.planID]
	now := rs.cfg.Now()
	if !c.held {
		if was {
			delete(rs.load.waiting, c.planID)
			rs.log.Info("plan no longer waits for the machine's load", "plan", c.planID, "waited", now.Sub(since).Round(time.Second))
			rs.emit(RunEvent{Kind: RunLoadResumed, PlanID: c.planID})
		}
		return
	}
	if !was {
		rs.load.waiting[c.planID] = now
		rs.log.Info("plan waits for the machine's load", "plan", c.planID, "reason", rs.loadReason())
		rs.emit(RunEvent{Kind: RunLoadWait, PlanID: c.planID, Reason: rs.loadReason()})
	}
	rs.recheckLoad()
}

// recheckLoad schedules the waiting plans again in loadRecheck, once.
// The caller holds rs.mu.
func (rs *RunService) recheckLoad() {
	if rs.load.timer != nil || rs.stopping {
		return
	}
	rs.load.timer = time.AfterFunc(loadRecheck, func() {
		rs.lock()
		defer rs.unlock()
		rs.load.timer = nil
		if rs.stopping {
			return
		}
		// One pass schedules every launched plan.
		first := ""
		for p := range rs.load.waiting {
			first = p
			break
		}
		if first != "" {
			rs.pump(first)
		}
	})
}

// stopLoad stops the recheck: the engine is stopping. The caller holds
// rs.mu.
func (rs *RunService) stopLoad() {
	if rs.load.timer != nil {
		rs.load.timer.Stop()
		rs.load.timer = nil
	}
}

// forgetLoad drops a plan that no longer runs (paused, aborted, done)
// from the guard's waits: a wait after it resumes starts anew. The caller
// holds rs.mu.
func (rs *RunService) forgetLoad(planID string) {
	delete(rs.load.waiting, planID)
}
