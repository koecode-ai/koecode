// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"slices"
	"sync"

	"koecode.ai/engine/internal/term"
)

// An agent may tell its terminal its state with the OSC 7501 Program
// Status Protocol (term/programstatus.go), which the session's terminal
// speaks: it answers the probe of an agent that asks for one, and gives
// the session every report (term.Spec.ProgramStatus). ProgramStatus is the
// adapter from those reports to the session's signals: it keeps only the
// agent's own reports (the app check), the last state, whether the agent
// reports at all, and one rule every agent measured so far follows:
// working after blocked means the call the agent asked about goes ahead
// (whether that closes its request is the profile's, WentOnGrants).
//
// What each state means beyond that is the agent's, as measured for it:
// which states are at rest (AtRest; an agent may report done in the middle
// of a turn, between a model answer with tool calls and the calls, so done
// is no turn's end by itself), and what a blocked report is about. The text
// of a report (msg) is never read: the protocol says it carries no meaning.

// ProgramStatus is what a session keeps of its agent's reports.
type ProgramStatus struct {
	// App is the agent's identifier in its reports: a report of another
	// app is not the agent's. A report that names no app is taken.
	App string
	// AtRest are the states in which the agent is at rest, for the agent:
	// a call that started before is not what a later blocked report is
	// about.
	AtRest []string

	mu sync.Mutex
	// reports: a report came. The agent is taken to report from its first
	// report, not from its probe: a dialog of its start may be on the
	// screen before the probe, and its report follow the probe in the same
	// output.
	reports bool
	// state is the last report's state.
	state string
}

// StatusReport is one of the agent's reports, with what it says.
type StatusReport struct {
	term.ProgramStatus
	// Prev is the state of the agent's report before this one, empty for
	// its first.
	Prev string
	// AtRest: the agent is at rest (ProgramStatus.AtRest).
	AtRest bool
	// WentOn: working after blocked, the call the agent asked about goes
	// ahead.
	WentOn bool
}

// Report takes one report the terminal gave, and reports false for one
// that is not the agent's own: the terminal's answer to the probe, a
// report of another app, or of a record other than the agent's root one
// (the agent keeps no other).
func (p *ProgramStatus) Report(r term.ProgramStatus) (StatusReport, bool) {
	if r.Probe || r.ID != "" || (r.App != "" && r.App != p.App) {
		return StatusReport{}, false
	}
	p.mu.Lock()
	prev := p.state
	p.reports = true
	p.state = r.State
	p.mu.Unlock()
	return StatusReport{
		ProgramStatus: r,
		Prev:          prev,
		AtRest:        slices.Contains(p.AtRest, r.State),
		WentOn:        r.State == term.StatusWorking && prev == term.StatusBlocked,
	}, true
}

// Blocked reports whether the agent's last report says it waits for the
// user.
func (p *ProgramStatus) Blocked() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state == term.StatusBlocked
}

// Reporting reports whether the agent reports its state: one of its
// reports came.
func (p *ProgramStatus) Reporting() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reports
}
