// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package subscription is the engine's meter of the agents' subscriptions: per agent of the catalogue, the windows
// (five hours, a week…) of the account the agent is signed in with, as
// the agent itself last reported them, in memory only. Nothing is
// estimated and the engine calls no endpoint of any vendor: the figures
// come from the agent's sessions and, for Claude Code, from asking it
// for its usage (Poller). A change of account clears the windows, and
// the sessions' reports wait for the new account's own figures. A
// timer retires a window when its resets_at passes. A window with a
// percentage warns past 90 % (WarnPercent), or past the agent's own
// threshold when it is higher; one without a percentage warns when the
// agent itself says it is close (allowed_warning). Either warns once per
// agent, account, window and period (told apart by its resets_at).
package subscription

import (
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// WarnPercent is the share of a window past which the meter warns, unless
// the agent's own threshold for it is higher. No setting changes it; an
// agent's word that a window is close (allowed_warning) counts only for a
// window with no percentage: Claude Code says it of the weekly window at
// 25 or 30 %.
const WarnPercent = 90

// Options are what the meter needs.
type Options struct {
	// Publish sends an engine-wide event to the clients
	// (agents.subscription_usage_changed and agents.subscription_warning).
	Publish func(koewire.Message)
	// Name is the agent's name as the user sees it; nil or "" is its id.
	Name func(agentID string) string
	// Warned hears every warning after it is published (the plans' alerts
	// and Koe).
	Warned func(w koewire.SubscriptionWarning)
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// AfterFunc arms the timer that retires a window; nil is
	// time.AfterFunc. Tests replace it and call Sweep.
	AfterFunc func(d time.Duration, f func()) Timer
	// Retired hears, after it is published, that windows of the agent were
	// retired because their reset passed (the Poller asks for the new
	// period). Nil hears nothing.
	Retired func(agentID string)
}

// PeriodTolerance is how far apart two resets of one window may be and
// still be the same period. The sources round them differently: the
// rate-limit headers behind the status line and rate_limit_event give
// whole seconds on the hour, the usage query a fraction of a second past
// it. Two periods of one window are at least five hours apart.
const PeriodTolerance = 10 * time.Minute

// Account is the account an agent is signed in with.
type Account struct {
	// ID is stable and opaque (Claude Code's account and organisation); "" is not known
	// (no account, or an agent that does not say).
	ID string
	// Label is how the user recognises it; "" when not known.
	Label string
}

// Timer is a timer the meter can stop.
type Timer interface{ Stop() bool }

// Meter is the subscriptions' meter. Its methods are safe for concurrent
// use.
//
// The windows are of an agent's account. Which account an agent's
// session reports for is the one signed in with the configuration the
// session runs with, its profile (Claude Code's CLAUDE_CONFIG_DIR; "" is
// the engine's own, the only one so far): SetAccount says it, per agent
// and profile, and a report names its profile.
type Meter struct {
	opts Options
	mu   sync.Mutex
	// accounts are the windows by agent and account; order keeps them in
	// the order they first reported.
	accounts map[meterKey]*accountMeter
	order    []meterKey
	// profiles is the account signed in with each agent's profile.
	profiles map[profileKey]Account
	// switched are the profiles whose account changed and whose new
	// account's figures no usage query has told yet: their sessions'
	// reports are not taken (Report).
	switched map[profileKey]bool
}

type meterKey struct{ agent, account string }

type profileKey struct{ agent, profile string }

type accountMeter struct {
	key     meterKey
	label   string
	windows []*window
	// warned is, per window id, the period (its resets_at) already warned
	// of.
	warned map[string]time.Time
	// checked is when the usage query last answered; pushed is when a
	// session last reported.
	checked, pushed time.Time
}

type window struct {
	id string
	// model is what a scoped window counts; "" for the whole subscription.
	model    string
	duration int64
	percent  *float64
	// threshold is the agent's own warning threshold, in percent; nil
	// when it gave none.
	threshold *float64
	resetsAt  time.Time
	reported  time.Time
	// source is where the figures shown came from.
	source provider.SubscriptionSource
	// queried: the usage query told this period, so a session's report of
	// another one is of another account, or stale.
	queried bool
	timer   Timer
}

// New is an empty meter: after a restart of the engine nothing is
// published until an agent reports again.
func New(opts Options) *Meter {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.AfterFunc == nil {
		opts.AfterFunc = func(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }
	}
	return &Meter{opts: opts, accounts: map[meterKey]*accountMeter{}, profiles: map[profileKey]Account{}, switched: map[profileKey]bool{}}
}

// Report takes a report of the agent's subscription: the windows it names
// replace the figures they give of those with the same id (a figure left
// out keeps the one before), the others stay. The report is of the account
// signed in with its profile when it arrives; one that names another
// account (Account) is dropped. Several sessions of one agent report,
// each its own last figures, so a session's report does not replace a
// newer one: a window whose reset has passed, or comes before the one
// known, is left out, and within one period the percentage only grows. A
// period other than the one the usage query told is of another account
// (a session still signed in with the account before) or stale, and is
// left out too. After a change of account (SetAccount), a report that does
// not name its account (a session's) is left out until the usage query
// tells the new account's figures: a session may still run on the account
// before, the CLI keeping a conversation on the account it began with
// until the user moves it, and its figures are not the new account's. The
// usage query's figures are the vendor's current ones
// and replace any other, lower or not; the cached figures only fill a
// window nothing else gave. A change of a figure is published, and so is
// every answer of the usage query (not a session's report that only
// repeats them, as a statusLine does many times a second), and a window past WarnPercent, or one the agent says is close,
// warns once per period.
func (m *Meter) Report(agentID string, r provider.SubscriptionReport) {
	m.report(agentID, r, false)
}

// A complete snapshot must also remove limits missing from the new answer.
func (m *Meter) report(agentID string, r provider.SubscriptionReport, replace bool) {
	if m == nil || agentID == "" || (!replace && len(r.Windows) == 0) {
		return
	}
	now := m.opts.Now()
	var warnings []koewire.SubscriptionWarning
	m.mu.Lock()
	pk := profileKey{agentID, r.Profile}
	acct := m.profiles[pk].ID
	if r.Account != "" && r.Account != acct || m.switched[pk] && r.Account == "" {
		m.mu.Unlock()
		return
	}
	if r.Source.Authoritative() {
		m.confirmLocked(agentID, acct)
	}
	a := m.meterLocked(meterKey{agentID, acct})
	before := a.figures()
	if replace {
		for _, w := range a.windows {
			if w.timer != nil {
				w.timer.Stop()
			}
		}
		a.windows = nil
	}
	retired := m.sweepLocked(a, now)
	if retired {
		before = nil
	}
	authoritative := r.Source.Authoritative()
	switch r.Source {
	case provider.SourceUsageQuery:
		a.checked = now
	case provider.SourceCached:
	default:
		a.pushed = now
	}
	for _, in := range r.Windows {
		if in.ID == "" || !in.ResetsAt.IsZero() && !now.Before(in.ResetsAt) {
			continue
		}
		w := a.find(in.ID)
		if w != nil && r.Source == provider.SourceCached {
			continue
		}
		if w != nil && !authoritative && !in.ResetsAt.IsZero() && !w.resetsAt.IsZero() &&
			!samePeriod(in.ResetsAt, w.resetsAt) && (w.queried || in.ResetsAt.Before(w.resetsAt)) {
			continue
		}
		if w == nil {
			w = &window{id: in.ID}
			a.windows = append(a.windows, w)
		}
		if in.DurationMins > 0 {
			w.duration = in.DurationMins
		}
		if in.Model != "" {
			w.model = in.Model
		}
		if in.Threshold != nil && !math.IsNaN(*in.Threshold) {
			t := *in.Threshold
			w.threshold = &t
		}
		newPeriod := !in.ResetsAt.IsZero() && !samePeriod(in.ResetsAt, w.resetsAt)
		adopted := false
		if in.UsedPercent != nil && !math.IsNaN(*in.UsedPercent) {
			p := math.Max(0, *in.UsedPercent)
			samePeriod := !in.ResetsAt.IsZero() && !newPeriod
			if authoritative || !samePeriod || w.percent == nil || p > *w.percent {
				w.percent = &p
				adopted = true
			}
		} else if newPeriod && !w.resetsAt.IsZero() {
			// A new period: the figure of the one before no longer holds.
			w.percent = nil
		}
		if newPeriod || authoritative && !in.ResetsAt.IsZero() && !in.ResetsAt.Equal(w.resetsAt) {
			w.resetsAt = in.ResetsAt
			m.armLocked(w, now)
		}
		switch {
		case authoritative:
			w.queried = true
		case newPeriod:
			w.queried = false
		}
		if adopted || newPeriod || w.source == "" {
			w.source = r.Source
		}
		w.reported = now
		if warn, ok := m.warningLocked(agentID, a, w, in.Warning); ok {
			warnings = append(warnings, warn)
		}
	}
	usage := a.koewire()
	// Every answer of the usage query is published: it tells checked_at.
	changed := before == nil || authoritative || !slices.Equal(before, a.figures())
	m.mu.Unlock()
	if changed {
		m.publish(&koewire.AgentsSubscriptionUsageChanged{Usage: usage})
	}
	if retired && m.opts.Retired != nil {
		m.opts.Retired(agentID)
	}
	for _, w := range warnings {
		m.publish(&koewire.AgentsSubscriptionWarning{Warning: w})
		if m.opts.Warned != nil {
			m.opts.Warned(w)
		}
	}
}

// SetAccount is the account signed in with the agent's profile now.
// Another account than the one known drops the windows of the account
// before, and what was warned of, unless another profile is signed in with
// it, and publishes it with no window: its figures are not of the account
// signed in. Then the profile's sessions' reports wait for the usage
// query's answer of the new account (Report). The first account read for
// the profile keeps what the sessions reported before it. It reports
// whether the account changed.
func (m *Meter) SetAccount(agentID, profile string, acct Account) bool {
	if m == nil || agentID == "" {
		return false
	}
	m.mu.Lock()
	pk := profileKey{agentID, profile}
	old, had := m.profiles[pk]
	m.profiles[pk] = acct
	if had && old.ID != acct.ID {
		m.switched[pk] = true
	}
	newKey := meterKey{agentID, acct.ID}
	if had && old.ID == acct.ID {
		a := m.accounts[newKey]
		if a == nil || a.label == acct.Label {
			m.mu.Unlock()
			return false
		}
		a.label = acct.Label
		usage, publish := a.koewire(), len(a.windows) > 0
		m.mu.Unlock()
		if publish {
			m.publish(&koewire.AgentsSubscriptionUsageChanged{Usage: usage})
		}
		return false
	}
	var published []koewire.SubscriptionUsage
	oldKey := meterKey{agentID, old.ID}
	if oa := m.accounts[oldKey]; oa != nil && !m.signedInLocked(oldKey) {
		if !had && acct.ID != "" && m.accounts[newKey] == nil {
			// The sessions reported before the account was read: of this
			// one.
			delete(m.accounts, oldKey)
			oa.key = newKey
			m.accounts[newKey] = oa
			m.order[slices.Index(m.order, oldKey)] = newKey
		} else {
			for _, w := range oa.windows {
				if w.timer != nil {
					w.timer.Stop()
				}
			}
			if len(oa.windows) > 0 {
				gone := oa.koewire()
				gone.Windows = []koewire.UsageWindow{}
				published = append(published, gone)
			}
			delete(m.accounts, oldKey)
			m.order = slices.DeleteFunc(m.order, func(k meterKey) bool { return k == oldKey })
		}
	}
	a := m.meterLocked(newKey)
	a.label = acct.Label
	if len(a.windows) > 0 {
		published = append(published, a.koewire())
	}
	m.mu.Unlock()
	for _, u := range published {
		m.publish(&koewire.AgentsSubscriptionUsageChanged{Usage: u})
	}
	return true
}

// Account is the account signed in with the agent's profile.
func (m *Meter) Account(agentID, profile string) Account {
	if m == nil {
		return Account{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles[profileKey{agentID, profile}]
}

// Pushed is when one of the agent's sessions last reported for the account
// of the profile (zero for never).
func (m *Meter) Pushed(agentID, profile string) time.Time {
	if m == nil {
		return time.Time{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if a := m.accounts[meterKey{agentID, m.profiles[profileKey{agentID, profile}].ID}]; a != nil {
		return a.pushed
	}
	return time.Time{}
}

// Limited is until when the account of the agent's profile has no margin
// left: the latest reset of its windows of the whole subscription at 100 %
// or more; zero when none is full. A window scoped to one model does not
// count: it stops that model only, and a plan's agent stopped by it is
// held again by its own failure.
func (m *Meter) Limited(agentID, profile string) time.Time {
	if m == nil {
		return time.Time{}
	}
	now := m.opts.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.accounts[meterKey{agentID, m.profiles[profileKey{agentID, profile}].ID}]
	if a == nil {
		return time.Time{}
	}
	var until time.Time
	for _, w := range a.windows {
		if w.model != "" || w.percent == nil || *w.percent < 100 || !now.Before(w.resetsAt) {
			continue
		}
		if w.resetsAt.After(until) {
			until = w.resetsAt
		}
	}
	return until
}

// confirmLocked takes the usage query's answer of agentID's account acct:
// the profiles signed in with it take their sessions' reports again;
// m.mu is held.
func (m *Meter) confirmLocked(agentID, acct string) {
	for pk := range m.switched {
		if pk.agent == agentID && m.profiles[pk].ID == acct {
			delete(m.switched, pk)
		}
	}
}

// meterLocked is the account's meter, created empty; m.mu is held.
func (m *Meter) meterLocked(k meterKey) *accountMeter {
	a := m.accounts[k]
	if a == nil {
		a = &accountMeter{key: k, warned: map[string]time.Time{}}
		m.accounts[k] = a
		m.order = append(m.order, k)
	}
	return a
}

// signedInLocked reports whether a profile of k's agent is signed in with
// k's account; m.mu is held.
func (m *Meter) signedInLocked(k meterKey) bool {
	for pk, a := range m.profiles {
		if pk.agent == k.agent && a.ID == k.account {
			return true
		}
	}
	return false
}

// samePeriod reports whether two resets of one window are of the same
// period (PeriodTolerance); a zero one is of none.
func samePeriod(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return false
	}
	d := a.Sub(b)
	return d <= PeriodTolerance && d >= -PeriodTolerance
}

// Usage is every agent's account that has a window, in the order they
// first reported (agents.subscription_usage).
func (m *Meter) Usage() []koewire.SubscriptionUsage {
	out := []koewire.SubscriptionUsage{}
	if m == nil {
		return out
	}
	m.Sweep()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range m.order {
		if a := m.accounts[k]; len(a.windows) > 0 {
			out = append(out, a.koewire())
		}
	}
	return out
}

// Sweep retires the windows whose resets_at has passed and publishes the
// agents that changed; it reports how many did. The timers call it.
func (m *Meter) Sweep() int {
	if m == nil {
		return 0
	}
	now := m.opts.Now()
	var changed []koewire.SubscriptionUsage
	m.mu.Lock()
	for _, k := range m.order {
		a := m.accounts[k]
		if m.sweepLocked(a, now) {
			changed = append(changed, a.koewire())
		}
	}
	m.mu.Unlock()
	for _, u := range changed {
		m.publish(&koewire.AgentsSubscriptionUsageChanged{Usage: u})
		if m.opts.Retired != nil {
			m.opts.Retired(u.AgentID)
		}
	}
	return len(changed)
}

// sweepLocked drops a's windows whose reset has passed; m.mu is held.
func (m *Meter) sweepLocked(a *accountMeter, now time.Time) bool {
	n := len(a.windows)
	a.windows = slices.DeleteFunc(a.windows, func(w *window) bool {
		if w.resetsAt.IsZero() || now.Before(w.resetsAt) {
			return false
		}
		if w.timer != nil {
			w.timer.Stop()
		}
		return true
	})
	return len(a.windows) != n
}

// armLocked arms w's timer for its reset; m.mu is held.
func (m *Meter) armLocked(w *window, now time.Time) {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	d := w.resetsAt.Sub(now)
	if d < 0 {
		d = 0
	}
	w.timer = m.opts.AfterFunc(d, func() { m.Sweep() })
}

// warningLocked is the warning of w when it is due, with a known reset and
// not yet warned of in this period: with a percentage, past WarnPercent
// (or the agent's own threshold when higher), whatever the agent says;
// without one, close by the agent's word (near). m.mu is held.
func (m *Meter) warningLocked(agentID string, a *accountMeter, w *window, near bool) (koewire.SubscriptionWarning, bool) {
	due := near
	if w.percent != nil {
		limit := float64(WarnPercent)
		if w.threshold != nil && *w.threshold > limit {
			limit = *w.threshold
		}
		due = *w.percent >= limit
	}
	if !due || w.resetsAt.IsZero() {
		return koewire.SubscriptionWarning{}, false
	}
	if samePeriod(a.warned[w.id], w.resetsAt) {
		return koewire.SubscriptionWarning{}, false
	}
	a.warned[w.id] = w.resetsAt
	name := agentID
	if m.opts.Name != nil {
		if n := m.opts.Name(agentID); n != "" {
			name = n
		}
	}
	pw := w.koewire()
	msg := texts.SubscriptionUsageWarningNear(name, pw.Label, w.resetsAt)
	if w.percent != nil {
		msg = texts.SubscriptionUsageWarning(name, pw.Label, int(math.Round(*w.percent)), w.resetsAt)
	}
	return koewire.SubscriptionWarning{AgentID: agentID, Window: pw, Message: msg}, true
}

func (m *Meter) publish(msg koewire.Message) {
	if m.opts.Publish != nil {
		m.opts.Publish(msg)
	}
}

func (a *accountMeter) find(id string) *window {
	for _, w := range a.windows {
		if w.id == id {
			return w
		}
	}
	return nil
}

// figure is what clients see of a window, without when it was reported.
type figure struct {
	id       string
	duration int64
	percent  int64 // -1 for none
	resetsAt int64
}

// figures are a's windows as clients see them, to tell a change from a
// report that repeats them.
func (a *accountMeter) figures() []figure {
	out := make([]figure, 0, len(a.windows))
	for _, w := range a.windows {
		f := figure{id: w.id, duration: w.duration, percent: -1, resetsAt: w.resetsAt.UnixMilli()}
		if w.percent != nil {
			f.percent = int64(math.Round(*w.percent))
		}
		out = append(out, f)
	}
	return out
}

func (a *accountMeter) koewire() koewire.SubscriptionUsage {
	u := koewire.SubscriptionUsage{AgentID: a.key.agent, Windows: make([]koewire.UsageWindow, 0, len(a.windows))}
	if a.key.account != "" {
		u.Account = &koewire.SubscriptionAccount{ID: a.key.account}
		if a.label != "" {
			l := a.label
			u.Account.Label = &l
		}
	}
	if !a.checked.IsZero() {
		c := a.checked.UnixMilli()
		u.CheckedAt = &c
	}
	for _, w := range a.windows {
		u.Windows = append(u.Windows, w.koewire())
	}
	if id := bindingWindow(u.Windows); id != "" {
		u.BindingWindow = &id
	}
	return u
}

func (w *window) koewire() koewire.UsageWindow {
	out := koewire.UsageWindow{ID: w.id, Label: Label(w.id, w.duration, w.model), ReportedAt: w.reported.UnixMilli()}
	if w.model != "" {
		m := w.model
		out.Model = &m
	}
	if w.source != "" {
		s := koewire.UsageSource(w.source)
		out.Source = &s
	}
	if w.duration > 0 {
		d := w.duration
		out.DurationMins = &d
	}
	if w.percent != nil {
		p := int64(math.Round(*w.percent))
		out.UsedPercent = &p
	}
	if !w.resetsAt.IsZero() {
		r := w.resetsAt.UnixMilli()
		out.ResetsAt = &r
	}
	return out
}

// The windows' lengths with a label of their own, in minutes.
const (
	fiveHourMins = 5 * 60
	weekMins     = 7 * 24 * 60
)

// Label is the short label of a window, by its id or else its length:
// «5 h», «weekly», «weekly · model» for a week of one model, one built
// from the length, or a generic one.
func Label(id string, durationMins int64, model string) koewire.Text {
	switch {
	case id == "monthly":
		return texts.UsageWindowMonthly()
	case id == "five_hour" || durationMins == fiveHourMins:
		return texts.UsageWindowFiveHour()
	case model != "" && (strings.HasPrefix(id, "seven_day") || durationMins == weekMins):
		return texts.UsageWindowWeeklyModel(model)
	case strings.HasPrefix(id, "seven_day") || durationMins == weekMins:
		return texts.UsageWindowWeekly()
	case durationMins > 0:
		return texts.UsageWindowDuration(time.Duration(durationMins) * time.Minute)
	}
	return texts.UsageWindowOther()
}
