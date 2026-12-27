// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"reflect"
	"testing"

	"koecode.ai/engine/internal/provider"
	koewiretexts "koecode.ai/engine/internal/wire/koewire/texts"
)

// CheckConversationUnknown checks how session s started once its agent
// answered that it does not have the saved conversation (saved) the
// session reopened (agentkit.OpenConversation): EvStarted with source
// startup and a new conversation, then a status line
// (provider.StatusLineSource) agent_conversation_unknown naming agent,
// stamped with the new conversation. Other status lines may come between
// (ACP's model line); an error may not. It returns the new conversation.
func CheckConversationUnknown(t *testing.T, s provider.Session, agent, saved string) string {
	t.Helper()
	var seen []provider.Event
	next := func() provider.Event {
		ev := NextEvent(t, s)
		seen = append(seen, ev)
		if ev.Kind == provider.EvFailed {
			t.Fatalf("an error after an unknown conversation: %+v", seen)
		}
		return ev
	}
	var started provider.Event
	for started = next(); started.Kind != provider.EvStarted; started = next() {
	}
	if started.Source != provider.SourceStartup || started.AgentSessionID == "" || started.AgentSessionID == saved {
		t.Fatalf("started %+v; want a new conversation (startup), not %s", started, saved)
	}
	want := koewiretexts.AgentConversationUnknown(agent)
	for {
		ev := next()
		if ev.Kind != provider.EvNotification {
			t.Fatalf("no %s line before %+v", want.Code, seen)
		}
		if ev.Error.Code != want.Code {
			continue
		}
		if ev.Source != provider.StatusLineSource || !reflect.DeepEqual(ev.Error, want) || ev.Message != want.Text ||
			ev.AgentSessionID != started.AgentSessionID {
			t.Fatalf("status line %+v; want %+v from %s in %s", ev, want, provider.StatusLineSource, started.AgentSessionID)
		}
		return started.AgentSessionID
	}
}
