// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
)

// session/prompt's errors: authentication required (-32000) is the
// credentials'; every other error is the agent's own, its words never
// read, a quota or a 429 in them included.
func TestPromptErrorCause(t *testing.T) {
	cases := []struct {
		name  string
		err   error
		cause provider.ExternalCause
	}{
		{"auth required", &jsonrpc.Error{Code: -32000, Message: "Authentication required"}, provider.ExternalCredentials},
		{"wrapped", fmt.Errorf("prompt: %w", &jsonrpc.Error{Code: -32000, Message: "auth"}), provider.ExternalCredentials},
		{"gemini quota", &jsonrpc.Error{Code: -32603, Message: "Internal error", Data: json.RawMessage(`{"details":"[API Error: You have exhausted your capacity on this model. Your quota will reset after 2h. RESOURCE_EXHAUSTED] Please retry in 2 hours."}`)}, ""},
		{"429 in words", &jsonrpc.Error{Code: -32603, Message: "status 429 Too Many Requests"}, ""},
		{"overloaded", &jsonrpc.Error{Code: -32603, Message: "The model is overloaded. Please try again later."}, ""},
		{"the agent's own", &jsonrpc.Error{Code: -32603, Message: "tool failed: file not found"}, ""},
		{"not an answer", errors.New("connection closed"), ""},
	}
	for _, c := range cases {
		ev := promptFailed(c.err, "s1")
		if ev.Kind != provider.EvFailed || ev.External != c.cause || !ev.RetryAt.IsZero() || ev.AgentSessionID != "s1" || ev.Error.Text == "" {
			t.Errorf("%s: %+v, want EvFailed with cause %q", c.name, ev, c.cause)
		}
	}
}
