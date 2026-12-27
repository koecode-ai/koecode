// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
)

// A usage_update of the session is EvUsage with the tokens in context and
// the cost, no window and no counts of a message; without cost,
// none.
func TestUsageUpdate(t *testing.T) {
	m := newMapper(t.TempDir())
	m.reset("s1")
	update := func(raw string) []provider.Event {
		return m.update("s1", protocol.SessionUpdate{SessionUpdate: protocol.SessionUpdateSessionUpdateUsageUpdate, Raw: json.RawMessage(raw)})
	}
	evs := update(`{"sessionUpdate":"usage_update","used":1200,"size":200000,"cost":{"amount":0.42,"currency":"USD"}}`)
	if len(evs) != 1 || evs[0].Kind != provider.EvUsage {
		t.Fatalf("events %+v", evs)
	}
	u := evs[0].Usage
	if u.Unknown != provider.CountsAll || *u.Context != 1200 || u.Cost == nil || u.Cost.Amount != 0.42 || u.Cost.Unit != "USD" {
		t.Errorf("usage %+v", u)
	}
	evs = update(`{"sessionUpdate":"usage_update","used":10,"size":20}`)
	if len(evs) != 1 || evs[0].Usage.Cost != nil {
		t.Errorf("without cost %+v", evs)
	}
	// Another conversation's update is not the session's.
	if evs := m.update("other", protocol.SessionUpdate{SessionUpdate: protocol.SessionUpdateSessionUpdateUsageUpdate,
		Raw: json.RawMessage(`{"sessionUpdate":"usage_update","used":1,"size":2}`)}); len(evs) != 0 {
		t.Errorf("other session %+v", evs)
	}
}
