// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"testing"

	"koecode.ai/engine/internal/provider"
)

// The engine counts a message it sends a session as delivered only when
// the agent names its prompt (session.Turn.Taken): its report of the
// prompt (EvPromptSubmitted), its taking it into the running turn
// (EvPromptAbsorbed) or its start of the turn naming it
// (EvProcessingStarted). Any other work of the agent takes nothing, so a
// provider that never names the prompts it sends would leave every
// delivery unacknowledged, and its session blocked with
// message_not_delivered. CheckPromptNamed holds each provider to it.

// CheckPromptNamed checks that the events of a turn the engine opened with
// a prompt of message id messageID (provider.Prompt.MessageID) name it.
func CheckPromptNamed(t testing.TB, evs []provider.Event, messageID string) {
	t.Helper()
	if !PromptNamed(evs, messageID) {
		t.Errorf("no event names the prompt %q, so the engine never counts it delivered: %s", messageID, kindNames(evs))
	}
}

// PromptNamed reports whether one of evs names the prompt messageID
// (CheckPromptNamed).
func PromptNamed(evs []provider.Event, messageID string) bool {
	if messageID == "" {
		return false
	}
	for _, ev := range evs {
		switch ev.Kind {
		case provider.EvPromptSubmitted, provider.EvPromptAbsorbed, provider.EvProcessingStarted:
			if ev.MessageID == messageID {
				return true
			}
		}
	}
	return false
}
