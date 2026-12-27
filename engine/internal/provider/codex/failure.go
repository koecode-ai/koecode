// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Codex's failures that are not the agent's, from its structured fields
// alone, never its words: its turn error carries a codexErrorInfo, a
// string («usageLimitExceeded») or an object with one key and, when the
// service answered, its HTTP status
// ({"httpConnectionFailed":{"httpStatusCode":429}}), null when it gave no
// answer at all (measured with 0.179.0, the model's address refused or not
// resolved: {"responseStreamDisconnected":{"httpStatusCode":null}}, with
// willRetry). A usage limit's reset comes from the account's rate limits
// (ratelimits.go). An error without a codexErrorInfo is the agent's own.

// errorInfoCauses are the codexErrorInfo values that are the service's:
// the spend limits of the OpenAI account (0.175.0) are its billing, as a
// usage limit. The connection's errors (noAnswer) are the service's when
// it answered with a status no cause names.
var errorInfoCauses = map[string]provider.ExternalCause{
	protocol.CodexErrorInfoUsageLimitExceeded:             provider.ExternalUsageLimit,
	protocol.CodexErrorInfoRateLimitExceeded:              provider.ExternalUsageLimit,
	protocol.CodexErrorInfoAPIKeySpendLimitExceeded:       provider.ExternalUsageLimit,
	protocol.CodexErrorInfoProjectSpendLimitExceeded:      provider.ExternalUsageLimit,
	protocol.CodexErrorInfoOrganizationSpendLimitExceeded: provider.ExternalUsageLimit,
	protocol.CodexErrorInfoUnauthorized:                   provider.ExternalCredentials,
	protocol.CodexErrorInfoServerOverloaded:               provider.ExternalService,
	protocol.CodexErrorInfoInternalServerError:            provider.ExternalService,
	protocol.CodexErrorInfoPolicyCapacityUnavailable:      provider.ExternalService,
	protocol.CodexErrorInfoFlexUnavailable:                provider.ExternalService,
	"httpConnectionFailed":                                provider.ExternalService,
	"responseStreamConnectionFailed":                      provider.ExternalService,
	"responseStreamDisconnected":                          provider.ExternalService,
	"responseTooManyFailedAttempts":                       provider.ExternalService,
}

// noAnswer are the codexErrorInfo values of the connection to the model:
// with no HTTP status, the service gave no answer, the network's.
var noAnswer = map[string]bool{
	"httpConnectionFailed":           true,
	"responseStreamConnectionFailed": true,
	"responseStreamDisconnected":     true,
}

// errorInfoTexts are the codexErrorInfo values whose own message says more
// to the user than Codex's words: which spend limit to raise, a request the
// usage policies blocked (cyber, bio, misalignment), and one the
// workspace's inference hook denied. Any other error shows Codex's message.
var errorInfoTexts = map[string]func() koewire.Text{
	protocol.CodexErrorInfoAPIKeySpendLimitExceeded:       texts.CodexSpendLimitAPIKey,
	protocol.CodexErrorInfoProjectSpendLimitExceeded:      texts.CodexSpendLimitProject,
	protocol.CodexErrorInfoOrganizationSpendLimitExceeded: texts.CodexSpendLimitOrganization,
	protocol.CodexErrorInfoCyberPolicy:                    texts.CodexUsagePolicy,
	protocol.CodexErrorInfoBioPolicy:                      texts.CodexUsagePolicy,
	protocol.CodexErrorInfoMisalignmentPolicyViolation:    texts.CodexUsagePolicy,
	protocol.CodexErrorInfoInferenceHookDenied:            texts.CodexInferenceHookDenied,
}

// errorText is what a failed turn shows: the text of its codexErrorInfo
// (errorInfoTexts), else Codex's message msg.
func errorText(e protocol.TurnError, msg string) koewire.Text {
	kind, _ := errorInfo(e.CodexErrorInfo)
	if text, ok := errorInfoTexts[kind]; ok {
		return text()
	}
	return texts.AgentError(msg)
}

// turnErrorCause is why a turn error of Codex is not the agent's, by its
// codexErrorInfo: its HTTP status's cause, the network's for a connection
// that got no answer, else its kind's; "" when it is the agent's.
func turnErrorCause(e protocol.TurnError) provider.ExternalCause {
	kind, status := errorInfo(e.CodexErrorInfo)
	if c := provider.HTTPStatusCause(status); c != "" {
		return c
	}
	if status == 0 && noAnswer[kind] {
		return provider.ExternalNetwork
	}
	return errorInfoCauses[kind]
}

// errorInfo is the kind of a codexErrorInfo and the HTTP status it carries
// (0 when none).
func errorInfo(info protocol.CodexErrorInfo) (kind string, status int) {
	if len(info.RawMessage) == 0 {
		return "", 0
	}
	if json.Unmarshal(info.RawMessage, &kind) == nil {
		return kind, 0
	}
	var obj map[string]struct {
		HTTPStatusCode *int `json:"httpStatusCode"`
	}
	if json.Unmarshal(info.RawMessage, &obj) != nil {
		return "", 0
	}
	for k, v := range obj {
		kind = k
		if v.HTTPStatusCode != nil {
			status = *v.HTTPStatusCode
		}
	}
	return kind, status
}

// retryEvent is the event of a turn error e Codex retries on its own:
// EvRetrying when its codexErrorInfo says its usage limit (with the
// account's reset), its service or no answer from it; otherwise a notice
// (EvNotification). A retry has the same cause as any turn error
// (turnErrorCause), here and for the stall (stall.observe): with no
// codexErrorInfo it knows, it has none, and what follows it is the
// agent's own. m.mu is held.
func (m *mapper) retryEvent(e protocol.TurnError) provider.Event {
	switch cause := turnErrorCause(e); cause {
	case provider.ExternalUsageLimit, provider.ExternalService, provider.ExternalNetwork:
		return provider.Event{Kind: provider.EvRetrying, External: cause, RetryAt: m.limits.retryAt(cause, time.Now()), AgentSessionID: m.thread}
	}
	return provider.Event{Kind: provider.EvNotification, Message: e.Message, Source: "retry"}
}

// failedEvent is the EvFailed of a turn error of the thread, with its
// message msg. m.mu is held.
func (m *mapper) failedEvent(e protocol.TurnError, msg string) provider.Event {
	cause := turnErrorCause(e)
	return provider.Event{Kind: provider.EvFailed, Error: errorText(e, msg), AgentSessionID: m.thread,
		External: cause, RetryAt: m.limits.retryAt(cause, time.Now())}
}
