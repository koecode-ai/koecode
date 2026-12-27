// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"sync"

	"koecode.ai/engine/internal/provider"
)

// messageUsageLimit is how many messages messageUsage remembers: the lines
// of one message come one after another, so the last few are enough.
const messageUsageLimit = 64

// messageUsage turns the usage of the transcript's assistant lines into
// EvUsage once per message: the CLI writes each content block of one API
// message on its own line, each with the message's usage so far, so a
// line of a message already counted only adds what grew since.
type messageUsage struct {
	mu    sync.Mutex
	seen  map[string]Usage
	order []string
}

// add is the usage line u adds to the conversation; false when it adds
// nothing (a repeated line of a message already counted).
func (m *messageUsage) add(u Usage) (provider.TokenUsage, bool) {
	out := provider.TokenUsage{
		Input: u.Input, Output: u.Output, CacheRead: u.CacheRead,
		CacheCreate5m: u.CacheCreate5m, CacheCreate1h: u.CacheCreate1h, Model: u.Model,
	}
	if u.MessageID == "" {
		return out, true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil {
		m.seen = map[string]Usage{}
	}
	prev, ok := m.seen[u.MessageID]
	if !ok {
		m.order = append(m.order, u.MessageID)
		if len(m.order) > messageUsageLimit {
			delete(m.seen, m.order[0])
			m.order = m.order[1:]
		}
		m.seen[u.MessageID] = u
		return out, true
	}
	grow := func(cur, was int) int { return max(cur-was, 0) }
	out.Input = grow(u.Input, prev.Input)
	out.Output = grow(u.Output, prev.Output)
	out.CacheRead = grow(u.CacheRead, prev.CacheRead)
	out.CacheCreate5m = grow(u.CacheCreate5m, prev.CacheCreate5m)
	out.CacheCreate1h = grow(u.CacheCreate1h, prev.CacheCreate1h)
	m.seen[u.MessageID] = Usage{
		Input: max(u.Input, prev.Input), Output: max(u.Output, prev.Output), CacheRead: max(u.CacheRead, prev.CacheRead),
		CacheCreate5m: max(u.CacheCreate5m, prev.CacheCreate5m), CacheCreate1h: max(u.CacheCreate1h, prev.CacheCreate1h),
		Model: u.Model, MessageID: u.MessageID,
	}
	return out, out.Input+out.Output+out.CacheRead+out.CacheCreate5m+out.CacheCreate1h > 0
}
