// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package autonomy is the engine's autonomous orchestrator: what reaches Koe and what Koe does.
//
// The delivery service (Service, delivery.go) hands Koe, through its
// delivery queue and with no clock, the attention events the session layer
// routed to Koe (a question, a block or a turn that ended of a session
// with Koe's footprint) and the plans' events, grouped in one entry, and
// settles them or hands them to the user when Koe's turn ends.
//
// It holds the decision inbox (Decision, DecisionBook, AutoResolver), Koe's
// pause and agent, what Koe sends and answers (KoeSend, MatchQuestionAnswers)
// and its footprint rules (koefootprint.go), their store (decisions.json and
// delegation.json, which holds the pause and Koe's agent), the append-only
// autonomy-log.jsonl and the feed the user reads it through (LogItems).
package autonomy
