// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
)

// An agent that announces a thought_level option gets the
// session's effort through session/set_config_option; a level it does not
// offer is not sent (its own applies).
func TestEffortConfigOption(t *testing.T) {
	sc := script.Script{ConfigOptions: json.RawMessage(`[{"id":"thinking","name":"Thinking","category":"thought_level","type":"select","currentValue":"low",
		"options":[{"value":"low","name":"Low"},{"value":"high","name":"High"}]}]`)}

	r := newRig(t, sc)
	s := r.mustOpen(provider.SessionConfig{Effort: "high"})
	providertest.NextEvent(t, s)
	if p := r.params("session/set_config_option", 0); p["configId"] != "thinking" || p["value"] != "high" {
		t.Fatalf("set_config_option %v", p)
	}

	r = newRig(t, sc)
	s = r.mustOpen(provider.SessionConfig{Effort: "max"})
	providertest.NextEvent(t, s)
	if n := len(script.Requests(t, r.log, "session/set_config_option")); n != 0 {
		t.Fatalf("a level not offered was sent %d times", n)
	}
}
