// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Codex's turn errors that are its service's, by their codexErrorInfo
// alone: a connection's error with no HTTP status got no answer, the
// network's; an error without one is the agent's own, whatever its words.
func TestTurnErrorCause(t *testing.T) {
	limit := "You've hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/codex/settings/usage to purchase more credits or try again at 5:00 PM."
	cases := []struct {
		name  string
		err   string
		cause provider.ExternalCause
	}{
		{"usage limit", `{"message":` + quote(limit) + `,"codexErrorInfo":"usageLimitExceeded"}`, provider.ExternalUsageLimit},
		{"usage limit in words only", `{"message":"You've hit your usage limit. Try again in 3 hours 20 minutes."}`, ""},
		{"unauthorized", `{"message":"Your access token could not be refreshed. Please log out and sign in again.","codexErrorInfo":"unauthorized"}`, provider.ExternalCredentials},
		{"http 401", `{"message":"unexpected status 401","codexErrorInfo":{"httpConnectionFailed":{"httpStatusCode":401}}}`, provider.ExternalCredentials},
		{"http 429", `{"message":"unexpected status 429","codexErrorInfo":{"responseStreamConnectionFailed":{"httpStatusCode":429}}}`, provider.ExternalUsageLimit},
		{"http 404", `{"message":"unexpected status 404","codexErrorInfo":{"httpConnectionFailed":{"httpStatusCode":404}}}`, provider.ExternalService},
		{"overloaded", `{"message":"server overloaded","codexErrorInfo":"serverOverloaded"}`, provider.ExternalService},
		// Recorded with 0.179.0, the model's address refused or not
		// resolved (network_test.go).
		{"no network", `{"message":"Reconnecting... waiting for network","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":null}},"additionalDetails":"Connection failed: error sending request","misalignment":null}`, provider.ExternalNetwork},
		{"connection failed", `{"message":"error sending request","codexErrorInfo":{"httpConnectionFailed":{"httpStatusCode":null}}}`, provider.ExternalNetwork},
		{"stream gone", `{"message":"stream disconnected before completion","codexErrorInfo":{"responseStreamDisconnected":{}}}`, provider.ExternalNetwork},
		{"stream gone, a string", `{"message":"stream disconnected before completion","codexErrorInfo":"responseStreamDisconnected"}`, provider.ExternalNetwork},
		{"too many attempts", `{"message":"exceeded retry limit","codexErrorInfo":{"responseTooManyFailedAttempts":{"httpStatusCode":null}}}`, provider.ExternalService},
		{"api key spend limit", `{"message":"spend limit reached","codexErrorInfo":"apiKeySpendLimitExceeded"}`, provider.ExternalUsageLimit},
		{"project spend limit", `{"message":"spend limit reached","codexErrorInfo":"projectSpendLimitExceeded"}`, provider.ExternalUsageLimit},
		{"organization spend limit", `{"message":"spend limit reached","codexErrorInfo":"organizationSpendLimitExceeded"}`, provider.ExternalUsageLimit},
		{"bio policy", `{"message":"flagged","codexErrorInfo":"bioPolicy"}`, ""},
		{"inference hook", `{"message":"denied","codexErrorInfo":"inferenceHookDenied"}`, ""},
		{"model not found", `{"message":"The model gpt-koecode-missing does not exist","codexErrorInfo":"modelNotFound"}`, ""},
		{"context window", `{"message":"context window exceeded","codexErrorInfo":"contextWindowExceeded"}`, ""},
		{"bad request mentions a limit", `{"message":"usage limit of the tool reached","codexErrorInfo":"badRequest"}`, ""},
		{"other mentions a 503", `{"message":"upstream said 503 service unavailable","codexErrorInfo":"other"}`, ""},
		{"the agent's own", `{"message":"the build is broken"}`, ""},
	}
	for _, c := range cases {
		var e protocol.TurnError
		if err := json.Unmarshal([]byte(c.err), &e); err != nil {
			t.Fatal(c.name, err)
		}
		if cause := turnErrorCause(e); cause != c.cause {
			t.Errorf("%s: %q, want %q", c.name, cause, c.cause)
		}
	}
}

// A usage limit's reset is the resetsAt of the subscription's window used
// up, as account/rateLimits/updated told it (partial updates merged),
// never its message's words: the later one when both are used up, none
// when no window is or its reset passed, none from a model's quota apart,
// and none for any other cause.
func TestUsageLimitReset(t *testing.T) {
	now := time.Now()
	at := func(d time.Duration) string { return strconv.FormatInt(now.Add(d).Unix(), 10) }
	window := func(used int, reset string) string {
		return `{"usedPercent":` + strconv.Itoa(used) + `,"windowDurationMins":300,"resetsAt":` + reset + `}`
	}
	limit := `{"threadId":"{{thread}}","turnId":"t1","willRetry":false,"error":{"message":"You've hit your usage limit. Try again in 2 hours.","codexErrorInfo":"usageLimitExceeded"}}`
	for _, c := range []struct {
		name    string
		updates []string
		want    time.Duration
	}{
		{"primary used up", []string{`{"rateLimits":{"primary":` + window(100, at(2*time.Hour)) + `,"secondary":` + window(40, at(72*time.Hour)) + `}}`}, 2 * time.Hour},
		{"both used up", []string{`{"rateLimits":{"primary":` + window(100, at(2*time.Hour)) + `,"secondary":` + window(100, at(72*time.Hour)) + `}}`}, 72 * time.Hour},
		{"a partial update keeps the other window", []string{
			`{"rateLimits":{"primary":` + window(100, at(2*time.Hour)) + `,"secondary":` + window(100, at(72*time.Hour)) + `}}`,
			`{"rateLimits":{"primary":` + window(100, at(time.Hour)) + `}}`,
		}, 72 * time.Hour},
		{"no window used up", []string{`{"rateLimits":{"primary":` + window(90, at(2*time.Hour)) + `}}`}, 0},
		{"a model's quota apart", []string{
			`{"rateLimits":{"limitId":"codex","primary":` + window(30, at(2*time.Hour)) + `}}`,
			`{"rateLimits":{"limitId":"codex_astra","limitName":"GPT-6.3 Astra","primary":` + window(100, at(3*time.Hour)) + `}}`,
		}, 0},
		{"a reset already passed", []string{`{"rateLimits":{"primary":` + window(100, at(-time.Minute)) + `}}`}, 0},
		{"no rate limits", nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newRecMapper()
			for _, u := range c.updates {
				m.handle("account/rateLimits/updated", json.RawMessage(u))
			}
			m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
			out := m.handle("error", json.RawMessage(limit))
			if len(out) != 1 || out[0].Kind != provider.EvFailed || out[0].External != provider.ExternalUsageLimit {
				t.Fatalf("events %+v", out)
			}
			want := time.Time{}
			if c.want != 0 {
				want = time.Unix(now.Add(c.want).Unix(), 0)
			}
			if !out[0].RetryAt.Equal(want) {
				t.Fatalf("retry at %v, want %v", out[0].RetryAt, want)
			}
		})
	}
	var l limitWindows
	l.merge(protocol.RateLimitSnapshot{Primary: &protocol.RateLimitWindow{UsedPercent: 100, ResetsAt: new(now.Add(time.Hour).Unix())}})
	if !l.retryAt(provider.ExternalService, now).IsZero() || l.retryAt(provider.ExternalUsageLimit, now).IsZero() {
		t.Fatal("a reset is only a usage limit's")
	}
}

// The mapper marks a failed turn of the usage limit as external, from the
// error notification or from turn/completed alone.
func TestEventsUsageLimit(t *testing.T) {
	m := newRecMapper()
	m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
	out := m.handle("error", json.RawMessage(`{"threadId":"{{thread}}","turnId":"t1","willRetry":false,"error":{"message":"You've hit your usage limit.","codexErrorInfo":"usageLimitExceeded"}}`))
	if len(out) != 1 || out[0].Kind != provider.EvFailed || out[0].External != provider.ExternalUsageLimit {
		t.Fatalf("events %+v", out)
	}
	m2 := newRecMapper()
	m2.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
	evs := m2.handle("turn/completed", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"failed","error":{"message":"unauthorized","codexErrorInfo":"unauthorized"}}}`))
	if len(evs) != 2 || evs[0].Kind != provider.EvFailed || evs[0].External != provider.ExternalCredentials {
		t.Fatalf("events %+v", evs)
	}
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// A failed turn shows the engine's own text for the spend limits, the
// usage policies' refusals and the inference hook's denial, and Codex's
// message for any other error.
func TestErrorText(t *testing.T) {
	for _, c := range []struct {
		info, want string
	}{
		{`"apiKeySpendLimitExceeded"`, texts.CodeCodexSpendLimitAPIKey},
		{`"projectSpendLimitExceeded"`, texts.CodeCodexSpendLimitProject},
		{`"organizationSpendLimitExceeded"`, texts.CodeCodexSpendLimitOrganization},
		{`"cyberPolicy"`, texts.CodeCodexUsagePolicy},
		{`"bioPolicy"`, texts.CodeCodexUsagePolicy},
		{`"misalignmentPolicyViolation"`, texts.CodeCodexUsagePolicy},
		{`"inferenceHookDenied"`, texts.CodeCodexInferenceHookDenied},
		{`"contextWindowExceeded"`, texts.CodeAgentError},
		{`{"httpConnectionFailed":{"httpStatusCode":500}}`, texts.CodeAgentError},
		{`null`, texts.CodeAgentError},
	} {
		var e protocol.TurnError
		if err := json.Unmarshal([]byte(`{"message":"Codex's words","codexErrorInfo":`+c.info+`}`), &e); err != nil {
			t.Fatal(err)
		}
		ev := newRecMapper().failedEvent(e, e.Message)
		if ev.Error.Code != c.want {
			t.Errorf("%s: %s, want %s", c.info, ev.Error.Code, c.want)
		}
		if c.want == texts.CodeAgentError && ev.Error.Text != "Codex's words" {
			t.Errorf("%s: %q, want Codex's message", c.info, ev.Error.Text)
		}
	}
}
