// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package messages carries what the engine sends a session on its own:
// the messages between the engine's sessions, whatever their agent, and
// the engine's own entries (Koe's digests, the plans' notices, first
// prompts). It has the one resolver of a recipient (a session's id, its
// name or project/name, never a guess between two), the sending with its
// result (delivered, queued or rejected with a reason) and one persisted
// queue per target session, by id. A queue hands its entries over in
// order through the engine's delivery entry
// (session.Manager.DeliverMessage), one at a time: only when the session's
// input gate says it can take input, and the next only after the
// turn-ended signal of the one before. It is tried on events alone, never
// on a clock, and never starts a session. An entry is typed at most once:
// one found in flight after a restart is reported, not typed again.
package messages
