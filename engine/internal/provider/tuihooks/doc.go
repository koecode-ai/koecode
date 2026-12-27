// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package tuihooks is what every agent that runs its own terminal interface
// in the session's PTY, and reports what it does through hooks, shares: the
// common body of a hook, the engine's hook server with one secret route per
// session, the filter that keeps a session's own conversation, the answers
// the engine gives a hook, the session's open calls and requests, its
// keyboard, the file that installs its hooks from its event table, the
// translation of the hook names agents share into the session's events,
// its turns by prompt_id, its final reply, the queue of its events with
// the hold on its start, the adapter of the agent's OSC 7501 reports of
// its state, and the session (Session) built from them and a profile,
// which asks the agent's Extension at fixed points for what only its
// provider reads. Nothing in it names an agent: what differs between agents
// (its launch, how its hooks reach it and which ones, the in-place restart
// rule, how a prompt's text reads, what its tools and error codes mean,
// the hooks only it has, its app id, when it is at rest, how its requests
// pair with their calls and how the engine reaches it) is the agent's
// Profile, and the side paths are a value its provider passes in.
package tuihooks
