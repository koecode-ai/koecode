// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
)

// The subscription meter's sources in Codex. Its own usage query
// (usagequery.go), with no session, asks account/rateLimits/read when the
// engine's poller says. A session adds account/rateLimits/updated, a
// partial RateLimitSnapshot (a window it leaves out keeps its figures,
// which the engine's meter merges), and one account/rateLimits/read when
// its app-server starts, so the meter does not wait for the first turn.
//
// Codex meters its limits by limit id: «codex», the subscription's own,
// and one of each model that has a quota apart (rateLimitsByLimitId, its
// snapshot naming the model in limitName or normalModelSlug). The
// subscription's limit gives the windows primary and secondary; a model's
// gives <limit id>_primary and <limit id>_secondary, scoped to the model
// (SubscriptionWindow.Model). The subscription's windows also give a
// usage limit its reset (limitWindows): the resetsAt of the window used
// up. A model's quota apart gives none: which one refused a turn is not
// told, and its hold waits with the backoff.

// mainLimitID is the limit id of the subscription's own limit, the one
// rateLimits mirrors.
const mainLimitID = "codex"

// rateLimitsReadResponse is account/rateLimits/read's result, as much of
// it as the meter reads. The generated protocol leaves it out (its schema
// names it GetAccountRateLimitsResponse).
type rateLimitsReadResponse struct {
	// RateLimits is the subscription's own limit (a single-bucket view
	// kept for older clients).
	RateLimits *protocol.RateLimitSnapshot `json:"rateLimits"`
	// ByLimitID is every limit by its id, the subscription's included.
	ByLimitID map[string]protocol.RateLimitSnapshot `json:"rateLimitsByLimitId"`
}

// report is the response's windows as a report for the meter; nil when it
// has none.
func (res rateLimitsReadResponse) report() *provider.SubscriptionReport {
	r := provider.SubscriptionReport{Source: provider.SourceRateLimit}
	main := mainLimitID
	if res.RateLimits != nil {
		if id := strOf(res.RateLimits.LimitID); id != "" {
			main = id
		}
		r.Windows = snapshotWindows(*res.RateLimits, true)
	}
	ids := make([]string, 0, len(res.ByLimitID))
	for id := range res.ByLimitID {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		snap := res.ByLimitID[id]
		switch {
		case id == main && res.RateLimits != nil:
			continue
		case id == main:
			r.Windows = append(r.Windows, snapshotWindows(snap, true)...)
		default:
			snap.LimitID = &id
			r.Windows = append(r.Windows, snapshotWindows(snap, false)...)
		}
	}
	if len(r.Windows) == 0 {
		return nil
	}
	return &r
}

// main is the subscription's own limit in the response: rateLimits, else
// its entry by its id; nil when it has none.
func (res rateLimitsReadResponse) main() *protocol.RateLimitSnapshot {
	if res.RateLimits != nil {
		return res.RateLimits
	}
	if snap, ok := res.ByLimitID[mainLimitID]; ok {
		return &snap
	}
	return nil
}

// isMain reports whether snap is the subscription's own limit (no limit
// id, or «codex»), not a model's quota apart.
func isMain(snap protocol.RateLimitSnapshot) bool {
	id := strOf(snap.LimitID)
	return id == "" || id == mainLimitID
}

// rateLimitsReport is snap's windows as a report for the meter, the
// subscription's or a model's by its limit id; nil when it has none.
func rateLimitsReport(snap protocol.RateLimitSnapshot) *provider.SubscriptionReport {
	id := strOf(snap.LimitID)
	ws := snapshotWindows(snap, id == "" || id == mainLimitID)
	if len(ws) == 0 {
		return nil
	}
	return &provider.SubscriptionReport{Source: provider.SourceRateLimit, Windows: ws}
}

// snapshotWindows is snap's windows: the subscription's (main) or one
// model's, named after its limit id.
func snapshotWindows(snap protocol.RateLimitSnapshot, main bool) []provider.SubscriptionWindow {
	prefix, model := "", ""
	if !main {
		prefix, model = strOf(snap.LimitID)+"_", limitModel(snap)
	}
	var out []provider.SubscriptionWindow
	for _, w := range []struct {
		id string
		w  *protocol.RateLimitWindow
	}{{"primary", snap.Primary}, {"secondary", snap.Secondary}} {
		if w.w == nil {
			continue
		}
		pct := float64(w.w.UsedPercent)
		win := provider.SubscriptionWindow{ID: prefix + w.id, UsedPercent: &pct, Model: model}
		if d := w.w.WindowDurationMins; d != nil && *d > 0 {
			win.DurationMins = *d
		}
		if t := w.w.ResetsAt; t != nil && *t > 0 {
			win.ResetsAt = unixTime(*t)
		}
		out = append(out, win)
	}
	return out
}

// limitModel is the name of the model a limit apart is of: its limitName,
// else the model whose quota it is (normalModelSlug), else its id.
func limitModel(snap protocol.RateLimitSnapshot) string {
	for _, s := range []*string{snap.LimitName, snap.NormalModelSlug, snap.LimitID} {
		if v := strOf(s); v != "" {
			return v
		}
	}
	return ""
}

func strOf(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// unixTime reads Codex's resetsAt: Unix seconds (a value too large for
// seconds is taken as milliseconds).
func unixTime(v int64) time.Time {
	if v > 1e12 {
		return time.UnixMilli(v)
	}
	return time.Unix(v, 0)
}

// limitWindows are the subscription's rate limit windows as Codex last
// told them, merged as the meter merges them: a window an update leaves
// out keeps its figures.
type limitWindows struct {
	primary, secondary *protocol.RateLimitWindow
}

// merge takes snap's windows when it is the subscription's own limit.
func (l *limitWindows) merge(snap protocol.RateLimitSnapshot) {
	if !isMain(snap) {
		return
	}
	if snap.Primary != nil {
		w := *snap.Primary
		l.primary = &w
	}
	if snap.Secondary != nil {
		w := *snap.Secondary
		l.secondary = &w
	}
}

// retryAt is when the account can be used again after a failure of
// cause: for a usage limit, the reset of the windows used up (100 % or
// more), the latest of them, as each must reset; zero for any other
// cause, or when no window is used up, none tells its reset or it passed.
func (l limitWindows) retryAt(cause provider.ExternalCause, now time.Time) time.Time {
	if cause != provider.ExternalUsageLimit {
		return time.Time{}
	}
	var at time.Time
	for _, w := range []*protocol.RateLimitWindow{l.primary, l.secondary} {
		if w == nil || w.UsedPercent < 100 || w.ResetsAt == nil || *w.ResetsAt <= 0 {
			continue
		}
		if t := unixTime(*w.ResetsAt); t.After(at) {
			at = t
		}
	}
	if !at.After(now) {
		return time.Time{}
	}
	return at
}

// rateLimitsUpdated maps account/rateLimits/updated, and keeps its
// windows. m.mu is held.
func (m *mapper) rateLimitsUpdated(params json.RawMessage) []mapped {
	var n protocol.AccountRateLimitsUpdatedNotification
	if json.Unmarshal(params, &n) != nil {
		return nil
	}
	m.limits.merge(n.RateLimits)
	r := rateLimitsReport(n.RateLimits)
	if r == nil {
		return nil
	}
	return wrap([]provider.Event{{Kind: provider.EvSubscriptionUsage, Time: time.Now(), Subscription: r}})
}

// readRateLimits asks the app-server once for its rate limits, in the
// background; an error (an API key account has none, an older Codex)
// is ignored.
func (s *session) readRateLimits(ctx context.Context) {
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		var res rateLimitsReadResponse
		if err := s.srv.Conn.Call(ctx, protocol.MethodAccountRateLimitsRead, nil, &res); err != nil {
			s.log.Debug("codex: rate limits not read", "err", err)
			return
		}
		if snap := res.main(); snap != nil {
			s.mapper.rateLimitsRead(*snap)
		}
		if r := res.report(); r != nil {
			s.Emit(provider.Event{Kind: provider.EvSubscriptionUsage, Time: time.Now(), Subscription: r})
		}
	}()
}

// rateLimitsRead keeps the windows account/rateLimits/read gave.
func (m *mapper) rateLimitsRead(snap protocol.RateLimitSnapshot) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limits.merge(snap)
}

// retryAt is limitWindows.retryAt of the account's windows now.
func (m *mapper) retryAt(cause provider.ExternalCause) time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.limits.retryAt(cause, time.Now())
}
