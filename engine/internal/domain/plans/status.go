// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// plan_status: a short summary of a launched plan, read when wanted. The
// routine events (a step done, an agent relaunched, a wait for disk, the
// machine asleep) reach no session any more, so the owner and Koe find
// them here, with the last of them. What the step's agents wrote (a
// question, why an attempt failed) goes inside the data mark.

// StatusMax is the most characters a plan's StatusReport takes.
const StatusMax = 4000

// recentEventsMax is how many events of each plan RecentEvents keeps.
const recentEventsMax = 10

// RecentEvent is one of a plan's last events, for plan_status.
type RecentEvent struct {
	At   time.Time
	Kind RunEventKind
	// Line is the event in a few words: what the step's agents wrote goes
	// inside the data mark.
	Line string
}

// recentEvents are the last events of each plan, kept in memory: a
// restart starts them anew.
type recentEvents struct {
	mu     sync.Mutex
	byPlan map[string][]RecentEvent
}

// remember keeps ev among its plan's last events.
func (rs *RunService) remember(rec *Record, ev RunEvent) {
	line := eventBrief(rec, ev)
	if line == "" {
		return
	}
	r := &rs.recent
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byPlan == nil {
		r.byPlan = map[string][]RecentEvent{}
	}
	list := append(r.byPlan[ev.PlanID], RecentEvent{At: rs.cfg.Now(), Kind: ev.Kind, Line: line})
	if len(list) > recentEventsMax {
		list = slices.Clone(list[len(list)-recentEventsMax:])
	}
	r.byPlan[ev.PlanID] = list
}

// RecentEvents are the plan's last events since the engine started,
// oldest first, at most 10.
func (rs *RunService) RecentEvents(planID string) []RecentEvent {
	r := &rs.recent
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.byPlan[planID])
}

// eventFacts are what every wording of a plan's event shares (the notice,
// RunEventLine; plan_status, eventBrief): what the event is about, the data
// mark's source of the text it quotes, and the agent of a hold.
type eventFacts struct {
	// has says the event is about a unit of the plan,
	// with that number and title; an event of the plan itself has none.
	has    bool
	number int64
	title  string
	// source names where a quoted text comes from: the unit, or the plan.
	source string
	// agent is the held agent; "its agent" when the hold does not say.
	agent string
}

func factsOf(rec *Record, ev RunEvent) eventFacts {
	m := stepModel{}
	f := eventFacts{source: fmt.Sprintf("plan %d", rec.Plan.Number), agent: "its agent"}
	if number, title, ok := m.eventUnit(rec, ev); ok {
		f.has, f.number, f.title = true, number, title
		f.source = unitSource(m.words().unit, number, rec.Plan.Number)
	}
	if ev.Hold != nil && ev.Hold.Agent != "" {
		f.agent = ev.Hold.Agent
	}
	return f
}

// unitName is the event's unit as «#3 «Title»» (its title a label, clipped
// to max characters; 0 keeps it whole), or other for the plan's own
// events.
func (f eventFacts) unitName(max int, other string) string {
	if !f.has {
		return other
	}
	title := provenance.Label(f.title)
	if max > 0 {
		title = ids.Clip(title, max)
	}
	return numbered(f.number, title)
}

// numbered is a step, as the engine names it:
// its number and its title between its marks, «#3 «Title»». It is the one
// place that form is written, for a step (stepName), for events (eventFacts.unitName); a
// test reads the package's sources for another. title is given as it is to
// be read, on one line and clipped where that is asked.
func numbered(number int64, title string) string {
	return "#" + itoa(number) + " «" + title + "»"
}

// briefPrefix opens the event's line in plan_status: its unit and a colon,
// nothing for the plan's own events.
func (f eventFacts) briefPrefix() string {
	if !f.has {
		return ""
	}
	return f.unitName(40, "") + ": "
}

// unitSource is the data mark's source of the text of a step.
func unitSource(unit string, number, plan int64) string {
	return fmt.Sprintf("%s #%d of plan %d", unit, number, plan)
}

// eventBrief is ev in a few words, for plan_status; RunEventLine is the
// whole notice. The plan's model words its own events (planModel.
// eventBrief); what any plan has is worded here.
func eventBrief(rec *Record, ev RunEvent) string {
	m := stepModel{}
	f := factsOf(rec, ev)
	if line, ok := m.eventBrief(rec, ev, f); ok {
		return line
	}
	unit := f.briefPrefix()
	switch ev.Kind {
	case RunFinished:
		switch ev.Status {
		case koewire.PlanStatusCompleted:
			return "plan completed"
		case koewire.PlanStatusAborted:
			return "plan aborted"
		}
		return "plan needs attention"
	case RunHeld:
		why := ""
		if h := ev.Hold; h != nil {
			why = " (" + string(h.Cause) + ")"
		}
		if ev.Until.IsZero() {
			return unit + f.agent + " held" + why + " until the user allows it in plans or gives its role another agent"
		}
		return unit + f.agent + " held" + why + " until " + clock(ev.Until)
	case RunLowDisk:
		return "plan PAUSED for lack of disk space"
	case RunDiskWait:
		return "a ready " + m.words().unit + " waits for disk"
	case RunLoadWait:
		return "agents wait for the machine's load"
	case RunLoadResumed:
		return "the machine's load is back to normal: agents start again"
	case RunSlept:
		return fmt.Sprintf("the machine slept %d min", int(ev.Slept.Minutes()))
	}
	return ""
}

// oneLine is s on one line, clipped to n characters.
func oneLine(s string, n int) string {
	return ids.Clip(strings.Join(strings.Fields(s), " "), n)
}

// clock is a time as the plans write it (plan_status, the notices, the
// inbox), in the engine's zone.
func clock(t time.Time) string { return t.Local().Format("Mon 2 Jan 15:04") }

// StatusInput is what a plan's StatusReport says besides its record.
type StatusInput struct {
	// Project and Owner are names: the plan's project and its owner
	// («Koe» or the session's name).
	Project, Owner string
	// Events are the plan's RecentEvents.
	Events []RecentEvent
	// LoadWait is the plan's wait for the machine's load (RunService.
	// LoadWait), with its reason; zero when it does not wait.
	LoadWait       time.Time
	LoadWaitReason string
}

// statusParts is a model's part of plan_status (planModel.status): the
// lines after the plan's own, its stopped units, under blockedTitle, and
// its running ones, and what of it waits for something.
type statusParts struct {
	head             []string
	blockedTitle     string
	blocked, running []string
	waits            []string
	// reviews are what each review of the plan found, oldest first; none
	// in a model without them.
	reviews []string
}

// StatusReport is a launched plan's plan_status, in StatusMax characters
// or fewer: its number, title, project, status and owner; then its model's
// part (how far it is, what of it is blocked, with its question inside the
// data mark, and what runs); an agent held or a wait for disk with its
// time; and its last events with their time.
func StatusReport(rec *Record, in StatusInput) string {
	board := Board(rec)
	p := &board
	m := stepModel{}
	parts := m.status(rec, p)
	head := append([]string{
		fmt.Sprintf("Plan %d «%s» of project %s: %s. Owner: %s.", p.Number, ids.Clip(provenance.Label(p.Title), 80), provenance.Label(in.Project), AppStatus(p.Status), in.Owner),
	}, parts.head...)
	blocked, running, reviews := parts.blocked, parts.running, parts.reviews
	waits := append(statusWaits(p, m.words().unit, in, clock), parts.waits...)
	events := make([]string, len(in.Events))
	for i, ev := range in.Events {
		events[i] = "- " + clock(ev.At) + " " + ev.Line
	}
	// The newest events, the first blocked units and the newest reviews
	// are what is kept when it does not fit.
	moreBlocked := 0
	for {
		s := renderStatus(head, parts.blockedTitle, blocked, moreBlocked, running, waits, reviews, events)
		if utf8.RuneCountInString(s) <= StatusMax {
			return s
		}
		switch {
		case len(events) > 1:
			events = events[1:]
		case len(blocked) > 1:
			blocked, moreBlocked = blocked[:len(blocked)-1], moreBlocked+1
		case len(running) > 1:
			running = running[:len(running)-1]
		case len(reviews) > 1:
			reviews = reviews[1:]
		default:
			return ids.Clip(s, StatusMax)
		}
	}
}

// statusWaits are the plan's holds and its wait or pause for disk, with
// their time: a hold's until when, a disk wait's since when (its event,
// when the engine saw it since it started). unit is what the plan is made
// of, and when writes a time: plan_status in the engine's zone (clock),
// the plan's document the same on any machine (docAt).
func statusWaits(p *koewire.Plan, unit string, in StatusInput, when func(time.Time) string) []string {
	events := in.Events
	var out []string
	if p.Run == nil {
		return nil
	}
	if !in.LoadWait.IsZero() {
		out = append(out, "- no new agent starts since "+when(in.LoadWait)+": "+in.LoadWaitReason)
	}
	for _, h := range p.Run.Holds {
		if h.RetryAt == nil {
			out = append(out, fmt.Sprintf("- %s held (%s) until the user allows it in plans or gives its role another agent", h.Agent, h.Cause))
			continue
		}
		out = append(out, fmt.Sprintf("- %s held (%s) until %s", h.Agent, h.Cause, when(time.UnixMilli(*h.RetryAt))))
	}
	since := func(kind RunEventKind) string {
		for i := len(events) - 1; i >= 0; i-- {
			if events[i].Kind == kind {
				return " since " + when(events[i].At)
			}
		}
		return ""
	}
	if d := p.Run.Disk; d != nil {
		gb := func(n *int64) string {
			if n == nil {
				return ""
			}
			return fmt.Sprintf(" (the next build needs about %.1f GB, %.1f GB free)", float64(*n)/1e9, float64(d.FreeBytes)/1e9)
		}
		switch {
		case d.Waiting != nil && *d.Waiting:
			out = append(out, "- a ready "+unit+" waits for disk"+since(RunDiskWait)+gb(d.NeedBytes))
		case p.Status == koewire.PlanStatusPaused && d.NeedBytes != nil:
			out = append(out, "- paused for lack of disk space"+since(RunLowDisk)+gb(d.NeedBytes))
		}
	}
	return out
}

// renderStatus puts StatusReport's parts together.
func renderStatus(head []string, blockedTitle string, blocked []string, moreBlocked int, running, waits, reviews, events []string) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(s); b.WriteByte('\n') }
	for _, s := range head {
		line(s)
	}
	if len(blocked) > 0 {
		line(blockedTitle)
		for _, s := range blocked {
			line(s)
		}
		if moreBlocked > 0 {
			line(fmt.Sprintf("- and %d more (get_plan)", moreBlocked))
		}
	}
	if len(running) > 0 {
		line("Running:")
		for _, s := range running {
			line(s)
		}
	}
	if len(waits) > 0 {
		line("Waiting:")
		for _, s := range waits {
			line(s)
		}
	}
	if len(reviews) > 0 {
		line("Reviews:")
		for _, s := range reviews {
			line(s)
		}
	}
	if len(events) > 0 {
		line("Last events since the engine started, oldest first:")
		for _, s := range events {
			line(s)
		}
	} else {
		line("No events since the engine started.")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Launched reports whether r is a launched plan that is not over (merged,
// aborted or archived): the plans plan_status lists.
func Launched(r *Record) bool { return ownedPlan(r) }

// StatusLine is a launched plan's line in plan_status without a plan: how
// far it is is its model's to say (planModel.progress).
func StatusLine(rec *Record, project, owner string) string {
	board := Board(rec)
	p := &board
	s := fmt.Sprintf("Plan %d «%s» (project %s): %s, %s, owner %s",
		p.Number, ids.Clip(p.Title, 80), project, AppStatus(p.Status), (stepModel{}).progress(p), owner)
	if p.Run != nil && len(p.Run.Holds) > 0 {
		s += ", an agent held"
	}
	if p.Run != nil && p.Run.Disk != nil && p.Run.Disk.Waiting != nil && *p.Run.Disk.Waiting {
		s += ", waiting for disk"
	}
	return s
}
