// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"slices"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/wire/koewire"
)

// IsOpen: still being defined or carried out (PlanStatus.isOpen).
func IsOpen(s koewire.PlanStatus) bool {
	switch s {
	case koewire.PlanStatusDrafting, koewire.PlanStatusRunning, koewire.PlanStatusPaused, koewire.PlanStatusNeedsAttention:
		return true
	}
	return false
}

// HoldsFolders: launched and holding worktrees, so its folders are taken
// (PlanStatus.holdsFolders).
func HoldsFolders(s koewire.PlanStatus) bool {
	return s == koewire.PlanStatusRunning || s == koewire.PlanStatusPaused || s == koewire.PlanStatusNeedsAttention
}

// OpenRank orders open plans, the one most in need of the user first
// (PlanStatus.openRank).
func OpenRank(s koewire.PlanStatus) int {
	switch s {
	case koewire.PlanStatusNeedsAttention:
		return 0
	case koewire.PlanStatusRunning:
		return 1
	case koewire.PlanStatusPaused:
		return 2
	case koewire.PlanStatusDrafting:
		return 3
	}
	return 4
}

// The saved record

// recordVersion is the version of a plan's file.
const recordVersion = 1

type Record struct {
	// Immutable scheduling snapshot, shared by readers and never persisted.
	readyReasons map[string]koewire.PlanReadyReason
	Version      int          `json:"version"`
	Plan         koewire.Plan `json:"plan"`
	// StepsPrivate keeps the execution state that never travels on the wire.
	StepsPrivate map[string]StepPrivate `json:"steps_private,omitempty"`
	// DiskPausedAt is the mark of a pause for lack of disk: when it began,
	// 0 when the plan is not paused for disk (pauseForDisk sets it;
	// resuming, aborting or archiving the plan clears it, so the user's own
	// pause is never taken for one). HoldsSince, by agent, is when the
	// agent's current hold began (its cause changing begins a new one).
	// Milliseconds since 1970-01-01 UTC. The key of each need (needs.go)
	// carries it, so a new pause or hold is a new need, not the one already
	// withdrawn.
	DiskPausedAt int64            `json:"disk_paused_at,omitempty"`
	HoldsSince   map[string]int64 `json:"holds_since,omitempty"`
	// Decisions are what the owner of a plan made of steps decided while
	// it ran, oldest first (step_decisions.go): the plan's document reads
	// them.
	Decisions []Decision `json:"decisions,omitempty"`
	// Integrated is how a merged plan came to be so (integrated.go); nil
	// in one that is not merged, and in one merged before this was kept.
	Integrated *Integrated `json:"integrated,omitempty"`
	// Document marks a plan whose PLAN.md the engine maintains.
	Document bool `json:"document,omitempty"`
}

// AddUsage is AgentUsage's +: times, turns and tokens add; the cost adds
// when either reported one; the models are a's then b's new ones.
func AddUsage(a, b koewire.AgentUsage) koewire.AgentUsage {
	out := koewire.AgentUsage{
		WallClockMs:  a.WallClockMs + b.WallClockMs,
		Turns:        a.Turns + b.Turns,
		InputTokens:  a.InputTokens + b.InputTokens,
		OutputTokens: a.OutputTokens + b.OutputTokens,
	}
	switch {
	case a.CostMicroUsd != nil:
		c := *a.CostMicroUsd
		if b.CostMicroUsd != nil {
			c += *b.CostMicroUsd
		}
		out.CostMicroUsd = &c
	case b.CostMicroUsd != nil:
		c := *b.CostMicroUsd
		out.CostMicroUsd = &c
	}
	models := slices.Clone(a.Models)
	for _, m := range b.Models {
		if !slices.Contains(a.Models, m) {
			models = append(models, m)
		}
	}
	if len(models) > 0 {
		out.Models = models
	}
	return out
}

func (r *Record) normalize() {
	r.Version = recordVersion
	p := &r.Plan
	normalizeSteps(p)
	r.Document = true
}

// Board is the plan as clients get it: a copy with the status of every
// step derived now, without what the record keeps
// private nor the steps' long texts (listSteps).
func Board(r *Record) koewire.Plan { return board(r, nil) }

// board is Board with what launch says each step that has not started
// would be launched with (Store.launches); nil: that is not told.
func board(r *Record, launch launchOf) koewire.Plan {
	p := jsonfile.Clone(r.Plan)
	listSteps(r, &p, nil, launch)
	return p
}

// Summary is the plan as plan.list lists it (list_plans).
func Summary(r *Record) koewire.PlanSummary {
	p := &r.Plan
	sum := koewire.PlanSummary{
		ID:         p.ID,
		ProjectID:  p.ProjectID,
		Number:     p.Number,
		Title:      p.Title,
		Status:     p.Status,
		CreatedAt:  p.CreatedAt,
		FinishedAt: p.FinishedAt,
	}
	if HasSteps(p) {
		sum.StepCount = new(int64(len(p.Steps)))
		done := 0
		for i := range p.Steps {
			if stepSettled(&p.Steps[i]) {
				done++
			}
		}
		sum.DoneStepCount = new(int64(done))
	}
	return sum
}
