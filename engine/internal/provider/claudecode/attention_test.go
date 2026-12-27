// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/wire/koewire"
)

// A turn the CLI failed (StopFailure) blocks the session with the reason of
// its error code, the same as every agent's (providertest.CheckFailedTurn):
// rate_limit and billing_error its usage limit, authentication_failed its
// credentials, server_error its service; any other code, or none, gives no
// reason. A turn with no network is server_error too: StopFailure carries
// no HTTP status to tell it apart, and KoeWire shows both as the
// service's.
func TestStopFailureBlockReason(t *testing.T) {
	for _, c := range []struct {
		name, code, message string
		want                koewire.SessionBlockReason
	}{
		{"rate_limit", "rate_limit", "API Error", koewire.SessionBlockReasonUsageLimit},
		{"billing_error", "billing_error", "API Error", koewire.SessionBlockReasonUsageLimit},
		{"authentication_failed", "authentication_failed", "API Error", koewire.SessionBlockReasonCredentials},
		{"cloud_credential_error", "cloud_credential_error", "API Error", koewire.SessionBlockReasonCredentials},
		{"server_error", "server_error", "API Error", koewire.SessionBlockReasonService},
		{"overloaded", "overloaded", "API Error", koewire.SessionBlockReasonService},
		{"no network", "server_error", "API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)", koewire.SessionBlockReasonService},
		{"invalid_request", "invalid_request", "API Error", ""},
		{"none", "", "API Error", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, upTo := hookSession(t)
			s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"UserPromptSubmit","prompt":"hi"}`))
			upTo()
			body := `{"session_id":"a","hook_event_name":"StopFailure","last_assistant_message":"` + c.message + `"}`
			if c.code != "" {
				body = `{"session_id":"a","hook_event_name":"StopFailure","error":"` + c.code + `","last_assistant_message":"` + c.message + `"}`
			}
			s.OnHook(hooktest.Parse(t, body))
			providertest.CheckFailedTurn(t, upTo(), c.want)
		})
	}
}

// A CLI that exits by itself (its terminal ends with no SessionEnd) leaves
// its session blocked with agent_exited (providertest.CheckExited); one
// that ends orderly (/exit's SessionEnd) leaves none.
func TestCLIExitBlocks(t *testing.T) {
	open := func(t *testing.T) (*session, *fakePTY) {
		s := newSession(provider.SessionConfig{SessionID: "s"}, Options{Typing: fastTyping()})
		s.Route = bareRoute(t)
		t.Cleanup(s.Queue.Close)
		pty := &fakePTY{}
		s.Attach(pty)
		return s, pty
	}
	t.Run("crash", func(t *testing.T) {
		s, pty := open(t)
		pty.End()
		providertest.CheckExited(t, providertest.UntilDone(t, s))
	})
	t.Run("exit", func(t *testing.T) {
		s, pty := open(t)
		s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"SessionEnd","reason":"prompt_input_exit"}`))
		ended := providertest.NextEvent(t, s)
		pty.End()
		evs := append([]provider.Event{ended}, providertest.UntilDone(t, s)...)
		if ended.Kind != provider.EvEnded {
			t.Fatalf("SessionEnd gave %+v", ended)
		}
		providertest.CheckOrderlyExit(t, evs)
	})
}
