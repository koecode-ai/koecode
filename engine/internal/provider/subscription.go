// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import "time"

// SubscriptionWindow is one window of the agent's subscription (five
// hours, a week…) as the agent itself reported it. A figure the agent
// did not give is left unset: the engine never estimates one.
type SubscriptionWindow struct {
	// ID is stable within the agent: primary and secondary for Codex
	// (<limit id>_primary and _secondary for a model's limit), five_hour
	// and seven_day for Claude Code.
	ID string
	// DurationMins is the window's length; 0 when not told.
	DurationMins int64
	// UsedPercent is how much of it is spent; nil when not told.
	UsedPercent *float64
	// ResetsAt is when the window starts again; zero when not told.
	ResetsAt time.Time
	// Warning: the agent itself says the window is close to its limit
	// (Claude Code's allowed_warning). Only a window with no UsedPercent
	// warns by it: with a percentage, the percentage decides
	// (subscription.WarnPercent, or Threshold when higher).
	Warning bool
	// Threshold is the percentage past which the agent itself warns of
	// the window (Claude Code's surpassedThreshold); nil when not told.
	Threshold *float64
	// Model is what a window scoped to one model counts (Claude Code's
	// weekly window of one model, a Codex limit of one model, by its
	// display name); "" for a window of the whole subscription.
	Model string
}

// SubscriptionReport is a report of the agent's subscription windows: the
// windows it names replace those with the same id; the others stay (a
// partial update does not clear what it leaves out).
type SubscriptionReport struct {
	Windows []SubscriptionWindow
	// Source is where the figures come from; "" is a report of one of the
	// agent's sessions (SourceStatusLine, SourceRateLimit or the agent's
	// own event).
	Source SubscriptionSource
	// Account is the account the figures are of when the source says so
	// (the usage query, the cached figures); "" is the account signed in
	// with Profile when the report arrives.
	Account string
	// Profile is the agent's configuration the figures were read with:
	// Claude Code's CLAUDE_CONFIG_DIR, which holds the account signed in;
	// "" is the engine's own (every session's so far).
	Profile string
}

// SubscriptionSource is where a report's figures come from. The engine's
// meter trusts them in this order: the usage query is the vendor's current
// figure and replaces the others; a session's report only adds to the
// period the query knows; the cached figures only fill a window nothing
// else gave.
type SubscriptionSource string

const (
	// SourceUsageQuery: the agent asked for its usage (Claude Code's
	// get_usage, or its `/usage`; Codex's account/rateLimits/read with
	// no session), which reads the vendor's current figures.
	SourceUsageQuery SubscriptionSource = "usage_query"
	// SourceStatusLine: an interactive session's status line data.
	SourceStatusLine SubscriptionSource = "status_line"
	// SourceRateLimit: a session's rate-limit event (Claude Code's
	// rate_limit_event, Codex's account/rateLimits).
	SourceRateLimit SubscriptionSource = "rate_limit"
	// SourceCached: the figures the agent's CLI last kept in its own
	// configuration, of the account it names.
	SourceCached SubscriptionSource = "cached"
)

// Authoritative reports whether figures of s replace those of a session's
// report even when they are lower or of an earlier reset.
func (s SubscriptionSource) Authoritative() bool { return s == SourceUsageQuery }

// SubscriptionSink receives the reports of an agent's subscription (the
// engine's meter, by the agent's id in the catalogue).
type SubscriptionSink func(agentID string, r SubscriptionReport)
