// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// RunEventKind is what happened in a launched plan.
type RunEventKind string

// The run events.
const (
	RunBlocked  RunEventKind = "blocked"
	RunFinished RunEventKind = "finished"
	// RunSlept: the machine slept while the plan ran; its agents were
	// frozen meanwhile.
	RunSlept RunEventKind = "slept"
	// RunHeld: an agent of the plan failed through no fault of its own
	// (a usage limit, its credentials, the model's service, its launch):
	// no job starts on that agent until Until, and nothing is counted
	// against the step. Once per plan and agent until it works again.
	RunHeld RunEventKind = "held"
	// RunLowDisk: the plan was paused because its disk had too little free
	// space for even one agent's build (disk.go).
	RunLowDisk RunEventKind = "low_disk"
	// RunDiskWait: a ready step waits for disk: its build does not fit
	// while other agents build, and it starts when one of them ends.
	RunDiskWait RunEventKind = "disk_wait"
	// RunUsageWarning: an agent with jobs in the plan is close to the
	// limit of its subscription (Warning): once per agent, window and
	// period, from the engine's meter.
	RunUsageWarning RunEventKind = "usage_warning"
	// RunLoadWait: the machine is overloaded, so no new agent of the plan
	// starts until it is not (load.go); RunLoadResumed: it is not any
	// more. Routine, however long the wait: they reach no session.
	RunLoadWait    RunEventKind = "load_wait"
	RunLoadResumed RunEventKind = "load_resumed"
	// RunStepDone: a step of a plan made of steps is done. RunStepRelaunched:
	// its agent was cut off without closing it (Reason), and a fresh one is
	// launched in its place, once. Routine: they reach no session.
	RunStepDone       RunEventKind = "step_done"
	RunStepRelaunched RunEventKind = "step_relaunched"
	// RunStepCorrection: a review step closed with blocking findings, and
	// the engine added their correction and its review (Reason says which).
	// Routine: it reaches no session.
	RunStepCorrection RunEventKind = "step_correction"
	// RunStepsAdded: the agent of a step added steps to the plan (Reason
	// says how many). Routine: it reaches no session.
	RunStepsAdded RunEventKind = "steps_added"
	// RunDelivered: a step that holds others and has a working copy of its
	// own is done, and its copy was merged into the plan branch: a block of
	// the plan is delivered, and can be tried from the plan branch. News
	// for the plan's owner, once per delivery: it asks for nothing.
	RunDelivered RunEventKind = "delivered"
	// RunStepsEdited: the owner of a launched plan made of steps changed
	// its steps while it was stopped (Reason says what: the steps it added,
	// changed or removed). Routine: it reaches no session.
	RunStepsEdited RunEventKind = "steps_edited"
)

// RunEvent is an event of a launched plan.
type RunEvent struct {
	Kind     RunEventKind
	PlanID   string
	Reason   string
	Question string
	// Status is the plan's, for RunFinished: completed or needs_attention.
	Status koewire.PlanStatus
	// Slept is how long the machine slept, for RunSlept.
	Slept time.Duration
	// Until is when the agent may be launched again, for RunHeld; zero
	// when the hold has no time (the user does not allow the agent in
	// plans: it ends when they allow it).
	Until time.Time
	// Hold is the agent held, for RunHeld.
	Hold *koewire.PlanAgentHold
	// Warning is the subscription's warning, for RunUsageWarning.
	Warning *koewire.SubscriptionWarning
	// WorkStepID is the event's step, in a plan made of steps: the one
	// stopped (RunBlocked, with what its owner must know in Question), done,
	// delivered, relaunched or corrected, or the one whose agent is held.
	WorkStepID string
}
