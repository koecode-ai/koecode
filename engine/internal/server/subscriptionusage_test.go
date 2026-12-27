// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// agents.subscription_usage answers the figures the engine has; only with
// refresh does it ask the agents again.
func TestSubscriptionUsageRefresh(t *testing.T) {
	var asked []bool
	reg := rpc.NewRegistry(nil)
	server.RegisterAgents(reg, nil, server.AgentsOptions{SubscriptionUsage: func(refresh bool) []koewire.SubscriptionUsage {
		asked = append(asked, refresh)
		return []koewire.SubscriptionUsage{{AgentID: "claude_code", Windows: []koewire.UsageWindow{}}}
	}})
	p := &rpc.Principal{Role: rpc.RoleCLI}
	for _, params := range []map[string]any{{}, {"refresh": true}, {"refresh": false}} {
		res := rpctest.Dispatch(t, reg, p, &koewire.RPC{ID: "1", Method: koewire.MethodAgentsSubscriptionUsage, Params: params})
		if res.Error != nil {
			t.Fatalf("%v: %+v", params, res.Error)
		}
		out, err := koewire.RPCAgentsSubscriptionUsage.ParseResult(res)
		if err != nil || len(out.Agents) != 1 {
			t.Fatalf("%v: %+v, %v", params, out, err)
		}
	}
	if !slices.Equal(asked, []bool{false, true, false}) {
		t.Fatalf("refresh asked %v, want only the second", asked)
	}
}
