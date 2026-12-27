// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentsettings

import (
	"context"
	"errors"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// TestEffort: a level the agent offers is saved and
// launched with; one it does not offer is refused; a saved level a new
// version no longer offers stays saved but is ignored at launch, with a
// log line; the reset forgets it.
func TestEffort(t *testing.T) {
	ctx := context.Background()
	c := catalog()
	c.set(codex, func(i *provider.AgentInfo) { i.Efforts = provider.StandardEfforts() })
	s, buf := open(t, t.TempDir(), c)

	if _, _, err := s.Update(ctx, Update{Agents: []AgentUpdate{{ID: codex, Effort: new("max")}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a level not offered: %v", err)
	}
	if _, _, err := s.Update(ctx, Update{Agents: []AgentUpdate{{ID: gemini, Effort: new("high")}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an agent without efforts: %v", err)
	}
	if _, _, err := s.Update(ctx, Update{Agents: []AgentUpdate{{ID: codex, Effort: new("high")}}}); err != nil {
		t.Fatal(err)
	}
	if a := agent(t, s.Settings(ctx), codex); a.Effort != "high" || a.EffectiveEffort != "high" {
		t.Errorf("saved effort: %+v", a)
	}
	if got := s.LaunchEffort(agent0(c, codex)); got != "high" {
		t.Errorf("launch effort %q, want high", got)
	}

	// A new version drops the level.
	c.set(codex, func(i *provider.AgentInfo) { i.Efforts = provider.StandardEfforts()[:2] })
	if a := agent(t, s.Settings(ctx), codex); a.Effort != "high" || a.EffectiveEffort != "" {
		t.Errorf("stale effort kept, agent's own applies: %+v", a)
	}
	if got := s.LaunchEffort(agent0(c, codex)); got != "" {
		t.Errorf("launch effort %q, want the agent's own", got)
	}
	if !strings.Contains(buf.String(), "no longer offers its saved default effort") {
		t.Errorf("no log line for the stale effort:\n%s", buf)
	}

	if _, _, err := s.Update(ctx, Update{Agents: []AgentUpdate{{ID: codex, Reset: []Field{FieldEffort}}}}); err != nil {
		t.Fatal(err)
	}
	if a := agent(t, s.Settings(ctx), codex); a.Effort != "" {
		t.Errorf("effort after reset: %+v", a)
	}
}
