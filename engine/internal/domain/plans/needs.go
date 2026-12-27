// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strconv"

	"koecode.ai/engine/internal/wire/koewire"
)

// What a plan needs is a view of its saved state, never a memory of the
// events that told it: the one place that decides what counts. Its needs
// are a stopped step, an agent held by something
// the user has to do (its credentials, or an agent not allowed in plans),
// and the plan paused for
// lack of disk. Each has who answers for it (the plan's owner, Koe for the
// disk), a key and the moment it began, both
// read from what is saved, so a restart keeps them and a new appearance
// changes the key. A hold by a usage limit or the service ends by itself,
// and a completed plan is only news (Info).

// NeedKind is what a plan needs.
type NeedKind string

const (
	NeedAgentHeld  NeedKind = "agent_held"
	NeedDiskPaused NeedKind = "disk_paused"
	// NeedStepStopped is a stopped step of a plan made of steps: the one
	// kind of what such a plan has stopped.
	NeedStepStopped NeedKind = "step_stopped"
)

// Need is one thing a plan needs.
type Need struct {
	Kind NeedKind
	// WorkStepID is the stopped step, in a plan made of steps.
	WorkStepID string
	Agent      string
	Hold       koewire.PlanHoldCause
	// Responsible is who answers for it.
	Responsible PlanOwner
	// Key lasts as long as this appearance of the need does.
	Key []string
	// Since is when it began, in milliseconds since 1970-01-01 UTC.
	Since int64
}

// InfoKind is news of a plan that needs nothing.
type InfoKind string

const (
	InfoCompleted InfoKind = "completed"
)

// Info is news of a plan for To.
type Info struct {
	Kind  InfoKind
	To    PlanOwner
	Key   []string
	Since int64
}

// PlanNeeds is what a plan needs and its news.
type PlanNeeds struct {
	Needs []Need
	Info  []Info
}

// NeedsOf is what the plan rec needs, given its owner (RunService.Owner):
// a pure reading of its saved state, by what the plan is made of
// (planModel.needs).
func NeedsOf(rec *Record, owner PlanOwner) PlanNeeds {
	return (stepModel{}).needs(rec, owner)
}

// needMaker makes a need of the plan's owner that began at at (0: when the
// plan last moved), with its key.
type needMaker func(kind NeedKind, at int64, key ...string) Need

// launchedNeeds is what a launched plan needs, whatever it is made of: the
// news of its completion; while it is open, what of it is stopped and
// waits for someone, which its model gives (stopped), an agent held that
// only the user can bring back, and a pause for lack of disk, which is
// Koe's. since is when the plan last moved.
func launchedNeeds(rec *Record, owner PlanOwner, since int64, stopped func(need needMaker) []Need) PlanNeeds {
	p := &rec.Plan
	if p.Run == nil {
		return PlanNeeds{}
	}
	need := func(kind NeedKind, at int64, key ...string) Need {
		if at == 0 {
			at = since
		}
		return Need{Kind: kind, Responsible: owner, Since: at, Key: append([]string{string(kind)}, key...)}
	}
	var out PlanNeeds
	switch p.Status {
	case koewire.PlanStatusCompleted:
		at := since
		if p.FinishedAt != nil {
			at = *p.FinishedAt
		}
		out.Info = append(out.Info, Info{Kind: InfoCompleted, To: owner, Since: at, Key: []string{string(InfoCompleted), strconv.FormatInt(at, 10)}})
		return out
	case koewire.PlanStatusRunning, koewire.PlanStatusPaused, koewire.PlanStatusNeedsAttention:
	default:
		return out
	}
	out.Needs = stopped(need)
	for _, h := range p.Run.Holds {
		if h.Cause != koewire.PlanHoldCauseCredentials && h.Cause != koewire.PlanHoldCauseUnavailable {
			continue
		}
		began := rec.HoldsSince[h.Agent]
		n := need(NeedAgentHeld, began, h.Agent, string(h.Cause), strconv.FormatInt(began, 10))
		n.Agent, n.Hold = h.Agent, h.Cause
		out.Needs = append(out.Needs, n)
	}
	if p.Status == koewire.PlanStatusPaused && rec.DiskPausedAt != 0 {
		n := need(NeedDiskPaused, rec.DiskPausedAt, strconv.FormatInt(rec.DiskPausedAt, 10))
		n.Responsible = KoeOwner
		out.Needs = append(out.Needs, n)
	}
	return out
}

// Needs resolves a plan's needs with the current owner. Koe takes over
// if a responsible session no longer exists.
func (rs *RunService) Needs(rec *Record) PlanNeeds {
	pn := NeedsOf(rec, rs.Owner(rec))
	for i := range pn.Needs {
		r := &pn.Needs[i].Responsible
		if id := r.Session(); id != "" && !rs.isKoe(id) {
			if _, ok := rs.sessionProject(id); !ok {
				*r = KoeOwner
			}
		}
	}
	return pn
}
