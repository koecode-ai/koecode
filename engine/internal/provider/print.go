// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// The executor of plan agents: step agents run headless, one job each, and
// exit. The plans reach it through PrintRunners, by the job's kind of agent;
// an agent whose AgentInfo says Unattended has one. Claude Code implements it
// with the CLI's print mode and its stream-json.

// PrintJob is one plan agent to run.
type PrintJob struct {
	// NextPrompt returns the follow-up after a successful turn, or "" to finish.
	NextPrompt func() string
	// ID is the job's id (plans.AgentJob.ID): the agent runs with the host
	// owner run/<ID>.
	ID string
	// Role is the plan agent's role.
	Role string
	// Dir is the agent's working folder.
	Dir          string
	Prompt       string
	SystemPrompt string
	// MCP is the engine's MCP server, with KOECODE_SESSION_ROLE in its Env.
	MCP          *MCPServer
	AllowedTools []string
	AddDirs      []string
	PluginDirs   []string
	// LogFile receives the agent's raw output.
	LogFile string
	// Timeout is the time the agent may run, awake.
	Timeout time.Duration
	// Model is "" for the user's default.
	Model string
	// Name is the agent's name as the user sees it.
	Name string
	// Kind is the kind of agent that runs it (PrintRunners.For), always
	// set: the one of the agent the job's plan resolved.
	Kind koewire.AgentProvider
	// Agent is the agent's id in the catalogue (AgentInfo.ID) for a
	// provider that runs several agents (acp); "" for the native ones.
	Agent string
	// Env are NAME=value pairs set for the agent after the login shell
	// read the user's profile, so the profile cannot undo them (a TMPDIR
	// of its own, the plan's build folder).
	Env []string
	// PathPrepend are folders put first in the agent's PATH after the
	// profile ran: macOS's path_helper in /etc/zprofile would otherwise
	// move them behind /usr/bin.
	PathPrepend []string
	// Subscription receives what the agent reports of its subscription's
	// windows (the engine's meter); nil drops it.
	Subscription func(SubscriptionReport)
}

// PrintTokens is what a plan agent told of the tokens it spent, split as
// it tells them: what it read that was not cached, what it wrote, and what
// it read from and wrote to its cache. Unknown are the counts it does not
// tell: each is 0 here, and is not told, never none spent.
type PrintTokens struct {
	Input, Output, CacheRead, CacheWrite int64
	Unknown                              UsageCounts
}

// PrintExit is how a plan agent ended.
type PrintExit struct {
	// Usage is what it spent, the same def the plan keeps. Its input
	// tokens are every token it read, cached or not.
	Usage koewire.AgentUsage
	// Tokens are the tokens of Usage as the agent split them, read from
	// the structured lines of its output alone; nil when it told none (it
	// was cut off before the line that tells them, or its agent tells no
	// usage), which is not the same as none spent.
	Tokens *PrintTokens
	// Failure is why it failed ("" when it ended on its own;
	// FailureCancelled when PrintRunner.Cancel stopped it).
	Failure string
	// ResultText is its final answer.
	ResultText string
	// LastCommands are the last shell commands it ran, for the report of a
	// leg cut off.
	LastCommands []string
	// MessagesSent counts the messages it sent with SendMessage.
	MessagesSent int
	// External: it failed through no fault of its own and says nothing of
	// its task: the model's service refused it (a usage limit, its
	// credentials, overloaded, unreachable). Trying again before RetryAt
	// cannot help.
	External bool
	// Cause is why it failed externally ("" when not External): each
	// agent's executor tells a usage limit from its credentials and its
	// service by the agent's own words.
	Cause ExternalCause
	// RetryAt is when the service said it can be used again (a usage
	// limit's reset); zero when it did not say.
	RetryAt time.Time
	// CannotRun is set when the agent could not run at all (its CLI
	// rejected the engine's arguments): a *CannotRunError with the agent's
	// own words, Failure saying the same. Trying again cannot help. A
	// failure that is neither this nor External is the agent's own.
	CannotRun error
}

// PrintRunner runs plan agents.
type PrintRunner interface {
	// Launch starts the agent with the host owner run/<job.ID>. onExit is
	// called exactly once. An agent whose binary is not there is an error
	// that wraps ErrAgentNotInstalled; one that cannot run, a
	// *CannotRunError (ErrCannotRun); nothing starts then.
	Launch(job PrintJob, onExit func(PrintExit)) error
	// Cancel stops the job's agent; its onExit still comes, with the
	// failure FailureCancelled.
	Cancel(jobID string)
}

// FailureCancelled is PrintExit.Failure of an agent PrintRunner.Cancel
// stopped.
const FailureCancelled = "cancelled"

// AddTokens accumulates both the plan totals and the provider's breakdown.
func (e *PrintExit) AddTokens(v PrintTokens) {
	e.Usage.InputTokens += v.Input + v.CacheRead + v.CacheWrite
	e.Usage.OutputTokens += v.Output
	if e.Tokens == nil {
		e.Tokens = &PrintTokens{}
	}
	t := e.Tokens
	t.Input += v.Input
	t.Output += v.Output
	t.CacheRead += v.CacheRead
	t.CacheWrite += v.CacheWrite
	t.Unknown |= v.Unknown
}
