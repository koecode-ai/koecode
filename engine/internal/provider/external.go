// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import "koecode.ai/engine/internal/wire/koewire"

// Failures that are not the agent's: its service refused it (a usage
// limit, its credentials, overloaded) or could not be reached. This is the
// one model of those failures, the same for every agent: each provider
// translates its protocol's structured fields into an ExternalCause in one
// place (an EvFailed's External, a PrintExit's Cause), and the engine
// decides on the cause alone (domain/plans/held.go, session/block.go). An
// agent that tells less falls in none: its failure is its own, never a
// cause guessed from its words. What else they share is here: the cause of
// an HTTP status, and the one translation of a cause into KoeWire.

// ExternalCause is why an agent failed through no fault of its own.
type ExternalCause string

const (
	// ExternalUsageLimit: the user's plan or account with the agent's
	// service ran out (a usage limit, a quota, a rate limit, no credit).
	ExternalUsageLimit ExternalCause = "usage_limit"
	// ExternalCredentials: the agent is not signed in, or its sign-in
	// expired: the user must sign in with the agent's own CLI.
	ExternalCredentials ExternalCause = "credentials"
	// ExternalService: the service answered with a failure of its own
	// (overloaded, a 5xx).
	ExternalService ExternalCause = "service"
	// ExternalNetwork: the service gave no answer at all: no connection,
	// its name not resolved, the connection dropped. The agent's own
	// failure to reach it, as its protocol tells it (no HTTP status), not
	// the system's state.
	ExternalNetwork ExternalCause = "network"
)

// koeWire is the cause's value in KoeWire, the one translation for the
// plans' holds (HoldCause) and the sessions' blocks (BlockReason), whose
// enums share these values. An unknown cause gives "".
func (c ExternalCause) koeWire() string {
	switch c {
	case ExternalUsageLimit, ExternalCredentials, ExternalService, ExternalNetwork:
		return string(c)
	}
	return ""
}

// HoldCause is the cause of a plan's hold of an agent that failed of c;
// "" for none.
func (c ExternalCause) HoldCause() koewire.PlanHoldCause { return koewire.PlanHoldCause(c.koeWire()) }

// BlockReason is the block reason of a session whose agent failed of c;
// "" for none.
func (c ExternalCause) BlockReason() koewire.SessionBlockReason {
	return koewire.SessionBlockReason(c.koeWire())
}

// HTTPStatusCause is the cause of an HTTP status an agent reports from its
// service: 429 a usage limit, 401 and 403 the credentials, 5xx the
// service; "" for any other.
func HTTPStatusCause(status int) ExternalCause {
	switch {
	case status == 429:
		return ExternalUsageLimit
	case status == 401 || status == 403:
		return ExternalCredentials
	case status >= 500 && status <= 599:
		return ExternalService
	}
	return ""
}
