// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package subscription

import (
	"context"
	"errors"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

type nopTimer struct{}

func (nopTimer) Stop() bool { return true }

// pollerTest drives a Poller's steps by hand on a fake clock: start
// records the queries instead of running them.
type pollerTest struct {
	t       *testing.T
	now     time.Time
	account Account
	seed    *provider.SubscriptionReport
	clients int
	meter   *Meter
	p       *Poller
	started []Account
	checked []string
}

func newPollerTest(t *testing.T) *pollerTest {
	pt := &pollerTest{t: t, now: time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC), account: Account{ID: "acc-a", Label: "a@example.com"}}
	pt.meter = New(Options{
		Now:       func() time.Time { return pt.now },
		AfterFunc: func(time.Duration, func()) Timer { return nopTimer{} },
	})
	pt.p = NewPoller(PollerOptions{
		Agent: "claude_code",
		Meter: pt.meter,
		Account: func() (Account, *provider.SubscriptionReport, error) {
			return pt.account, pt.seed, nil
		},
		Query:   func(context.Context) (provider.SubscriptionReport, error) { panic("start is replaced") },
		Clients: func() int { return pt.clients },
		Now:     func() time.Time { return pt.now },
	})
	pt.p.start = func(acct Account) { pt.started = append(pt.started, acct) }
	pt.p.opts.Checked = func(agent, _ string) { pt.checked = append(pt.checked, agent) }
	return pt
}

// step advances the clock by d and lets the poller check what is due; it
// reports the query it started, if any.
func (pt *pollerTest) step(d time.Duration) (Account, bool) {
	pt.now = pt.now.Add(d)
	n := len(pt.started)
	pt.p.evaluate()
	if len(pt.started) > n+1 {
		pt.t.Fatalf("%d queries at once", len(pt.started)-n)
	}
	if len(pt.started) == n {
		return Account{}, false
	}
	return pt.started[n], true
}

func (pt *pollerTest) mustAsk(d time.Duration, why string) Account {
	pt.t.Helper()
	acct, ok := pt.step(d)
	if !ok {
		pt.t.Fatalf("%s: no query", why)
	}
	return acct
}

func (pt *pollerTest) mustNotAsk(d time.Duration, why string) {
	pt.t.Helper()
	if _, ok := pt.step(d); ok {
		pt.t.Fatalf("%s: a query", why)
	}
}

// answer finishes the running query of acct with a weekly window at
// percent.
func (pt *pollerTest) answer(acct Account, percent float64) {
	pt.p.finish(queryResult{account: acct, report: provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
		{ID: "seven_day", DurationMins: 10080, UsedPercent: &percent, ResetsAt: pt.now.Add(3 * 24 * time.Hour)},
	}}})
}

func (pt *pollerTest) percent() int64 {
	for _, u := range pt.meter.Usage() {
		for _, w := range u.Windows {
			if w.ID == "seven_day" && w.UsedPercent != nil {
				return *w.UsedPercent
			}
		}
	}
	return -1
}

// It asks when the engine starts and when the account changes, and the
// change clears the figures of the account before.
func TestPollerStartAndAccountChange(t *testing.T) {
	pt := newPollerTest(t)
	a := pt.mustAsk(0, "start")
	pt.mustNotAsk(AccountCheck, "while the query runs")
	pt.answer(a, 80)
	if pt.percent() != 80 {
		t.Fatalf("percent = %d, want 80", pt.percent())
	}
	pt.mustNotAsk(AccountCheck, "nothing new")

	pt.account = Account{ID: "acc-b", Label: "b@example.com"}
	b := pt.mustAsk(AccountCheck, "account changed")
	if b.ID != "acc-b" {
		t.Fatalf("asked for %q, want acc-b", b.ID)
	}
	if pt.percent() != -1 {
		t.Fatalf("after the change: %d %%, want none", pt.percent())
	}
	pt.answer(b, 10)
	if pt.percent() != 10 || pt.meter.Account("claude_code", "") != pt.account {
		t.Fatalf("after the answer: %d %% of %+v", pt.percent(), pt.meter.Account("claude_code", ""))
	}
}

// The answer of a query that ran while the account changed is dropped,
// and the new account is asked.
func TestPollerDropsTheAccountBefore(t *testing.T) {
	pt := newPollerTest(t)
	a := pt.mustAsk(0, "start")
	pt.account = Account{ID: "acc-b"}
	n := len(pt.started)
	pt.answer(a, 100)
	if pt.percent() != -1 {
		t.Fatalf("the account before's answer was shown: %d %%", pt.percent())
	}
	if len(pt.started) != n+1 || pt.started[n].ID != "acc-b" {
		t.Fatalf("queries = %+v, want one for acc-b", pt.started[n:])
	}
}

// The usage the CLI cached for the account shows at once.
func TestPollerSeed(t *testing.T) {
	pt := newPollerTest(t)
	p := 33.0
	pt.seed = &provider.SubscriptionReport{Source: provider.SourceCached, Account: "acc-a", Windows: []provider.SubscriptionWindow{
		{ID: "seven_day", DurationMins: 10080, UsedPercent: &p, ResetsAt: pt.now.Add(time.Hour)},
	}}
	pt.mustAsk(0, "start")
	if pt.percent() != 33 {
		t.Fatalf("percent = %d, want the seed's 33", pt.percent())
	}
}

// A client's read asks at most once per RefreshInterval.
func TestPollerRefresh(t *testing.T) {
	pt := newPollerTest(t)
	pt.answer(pt.mustAsk(0, "start"), 50)
	pt.p.Refresh()
	pt.mustNotAsk(30*time.Second, "a read within the interval")
	pt.mustNotAsk(RefreshInterval, "the interval passed with no read")
	pt.p.Refresh()
	pt.mustAsk(0, "a read past the interval")
}

// Every PollInterval while a client is connected and no session reported
// in PushQuiet.
func TestPollerPeriodic(t *testing.T) {
	pt := newPollerTest(t)
	pt.answer(pt.mustAsk(0, "start"), 50)
	pt.mustNotAsk(PollInterval, "no client")
	pt.clients = 1
	pt.meter.Report("claude_code", provider.SubscriptionReport{Source: provider.SourceStatusLine, Windows: []provider.SubscriptionWindow{
		{ID: "five_hour", DurationMins: 300, UsedPercent: new(float64), ResetsAt: pt.now.Add(time.Hour)},
	}})
	pt.mustNotAsk(PushQuiet-time.Second, "a session reported")
	pt.mustAsk(time.Second, "quiet and a client")
}

// AfterReset past a window's reset, the new period is asked.
func TestPollerAfterReset(t *testing.T) {
	pt := newPollerTest(t)
	pt.answer(pt.mustAsk(0, "start"), 50)
	pt.p.Retired("codex")
	pt.mustNotAsk(AfterReset, "another agent's window")
	pt.p.Retired("claude_code")
	pt.mustNotAsk(AfterReset-time.Second, "right after the reset")
	pt.mustAsk(time.Second, "after the reset")
}

// A query that fails is not retried until something else is due; no one
// signed in is never asked.
func TestPollerFailureAndSignedOut(t *testing.T) {
	pt := newPollerTest(t)
	a := pt.mustAsk(0, "start")
	pt.p.finish(queryResult{account: a, err: errors.New("claude exited 1")})
	pt.mustNotAsk(RefreshInterval, "after a failure")
	pt.account = Account{}
	pt.mustNotAsk(AccountCheck, "signed out")
	pt.clients = 1
	pt.p.Refresh()
	pt.mustNotAsk(PollInterval, "signed out, with a client")
}

// Run: the loop asks at start, takes the answer, and asks again when the
// account changes, woken by its ticks.
func TestPollerRun(t *testing.T) {
	account := make(chan Account, 1)
	account <- Account{ID: "acc-a"}
	current := Account{}
	asked := make(chan chan provider.SubscriptionReport)
	published := make(chan koewire.SubscriptionUsage, 8)
	meter := New(Options{Publish: func(m koewire.Message) {
		if c, ok := m.(*koewire.AgentsSubscriptionUsageChanged); ok {
			published <- c.Usage
		}
	}})
	ticks := make(chan time.Time)
	p := NewPoller(PollerOptions{
		Agent: "claude_code",
		Meter: meter,
		Account: func() (Account, *provider.SubscriptionReport, error) {
			select {
			case current = <-account:
			default:
			}
			return current, nil, nil
		},
		Query: func(ctx context.Context) (provider.SubscriptionReport, error) {
			reply := make(chan provider.SubscriptionReport)
			select {
			case asked <- reply:
			case <-ctx.Done():
				return provider.SubscriptionReport{}, ctx.Err()
			}
			return <-reply, nil
		},
		Ticks: ticks,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	week := func(percent float64) provider.SubscriptionReport {
		return provider.SubscriptionReport{Windows: []provider.SubscriptionWindow{
			{ID: "seven_day", DurationMins: 10080, UsedPercent: &percent, ResetsAt: time.Now().Add(72 * time.Hour)},
		}}
	}
	(<-asked) <- week(40)
	if u := <-published; len(u.Windows) != 1 || *u.Windows[0].UsedPercent != 40 {
		t.Fatalf("published %+v", u)
	}
	account <- Account{ID: "acc-b"}
	ticks <- time.Now()
	reply := <-asked
	if u := <-published; len(u.Windows) != 0 {
		t.Fatalf("the change of account published %+v, want no window", u)
	}
	reply <- week(5)
	if u := <-published; len(u.Windows) != 1 || *u.Windows[0].UsedPercent != 5 {
		t.Fatalf("published %+v", u)
	}
}

// Recheck (a plan held by the limit was resumed) asks at once, whatever
// was asked last, and its answer goes to Checked; so does the first answer
// after a change of account, and no other.
func TestPollerRecheck(t *testing.T) {
	pt := newPollerTest(t)
	pt.answer(pt.mustAsk(0, "start"), 100)
	if len(pt.checked) != 1 {
		t.Fatalf("checked %v after the start, want one: the first account is a change", pt.checked)
	}
	pt.p.Refresh()
	pt.mustNotAsk(10*time.Second, "a client's read")
	if pt.p.Recheck("codex") {
		t.Fatal("Recheck of another agent")
	}
	if !pt.p.Recheck("claude_code") {
		t.Fatal("Recheck refused")
	}
	a := pt.mustAsk(0, "recheck")
	pt.p.Recheck("claude_code")
	pt.mustNotAsk(0, "a recheck while the query runs")
	pt.answer(a, 30)
	if len(pt.checked) != 2 || pt.percent() != 30 {
		t.Fatalf("checked %v, %d %%", pt.checked, pt.percent())
	}
	pt.mustNotAsk(time.Second, "the running query served the second recheck")

	pt.clients = 1
	pt.answer(pt.mustAsk(PollInterval, "periodic"), 31)
	if len(pt.checked) != 2 {
		t.Fatalf("a periodic answer was checked: %v", pt.checked)
	}
	pt.account = Account{ID: "acc-b"}
	pt.answer(pt.mustAsk(AccountCheck, "account changed"), 5)
	if len(pt.checked) != 3 {
		t.Fatalf("the change of account was not checked: %v", pt.checked)
	}
}

func TestAnonymousSnapshot(t *testing.T) {
	pt := newPollerTest(t)
	active := false
	pt.p.opts.Active = func() bool { return active }
	pt.p.opts.Account = nil
	pt.clients = 1
	pt.mustNotAsk(0, "no active session")
	active = true
	a := pt.mustAsk(AccountCheck, "first session")
	pt.answer(a, 42)
	if pt.percent() != 42 || pt.meter.Usage()[0].Account != nil {
		t.Fatal(pt.meter.Usage())
	}
	a = pt.mustAsk(PollInterval, "refresh")
	pt.p.finish(queryResult{account: a, err: errors.New("signed out")})
	if len(pt.meter.Usage()) != 0 {
		t.Fatal("kept previous account")
	}
	pt.mustNotAsk(AccountCheck, "no immediate retry")
	a = pt.mustAsk(PollInterval, "signed in again")
	pt.answer(a, 12)
	active = false
	pt.mustNotAsk(AccountCheck, "session stopped")
	if len(pt.meter.Usage()) != 0 {
		t.Fatal("stale snapshot")
	}
}
