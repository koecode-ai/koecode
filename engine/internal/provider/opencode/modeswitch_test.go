// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// A session in plan changes to default while open: its OpenCode session
// changes to the build agent (POST …/agent), in the same session on the
// same server, and back; a mode it cannot reach while open is refused and
// sends nothing. A /clear's new session starts with the mode's agent.
func TestSetPermissionModeAgent(t *testing.T) {
	r := newRig(t)
	s, err := r.open("s1", provider.SessionConfig{PermissionMode: koewire.PermissionModePlan})
	if err != nil {
		t.Fatal(err)
	}
	ocSession := providertest.NextEvent(t, s).AgentSessionID
	if want := []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan}; !slices.Equal(s.SwitchModes(), want) {
		t.Fatalf("switch modes %v, want %v", s.SwitchModes(), want)
	}
	if s.modeAgent() != "" {
		t.Fatalf("agent before a change %q", s.modeAgent())
	}
	ctx := context.Background()
	if err := s.SetPermissionMode(ctx, koewire.PermissionModeBypassPermissions); !errors.Is(err, provider.ErrModeUnavailable) {
		t.Fatalf("bypass while open: %v", err)
	}
	if err := s.SetPermissionMode(ctx, koewire.PermissionModeDefault); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPermissionMode(ctx, koewire.PermissionModePlan); err != nil || s.modeAgent() != planAgent {
		t.Errorf("back to plan: %v, agent %q", err, s.modeAgent())
	}
	var agents []string
	for _, req := range script.ReadLog(t, r.log) {
		if strings.HasSuffix(req.Path, "/agent") {
			var body struct{ Agent string }
			_ = json.Unmarshal(req.Body, &body)
			if req.Path != "/api/session/"+ocSession+"/agent" {
				t.Errorf("agent changed on %s", req.Path)
			}
			agents = append(agents, body.Agent)
		}
	}
	if want := []string{buildAgent, planAgent}; !slices.Equal(agents, want) {
		t.Errorf("agents %q, want %q", agents, want)
	}
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "/clear"}); err != nil {
		t.Fatal(err)
	}
	var created []string
	for _, req := range script.ReadLog(t, r.log) {
		if req.Path == "/api/session" {
			var body struct{ Agent string }
			_ = json.Unmarshal(req.Body, &body)
			created = append(created, body.Agent)
		}
	}
	if want := []string{"", planAgent}; !slices.Equal(created, want) {
		t.Errorf("sessions created with agents %q, want %q", created, want)
	}
}

// A session launched in bypass (a server that allows everything), Koe and
// a plan agent do not change their mode while open.
func TestSwitchModesNone(t *testing.T) {
	for name, cfg := range map[string]provider.SessionConfig{
		"bypass":     {PermissionMode: koewire.PermissionModeBypassPermissions},
		"koe":        {PermissionMode: koewire.PermissionModeAutoMode, Orchestrator: true},
		"plan agent": {PlanAgent: &provider.PlanPolicy{}},
	} {
		s := &session{ServerSession: agentkit.NewServerSession(cfg, nil, nil)}
		if len(s.SwitchModes()) != 0 {
			t.Errorf("%s: switch modes %v", name, s.SwitchModes())
		}
		if err := s.SetPermissionMode(context.Background(), koewire.PermissionModeDefault); !errors.Is(err, provider.ErrModeUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
