// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// fakeApprovals answers every call with ok, and records what it was asked.
type fakeApprovals struct {
	ok  bool
	got []string
}

func (f *fakeApprovals) ApproveCall(_ context.Context, sessionID, tool string, _ map[string]any) (bool, error) {
	f.got = append(f.got, sessionID+" "+tool)
	return f.ok, nil
}

// requiredArgs are arguments the tool's schema takes, of its required ones.
func requiredArgs(t *testing.T, tool catalog.Tool) map[string]any {
	t.Helper()
	var schema struct {
		Properties map[string]struct{ Type any }
		Required   []string
	}
	if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{}
	for _, name := range schema.Required {
		switch schema.Properties[name].Type {
		case "boolean":
			args[name] = true
		case "array":
			args[name] = []any{}
		case "object":
			args[name] = map[string]any{}
		case "string":
			args[name] = "x"
		default:
			args[name] = 1
		}
	}
	return args
}

// mcp.call asks about each tool the caller's role is always asked about
// (provider.AlwaysAskedTools) and about no other, and runs none the user
// did not allow, or that nobody can ask about.
func TestCallsThatAlwaysAsk(t *testing.T) {
	for _, role := range []catalog.Role{catalog.RoleStandard, catalog.RoleOrchestrator} {
		for _, tool := range catalog.ForCaller(role, true) {
			asks := slices.Contains(provider.AlwaysAskedTools(role == catalog.RoleOrchestrator), provider.KoeCodeToolPrefix+tool.Name)
			for _, ap := range []*fakeApprovals{{ok: true}, {}, nil} {
				ran := false
				deps := Deps{SessionRole: func(string) catalog.Role { return role }}
				if ap != nil {
					deps.Approvals = ap
				}
				tl := New(deps)
				tl.funcs[tool.Name] = func(Call, Args) *koewire.McpCallResult { ran = true; return Text("ran") }
				_, err := tl.handle(rpc.Call{Ctx: t.Context(), Principal: &rpc.Principal{Role: rpc.RoleSession, Session: "s1"}},
					&koewire.McpCallParams{Tool: tool.Name, Arguments: requiredArgs(t, tool)})
				if err != nil {
					t.Fatalf("%s: %v", tool.Name, err)
				}
				if want := !asks || ap != nil && ap.ok; ran != want {
					t.Errorf("%s %s (%+v) ran %v, want %v", role, tool.Name, ap, ran, want)
				}
				if ap != nil && (len(ap.got) == 1) != asks {
					t.Errorf("%s %s asked %v, want %v", role, tool.Name, ap.got, asks)
				}
			}
		}
	}
}
