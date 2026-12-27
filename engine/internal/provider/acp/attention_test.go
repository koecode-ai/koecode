// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"errors"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// Every error of session/prompt fails the turn (EvFailed before its end),
// never a normal end: authentication required (-32000) blocks the
// session for its credentials, the same as every agent's
// (providertest.CheckFailedTurn); an error of the agent's own, one with no
// code, or a quota read from its words gives no reason.
func TestFailedTurnBlockReason(t *testing.T) {
	for _, c := range []struct {
		name string
		err  script.Error
		want koewire.SessionBlockReason
	}{
		{"credentials", script.Error{Code: -32000, Message: "Authentication required"}, koewire.SessionBlockReasonCredentials},
		{"the agent's own", script.Error{Code: -32603, Message: "tool failed: file not found"}, ""},
		{"no code", script.Error{Message: "something broke"}, ""},
		{"quota by words", script.Error{Code: -32603, Message: "Quota exceeded for quota metric 'Gemini 2.5 Pro Requests'"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, script.Script{Answers: map[string]script.Answer{"session/prompt": {Error: &c.err}}})
			s := r.mustOpen(provider.SessionConfig{})
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hi"}); err != nil {
				t.Fatal(err)
			}
			evs := until(t, s, provider.EvProcessingFinished)
			// The turn: what the prompt started.
			for i, ev := range evs {
				if ev.Kind == provider.EvPromptSubmitted {
					evs = evs[i:]
					break
				}
			}
			providertest.CheckFailedTurn(t, evs, c.want)
		})
	}
}

// promptFailed is an EvFailed for any error of session/prompt: the
// agent's service's (-32000) with its cause, from its code and not its
// words; any other error, with no code, or not an answer at all, with
// none.
func TestPromptFailed(t *testing.T) {
	for _, c := range []struct {
		name  string
		err   error
		cause provider.ExternalCause
	}{
		{"auth required", &jsonrpc.Error{Code: -32000, Message: "Authentication required"}, provider.ExternalCredentials},
		{"quota by words", &jsonrpc.Error{Code: -32603, Message: "Quota exceeded"}, ""},
		{"no code", &jsonrpc.Error{Message: "boom"}, ""},
		{"not an answer", errors.New("connection closed"), ""},
	} {
		ev := promptFailed(c.err, "s1")
		if ev.Kind != provider.EvFailed || ev.External != c.cause || ev.AgentSessionID != "s1" || ev.Error.Text == "" {
			t.Errorf("%s: %+v, want EvFailed with cause %q", c.name, ev, c.cause)
		}
	}
}

// An ACP agent that exits by itself leaves its session blocked with
// agent_exited (providertest.CheckExited): its end is no orderly one.
func TestAgentExitBlocks(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{{Exit: script.Int(3)}}}}})
	s := r.mustOpen(provider.SessionConfig{})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "die"}); err != nil {
		t.Fatal(err)
	}
	providertest.CheckExited(t, providertest.UntilDone(t, s))
}
