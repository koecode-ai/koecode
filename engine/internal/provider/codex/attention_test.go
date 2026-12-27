// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/wire/koewire"
)

// A failed turn of Codex blocks its session with the reason of its
// codexErrorInfo, the same as every agent's (providertest.CheckFailedTurn):
// its usage limit, its sign-in, its service; an error of the agent's own,
// or one whose cause is read from its words (an older Codex), gives none.
func TestFailedTurnBlockReason(t *testing.T) {
	for _, c := range []struct {
		name string
		err  string
		want koewire.SessionBlockReason
	}{
		{"usage limit", `{"message":"You've hit your usage limit. Try again in 2 hours.","codexErrorInfo":"usageLimitExceeded"}`, koewire.SessionBlockReasonUsageLimit},
		{"credentials", `{"message":"Your access token could not be refreshed.","codexErrorInfo":"unauthorized"}`, koewire.SessionBlockReasonCredentials},
		{"service", `{"message":"server overloaded","codexErrorInfo":"serverOverloaded"}`, koewire.SessionBlockReasonService},
		// No answer from the model (0.179.0, measured).
		{"no network", `{"message":"Reconnecting... waiting for network","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":null}},"additionalDetails":"Connection failed: error sending request"}`, koewire.SessionBlockReasonNetwork},
		{"the agent's own", `{"message":"The model gpt-koecode-missing does not exist","codexErrorInfo":"modelNotFound"}`, ""},
		{"by words", `{"message":"You've hit your usage limit. Try again in 3 hours."}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newRecMapper()
			var evs []provider.Event
			feed := func(method, params string) {
				for _, ev := range m.handle(method, json.RawMessage(params)) {
					evs = append(evs, ev.Event)
				}
			}
			feed("turn/started", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`)
			feed("error", `{"threadId":"{{thread}}","turnId":"t1","willRetry":false,"error":`+c.err+`}`)
			feed("turn/completed", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"failed","error":`+c.err+`}}`)
			providertest.CheckFailedTurn(t, evs, c.want)
		})
	}
}

// A Codex server that dies leaves its session blocked with agent_exited
// (providertest.CheckExited): its end is no orderly one.
func TestServerDeathExits(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	providertest.KillOutside(t, s.srv.Proc.Pid())
	providertest.CheckExited(t, providertest.UntilDone(t, s))
}
