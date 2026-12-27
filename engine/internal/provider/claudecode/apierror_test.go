// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
)

// A failed `claude -p` is classified by its structured fields alone, the
// lines as plan agents' logs show them (Claude Code 2.1.314–2.1.352, cut
// to the fields read): an API error code on the synthetic assistant
// message, the result's terminal_reason and api_error_status, and the
// rate_limit_event that refused the turn with its reset. The network's
// failures have no HTTP status. Words alone, with no field, say nothing.
func TestPrintFailureStructured(t *testing.T) {
	now := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	reset := time.Unix(1794844800, 0) // Nov 16, 16:00 UTC
	const (
		retryNoAnswer = `{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":565,"error_status":null,"error":"unknown","session_id":"s"}`
		retry503      = `{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":565,"error_status":503,"error":"server_error","session_id":"s"}`
		allowed       = `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","resetsAt":1794844800,"rateLimitType":"seven_day","utilization":0.99}}`
		rejected      = `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1794844800,"rateLimitType":"seven_day"}}`
		rejectedPast  = `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1700000000,"rateLimitType":"five_hour"}}`
	)
	assistantError := func(code, text string) string {
		return `{"type":"assistant","message":{"model":"<synthetic>","role":"assistant","content":[{"type":"text","text":"` + text + `"}]},"error":"` + code + `","is_api_error_message":true}`
	}
	result := func(text, fields string) string {
		return `{"type":"result","subtype":"success","is_error":true,"result":"` + text + `","num_turns":3` + fields + `}`
	}
	cases := []struct {
		name    string
		lines   []string
		cause   provider.ExternalCause
		retryAt time.Time
	}{
		{"name not resolved", []string{retryNoAnswer, retryNoAnswer,
			assistantError("server_error", "API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)"),
			result("API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)", `,"terminal_reason":"api_error","api_error":"connection_failed","api_error_status":null`)},
			provider.ExternalNetwork, time.Time{}},
		{"connection dropped", []string{
			assistantError("server_error", "API Error: Connection dropped (ECONNRESET)."),
			result("API Error: Connection dropped (ECONNRESET).", `,"terminal_reason":"api_error","api_error_status":null`)},
			provider.ExternalNetwork, time.Time{}},
		{"weekly limit", []string{allowed, rejected,
			assistantError("rate_limit", "You've hit your weekly limit · resets Nov 16 at 5pm (Europe/Madrid)"),
			result("You've hit your weekly limit · resets Nov 16 at 5pm (Europe/Madrid)", `,"terminal_reason":"api_error","api_error":"usage_limit_reached","api_error_status":429,"api_error_origin":"first_party"`)},
			provider.ExternalUsageLimit, reset},
		{"limit with a reset gone", []string{rejectedPast,
			assistantError("rate_limit", "You've hit your limit"),
			result("You've hit your limit", `,"terminal_reason":"api_error","api_error_status":429`)},
			provider.ExternalUsageLimit, time.Time{}},
		{"limit refused, then allowed again", []string{rejected, allowed,
			assistantError("rate_limit", "x"),
			result("x", `,"terminal_reason":"api_error","api_error_status":429`)},
			provider.ExternalUsageLimit, time.Time{}},
		{"forbidden", []string{
			assistantError("authentication_failed", "Failed to authenticate. API Error: 403 Attention Required! | Cloudflare"),
			result("Failed to authenticate. API Error: 403 Attention Required! | Cloudflare", `,"terminal_reason":"api_error","api_error_status":403,"api_error_origin":"first_party"`)},
			provider.ExternalCredentials, time.Time{}},
		{"overloaded", []string{retry503,
			assistantError("server_error", "API Error: Repeated 529 Overloaded errors"),
			result("API Error: Repeated 529 Overloaded errors", `,"terminal_reason":"api_error","api_error_status":529`)},
			provider.ExternalService, time.Time{}},
		{"code without a status nor a terminal reason", []string{
			assistantError("overloaded", "x"), result("x", "")},
			provider.ExternalService, time.Time{}},
		{"the API refused the request", []string{
			assistantError("invalid_request", "API Error: 400 prompt is too long"),
			result("API Error: 400 prompt is too long", `,"terminal_reason":"api_error","api_error_status":400`)},
			"", time.Time{}},
		{"words alone", []string{
			`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"You've hit your usage limit · API Error: 529 overloaded · Connection error","num_turns":1}`},
			"", time.Time{}},
		{"an error of an earlier turn", []string{
			assistantError("server_error", "x"), result("x", `,"terminal_reason":"api_error","api_error_status":500`),
			`{"type":"result","subtype":"error_max_turns","is_error":true,"result":"","num_turns":9}`},
			"", time.Time{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := newPrintOutput("", platform.AwakeClock)
			for _, l := range c.lines {
				o.parse([]byte(l + "\n"))
			}
			exit := o.exit(time.Second, 1, now)
			if exit.Cause != c.cause || exit.External != (c.cause != "") || !exit.RetryAt.Equal(c.retryAt) {
				t.Fatalf("cause %q (external %v) until %v, want %q until %v", exit.Cause, exit.External, exit.RetryAt, c.cause, c.retryAt)
			}
			if !strings.HasPrefix(exit.Failure, "agent exited with status 1") {
				t.Fatalf("failure %q", exit.Failure)
			}
		})
	}
}

// A retry the CLI announces is its service's: the network's when it gave
// no answer, the HTTP status's otherwise; any other event after it ends
// it.
func TestPrintRetrying(t *testing.T) {
	for _, c := range []struct {
		line string
		want provider.ExternalCause
	}{
		{`{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":565,"error_status":null,"error":"unknown"}`, provider.ExternalNetwork},
		{`{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":565,"error_status":503,"error":"server_error"}`, provider.ExternalService},
		{`{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":565,"error_status":503,"error":"overloaded"}`, provider.ExternalService},
		{`{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":565,"error_status":401,"error":"authentication_failed"}`, provider.ExternalCredentials},
	} {
		o := newPrintOutput("", platform.AwakeClock)
		a := &printAgent{out: o}
		o.parse([]byte(c.line + "\n"))
		if got := a.Activity().Retrying; got != c.want {
			t.Errorf("%s: retrying %q, want %q", c.line, got, c.want)
		}
		o.parse([]byte(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"ok"}]}}` + "\n"))
		if got := a.Activity().Retrying; got != "" {
			t.Errorf("retrying %q after an answer", got)
		}
	}
}

// A session's StopFailure and a plan agent's assistant message give the
// same API error codes: one table classifies both.
func TestAPIErrorCauses(t *testing.T) {
	for code, want := range map[string]provider.ExternalCause{
		"rate_limit": provider.ExternalUsageLimit, "billing_error": provider.ExternalUsageLimit,
		"authentication_failed": provider.ExternalCredentials, "cloud_credential_error": provider.ExternalCredentials,
		"server_error": provider.ExternalService, "overloaded": provider.ExternalService,
		"invalid_request": "", "model_not_found": "", "max_output_tokens": "", "unknown": "",
	} {
		if got := apiErrorCauses[code]; got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
	if claudeProfile().Translation.FailureCauses == nil {
		t.Fatal("the sessions do not read the table")
	}
}
