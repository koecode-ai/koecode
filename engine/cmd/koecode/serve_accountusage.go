// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"time"

	"koecode.ai/engine/internal/domain/subscription"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/builtin"
	"koecode.ai/engine/internal/wire/koewire"
)

// usagePollerConfig is what newUsagePoller needs.
type usagePollerConfig struct {
	// Dir holds the .claude.json of the account Claude Code is signed in
	// with (builtin.ClaudeAccountDir).
	Dir string
	// Executable, Shell and Env run the CLI (builtin.ClaudeUsageOptions).
	Executable string
	Shell      string
	Env        []string
	pollerDeps
}

// pollerDeps is what every agent's usage poller shares.
type pollerDeps struct {
	Meter   *subscription.Meter
	Clients func() int
	Now     func() time.Time
	Ticks   <-chan time.Time
	// Checked hears a rechecked usage (subscription.PollerOptions.Checked).
	Checked func(agentID, profile string)
	Log     *slog.Logger
}

// newAgentPoller asks agent for the usage of the account it is signed in
// with (u) when it can be new, and follows that account
// (subscription.Poller). It is the engine's own profile (""), the
// configuration every session runs with.
func newAgentPoller(agent string, u builtin.AgentUsage, d pollerDeps) *subscription.Poller {
	return subscription.NewPoller(subscription.PollerOptions{
		Agent:  agent,
		Active: u.Active,
		Meter:  d.Meter,
		Account: func() (subscription.Account, *provider.SubscriptionReport, error) {
			a, err := u.Account()
			if err != nil {
				return subscription.Account{}, nil, err
			}
			return subscription.Account{ID: a.ID, Label: a.Label}, a.Seed, nil
		},
		Query:   u.Query,
		Clients: d.Clients,
		Now:     d.Now,
		Ticks:   d.Ticks,
		Checked: d.Checked,
		Log:     d.Log,
	})
}

// newUsagePoller is Claude Code's poller (builtin.NewClaudeUsage), which
// follows the account in Dir/.claude.json.
func newUsagePoller(c usagePollerConfig) *subscription.Poller {
	log := c.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	// get_usage is not in Claude Code's public documentation: when it
	// fails the query asks /usage, and the log says so once per reason.
	var (
		mu      sync.Mutex
		lastWhy string
	)
	fallback := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if why := err.Error(); why != lastWhy {
			lastWhy = why
			log.Info("subscription: get_usage failed, asking /usage", "err", err)
		}
	}
	claude := builtin.NewClaudeUsage(builtin.ClaudeUsageOptions{Dir: c.Dir, Executable: c.Executable, Shell: c.Shell, Env: c.Env, Now: c.Now, Fallback: fallback})
	return newAgentPoller(string(koewire.AgentProviderClaudeCode), claude, c.pollerDeps)
}

// usagePollers are the engine's usage pollers, one per agent whose usage
// it asks: each hears what is of its agent.
type usagePollers []*subscription.Poller

// Refresh is Poller.Refresh of each.
func (ps usagePollers) Refresh() {
	for _, p := range ps {
		p.Refresh()
	}
}

// Recheck is Poller.Recheck of agentID's: whether its usage can be asked
// here.
func (ps usagePollers) Recheck(agentID string) bool {
	asked := false
	for _, p := range ps {
		asked = p.Recheck(agentID) || asked
	}
	return asked
}

// Retired is Poller.Retired of agentID's.
func (ps usagePollers) Retired(agentID string) {
	for _, p := range ps {
		p.Retired(agentID)
	}
}

// buildUsagePoller makes the pollers of the agents' account usage, right
// after the meter; startUsagePoller runs them once the engine is served.
// Claude Code's not in the tests that run the agents with fakeclaude: a
// query would be one more run of it, whose arguments it records over
// theirs. Codex's only with the built-in agents as they are (no test
// replaced them or their options), and when Codex runs here.
func (e *engine) buildUsagePoller(hooks serveHooks) {
	deps := pollerDeps{
		Meter:   e.meter,
		Clients: func() int { return len(e.srv.Conns()) },
		// A plan held by the usage limit goes on if the account has
		// margin now. The poller runs after the run service is made.
		Checked: func(agent, profile string) {
			e.runs.UsageChecked(agent, e.meter.Limited(agent, profile))
		},
		Log: e.log,
	}
	if hooks.printExecutable == "" {
		if home, err := os.UserHomeDir(); err != nil {
			e.log.Info("subscription: no home, Claude Code's usage is not asked", "err", err)
		} else {
			// The CLI reads its configuration where the engine's
			// environment, and what it adds to the agents', say.
			env := append(os.Environ(), hooks.printEnv...)
			e.usage = append(e.usage, newUsagePoller(usagePollerConfig{
				Dir:        builtin.ClaudeAccountDir(env, home),
				Shell:      hooks.printShell,
				Env:        hooks.printEnv,
				pollerDeps: deps,
			}))
		}
	}
	if hooks.providers == nil && hooks.agents == nil {
		agents := e.agents.SessionUsage(func(agent string) bool {
			for _, id := range e.mgr.Running() {
				if s, ok := e.mgr.Session(id); ok && s.Agent != nil && *s.Agent == agent {
					return true
				}
			}
			return false
		})
		for id, u := range agents {
			e.usage = append(e.usage, newAgentPoller(id, u, deps))
		}
		if u, ok := builtin.NewCodexUsage(e.agentProviders); ok {
			e.usage = append(e.usage, newAgentPoller(string(koewire.AgentProviderCodex), u, deps))
		}
	}
}

// startUsagePoller runs the usage pollers until the engine stops.
func (e *engine) startUsagePoller() {
	if len(e.usage) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for _, p := range e.usage {
		wg.Go(func() { p.Run(ctx) })
	}
	e.onStop("usage", func(stopping) {
		cancel()
		wg.Wait()
	})
}

// subscriptionUsage is agents.subscription_usage: the meter's figures now
// and, with refresh, a query of each agent's when they may be old
// (Poller.Refresh), whose answers are published.
func (e *engine) subscriptionUsage(refresh bool) []koewire.SubscriptionUsage {
	if refresh {
		e.usage.Refresh()
	}
	return e.meter.Usage()
}
