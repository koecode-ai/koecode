// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package subscription_test

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/subscription"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

var (
	accountA = subscription.Account{ID: "account-a", Label: "a@example.com"}
	accountB = subscription.Account{ID: "account-b", Label: "b@example.com"}
)

func weekly(percent float64, reset time.Time) []provider.SubscriptionWindow {
	return []provider.SubscriptionWindow{{ID: "seven_day", DurationMins: 10080, UsedPercent: pct(percent), ResetsAt: reset}}
}

// percentOf is the percent the meter shows of the agent's window, -1 when
// it shows none.
func percentOf(t *testing.T, f *meterFixture, agent, window string) int64 {
	t.Helper()
	for _, u := range f.m.Usage() {
		if u.AgentID != agent {
			continue
		}
		for _, w := range u.Windows {
			if w.ID == window && w.UsedPercent != nil {
				return *w.UsedPercent
			}
		}
	}
	return -1
}

// When the account changes, the meter clears the windows and shows the new
// account's figures, even when its week resets earlier than the last one's
// (within one account, a report of an earlier reset is stale). A session
// still signed in with the account before cannot bring its figures back.
func TestMeterAccountChange(t *testing.T) {
	f := newFixture()
	resetA, resetB := f.now.Add(6*24*time.Hour), f.now.Add(2*24*time.Hour)
	f.m.SetAccount("claude_code", "", accountA)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(100, resetA)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 100 {
		t.Fatalf("before the change: %d %%, want 100", got)
	}

	published := len(f.changed)
	if !f.m.SetAccount("claude_code", "", accountB) {
		t.Fatal("SetAccount: the change was not seen")
	}
	if len(f.changed) != published+1 || len(f.changed[published].Windows) != 0 {
		t.Fatalf("the change of account published %+v, want the agent with no window", f.changed[published:])
	}
	if u := f.m.Usage(); len(u) != 0 {
		t.Fatalf("usage after the change = %+v, want none", u)
	}

	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Account: accountB.ID, Windows: weekly(20, resetB)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 20 {
		t.Fatalf("after the query: %d %%, want 20", got)
	}
	// A session still on the account before reports its week.
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(100, resetA)})
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceRateLimit, Windows: weekly(100, resetA)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 20 {
		t.Fatalf("after a report of the account before: %d %%, want 20", got)
	}
	// A query that ran with the account before is dropped whole.
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Account: accountA.ID, Windows: weekly(100, resetA)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 20 {
		t.Fatalf("after a query of the account before: %d %%, want 20", got)
	}
	if got := f.m.Account("claude_code", ""); got != accountB {
		t.Fatalf("account = %+v, want %+v", got, accountB)
	}
}

// A session still on the account before reports between the change of
// account and the usage query's first answer: the CLI keeps a
// conversation on the account it began with until the user moves it, and
// its status line keeps that account's figures. They are not the new
// account's, so they show nothing and warn of nothing; the new account's
// own figures (the ones its CLI cached, the query's) are taken, and once
// the query told them the sessions' reports add to them again.
func TestMeterAccountChangeBeforeTheQuery(t *testing.T) {
	f := newFixture()
	resetA, resetB := f.now.Add(6*24*time.Hour), f.now.Add(2*24*time.Hour)
	f.m.SetAccount("claude_code", "", accountA)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(99, resetA)})
	if len(f.warnings) != 1 {
		t.Fatalf("warnings of the account before = %d, want 1", len(f.warnings))
	}

	f.m.SetAccount("claude_code", "", accountB)
	published := len(f.changed)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(99, resetA)})
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceRateLimit, Windows: weekly(99, resetA)})
	if u := f.m.Usage(); len(u) != 0 {
		t.Fatalf("usage before the query = %+v, want none", u)
	}
	if len(f.warnings) != 1 || len(f.changed) != published {
		t.Fatalf("a session of the account before warned %d times and published %d, want neither",
			len(f.warnings)-1, len(f.changed)-published)
	}

	// The figures the CLI cached of the new account name it: taken.
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceCached, Account: accountB.ID, Windows: weekly(15, resetB)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 15 {
		t.Fatalf("after the seed: %d %%, want 15", got)
	}
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(99, resetA)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 15 {
		t.Fatalf("a session of the account before after the seed: %d %%, want 15", got)
	}

	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Account: accountB.ID, Windows: weekly(20, resetB)})
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(99, resetA)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 20 {
		t.Fatalf("a session of the account before after the query: %d %%, want 20", got)
	}
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(22, resetB)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 22 {
		t.Fatalf("a session of the new account after the query: %d %%, want 22", got)
	}
	if len(f.warnings) != 1 {
		t.Fatalf("warnings = %d, want only the account before's", len(f.warnings))
	}
}

// Signed out, then in with another account: what a session reported while
// no one was signed in is not of the new account.
func TestMeterSignedOutThenAnotherAccount(t *testing.T) {
	f := newFixture()
	reset := f.now.Add(3 * 24 * time.Hour)
	f.m.SetAccount("claude_code", "", accountA)
	f.m.SetAccount("claude_code", "", subscription.Account{})
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(99, reset)})
	if u := f.m.Usage(); len(u) != 0 {
		t.Fatalf("usage while signed out = %+v, want none", u)
	}
	f.m.SetAccount("claude_code", "", accountB)
	if got := percentOf(t, f, "claude_code", "seven_day"); got != -1 {
		t.Fatalf("after signing in with another account: %d %%, want none", got)
	}
	if len(f.warnings) != 0 {
		t.Fatalf("warnings = %d, want none", len(f.warnings))
	}
}

// Within the account, the query's figure replaces a session's, even a
// lower one or one of an earlier reset; a session's report then adds to
// it only within the period the query told.
func TestMeterQueryIsTheVendorsFigure(t *testing.T) {
	f := newFixture()
	reset := f.now.Add(3 * 24 * time.Hour)
	f.m.SetAccount("claude_code", "", accountA)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(60, f.now.Add(5*24*time.Hour))})
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Account: accountA.ID, Windows: weekly(40, reset)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 40 {
		t.Fatalf("after the query: %d %%, want 40", got)
	}
	// The headers give the reset on the hour, the query a moment past it:
	// the same period.
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(45, reset.Add(-400*time.Millisecond))})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 45 {
		t.Fatalf("after a session's report of the same period: %d %%, want 45", got)
	}
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(44, reset)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 45 {
		t.Fatalf("a session's lower figure in the period: %d %%, want 45", got)
	}
	if w := f.m.Usage()[0].Windows[0]; *w.ResetsAt != reset.UnixMilli() {
		t.Fatalf("resets_at = %d, want the query's %d", *w.ResetsAt, reset.UnixMilli())
	}
}

// The cached figures only fill a window nothing else gave.
func TestMeterCachedOnlyFills(t *testing.T) {
	f := newFixture()
	reset := f.now.Add(3 * 24 * time.Hour)
	f.m.SetAccount("claude_code", "", accountA)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceCached, Account: accountA.ID, Windows: []provider.SubscriptionWindow{
		{ID: "seven_day", DurationMins: 10080, UsedPercent: pct(30), ResetsAt: reset},
		{ID: "five_hour", DurationMins: 300, UsedPercent: pct(10), ResetsAt: f.now.Add(time.Hour)},
	}})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 30 {
		t.Fatalf("seeded: %d %%, want 30", got)
	}
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Account: accountA.ID, Windows: weekly(25, reset)})
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceCached, Account: accountA.ID, Windows: weekly(30, reset)})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 25 {
		t.Fatalf("cached after the query: %d %%, want the query's 25", got)
	}
	// Of another account, not even a seed.
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceCached, Account: accountB.ID, Windows: []provider.SubscriptionWindow{
		{ID: "seven_day_fable", DurationMins: 10080, UsedPercent: pct(70), ResetsAt: reset},
	}})
	if got := percentOf(t, f, "claude_code", "seven_day_fable"); got != -1 {
		t.Fatalf("a seed of another account was taken: %d %%", got)
	}
}

// The first account read keeps what the sessions reported before it; an
// account signed out clears.
func TestMeterFirstAccountKeeps(t *testing.T) {
	f := newFixture()
	reset := f.now.Add(3 * 24 * time.Hour)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(50, reset)})
	if !f.m.SetAccount("claude_code", "", accountA) {
		t.Fatal("the first account was not a change")
	}
	if got := percentOf(t, f, "claude_code", "seven_day"); got != 50 {
		t.Fatalf("after the first account: %d %%, want 50", got)
	}
	if f.m.SetAccount("claude_code", "", accountA) {
		t.Fatal("the same account again was a change")
	}
	f.m.SetAccount("claude_code", "", subscription.Account{})
	if got := percentOf(t, f, "claude_code", "seven_day"); got != -1 {
		t.Fatalf("signed out: %d %%, want none", got)
	}
}

// A warning is once per period, whichever source tells it, and again for
// the next account.
func TestMeterWarnsOncePerPeriodAcrossSources(t *testing.T) {
	f := newFixture()
	reset := f.now.Add(3 * 24 * time.Hour)
	f.m.SetAccount("claude_code", "", accountA)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(95, reset.Add(-400*time.Millisecond))})
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Account: accountA.ID, Windows: weekly(96, reset)})
	if len(f.warnings) != 1 {
		t.Fatalf("warnings = %d, want 1", len(f.warnings))
	}
	f.m.SetAccount("claude_code", "", accountB)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Account: accountB.ID, Windows: weekly(92, reset)})
	if len(f.warnings) != 2 {
		t.Fatalf("warnings after the change of account = %d, want 2", len(f.warnings))
	}
}

// When a window's reset passes the meter retires it and says so, for the
// poller to ask for the new period.
func TestMeterRetiredIsHeard(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	var retired []string
	var order []string
	m := subscription.New(subscription.Options{
		Publish: func(msg koewire.Message) {
			if _, ok := msg.(*koewire.AgentsSubscriptionUsageChanged); ok {
				order = append(order, "published")
			}
		},
		Now:       func() time.Time { return now },
		AfterFunc: func(time.Duration, func()) subscription.Timer { return fakeTimer{} },
		Retired: func(agent string) {
			retired = append(retired, agent)
			order = append(order, "retired")
		},
	})
	m.Report("claude_code", provider.SubscriptionReport{Windows: weekly(10, now.Add(time.Hour))})
	if m.Sweep() != 0 || len(retired) != 0 {
		t.Fatalf("retired before the reset: %v", retired)
	}
	now = now.Add(time.Hour)
	if m.Sweep() != 1 || len(retired) != 1 || retired[0] != "claude_code" {
		t.Fatalf("retired = %v, want [claude_code]", retired)
	}
	if order[len(order)-2] != "published" || order[len(order)-1] != "retired" {
		t.Fatalf("order = %v, want the change published before it is heard", order)
	}
}

// Two configurations of one agent signed in with two accounts: each
// account's windows are its own, a session's report goes to the account of
// its profile, and an account another profile is still signed in with is
// not dropped when one profile leaves it.
func TestMeterTwoProfiles(t *testing.T) {
	f := newFixture()
	reset := f.now.Add(3 * 24 * time.Hour)
	f.m.SetAccount("claude_code", "", accountA)
	f.m.SetAccount("claude_code", "/cfg/work", accountB)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(100, reset)})
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Profile: "/cfg/work", Windows: weekly(20, reset)})
	if u := f.m.Usage(); len(u) != 2 || *u[0].Windows[0].UsedPercent != 100 || *u[1].Windows[0].UsedPercent != 20 {
		t.Fatalf("usage = %+v, want each account's week", u)
	}
	if !f.m.Limited("claude_code", "").Equal(reset) || !f.m.Limited("claude_code", "/cfg/work").IsZero() {
		t.Fatal("Limited is not per account")
	}
	// The engine's own profile signs in with the work account: the
	// account before is dropped, the work account's week stays.
	f.m.SetAccount("claude_code", "", accountB)
	if u := f.m.Usage(); len(u) != 1 || *u[0].Windows[0].UsedPercent != 20 {
		t.Fatalf("usage = %+v, want only the work account's 20 %%", u)
	}
	// The other profile signs out: the work account stays, the engine's
	// profile is still signed in with it.
	f.m.SetAccount("claude_code", "/cfg/work", subscription.Account{})
	if u := f.m.Usage(); len(u) != 1 || *u[0].Windows[0].UsedPercent != 20 {
		t.Fatalf("usage = %+v, want the work account kept", u)
	}
}

// What a client is told: the account the windows are of, with its label;
// when the query last answered; where each window's figures came from; the
// model of a week of one model, with its own label. A query's answer that
// repeats the figures is published too, so that checked_at reaches the
// clients; a session's that repeats them is not.
func TestMeterTellsAccountSourceAndModel(t *testing.T) {
	f := newFixture()
	reset := f.now.Add(3 * 24 * time.Hour)
	f.m.SetAccount("claude_code", "", accountA)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(40, reset)})
	u := f.m.Usage()[0]
	if u.Account == nil || u.Account.ID != accountA.ID || u.Account.Label == nil || *u.Account.Label != accountA.Label {
		t.Fatalf("account = %+v, want %+v", u.Account, accountA)
	}
	if u.CheckedAt != nil {
		t.Fatalf("checked_at = %d before any query", *u.CheckedAt)
	}
	if w := u.Windows[0]; w.Source == nil || *w.Source != koewire.UsageSourceStatusLine || w.Model != nil {
		t.Fatalf("window = %+v, want the status line's, of no model", w)
	}

	f.now = f.now.Add(time.Minute)
	windows := append(weekly(40, reset), provider.SubscriptionWindow{ID: "seven_day_fable", DurationMins: 10080, UsedPercent: pct(12), ResetsAt: reset, Model: "Fable"})
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Account: accountA.ID, Windows: windows})
	u = f.m.Usage()[0]
	if u.CheckedAt == nil || *u.CheckedAt != f.now.UnixMilli() {
		t.Fatalf("checked_at = %v, want the query's %d", u.CheckedAt, f.now.UnixMilli())
	}
	if len(u.Windows) != 2 {
		t.Fatalf("windows = %+v", u.Windows)
	}
	for _, w := range u.Windows {
		if w.Source == nil || *w.Source != koewire.UsageSourceUsageQuery {
			t.Errorf("%s: source %v, want usage_query", w.ID, w.Source)
		}
	}
	if w := u.Windows[1]; w.Model == nil || *w.Model != "Fable" || w.Label.Code != "usage_window_weekly_model" || w.Label.Text != "weekly · Fable" {
		t.Fatalf("the week of a model = %+v", w)
	}
	if w := u.Windows[0]; w.Label.Code != "usage_window_weekly" {
		t.Fatalf("the whole week's label = %+v", w.Label)
	}

	published := len(f.changed)
	f.now = f.now.Add(5 * time.Minute)
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Account: accountA.ID, Windows: windows})
	if len(f.changed) != published+1 || *f.changed[published].CheckedAt != f.now.UnixMilli() {
		t.Fatalf("a query repeating the figures published %d, want its checked_at", len(f.changed)-published)
	}
	f.m.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: weekly(40, reset)})
	if len(f.changed) != published+1 {
		t.Fatal("a session's report repeating the figures was published")
	}
}
