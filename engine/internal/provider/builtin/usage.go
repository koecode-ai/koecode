// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package builtin

import (
	"context"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/antigravity"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/provider/copilot"
)

// ClaudeUsageOptions configure NewClaudeUsage.
type ClaudeUsageOptions struct {
	// Dir holds the .claude.json of the account Claude Code is signed in
	// with (ClaudeAccountDir).
	Dir string
	// Executable, Shell and Env run the CLI; an empty Executable is the
	// one the login shell finds.
	Executable string
	Shell      string
	Env        []string
	// Now is the clock; nil time.Now.
	Now func() time.Time
	// Fallback, when set, hears why get_usage failed before /usage is
	// asked (claudecode.UsageQueryOptions.Fallback).
	Fallback func(err error)
}

// UsageAccount is the account an agent is signed in with: ID "" when no
// one is, or with no subscription (an API key); Seed, the usage its CLI
// cached for it, or nil.
type UsageAccount struct {
	ID, Label string
	Seed      *provider.SubscriptionReport
}

// AgentUsage is what the engine's usage poller needs of an agent: the
// account it is signed in with now, and a query of that account's usage.
type AgentUsage struct {
	// Active replaces Account for agents that only return anonymous snapshots.
	Active  func() bool
	Account func() (UsageAccount, error)
	Query   func(ctx context.Context) (provider.SubscriptionReport, error)
}

// NewClaudeUsage follows Claude Code's account in o.Dir (read again only
// when the file changed) and asks its usage (claudecode.QueryUsage).
func NewClaudeUsage(o ClaudeUsageOptions) AgentUsage {
	file := claudecode.NewAccountFile(o.Dir, o.Now)
	opts := claudecode.UsageQueryOptions{Executable: o.Executable, Shell: o.Shell, Env: o.Env, Fallback: o.Fallback}
	return AgentUsage{
		Account: func() (UsageAccount, error) {
			a, err := file.Read()
			return UsageAccount{ID: a.ID, Label: a.Label, Seed: a.Seed}, err
		},
		Query: func(ctx context.Context) (provider.SubscriptionReport, error) {
			return claudecode.QueryUsage(ctx, opts)
		},
	}
}

// NewCodexUsage follows the account of the Codex among ps and asks its
// usage (codex.Usage), with the CLI and environment its sessions run with;
// false when ps has no Codex.
func NewCodexUsage(ps []provider.Provider) (AgentUsage, bool) {
	for _, p := range ps {
		if c, ok := p.(*codex.Provider); ok {
			u := c.Usage()
			return AgentUsage{
				Account: func() (UsageAccount, error) {
					a, err := u.Account()
					return UsageAccount{ID: a.ID, Label: a.Label}, err
				},
				Query: u.Query,
			}, true
		}
	}
	return AgentUsage{}, false
}

// ClaudeAccountDir is the folder of the .claude.json Claude Code reads
// when run with env (claudecode.AccountDir).
func ClaudeAccountDir(env []string, home string) string {
	return claudecode.AccountDir(env, home)
}

// SessionUsage asks only the included CLIs with running sessions. The
// standalone commands use the same executable and environment as the agent.
func (c *Catalog) SessionUsage(active func(string) bool) map[string]AgentUsage {
	type query func(context.Context, string, []string) (provider.SubscriptionReport, error)
	agents := make(map[string]AgentUsage)
	add := func(id string, min agentkit.Version, ask query) {
		agents[id] = AgentUsage{
			Active: func() bool { return active(id) },
			Query: func(ctx context.Context) (provider.SubscriptionReport, error) {
				ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				defer cancel()
				exe, env, ok := c.acp.UsageCLI(ctx, id, min)
				if !ok {
					return provider.SubscriptionReport{}, nil
				}
				return ask(ctx, exe, env)
			},
		}
	}
	add("antigravity", antigravity.MinVersion, antigravity.QueryUsage)
	add("copilot", copilot.UsageMinVersion, copilot.QueryUsage)
	return agents
}
