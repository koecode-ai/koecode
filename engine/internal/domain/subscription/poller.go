// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package subscription

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
)

// When the Poller asks. The query spends no token and, for Claude Code or
// Codex, about a second of the CLI's time, but it starts a CLI and asks the
// vendor, so it is asked only when its answer can be new: when the engine
// starts and when the account changes, when a plan held by the usage limit
// is resumed (Recheck), when a client asks for it (Refresh, at most once
// per RefreshInterval), every PollInterval
// while a client is connected and no session reported in PushQuiet (a
// working session already reports), and AfterReset past a window's reset.
// A query that fails is not retried before one of these comes again.
const (
	// AccountCheck is how often the account is read (a stat of the file
	// unless it changed).
	AccountCheck = 5 * time.Second
	// RefreshInterval is the least time between two queries a client asks
	// for.
	RefreshInterval = 5 * time.Minute
	// PollInterval is how often the usage is asked while clients are
	// connected.
	PollInterval = 15 * time.Minute
	// PushQuiet is how long with no session's report the periodic query
	// waits for.
	PushQuiet = 5 * time.Minute
	// AfterReset is how long after a window's reset the new period is
	// asked: the vendor's figures of the period before may linger.
	AfterReset = time.Minute
)

// PollerOptions are what a Poller needs.
type PollerOptions struct {
	// Active replaces Account for CLIs that give a complete snapshot but
	// no identity. Only ask while a session is running.
	Active func() bool
	// Agent is the catalogue agent whose usage is asked (claude_code,
	// codex).
	Agent string
	// Profile is the agent's configuration asked for (Meter): its folder,
	// whose account Account reads and Query runs with; "" is the engine's
	// own.
	Profile string
	// Meter gets the account and the figures.
	Meter *Meter
	// Account reads the account the agent is signed in with now, with the
	// usage its CLI cached for that account (nil when none). An error
	// keeps the account known.
	Account func() (Account, *provider.SubscriptionReport, error)
	// Query asks the agent for the usage of the account it is signed in
	// with. Required.
	Query func(ctx context.Context) (provider.SubscriptionReport, error)
	// Clients is how many clients are connected; nil is none.
	Clients func() int
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Ticks wakes the poller to read the account and check what is due;
	// nil is a ticker of AccountCheck.
	Ticks <-chan time.Time
	// Checked hears, after the meter has them, the figures of a query
	// that Recheck asked for or that followed a change of account: a
	// plan's agent held by a usage limit is released if there is margin
	// (plans.RunService.UsageChecked). Nil hears nothing.
	Checked func(agentID, profile string)
	// Log (discarded when nil).
	Log *slog.Logger
}

// Poller asks an agent for its subscription's usage when it can be new,
// and tells the meter of the account it is signed in with. Refresh and
// Retired are safe for concurrent use; Run owns the rest.
type Poller struct {
	opts PollerOptions
	log  *slog.Logger
	kick chan struct{}
	done chan queryResult

	mu      sync.Mutex
	refresh bool
	recheck bool
	retired time.Time

	// Run's goroutine only.
	account     Account
	known       bool
	running     bool
	asked       bool
	lastAsked   time.Time
	wantAccount bool
	// release: the next answer goes to Checked (Recheck, a change of
	// account).
	release   bool
	retiredAt time.Time
	lastErr   string
	// start runs a query of acct; Run sets it, tests replace it.
	start func(acct Account)
}

type queryResult struct {
	account Account
	report  provider.SubscriptionReport
	err     error
}

// NewPoller is a poller; Run starts it.
func NewPoller(opts PollerOptions) *Poller {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	log := opts.Log
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Poller{opts: opts, log: log, kick: make(chan struct{}, 1), done: make(chan queryResult, 1)}
}

// Run asks until ctx is done; a query running then is cancelled.
func (p *Poller) Run(ctx context.Context) {
	ticks := p.opts.Ticks
	if ticks == nil {
		t := time.NewTicker(AccountCheck)
		defer t.Stop()
		ticks = t.C
	}
	p.start = func(acct Account) {
		go func() {
			r, err := p.opts.Query(ctx)
			p.done <- queryResult{account: acct, report: r, err: err}
		}()
	}
	p.evaluate()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			p.evaluate()
		case <-p.kick:
			p.evaluate()
		case res := <-p.done:
			p.finish(res)
		}
	}
}

// Refresh says that a client asked for the usage (agents.subscription_usage
// with refresh): it is asked unless it was within RefreshInterval.
func (p *Poller) Refresh() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.refresh = true
	p.mu.Unlock()
	p.wake()
}

// Recheck asks for the usage now, whatever was asked last, unless a query
// is already running (its answer serves): a plan held by a usage limit
// was resumed. Checked hears the answer. It reports whether agentID's
// usage can be asked here.
func (p *Poller) Recheck(agentID string) bool {
	if p == nil || agentID != p.opts.Agent {
		return false
	}
	p.mu.Lock()
	p.recheck = true
	p.mu.Unlock()
	p.wake()
	return true
}

// Retired hears the meter retire windows of agentID (Options.Retired):
// the new period is asked AfterReset.
func (p *Poller) Retired(agentID string) {
	if p == nil || agentID != p.opts.Agent {
		return
	}
	p.mu.Lock()
	if p.retired.IsZero() {
		p.retired = p.opts.Now()
	}
	p.mu.Unlock()
	p.wake()
}

func (p *Poller) wake() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

// evaluate reads the account and starts a query when one is due.
func (p *Poller) evaluate() {
	now := p.opts.Now()
	p.mu.Lock()
	refresh, recheck, retired := p.refresh, p.recheck, p.retired
	p.refresh, p.recheck, p.retired = false, false, time.Time{}
	p.mu.Unlock()
	if recheck {
		p.release = true
	}
	if !retired.IsZero() && (p.retiredAt.IsZero() || retired.Before(p.retiredAt)) {
		p.retiredAt = retired
	}
	p.checkAccount()
	if p.running || !p.known || (p.opts.Active == nil && p.account.ID == "") {
		return
	}
	since := now.Sub(p.lastAsked)
	due := p.wantAccount || !p.asked || recheck ||
		refresh && since >= RefreshInterval ||
		!p.retiredAt.IsZero() && !now.Before(p.retiredAt.Add(AfterReset)) ||
		p.clients() > 0 && since >= PollInterval && now.Sub(p.opts.Meter.Pushed(p.opts.Agent, p.opts.Profile)) >= PushQuiet
	if !due {
		return
	}
	p.running, p.asked, p.lastAsked = true, true, now
	p.wantAccount, p.retiredAt = false, time.Time{}
	p.start(p.account)
}

// checkAccount reads the account and tells the meter of a change, with
// the usage the CLI cached for the new one; a change asks at once.
func (p *Poller) checkAccount() {
	if p.opts.Active != nil {
		active := p.opts.Active()
		if active != p.known {
			p.known, p.wantAccount = active, active
			if !active {
				p.opts.Meter.report(p.opts.Agent, provider.SubscriptionReport{Source: provider.SourceUsageQuery, Profile: p.opts.Profile}, true)
			}
		}
		return
	}
	acct, seed, err := p.opts.Account()
	if err != nil {
		p.logOnce("subscription: account not read", err)
		return
	}
	changed := !p.known || acct.ID != p.account.ID
	if !changed && acct.Label == p.account.Label {
		return
	}
	p.known, p.account = true, acct
	p.opts.Meter.SetAccount(p.opts.Agent, p.opts.Profile, acct)
	if !changed {
		return
	}
	if seed != nil {
		r := *seed
		r.Profile = p.opts.Profile
		p.opts.Meter.Report(p.opts.Agent, r)
	}
	p.wantAccount = acct.ID != ""
	p.release = p.release || p.wantAccount
}

// finish takes a query's answer: of the account still signed in, it goes
// to the meter; of the one before, it is dropped (the change asked
// again).
func (p *Poller) finish(res queryResult) {
	p.running = false
	p.checkAccount()
	switch {
	case p.opts.Active != nil && (!p.known || p.wantAccount):
	// The session ended while the command was running.
	case p.opts.Active != nil && (res.err != nil || len(res.report.Windows) == 0):
		p.opts.Meter.report(p.opts.Agent, provider.SubscriptionReport{Source: provider.SourceUsageQuery, Profile: p.opts.Profile}, true)
	case res.err != nil:
		p.logOnce("subscription: usage not asked", res.err)
	case res.account.ID != p.account.ID:
		p.log.Info("subscription: usage of the account before dropped", "agent", p.opts.Agent)
	default:
		p.lastErr = ""
		r := res.report
		r.Source, r.Account, r.Profile = provider.SourceUsageQuery, res.account.ID, p.opts.Profile
		p.opts.Meter.report(p.opts.Agent, r, p.opts.Active != nil)
		if p.release {
			p.release = false
			if p.opts.Checked != nil {
				p.opts.Checked(p.opts.Agent, p.opts.Profile)
			}
		}
	}
	p.evaluate()
}

func (p *Poller) clients() int {
	if p.opts.Clients == nil {
		return 0
	}
	return p.opts.Clients()
}

// logOnce logs err unless it is the one logged last.
func (p *Poller) logOnce(msg string, err error) {
	if s := err.Error(); s != p.lastErr {
		p.lastErr = s
		p.log.Info(msg, "agent", p.opts.Agent, "err", err)
	}
}
