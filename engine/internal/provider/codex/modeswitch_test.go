// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"errors"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/wire/koewire"
)

// A session in plan changes to default while open: the next turn/start
// carries Auto's policy (on-request, the person reviewing,
// workspace-write) on the same thread, and the approvals follow the mode
// in force. Before the change, turn/start carries the policy the thread
// started with (plan's: never, read-only), so a turn of the agent terminal
// cannot leave the thread on another.
func TestSetPermissionModeOverridesTurn(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: koewire.PermissionModePlan})
	thread := providertest.NextEvent(t, s).AgentSessionID
	if !slices.Equal(s.SwitchModes(), PermissionModes()) {
		t.Fatalf("switch modes %v", s.SwitchModes())
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "plan it", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	if p := r.params("turn/start", 0); p["approvalPolicy"] != "never" || p["sandboxPolicy"].(map[string]any)["type"] != "readOnly" {
		t.Fatalf("first turn's policy %v %v", p["approvalPolicy"], p["sandboxPolicy"])
	}

	if err := s.SetPermissionMode(context.Background(), koewire.PermissionModeDefault); err != nil {
		t.Fatal(err)
	}
	if s.PermissionMode() != koewire.PermissionModeDefault {
		t.Fatalf("mode in force %s", s.PermissionMode())
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "do it", MessageID: "m-2"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	p := r.params("turn/start", 1)
	sandbox, _ := p["sandboxPolicy"].(map[string]any)
	if p["threadId"] != thread || p["approvalPolicy"] != "on-request" || p["approvalsReviewer"] != "user" || sandbox["type"] != "workspaceWrite" {
		t.Fatalf("turn/start %v", p)
	}
	if s.AgentSessionID() != thread {
		t.Fatalf("thread %s, want %s", s.AgentSessionID(), thread)
	}
}

// Between the mode that asks and autoMode, both ways and from either: each
// turn names the reviewer of the mode in force.
func TestSetPermissionModeSwitchesReviewer(t *testing.T) {
	ask, auto := koewire.PermissionModeDefault, provider.PermissionModeAuto
	for _, modes := range [][]koewire.PermissionMode{{auto, ask, auto}, {ask, auto, ask}} {
		t.Run(string(modes[0]), func(t *testing.T) {
			r := newRig(t, "")
			s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: modes[0]})
			providertest.NextEvent(t, s)
			for i, mode := range modes {
				if i > 0 {
					if err := s.SetPermissionMode(context.Background(), mode); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
					t.Fatal(err)
				}
				until(t, s, provider.EvProcessingFinished)
				p := r.params("turn/start", i)
				sandbox, _ := p["sandboxPolicy"].(map[string]any)
				if p["approvalsReviewer"] != string(*Reviewer(mode)) || p["approvalPolicy"] != "on-request" || sandbox["type"] != "workspaceWrite" {
					t.Errorf("turn %d in %s: %v", i, mode, p)
				}
			}
		})
	}
}

// A plan agent does not change its mode: its policy is its rule's.
func TestSetPermissionModePlanAgent(t *testing.T) {
	s := &session{ServerSession: agentkit.NewServerSession(provider.SessionConfig{PlanAgent: &provider.PlanPolicy{}}, nil, nil)}
	if len(s.SwitchModes()) != 0 {
		t.Fatalf("plan agent switch modes %v", s.SwitchModes())
	}
	if err := s.SetPermissionMode(context.Background(), koewire.PermissionModeDefault); !errors.Is(err, provider.ErrModeUnavailable) {
		t.Fatalf("err %v", err)
	}
}
