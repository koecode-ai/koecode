// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	koewiretexts "koecode.ai/engine/internal/wire/koewire/texts"
)

// CheckLostEnd checks how session s ended once the connection to its
// agent's server was lost with a reply open (agentkit.ServerWatch): Done
// is closed, and the events from the reply on are the reply handed with
// text, one agent_server_disconnected naming agent, then the turn's end,
// and nothing else.
func CheckLostEnd(t *testing.T, s provider.Session, agent, text string) {
	t.Helper()
	select {
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Done not closed after the connection was lost")
	}
	// Done is closed after the last event was emitted: what is not in the
	// channel now never comes.
	var evs []provider.Event
	for drained := false; !drained; {
		select {
		case ev := <-s.Events():
			if len(evs) > 0 || ev.Kind == provider.EvResponse {
				evs = append(evs, ev)
			}
		default:
			drained = true
		}
	}
	if len(evs) != 3 || evs[0].Text != text ||
		evs[1].Kind != provider.EvFailed || evs[1].Error.Code != koewiretexts.CodeAgentServerDisconnected || evs[1].Error.Args["agent"] != agent ||
		evs[2].Kind != provider.EvProcessingFinished {
		t.Fatalf("events after the connection was lost %+v; want the reply %q, %s naming %s, processing_finished",
			evs, text, koewiretexts.CodeAgentServerDisconnected, agent)
	}
}
