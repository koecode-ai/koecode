// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
)

// A conversation the agent does not know (session/load answered
// with ACP's «Resource not found», -32002) has an empty history.
func TestHistoryUnknownConversation(t *testing.T) {
	r := newRig(t, script.Script{})
	s := r.mustOpen(provider.SessionConfig{AgentSessionID: "nope", HistoryOnly: true})
	items, err := s.History(context.Background())
	if err != nil || len(items) != 0 {
		t.Fatalf("history %+v, err %v", items, err)
	}
	if n := len(script.Requests(t, r.log, "session/load")); n != 1 {
		t.Fatalf("session/load sent %d times, want 1", n)
	}
}

// Any other failure of session/load (another error answer, an
// answer that is not a LoadSessionResponse, the agent's end before it
// answers) is History's error, not an empty history; the session's own
// conversation is read by a process of its own, the one that fails.
func TestHistoryErrors(t *testing.T) {
	exit := 3
	for _, tc := range []struct {
		name   string
		answer script.Answer
		check  func(error) bool
	}{
		{"internal error", script.Answer{Error: &script.Error{Code: codeInternal, Message: "Internal error"}}, func(err error) bool {
			var rpcErr *jsonrpc.Error
			return errors.As(err, &rpcErr) && rpcErr.Code == codeInternal
		}},
		{"not found in another code", script.Answer{Error: &script.Error{Code: jsonrpc.CodeMethodNotFound, Message: "Resource not found"}}, func(err error) bool {
			var rpcErr *jsonrpc.Error
			return errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc.CodeMethodNotFound
		}},
		{"malformed", script.Answer{Result: json.RawMessage(`"not a response"`)}, func(err error) bool {
			var typeErr *json.UnmarshalTypeError
			return errors.As(err, &typeErr)
		}},
		{"closed", script.Answer{Exit: &exit}, func(err error) bool { return errors.Is(err, jsonrpc.ErrClosed) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, script.Script{Answers: map[string]script.Answer{"session/load": tc.answer}})
			s := r.mustOpen(provider.SessionConfig{})
			until(t, s, provider.EvStarted)
			items, err := s.History(context.Background())
			if err == nil || items != nil || !tc.check(err) {
				t.Fatalf("history %+v, err %v (%T)", items, err, err)
			}
			// The session itself goes on.
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hi"}); err != nil {
				t.Fatal(err)
			}
			until(t, s, provider.EvProcessingFinished)
		})
	}
}

// An agent may send updates after its answer to session/load (Qwen Code
// sends its commands and hook updates): they reach the reader on the
// connection's goroutine while items reads the history, so they are
// ordered with it (go test -race), and one after items is dropped.
func TestHistoryReaderUpdateAfterItems(t *testing.T) {
	r := newHistoryReader("s", "/w", agentkit.NewHistory("k", func(string) (string, bool) { return "", false }))
	update := func(kind, text string) json.RawMessage {
		b, err := json.Marshal(map[string]any{"sessionId": "s", "update": map[string]any{
			"sessionUpdate": kind, "content": map[string]any{"type": "text", "text": text},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	ctx := context.Background()
	r.Notification(ctx, protocol.MethodSessionUpdate, update("user_message_chunk", "Say hello."))
	r.Notification(ctx, protocol.MethodSessionUpdate, update("agent_message_chunk", "Hello."))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			r.Notification(ctx, protocol.MethodSessionUpdate, update("user_message_chunk", "late"))
		}
	}()
	items := r.items()
	<-done
	if len(items) == 0 {
		t.Fatal("no history")
	}
	r.Notification(ctx, protocol.MethodSessionUpdate, update("agent_message_chunk", "after"))
	if got := r.h.Items(); len(got) != len(items) {
		t.Fatalf("an update after items changed the history: %d items, then %d", len(items), len(got))
	}
}
