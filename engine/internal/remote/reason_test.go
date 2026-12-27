// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"errors"
	"fmt"
	"testing"

	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

func TestFailureReason(t *testing.T) {
	cases := []struct {
		err   error
		code  string
		retry bool
	}{
		{fmt.Errorf("start: %w", tailcatnet.ErrNoRelay), texts.CodeRemoteRelayUnreachable, true},
		{fmt.Errorf("start: %w", tailcatnet.ErrBadKeys), texts.CodeRemoteKeysUnreadable, false},
		{&tailcatnet.MapError{URL: "https://relays.example/derpmap.json", Err: errors.New("404")}, texts.CodeRemoteRelayMapUnavailable, true},
		{errors.New("boom"), texts.CodeRemoteStartFailed, true},
	}
	for _, c := range cases {
		if got := FailureReason(c.err); got.Code != c.code {
			t.Errorf("FailureReason(%v) = %s, want %s", c.err, got.Code, c.code)
		}
		if got := Retryable(c.err); got != c.retry {
			t.Errorf("Retryable(%v) = %v, want %v", c.err, got, c.retry)
		}
	}
	r := RetryReason(tailcatnet.ErrNoRelay)
	if r.Code != texts.CodeRemoteRetrying {
		t.Fatalf("RetryReason code = %s", r.Code)
	}
	if NoRelayReason().Code != texts.CodeRemoteNoRelay {
		t.Fatal("NoRelayReason code")
	}
	if AwaitingIdentityReason().Code != texts.CodeRemoteAwaitingIdentity {
		t.Fatal("AwaitingIdentityReason code")
	}
}
