// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"sync"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/mcp/catalog"
)

// JobTable is the registry of the live plan agents' jobs: a
// job is added when its agent is launched and removed when it ends or is
// cancelled. The admission of the local socket (transport.Config.JobOf) and
// mcp.call read it, so an agent, and whatever it starts, reaches the tools
// of its part only while its job is alive. Report accepts finish_step once.
type JobTable struct {
	mu   sync.Mutex
	jobs map[string]*liveJob
	// live are called with the count of live jobs when it changes
	// (OnLive), in order: liveMu serializes the changes with their calls.
	live   []func(int)
	liveMu sync.Mutex
}

type liveJob struct {
	job AgentJob
	// reporting is a report being taken (Report's fn running); reported
	// is one taken.
	reporting, reported bool
}

// The errors of the job table.
var (
	// ErrJobGone is a job that is not alive (never added, ended or
	// cancelled).
	ErrJobGone = errors.New("the plan agent's job is not alive")
	// ErrJobReported is a second report of a job, or one while the first is
	// being taken.
	ErrJobReported = errors.New("the plan agent's job has already reported")
	// ErrJobExists is a job added twice.
	ErrJobExists = errors.New("the plan agent's job is already alive")
)

// NewJobTable is an empty registry.
func NewJobTable() *JobTable {
	return &JobTable{jobs: map[string]*liveJob{}}
}

// Add makes j alive. Its id must not be empty nor alive already.
func (t *JobTable) Add(j AgentJob) error {
	key := ids.Norm(j.ID)
	if key == "" {
		return ErrJobGone
	}
	j.ID = key
	t.liveMu.Lock()
	defer t.liveMu.Unlock()
	t.mu.Lock()
	if _, ok := t.jobs[key]; ok {
		t.mu.Unlock()
		return ErrJobExists
	}
	t.jobs[key] = &liveJob{job: j}
	n, hooks := len(t.jobs), t.live
	t.mu.Unlock()
	for _, h := range hooks {
		h(n)
	}
	return nil
}

// Remove ends the job: from now on its agent's calls are refused. It
// returns the job and whether it reported; ok is false for a job that was
// not alive.
func (t *JobTable) Remove(id string) (j AgentJob, reported, ok bool) {
	t.liveMu.Lock()
	defer t.liveMu.Unlock()
	t.mu.Lock()
	lj, ok := t.jobs[ids.Norm(id)]
	if !ok {
		t.mu.Unlock()
		return AgentJob{}, false, false
	}
	delete(t.jobs, ids.Norm(id))
	n, hooks := len(t.jobs), t.live
	t.mu.Unlock()
	for _, h := range hooks {
		h(n)
	}
	return lj.job, lj.reported, true
}

// OnLive calls fn, outside the table's lock, with the number of live jobs
// each time a job is added or removed: the engine keeps the machine awake
// while any plan agent works (with the platform's tool: the engine has no
// AppKit).
func (t *JobTable) OnLive(fn func(live int)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.live = append(t.live, fn)
}

// Job is the live job id (Jobs).
func (t *JobTable) Job(id string) (AgentJob, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	lj, ok := t.jobs[ids.Norm(id)]
	if !ok {
		return AgentJob{}, false
	}
	return lj.job, true
}

// deliveryReminder belongs to one launch. Only a normal turn end can
// request it. A report being accepted already owns the job.
func (t *JobTable) deliveryReminder(id string, role catalog.Role) func() string {
	tool := role.DeliveryTool()
	return func() string {
		t.mu.Lock()
		defer t.mu.Unlock()
		j := t.jobs[ids.Norm(id)]
		if tool == "" || j == nil || j.reporting || j.reported {
			return ""
		}
		message := "You ended your turn without submitting. Your last action must be to call " + tool + "."
		tool = ""
		return message
	}
}

// Live are the live jobs, in no order.
func (t *JobTable) Live() []AgentJob {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]AgentJob, 0, len(t.jobs))
	for _, lj := range t.jobs {
		out = append(out, lj.job)
	}
	return out
}

// Report takes the job's one report: fn runs with the job, outside the
// table's lock (it may run git), and the job counts as reported only when
// fn returns nil, so an agent whose report was refused (for instance,
// a handoff without a note) can fix it and call again. A report while
// another is being taken, or after one was taken, is ErrJobReported; one
// of a job that is not alive, ErrJobGone. fn must fail only when it
// recorded nothing.
func (t *JobTable) Report(id string, fn func(AgentJob) error) error {
	key := ids.Norm(id)
	t.mu.Lock()
	lj, ok := t.jobs[key]
	switch {
	case !ok:
		t.mu.Unlock()
		return ErrJobGone
	case lj.reported || lj.reporting:
		t.mu.Unlock()
		return ErrJobReported
	}
	lj.reporting = true
	job := lj.job
	t.mu.Unlock()

	err := fn(job)

	t.mu.Lock()
	lj.reporting = false
	if err == nil {
		lj.reported = true
	}
	t.mu.Unlock()
	return err
}
