// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/wire/koewire"
)

// A failed turn of OpenCode blocks its session with the reason of its
// error's type or HTTP status, the same as every agent's
// (providertest.CheckFailedTurn); an error of the agent's own, or one whose
// cause could only be read from its words, gives none.
func TestFailedTurnBlockReason(t *testing.T) {
	for _, c := range []struct {
		name string
		err  string
		want koewire.SessionBlockReason
	}{
		{"usage limit", `{"type":"provider.rate-limit","message":"Too Many Requests","status":429}`, koewire.SessionBlockReasonUsageLimit},
		{"plan limit", `{"type":"provider.go-limit","message":"OpenCode Go limit reached"}`, koewire.SessionBlockReasonUsageLimit},
		{"credentials", `{"type":"provider.auth","message":"No API key or OAuth token found"}`, koewire.SessionBlockReasonCredentials},
		{"service", `{"type":"provider.unknown","message":"Overloaded","status":529}`, koewire.SessionBlockReasonService},
		// No answer from the model (2.5.1, measured).
		{"no network", `{"type":"provider.transport","message":"ECONNREFUSED: Unable to connect. Is the computer able to access the url?"}`, koewire.SessionBlockReasonNetwork},
		{"the agent's own", `{"type":"session.unknown","message":"The scripted model refuses this prompt."}`, ""},
		{"by words", `{"type":"session.unknown","message":"You've hit your usage limit. Try again in 3 hours."}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMapper(testRoot, testDir, nil)
			var evs []provider.Event
			feed := func(typ string, data map[string]any) { evs = append(evs, m.Handle(event(t, typ, data))...) }
			feed(evExecutionStarted, map[string]any{"sessionID": testRoot})
			feed(evExecutionFailed, map[string]any{"sessionID": testRoot, "error": json.RawMessage(c.err)})
			providertest.CheckFailedTurn(t, evs, c.want)
		})
	}
}

// An OpenCode server that dies leaves its session blocked with
// agent_exited (providertest.CheckExited): its end is no orderly one.
func TestServerDeathExits(t *testing.T) {
	r := newRig(t)
	s, err := r.open("S1", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	providertest.NextEvent(t, s)
	providertest.KillOutside(t, s.srv.Proc.Pid())
	providertest.CheckExited(t, providertest.UntilDone(t, s))
}
