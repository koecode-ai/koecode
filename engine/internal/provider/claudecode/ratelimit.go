// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"

	"koecode.ai/engine/internal/provider"
)

// The subscription meter's sources in Claude Code: rate_limit_event in
// `claude -p`'s stream-json (plan agents) and rate_limits in the status
// line's data of the interactive sessions (statusline.go).
//
// rate_limit_event, as captured from Claude Code 2.1.329
// (testdata/ratelimit): rate_limit_info has status (allowed,
// allowed_warning, rejected), resetsAt (Unix seconds), rateLimitType
// (five_hour, seven_day…), overage fields, and unifiedWindows: per window
// id, utilization (a fraction: 0.09 is 9 %), resetsAt and status. The
// window of rateLimitType may come with no utilization at all: then only
// its reset is reported. From 2.1.325 a window past Claude's own warning
// threshold carries it, surpassedThreshold (a fraction, 0.75 seen), and
// 2.1.330 sends status allowed_warning for the weekly window at 25 or 30 %
// with no threshold while the window's own status is allowed
// (testdata/ratelimit/claude-2.1.330.jsonl): the meter lets the
// percentage decide. Fields the engine does not know are ignored.

type rateLimitInfo struct {
	Status         string                       `json:"status"`
	ResetsAt       *float64                     `json:"resetsAt"`
	RateLimitType  string                       `json:"rateLimitType"`
	Utilization    *float64                     `json:"utilization"`
	Threshold      *float64                     `json:"surpassedThreshold"`
	UnifiedWindows map[string]rateLimitWindowIn `json:"unifiedWindows"`
}

type rateLimitWindowIn struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *float64 `json:"resetsAt"`
	Status      string   `json:"status"`
	Threshold   *float64 `json:"surpassedThreshold"`
}

// statusWarning is the status of a window close to its limit.
const statusWarning = "allowed_warning"

// rateLimitEvent is the report of a rate_limit_event line; nil when it
// has nothing the meter reads.
func rateLimitEvent(line []byte) *provider.SubscriptionReport {
	var ev struct {
		Info json.RawMessage `json:"rate_limit_info"`
	}
	if json.Unmarshal(line, &ev) != nil || len(ev.Info) == 0 {
		return nil
	}
	var info rateLimitInfo
	if json.Unmarshal(ev.Info, &info) != nil {
		return nil
	}
	r := provider.SubscriptionReport{Source: provider.SourceRateLimit}
	seen := map[string]bool{}
	percent := func(f *float64) *float64 {
		if f == nil {
			return nil
		}
		p := *f * 100
		return &p
	}
	add := func(id string, util, reset *float64, status string, threshold *float64) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		if w, ok := subscriptionWindow(id, percent(util), reset, status == statusWarning); ok {
			w.Threshold = percent(threshold)
			r.Windows = append(r.Windows, w)
		}
	}
	// The window the event is about first, with the unified one's figures
	// when the event has none of its own.
	if info.RateLimitType != "" {
		util, reset, status, threshold := info.Utilization, info.ResetsAt, info.Status, info.Threshold
		if u, ok := info.UnifiedWindows[info.RateLimitType]; ok {
			if util == nil {
				util = u.Utilization
			}
			if reset == nil {
				reset = u.ResetsAt
			}
			if u.Status == statusWarning {
				status = statusWarning
			}
			if threshold == nil {
				threshold = u.Threshold
			}
		}
		add(info.RateLimitType, util, reset, status, threshold)
	}
	for id, u := range info.UnifiedWindows {
		add(id, u.Utilization, u.ResetsAt, u.Status, u.Threshold)
	}
	if len(r.Windows) == 0 {
		return nil
	}
	return &r
}
