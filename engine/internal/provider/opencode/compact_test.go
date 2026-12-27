// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// TestCompactionEvents: /compact answers at once and the compaction comes
// as events. Its start opens the turn when none runs (compacting), its end
// says it is over; a failure says so and its error is one error item, with
// its cause from its type. A second start while one runs, and an end with
// none running, change nothing; a subagent's compaction is not the
// session's.
func TestCompactionEvents(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  []byte
		want []string
	}{
		{"ended", nil, []string{"busy", "compacting", "compacted", "idle"}},
		{"failed", []byte(`{"type":"provider.rate-limit","message":"Rate limited","status":429}`),
			[]string{"busy", "compacting", "compacted", "error Rate limited (usage_limit)", "idle"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMapper(testRoot, testDir, nil)
			var out []provider.Event
			h := func(typ string, data map[string]any) { out = append(out, m.Handle(event(t, typ, data))...) }
			h(evCompactionEnded, map[string]any{"sessionID": testRoot})
			h(evCompactionStarted, map[string]any{"sessionID": "ses_child"})
			h(evCompactionStarted, map[string]any{"sessionID": testRoot})
			h(evCompactionStarted, map[string]any{"sessionID": testRoot})
			if tc.end == nil {
				h(evCompactionEnded, map[string]any{"sessionID": testRoot})
			} else {
				h(evCompactionFailed, map[string]any{"sessionID": testRoot, "error": json.RawMessage(tc.end)})
			}
			h(evExecutionSucceeded, map[string]any{"sessionID": testRoot})
			if got := facts(out); !slices.Equal(got, tc.want) {
				t.Errorf("events %q, want %q", got, tc.want)
			}
		})
	}
}
