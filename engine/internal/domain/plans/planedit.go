// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// The edits of any plan, whatever it is made of, as methods of the Record
// that Store.Update hands over, and the helpers its models' edits share:
// the numbers of their items, the references to them and what is left of
// their dependencies.

// AgentTimeoutMin and AgentTimeoutMax bound a plan's time limit for each of
// its agents, in minutes.
const (
	AgentTimeoutMin = 15
	AgentTimeoutMax = 720
	// AgentTimeoutDefault is the limit of a plan without one of its own; the
	// engine has no setting for it.
	AgentTimeoutDefault = 60
)

// nextNumber is the number of the next item of a plan's list whose items
// are numbered from 1: one more than the highest in use.
func nextNumber[T any](items []T, number func(*T) int64) int64 {
	var next int64 = 1
	for i := range items {
		if n := number(&items[i]) + 1; n > next {
			next = n
		}
	}
	return next
}

// withoutDependencies is deps without those gone names, and whether it
// dropped any: what is left of an item's dependencies once others leave
// the plan.
func withoutDependencies(deps []string, gone func(id string) bool) ([]string, bool) {
	left := slices.DeleteFunc(slices.Clone(deps), gone)
	return left, len(left) != len(deps)
}

// trimSpaces trims spaces and tabs, not newlines (Swift's .whitespaces).
func trimSpaces(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r == '\t' || unicode.Is(unicode.Zs, r) })
}

// refNumber is the number ref names, once the marks in front of it (any of
// the characters of marks) are dropped: "3", "#3". False when what is left
// is not a number.
func refNumber(ref, marks string) (int64, bool) {
	digits := strings.TrimLeft(ref, marks)
	if digits == "" {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	return int64(n), err == nil
}

// requireDrafting: the structure changes only while the plan is defined
// (Plan.requireDrafting).
func (r *Record) requireDrafting() error {
	p := &r.Plan
	if p.Status != koewire.PlanStatusDrafting {
		return rpc.New(koewire.RPCErrorCodeConflict,
			"plan "+itoa(p.Number)+" is "+AppStatus(p.Status)+"; its structure can only change while drafting")
	}
	return nil
}

// updateTitleGoal is Plan.update(title:goal:); nil leaves a field as it is.
func (r *Record) updateTitleGoal(title, goal *string) error {
	if err := r.requireDrafting(); err != nil {
		return err
	}
	if title != nil {
		t := strings.TrimSpace(*title)
		if t == "" {
			return rpc.New(koewire.RPCErrorCodeInvalidParams, "title cannot be empty")
		}
		r.Plan.Title = t
	}
	if goal != nil {
		r.Plan.Goal = strings.TrimSpace(*goal)
	}
	return nil
}

// setAgentTimeout is Plan.setAgentTimeout: allowed while the plan is open,
// also running (for the agents launched afterwards); 0 goes back to the
// engine's setting.
func (r *Record) setAgentTimeout(minutes int64) error {
	p := &r.Plan
	if !IsOpen(p.Status) {
		return rpc.New(koewire.RPCErrorCodeConflict,
			"plan "+itoa(p.Number)+" is "+AppStatus(p.Status)+"; its time limit can only change while it is open")
	}
	if minutes == 0 {
		p.AgentTimeoutMinutes = nil
		return nil
	}
	if minutes < AgentTimeoutMin || minutes > AgentTimeoutMax {
		return rpc.New(koewire.RPCErrorCodeInvalidParams,
			"agent_timeout_minutes must be between "+strconv.Itoa(AgentTimeoutMin)+" and "+strconv.Itoa(AgentTimeoutMax)+" (0 uses the app setting)")
	}
	p.AgentTimeoutMinutes = &minutes
	return nil
}
