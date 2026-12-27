// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package subscription_test

import (
	"fmt"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/subscription"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

type fakeTimer struct{}

func (fakeTimer) Stop() bool { return true }

type meterFixture struct {
	now      time.Time
	m        *subscription.Meter
	changed  []koewire.SubscriptionUsage
	warnings []koewire.SubscriptionWarning
	heard    int
}

func newFixture() *meterFixture {
	f := &meterFixture{now: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)}
	f.m = subscription.New(subscription.Options{
		Publish: func(m koewire.Message) {
			switch m := m.(type) {
			case *koewire.AgentsSubscriptionUsageChanged:
				f.changed = append(f.changed, m.Usage)
			case *koewire.AgentsSubscriptionWarning:
				f.warnings = append(f.warnings, m.Warning)
			}
		},
		Name:      func(string) string { return "Codex" },
		Warned:    func(koewire.SubscriptionWarning) { f.heard++ },
		Now:       func() time.Time { return f.now },
		AfterFunc: func(time.Duration, func()) subscription.Timer { return fakeTimer{} },
	})
	return f
}

func pct(v float64) *float64 { return &v }

// two windows, then a partial update that keeps the other.
func TestMeterPartialUpdate(t *testing.T) {
	f := newFixture()
	r1, r2 := f.now.Add(3*time.Hour), f.now.Add(6*24*time.Hour)
	f.m.Report("codex", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "primary", DurationMins: 300, UsedPercent: pct(42), ResetsAt: r1},
		{ID: "secondary", DurationMins: 10080, UsedPercent: pct(80), ResetsAt: r2},
	}})
	f.m.Report("codex", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "primary", DurationMins: 300, UsedPercent: pct(45), ResetsAt: r1},
	}})
	u := f.m.Usage()
	if len(u) != 1 || len(u[0].Windows) != 2 {
		t.Fatalf("usage = %+v", u)
	}
	p, s := u[0].Windows[0], u[0].Windows[1]
	if *p.UsedPercent != 45 || *s.UsedPercent != 80 || *s.ResetsAt != r2.UnixMilli() || *s.DurationMins != 10080 {
		t.Fatalf("windows = %+v %+v", p, s)
	}
	if p.Label.Code != "usage_window_five_hour" || s.Label.Code != "usage_window_weekly" {
		t.Fatalf("labels = %s %s", p.Label.Code, s.Label.Code)
	}
	if len(f.changed) != 2 || len(f.warnings) != 0 {
		t.Fatalf("changed %d, warnings %d", len(f.changed), len(f.warnings))
	}
}

// one warning per window and period past 90 %, another after the
// reset; the expired window is no longer published.
func TestMeterWarnsOncePerPeriod(t *testing.T) {
	f := newFixture()
	r1 := f.now.Add(time.Hour)
	report := func(v float64, reset time.Time) {
		f.m.Report("codex", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
			{ID: "primary", DurationMins: 300, UsedPercent: pct(v), ResetsAt: reset},
		}})
	}
	report(89, r1)
	report(91, r1)
	report(95, r1)
	if len(f.warnings) != 1 || f.heard != 1 {
		t.Fatalf("warnings = %d (heard %d), want 1", len(f.warnings), f.heard)
	}
	w := f.warnings[0]
	if w.AgentID != "codex" || w.Message.Code != "subscription_usage_warning" || fmt.Sprint(w.Message.Args["percent"]) != "91" {
		t.Fatalf("warning = %+v", w)
	}
	f.now = r1.Add(time.Second)
	if n := f.m.Sweep(); n != 1 {
		t.Fatalf("sweep changed %d agents", n)
	}
	if last := f.changed[len(f.changed)-1]; len(last.Windows) != 0 {
		t.Fatalf("expired window still published: %+v", last)
	}
	if u := f.m.Usage(); len(u) != 0 {
		t.Fatalf("usage after reset = %+v", u)
	}
	report(92, f.now.Add(5*time.Hour))
	if len(f.warnings) != 2 {
		t.Fatalf("warnings after the reset = %d, want 2", len(f.warnings))
	}
}

// a report without a percentage keeps the one published and only
// moves the reset; allowed_warning does not warn of a window whose
// percentage is low, and warns of one without a percentage.
func TestMeterNoPercentAndAgentWarning(t *testing.T) {
	f := newFixture()
	r := f.now.Add(2 * time.Hour)
	f.m.Report("claude_code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "five_hour", UsedPercent: pct(30), ResetsAt: r},
	}})
	f.m.Report("claude_code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "five_hour", ResetsAt: r, Warning: true},
	}})
	u := f.m.Usage()
	if got := *u[0].Windows[0].UsedPercent; got != 30 {
		t.Fatalf("percent = %d, want 30", got)
	}
	if len(f.warnings) != 0 {
		t.Fatalf("warnings of a window at 30 %% = %+v", f.warnings)
	}
	// A window never given a percentage warns with the «close» text.
	f.m.Report("claude_code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "seven_day", ResetsAt: f.now.Add(48 * time.Hour), Warning: true},
	}})
	if len(f.warnings) != 1 || f.warnings[0].Message.Code != "subscription_usage_warning_near" || f.warnings[0].Window.UsedPercent != nil {
		t.Fatalf("warnings = %+v", f.warnings)
	}
}

// an agent that never reported has no entry.
func TestMeterEmpty(t *testing.T) {
	f := newFixture()
	f.m.Report("opencode", provider.SubscriptionReport{})
	if u := f.m.Usage(); len(u) != 0 {
		t.Fatalf("usage = %+v", u)
	}
}

// Two sessions of one agent each report their own last figures: an idle
// session's older ones do not replace the current ones. A window whose
// reset has passed or comes before the known one is left out, and within
// one period the percentage only grows.
func TestMeterIgnoresOlderReports(t *testing.T) {
	f := newFixture()
	old, cur := f.now.Add(-time.Minute), f.now.Add(4*time.Hour)
	f.m.Report("claude-code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "five_hour", UsedPercent: pct(95), ResetsAt: old},
	}})
	if u := f.m.Usage(); len(u) != 0 || len(f.warnings) != 0 || len(f.changed) != 0 {
		t.Fatalf("a past period was taken: usage %+v, warnings %d, changed %d", u, len(f.warnings), len(f.changed))
	}
	f.m.Report("claude-code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "five_hour", UsedPercent: pct(40), ResetsAt: cur},
	}})
	// An idle session still holds the period before.
	f.m.Report("claude-code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "five_hour", UsedPercent: pct(97), ResetsAt: cur.Add(-5 * time.Hour)},
	}})
	// Another session read the same period a little earlier.
	f.m.Report("claude-code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "five_hour", UsedPercent: pct(35), ResetsAt: cur},
	}})
	w := f.m.Usage()[0].Windows[0]
	if *w.UsedPercent != 40 || *w.ResetsAt != cur.UnixMilli() {
		t.Fatalf("window %+v, want 40 %% until %v", w, cur)
	}
	if len(f.warnings) != 0 {
		t.Fatalf("warned for a period already over: %+v", f.warnings)
	}
	f.m.Report("claude-code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "five_hour", UsedPercent: pct(55), ResetsAt: cur},
	}})
	if w := f.m.Usage()[0].Windows[0]; *w.UsedPercent != 55 {
		t.Fatalf("window %+v, want 55 %%", w)
	}
}

// A report that only repeats the figures (a statusLine refreshes many
// times a second) publishes nothing; a change of a figure does.
func TestMeterPublishesOnlyChanges(t *testing.T) {
	f := newFixture()
	r := f.now.Add(3 * time.Hour)
	report := func(p float64) {
		f.m.Report("claude-code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
			{ID: "five_hour", DurationMins: 300, UsedPercent: pct(p), ResetsAt: r},
		}})
	}
	report(42)
	for range 5 {
		f.now = f.now.Add(300 * time.Millisecond)
		report(42)
	}
	if len(f.changed) != 1 {
		t.Fatalf("published %d times for one figure", len(f.changed))
	}
	report(42.2) // the same whole percentage clients see
	report(43)
	if len(f.changed) != 2 || *f.changed[1].Windows[0].UsedPercent != 43 {
		t.Fatalf("changes = %+v", f.changed)
	}
}

// With a percentage, the percentage decides: allowed_warning at 30 % is no
// warning, 92 % is one (with or without allowed_warning), and an agent's
// own threshold above WarnPercent moves the line up, one below does not.
func TestMeterPercentDecides(t *testing.T) {
	f := newFixture()
	week := f.now.Add(72 * time.Hour)
	report := func(id string, p float64, threshold *float64, warning bool, reset time.Time) {
		f.m.Report("claude_code", provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
			{ID: id, UsedPercent: pct(p), ResetsAt: reset, Warning: warning, Threshold: threshold},
		}})
	}
	report("seven_day", 30, nil, true, week)
	report("seven_day", 89, pct(75), true, week)
	if len(f.warnings) != 0 {
		t.Fatalf("warnings below 90 %% = %+v", f.warnings)
	}
	report("seven_day", 92, pct(75), true, week)
	if len(f.warnings) != 1 || f.warnings[0].Message.Code != "subscription_usage_warning" || *f.warnings[0].Window.UsedPercent != 92 {
		t.Fatalf("warnings at 92 %% = %+v", f.warnings)
	}

	five := f.now.Add(3 * time.Hour)
	report("five_hour", 92, pct(95), false, five)
	if len(f.warnings) != 1 {
		t.Fatalf("warned at 92 %% under the agent's threshold of 95: %+v", f.warnings)
	}
	report("five_hour", 96, pct(95), false, five)
	if len(f.warnings) != 2 || f.warnings[1].Window.ID != "five_hour" {
		t.Fatalf("warnings past the agent's threshold of 95 = %+v", f.warnings)
	}
}

func TestCalendarMonth(t *testing.T) {
	f := newFixture()
	reset := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f.m.Report("copilot", provider.SubscriptionReport{Source: provider.SourceUsageQuery, Windows: []provider.SubscriptionWindow{
		{ID: "monthly", UsedPercent: pct(37), ResetsAt: reset},
	}})
	u := f.m.Usage()
	if len(u) != 1 || len(u[0].Windows) != 1 || u[0].BindingWindow == nil || *u[0].BindingWindow != "monthly" {
		t.Fatal(u)
	}
	w := u[0].Windows[0]
	if w.Label.Code != "usage_window_monthly" || w.Label.Text != "monthly" || w.DurationMins != nil || *w.ResetsAt != reset.UnixMilli() || *w.UsedPercent != 37 {
		t.Fatal(w)
	}
}
