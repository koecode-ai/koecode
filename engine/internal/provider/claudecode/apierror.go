// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"math"
	"time"

	"koecode.ai/engine/internal/provider"
)

// Claude Code's failures of the model's service, read from its structured
// fields alone, never from its words (provider.ExternalCause, the common
// failure model). Its documented sources (the Agent SDK's message types,
// the hooks reference):
//   - the API error code of a turn that ended on an API error
//     (SDKAssistantMessageError: rate_limit, authentication_failed,
//     server_error, overloaded…): StopFailure's error in a session, the
//     error of the synthetic assistant message in `claude -p`'s
//     stream-json;
//   - the `result` line of `claude -p`: terminal_reason api_error, and
//     api_error_status, the HTTP status that ended the turn, null when the
//     service gave no answer at all (no connection, its name not resolved,
//     the connection dropped: seen as the error server_error or unknown);
//   - rate_limit_event's rate_limit_info: status rejected with resetsAt
//     (Unix seconds), the reset of the limit that refused the turn;
//   - system/api_retry, a retry the CLI announces: error_status, the HTTP
//     status that failed, null when the service gave no answer, and its
//     error code.
//
// A failure with none of them is the agent's own.

// apiErrorCauses are the external causes of Claude Code's API error codes
// (SDKAssistantMessageError), for a session's block reason (StopFailure)
// and a plan agent's failure (the assistant message's error). Any other
// code (invalid_request, model_not_found, max_output_tokens, unknown…) is
// no cause.
var apiErrorCauses = map[string]provider.ExternalCause{
	"rate_limit":             provider.ExternalUsageLimit,
	"billing_error":          provider.ExternalUsageLimit,
	"authentication_failed":  provider.ExternalCredentials,
	"cloud_credential_error": provider.ExternalCredentials,
	"server_error":           provider.ExternalService,
	"overloaded":             provider.ExternalService,
}

// terminalAPIError is the result's terminal_reason of a turn an API error
// ended.
const terminalAPIError = "api_error"

// printFailure is what a failed `claude -p` turn's structured fields say:
// its result line res, apiError the error code of the turn's assistant
// message ("" when none), and rejectedUntil the reset of the rate limit
// that refused it (zero when none). It returns the external cause, ""
// when the failure is the agent's own, and when the service can be used
// again (a usage limit's reset still to come; zero when not known).
func printFailure(res map[string]any, apiError string, rejectedUntil, now time.Time) (provider.ExternalCause, time.Time) {
	status := 0
	if s, ok := res["api_error_status"].(float64); ok {
		status = int(s)
	}
	terminal, _ := res["terminal_reason"].(string)
	var cause provider.ExternalCause
	switch {
	case status != 0:
		cause = provider.HTTPStatusCause(status)
		if cause == "" {
			cause = apiErrorCauses[apiError]
		}
	case terminal == terminalAPIError && (apiError == "" || apiError == "server_error" || apiError == "unknown"):
		// The service gave no answer: the network's.
		cause = provider.ExternalNetwork
	default:
		cause = apiErrorCauses[apiError]
	}
	if cause != provider.ExternalUsageLimit || !rejectedUntil.After(now) {
		return cause, time.Time{}
	}
	return cause, rejectedUntil
}

// apiRetryCause is the cause of the retry an api_retry line announces:
// the network's when the service gave no answer (error_status null),
// else its HTTP status's or its error code's, and the service's when
// neither says more.
func apiRetryCause(line []byte) provider.ExternalCause {
	var ev struct {
		ErrorStatus *float64 `json:"error_status"`
		Error       string   `json:"error"`
	}
	_ = json.Unmarshal(line, &ev)
	if ev.ErrorStatus == nil {
		return provider.ExternalNetwork
	}
	if c := provider.HTTPStatusCause(int(*ev.ErrorStatus)); c != "" {
		return c
	}
	if c := apiErrorCauses[ev.Error]; c != "" {
		return c
	}
	return provider.ExternalService
}

// rateLimitRejected reads a rate_limit_event line: known when it tells its
// status, and the reset of a limit that refused the turn (status rejected
// with resetsAt), zero when it did not refuse it.
func rateLimitRejected(line []byte) (until time.Time, known bool) {
	var ev struct {
		Info *rateLimitInfo `json:"rate_limit_info"`
	}
	if json.Unmarshal(line, &ev) != nil || ev.Info == nil || ev.Info.Status == "" {
		return time.Time{}, false
	}
	if ev.Info.Status != "rejected" || ev.Info.ResetsAt == nil {
		return time.Time{}, true
	}
	sec, frac := math.Modf(*ev.Info.ResetsAt)
	return time.Unix(int64(sec), int64(frac*1e9)), true
}
