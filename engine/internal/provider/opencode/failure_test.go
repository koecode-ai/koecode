// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
)

// TestErrorCause: a failure's cause comes from OpenCode's error type (its
// plans' and the providers' limits, the credentials, the service, no
// answer from it), else
// from its HTTP status; an interrupt, a tool's failure and the agent's own
// errors have none. retryAfterMs is when it can be used again.
func TestErrorCause(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		err     structuredError
		want    provider.ExternalCause
		retryAt time.Time
	}{
		{structuredError{Type: "provider.rate-limit", Status: 429, RetryAfterMs: 60000}, provider.ExternalUsageLimit, now.Add(time.Minute)},
		{structuredError{Type: "provider.quota"}, provider.ExternalUsageLimit, time.Time{}},
		{structuredError{Type: "provider.budget-limit"}, provider.ExternalUsageLimit, time.Time{}},
		{structuredError{Type: "provider.model-budget-limit"}, provider.ExternalUsageLimit, time.Time{}},
		{structuredError{Type: "provider.free-limit"}, provider.ExternalUsageLimit, time.Time{}},
		{structuredError{Type: "provider.go-limit"}, provider.ExternalUsageLimit, time.Time{}},
		{structuredError{Type: "provider.chatgpt-limit"}, provider.ExternalUsageLimit, time.Time{}},
		{structuredError{Type: "provider.chatgpt-workspace-limit"}, provider.ExternalUsageLimit, time.Time{}},
		{structuredError{Type: "provider.auth", Status: 401}, provider.ExternalCredentials, time.Time{}},
		{structuredError{Type: "provider.internal", Status: 500}, provider.ExternalService, time.Time{}},
		{structuredError{Type: "provider.timeout"}, provider.ExternalService, time.Time{}},
		// No answer: the network's. Recorded with 2.5.1, the model's
		// address refused or not resolved.
		{structuredError{Type: "provider.transport", Message: "ECONNREFUSED: Unable to connect. Is the computer able to access the url?"}, provider.ExternalNetwork, time.Time{}},
		{structuredError{Type: "provider.transport", Message: "Can't reach no-network.invalid. Check the network connection. (getaddrinfo ENOTFOUND no-network.invalid)"}, provider.ExternalNetwork, time.Time{}},
		{structuredError{Type: "provider.connect"}, provider.ExternalNetwork, time.Time{}},
		{structuredError{Type: "provider.no-route"}, provider.ExternalNetwork, time.Time{}},
		// No cause of its own: its HTTP status says.
		{structuredError{Type: "provider.unknown", Status: 503}, provider.ExternalService, time.Time{}},
		{structuredError{Type: "provider.unknown", Status: 429}, provider.ExternalUsageLimit, time.Time{}},
		{structuredError{Type: "provider.invalid-request", Status: 400}, "", time.Time{}},
		{structuredError{Type: "provider.content-filter"}, "", time.Time{}},
		{structuredError{Type: abortedError, Status: 500}, "", time.Time{}},
		{structuredError{Type: "tool.execution", Status: 500}, "", time.Time{}},
	} {
		cause, retryAt := tc.err.cause(now)
		if cause != tc.want || !retryAt.Equal(tc.retryAt) {
			t.Errorf("%s %d: %q %v, want %q %v", tc.err.Type, tc.err.Status, cause, retryAt, tc.want, tc.retryAt)
		}
	}
	var none *structuredError
	if cause, _ := none.cause(now); cause != "" {
		t.Errorf("no error: %q", cause)
	}
}

// TestExecutionFailed: a failed execution is an error item with its
// message and cause, then the turn's end; an interrupted one is the
// interrupted end, with no error.
func TestExecutionFailed(t *testing.T) {
	m := newMapper(testRoot, testDir, nil)
	m.Handle(event(t, evExecutionStarted, map[string]any{"sessionID": testRoot}))
	out := m.Handle(event(t, evExecutionFailed, map[string]any{"sessionID": testRoot,
		"error": map[string]any{"type": "provider.go-limit", "message": "OpenCode Go limit reached", "status": 429}}))
	if got := facts(out); len(got) != 2 || got[0] != "error OpenCode Go limit reached (usage_limit)" || got[1] != "idle" {
		t.Errorf("failed execution: %q", got)
	}
	m.Handle(event(t, evExecutionStarted, map[string]any{"sessionID": testRoot}))
	out = m.Handle(event(t, evExecutionInterrupted, map[string]any{"sessionID": testRoot, "reason": "user"}))
	if got := facts(out); len(got) != 1 || got[0] != "interrupted" {
		t.Errorf("interrupted execution: %q", got)
	}
}
