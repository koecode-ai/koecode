// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"strings"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// OpenCode 2's failures come typed (structuredError.Type, read from the
// 2.5.1 binary): `provider.*` for the model provider's (its HTTP status and
// retryAfterMs with them), `aborted` for an interrupt, `tool.*` for a
// tool's. The cause of a failure that is not the agent's comes from that
// type, else from the HTTP status, never from its words. A model out of
// reach (measured with 2.5.1, its address refused or not resolved) is
// `provider.transport` with no status: about ten retries
// (session.retry.scheduled) over a minute or two, then a failed
// execution of the same error.

// errorCauses are the provider error types that say a cause on their own:
// the account's limits (its rate, quota, budget, OpenCode's own plans'
// limits), its credentials, the service's failures, and the connection
// that got no answer from it (the network's).
var errorCauses = map[string]provider.ExternalCause{
	"provider.rate-limit":              provider.ExternalUsageLimit,
	"provider.quota":                   provider.ExternalUsageLimit,
	"provider.budget-limit":            provider.ExternalUsageLimit,
	"provider.model-budget-limit":      provider.ExternalUsageLimit,
	"provider.free-limit":              provider.ExternalUsageLimit,
	"provider.go-limit":                provider.ExternalUsageLimit,
	"provider.chatgpt-limit":           provider.ExternalUsageLimit,
	"provider.chatgpt-workspace-limit": provider.ExternalUsageLimit,
	"provider.auth":                    provider.ExternalCredentials,
	"provider.internal":                provider.ExternalService,
	"provider.timeout":                 provider.ExternalService,
	"provider.transport":               provider.ExternalNetwork,
	"provider.connect":                 provider.ExternalNetwork,
	"provider.no-route":                provider.ExternalNetwork,
}

// cause is why the error is not the agent's ("" when it is) and when the
// service said it can be used again (zero when it did not).
func (e *structuredError) cause(now time.Time) (provider.ExternalCause, time.Time) {
	if e == nil || e.Type == abortedError || !strings.HasPrefix(e.Type, "provider.") {
		return "", time.Time{}
	}
	cause, ok := errorCauses[e.Type]
	if !ok {
		cause = provider.HTTPStatusCause(e.Status)
	}
	if cause == "" {
		return "", time.Time{}
	}
	var retryAt time.Time
	if e.RetryAfterMs > 0 {
		retryAt = now.Add(time.Duration(e.RetryAfterMs) * time.Millisecond)
	}
	return cause, retryAt
}

// failedEvent is the EvFailed of a failed execution or compaction: its
// message, and the cause when it is not the agent's. nil for an interrupt
// (aborted), which is no failure.
func failedEvent(e *structuredError) *provider.Event {
	if e != nil && e.Type == abortedError {
		return nil
	}
	msg := "OpenCode: the turn failed"
	if e != nil && e.Message != "" {
		msg = e.Message
	}
	ev := provider.Event{Kind: provider.EvFailed, Error: texts.AgentError(msg)}
	ev.External, ev.RetryAt = e.cause(time.Now())
	return &ev
}
