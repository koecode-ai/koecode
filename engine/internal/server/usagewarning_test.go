// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The meter's events reach a client in order with the others of the engine
// and its projects.
func TestUsageWarning(t *testing.T) {
	f := newFixture(t, nil)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	pct := int64(91)
	window := koewire.UsageWindow{ID: "primary", Label: texts.UsageWindowFiveHour(), UsedPercent: &pct, ReportedAt: 1}
	warning := koewire.SubscriptionWarning{AgentID: "codex", Window: window, Message: koewire.Text{Code: texts.CodeSubscriptionUsageWarning}}
	topic := session.Topic{Kind: session.TopicProject, ProjectID: "q"}
	engine := session.Topic{Kind: session.TopicEngine}
	for _, m := range []struct {
		topic session.Topic
		msg   koewire.Message
	}{
		{engine, &koewire.AgentsSubscriptionUsageChanged{Usage: koewire.SubscriptionUsage{AgentID: "codex", Windows: []koewire.UsageWindow{window}}}},
		{engine, &koewire.AgentsSubscriptionWarning{Warning: warning}},
		{topic, &koewire.PlanRemoved{PlanID: "p", ProjectID: "q"}},
	} {
		if err := f.srv.Publish(m.topic, m.msg); err != nil {
			t.Fatal(err)
		}
	}

	if u, _ := testclient.ExpectKoeWire[koewire.AgentsSubscriptionUsageChanged](t, c, nil); u.Usage.AgentID != "codex" {
		t.Errorf("usage changed %+v", u)
	}
	if w, _ := testclient.ExpectKoeWire[koewire.AgentsSubscriptionWarning](t, c, nil); w.Warning.AgentID != "codex" {
		t.Errorf("warning %+v", w)
	}
	if r, _ := testclient.ExpectKoeWire[koewire.PlanRemoved](t, c, nil); r.PlanID != "p" {
		t.Errorf("plan event %+v", r)
	}
}
