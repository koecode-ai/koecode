// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package plans edits and runs project plans made of a tree of steps.
//
// Store validates each change, saves the plan and its private execution
// state, writes PLAN.md and publishes plan.upsert with the changed steps.
// Service implements the operations shared by MCP tools and KoeWire.
// RunService manages working copies, scheduling, agent jobs, resource
// limits and notices to the owner. See planner.go for lock ordering.
package plans
