// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package provider is the interface between the engine and an agent CLI.
// Everything specific to one agent lives
// in a subpackage (claudecode, opencode, codex); nothing outside a
// provider's package may depend on it, and only the composition root
// (builtin) names the agents.
//
// The common agent interface is what sessions and plans use: Provider and
// Session run an agent's sessions, Agent adds its description (AgentInfo),
// and PrintRunners gives the executor of plan agents (PrintRunner) of each
// kind of agent. Each reply reaches the session once, whole, before the
// turn ends: one EvResponse per reply, never its pieces (agentkit.Replies
// assembles them for the agents that stream).
package provider
