// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"math"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The session's usage (Session.usage) is the token use of its current
// conversation, in memory only: it counts from the session's start in
// this run of the engine and is gone when the conversation changes
// (/clear, session.clear) but not with /compact, whose conversation goes
// on. Each EvUsage is one message of the agent, or what it tells of its
// context (Claude Code's status line, refreshed on each message and after
// /compact), and a patch goes out only when the usage changed, so a
// client gets at most about one per message.

// usageAdded is the session usage u after one EvUsage: the counts the
// agent tells are added to the sums, the ones it does not stay as they
// were (absent until some message tells them, never 0); the model,
// context, compaction window percent and cost, when told, replace what was
// there, and a stated context (TokenUsage.ContextStated) also removes the
// context and percent it does not tell.
//
// The percent is only ever the agent's own share of its auto-compact
// window (Claude Code 2.1.336 or later), published as it comes: the engine
// sets no thresholds nor zones over it, works no share out of the tokens
// and passes on no context window, since none of those says when the
// agent compacts.
func usageAdded(u *koewire.SessionUsage, ev *provider.TokenUsage) *koewire.SessionUsage {
	next := koewire.CloneSessionUsage(u)
	if next == nil {
		next = &koewire.SessionUsage{}
	}
	add := func(sum **int64, count provider.UsageCounts, n int) {
		if ev.Unknown&count != 0 {
			return
		}
		v := int64(n)
		if *sum != nil {
			v += **sum
		}
		*sum = &v
	}
	add(&next.InputTokens, provider.CountInput, ev.Input)
	add(&next.OutputTokens, provider.CountOutput, ev.Output)
	add(&next.CacheReadTokens, provider.CountCacheRead, ev.CacheRead)
	add(&next.CacheWriteTokens, provider.CountCacheWrite, ev.CacheCreate5m+ev.CacheCreate1h)
	if ev.Model != "" {
		next.Model = koewire.OptString(ev.Model)
	}
	if ev.Context != nil {
		next.ContextTokens = new(*ev.Context)
	} else if ev.ContextStated {
		next.ContextTokens = nil
	}
	if p := ev.CompactionPercent; p != nil && !math.IsNaN(*p) && !math.IsInf(*p, 0) {
		next.CompactionWindowUsedPercent = new(int64(math.Round(*p)))
	} else if ev.ContextStated {
		next.CompactionWindowUsedPercent = nil
	}
	if c := ev.Cost; c != nil && c.Unit != "" && !math.IsNaN(c.Amount) && !math.IsInf(c.Amount, 0) {
		next.Cost = &koewire.UsageCost{AmountMicros: int64(math.Round(c.Amount * 1e6)), Unit: c.Unit}
	}
	if *next == (koewire.SessionUsage{}) {
		// Nothing told, or a stated context removed all there was.
		return nil
	}
	return next
}

// resetUsage forgets the session's usage: its conversation changed.
func (m *Manager) resetUsage(id string) {
	m.apply(id, func(s *koewire.Session) { s.Usage = nil })
}
