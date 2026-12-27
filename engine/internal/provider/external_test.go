// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import "testing"

// The cause of an HTTP status an agent reports from its service.
func TestHTTPStatusCause(t *testing.T) {
	for status, want := range map[int]ExternalCause{429: ExternalUsageLimit, 401: ExternalCredentials, 403: ExternalCredentials, 502: ExternalService, 400: "", 0: ""} {
		if got := HTTPStatusCause(status); got != want {
			t.Errorf("status %d: %q, want %q", status, got, want)
		}
	}
}

// Each cause of the common failure model has one value in KoeWire, the
// same for a plan's hold and a session's block, and a known one of each
// enum. An agent's own failure has none.
func TestCauseInKoeWire(t *testing.T) {
	for cause, want := range map[ExternalCause]string{
		ExternalUsageLimit:  "usage_limit",
		ExternalCredentials: "credentials",
		ExternalService:     "service",
		ExternalNetwork:     "network",
		"":                  "",
	} {
		hold, block := cause.HoldCause(), cause.BlockReason()
		if string(hold) != want || string(block) != want {
			t.Errorf("%q: hold %q, block %q, want %q", cause, hold, block, want)
		}
		if want != "" && (!hold.Known() || !block.Known()) {
			t.Errorf("%q: %q is not a value KoeWire knows", cause, want)
		}
	}
}
