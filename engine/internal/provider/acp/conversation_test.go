// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"errors"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
)

// A saved conversation the agent answers it does not have (-32002,
// «Resource not found»), to session/resume or to session/load: the session
// starts a new one (session/new, source startup) and says so in a status
// line, instead of failing its start. Any other refusal fails the start
// with that error and opens nothing in its place.
func TestReopenUnknownConversation(t *testing.T) {
	notFound := script.Answer{Error: &script.Error{Code: codeResourceNotFound, Message: "Resource not found: session nope"}}
	internal := script.Answer{Error: &script.Error{Code: codeInternal, Message: "Internal error"}}
	for _, c := range []struct {
		name   string
		sc     script.Script
		method string
	}{
		{"resume", script.Script{}, "session/resume"},
		{"load", script.Script{NoResume: true}, "session/load"},
	} {
		t.Run(c.name+" not found", func(t *testing.T) {
			sc := c.sc
			sc.Answers = map[string]script.Answer{c.method: notFound}
			r := newRig(t, sc)
			s := r.mustOpen(provider.SessionConfig{AgentSessionID: "nope"})
			if id := providertest.CheckConversationUnknown(t, s, "Fake", "nope"); s.AgentSessionID() != id {
				t.Fatalf("the session follows %s, want %s", s.AgentSessionID(), id)
			}
			methods := script.Methods(t, r.log)
			if !slices.Contains(methods, c.method) || !slices.Contains(methods, "session/new") {
				t.Fatalf("methods %v", methods)
			}
		})
		t.Run(c.name+" other error", func(t *testing.T) {
			sc := c.sc
			sc.Answers = map[string]script.Answer{c.method: internal}
			r := newRig(t, sc)
			_, err := r.open(provider.SessionConfig{AgentSessionID: "nope"})
			var se *provider.StartError
			var rpcErr *jsonrpc.Error
			if !errors.As(err, &se) || se.Message.Code != "agent_start_failed" || !errors.As(err, &rpcErr) || rpcErr.Code != codeInternal {
				t.Fatalf("err %v", err)
			}
			if slices.Contains(script.Methods(t, r.log), "session/new") {
				t.Fatal("a new conversation was opened in its place")
			}
		})
	}
}

// A session opened only to read the history of a conversation the agent
// does not have opens none and reports nothing.
func TestHistoryOnlyUnknownConversation(t *testing.T) {
	r := newRig(t, script.Script{NoResume: true})
	s := r.mustOpen(provider.SessionConfig{AgentSessionID: "nope", HistoryOnly: true})
	if items, err := s.History(t.Context()); err != nil || len(items) != 0 {
		t.Fatalf("history %v, %v", items, err)
	}
	_ = s.Close()
	if slices.Contains(script.Methods(t, r.log), "session/new") {
		t.Fatal("a conversation was opened")
	}
	for ev := range s.Events() {
		if ev.Kind == provider.EvStarted || ev.Kind == provider.EvNotification {
			t.Fatalf("reported %+v", ev)
		}
	}
}
