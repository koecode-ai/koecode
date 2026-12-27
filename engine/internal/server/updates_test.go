// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

type recordingActions struct{ calls []string }

func (r *recordingActions) UpdateApply(c rpc.Call, _ *koewire.EngineUpdateApplyParams) (*koewire.EngineUpdateApplyResult, error) {
	r.calls = append(r.calls, c.Method)
	return &koewire.EngineUpdateApplyResult{Outcome: koewire.EngineUpdateOutcomeScheduled, Installed: "0.4.0"}, nil
}

func (r *recordingActions) RestartWhenIdle(c rpc.Call, _ *koewire.EngineRestartWhenIdleParams) (*koewire.EngineRestartWhenIdleResult, error) {
	r.calls = append(r.calls, c.Method)
	return &koewire.EngineRestartWhenIdleResult{Outcome: koewire.EngineUpdateOutcomeScheduled}, nil
}

// TestUpdateActionsRoles: applying an update and restarting are for the
// user's clients (device, cli, mac_app); a process inside a session gets
// unauthorized and nothing happens.
func TestUpdateActionsRoles(t *testing.T) {
	for _, c := range []struct {
		role rpc.Role
		ok   bool
	}{
		{rpc.RoleDevice, true},
		{rpc.RoleCLI, true},
		{rpc.RoleMacApp, true},
		{rpc.RoleSession, false},
	} {
		acts := &recordingActions{}
		reg := rpc.NewRegistry(nil)
		server.RegisterUpdateActions(reg, acts)
		p := &rpc.Principal{Role: c.role, Session: "s1"}
		for _, method := range []string{koewire.MethodEngineUpdateApply, koewire.MethodEngineRestartWhenIdle} {
			force := true
			res := rpctest.Dispatch(t, reg, p, &koewire.RPC{ID: "1", Method: method, Params: map[string]any{"force": force}})
			switch {
			case c.ok && res.Error != nil:
				t.Errorf("%s from %s: %+v", method, c.role, res.Error)
			case !c.ok && (res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized):
				t.Errorf("%s from %s: %+v, want unauthorized", method, c.role, res)
			}
		}
		if want := map[bool]int{true: 2, false: 0}[c.ok]; len(acts.calls) != want {
			t.Errorf("%s: the engine was asked %v", c.role, acts.calls)
		}
	}

	// Without the engine's actions both answer unavailable.
	reg := rpc.NewRegistry(nil)
	server.RegisterUpdateActions(reg, nil)
	res := rpctest.Dispatch(t, reg, &rpc.Principal{Role: rpc.RoleCLI}, &koewire.RPC{ID: "1", Method: koewire.MethodEngineUpdateApply, Params: map[string]any{}})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable {
		t.Errorf("update_apply without actions: %+v", res)
	}
}
