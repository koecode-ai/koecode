// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// OpenConversation: the saved conversation is reopened; a not-found
// answer gives a new one that is announced (a history read creates none);
// every other error, and every error of an agent with no not-found
// answer, fails the open without a new conversation.
func TestOpenConversation(t *testing.T) {
	errNotFound := errors.New("not found")
	errOther := errors.New("refused")
	for _, c := range []struct {
		name        string
		id          string
		historyOnly bool
		reopenErr   error
		noPredicate bool
		wantConv    string
		wantSource  string
		wantUnknown bool
		wantErr     error
	}{
		{name: "new", wantConv: "new", wantSource: provider.SourceStartup},
		{name: "new history only", historyOnly: true},
		{name: "reopened", id: "saved", wantConv: "saved", wantSource: provider.SourceResume},
		{name: "reopened history only", id: "saved", historyOnly: true, wantConv: "saved", wantSource: provider.SourceResume},
		{name: "not found", id: "saved", reopenErr: errNotFound, wantConv: "new", wantSource: provider.SourceStartup, wantUnknown: true},
		{name: "not found history only", id: "saved", historyOnly: true, reopenErr: errNotFound},
		{name: "other error", id: "saved", reopenErr: errOther, wantErr: errOther},
		{name: "no not-found answer", id: "saved", reopenErr: errNotFound, noPredicate: true, wantErr: errNotFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			var newCalls int
			conv := Conversation[string]{
				Agent:       "Agent",
				ID:          c.id,
				HistoryOnly: c.historyOnly,
				Reopen: func(_ context.Context, id string) (string, error) {
					if c.reopenErr != nil {
						return "", c.reopenErr
					}
					return id, nil
				},
				NotFound: func(err error) bool { return errors.Is(err, errNotFound) },
				New: func(context.Context) (string, error) {
					newCalls++
					return "new", nil
				},
			}
			if c.noPredicate {
				conv.NotFound = nil
			}
			got, err := OpenConversation(context.Background(), conv)
			if !errors.Is(err, c.wantErr) || got.Conv != c.wantConv || got.Source != c.wantSource || got.Unknown() != c.wantUnknown {
				t.Fatalf("got %+v, %v", got, err)
			}
			wantNew := 0
			if c.wantConv == "new" {
				wantNew = 1
			}
			if newCalls != wantNew {
				t.Fatalf("New called %d times, want %d", newCalls, wantNew)
			}
			s := NewServerSession(provider.SessionConfig{}, nil, nil)
			s.SetAgentSessionID(got.Conv)
			got.Announce(s)
			select {
			case ev := <-s.Events():
				want := texts.AgentConversationUnknown("Agent")
				if !c.wantUnknown || ev.Kind != provider.EvNotification || ev.Source != provider.StatusLineSource ||
					!reflect.DeepEqual(ev.Error, want) || ev.AgentSessionID != "new" {
					t.Fatalf("announced %+v", ev)
				}
			default:
				if c.wantUnknown {
					t.Fatal("nothing announced")
				}
			}
		})
	}
}
