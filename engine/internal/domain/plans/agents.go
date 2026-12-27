// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/wire/koewire"
)

// AgentRole is the part a plan agent plays: it is the agent's MCP role,
// which decides the tools it sees and may call.
type AgentRole = catalog.Role

// The plan agents' roles.
const (
	// AgentWorker does a step of a plan made of steps (step_planner.go).
	AgentWorker = catalog.RoleWorker
	// AgentReviewer judges, in a review step of a plan made of steps, the
	// work of the steps before it (step_review.go).
	AgentReviewer = catalog.RoleReviewer
)

// AgentJob is one step agent.
// Its agent runs with the host owner run/<ID>, and what it
// starts inherits it.
type AgentJob struct {
	// ID is the job's lower-case UUID.
	ID     string
	Role   AgentRole
	PlanID string
	// WorkStepID is the worker's step, in a plan made of steps.
	WorkStepID string
	// Agent is the kind of agent that runs it, set when it is launched
	// (agentPick.apply); "" before.
	Agent koewire.AgentProvider
	// AgentID is its agent's id in the catalogue, resolved from the plan
	// when it is launched: a job keeps it when the role's agent
	// changes afterwards.
	AgentID string
}

func (j AgentJob) Unit() string {
	return j.WorkStepID
}

// Jobs gives the live plan agents' jobs: one that ended or was cancelled is
// not there any more, so its agent's MCP calls are refused (the plan run
// implements it).
type Jobs interface {
	Job(id string) (AgentJob, bool)
}
