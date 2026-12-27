// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

func mcpCall(id, tool string, args map[string]any) *koewire.RPC {
	params := map[string]any{"tool": tool}
	if args != nil {
		params["arguments"] = args
	}
	return &koewire.RPC{ID: id, Method: koewire.MethodMcpCall, Params: params}
}

// Only the session role reaches mcp.call, and the session it acts for is the
// one admission found, whatever the arguments say.
func TestOnlySessionsCallTools(t *testing.T) {
	reg := rpc.NewRegistry(nil)
	tl := Register(reg, Deps{})
	var seen []string
	tl.funcs["list_tasks"] = func(c Call, args Args) *koewire.McpCallResult {
		seen = append(seen, c.Session)
		return Text("ok")
	}
	for _, role := range []rpc.Role{rpc.RoleDevice, rpc.RoleCLI, rpc.RoleMacApp, rpc.RoleUnauthenticated} {
		if r := rpctest.Dispatch(t, reg, &rpc.Principal{Role: role, Session: "s-1"}, mcpCall("1", "list_tasks", nil)); r.Error == nil || r.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Errorf("%s: %+v", role, r)
		}
	}
	// A session role without a session (it cannot happen: second lock).
	if r := rpctest.Dispatch(t, reg, &rpc.Principal{Role: rpc.RoleSession}, mcpCall("1", "list_tasks", nil)); r.Error == nil || r.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Errorf("session role without a session: %+v", r)
	}
	if len(seen) != 0 {
		t.Fatalf("a tool ran: %v", seen)
	}

	r := rpctest.Dispatch(t, reg, &rpc.Principal{Role: rpc.RoleSession, Session: "s-1"},
		mcpCall("1", "list_tasks", map[string]any{"session": "s-2", "session_id": "s-2", "project": "p"}))
	res, err := koewire.RPCMcpCall.ParseResult(r)
	if err != nil || r.Error != nil || res.IsError != nil {
		t.Fatalf("session: %+v %v", r, err)
	}
	if len(seen) != 1 || seen[0] != "s-1" {
		t.Errorf("the tool ran for %v, want s-1", seen)
	}
}

func TestInvalidCalls(t *testing.T) {
	reg := rpc.NewRegistry(nil)
	tl := Register(reg, Deps{})
	tl.funcs["create_task"] = func(Call, Args) *koewire.McpCallResult { panic("boom") }
	p := &rpc.Principal{Role: rpc.RoleSession, Session: "s-1"}
	for _, call := range []*koewire.RPC{
		mcpCall("1", "no_such_tool", nil),
		mcpCall("2", "create_task", map[string]any{}),
		mcpCall("3", "create_task", map[string]any{"title": true}),
	} {
		if r := rpctest.Dispatch(t, reg, p, call); r.Error == nil || r.Error.Code != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("%v: %+v", call.Params, r)
		}
	}
	// A tool that panics answers with an error result.
	r := rpctest.Dispatch(t, reg, p, mcpCall("4", "create_task", map[string]any{"title": "x"}))
	res, err := koewire.RPCMcpCall.ParseResult(r)
	if err != nil {
		t.Fatalf("%+v %v", r, err)
	}
	if res.IsError == nil || !*res.IsError || *res.Content[0].Text != "Tool 'create_task' failed: internal error" {
		t.Errorf("panic: %+v", res)
	}
}

// pendingTools are the tools of the catalogue whose functions are still to
// come: none left.
var pendingTools []string

// Every tool of the catalogue has a function: Run's error for a missing one
// is only for names outside it.
func TestEveryToolHasAFunction(t *testing.T) {
	tl := New(Deps{})
	for _, name := range catalog.Names() {
		if _, ok := tl.funcs[name]; !ok && !slices.Contains(pendingTools, name) {
			t.Errorf("tool %s has no function", name)
		}
	}
	if len(tl.funcs)+len(pendingTools) != len(catalog.Names()) {
		t.Errorf("%d functions and %d pending for %d tools of the catalogue", len(tl.funcs), len(pendingTools), len(catalog.Names()))
	}
}

type fakeJobs map[string]plans.AgentJob

func (f fakeJobs) Job(id string) (plans.AgentJob, bool) {
	j, ok := f[id]
	return j, ok
}

// mcp.call resolves the caller's role by ancestry on every call (the session's
// role, or the live job's), and a tool outside it answers with
// catalog.NotAvailable as an error, never a success, without running.
func TestCallsCheckedAgainstTheRole(t *testing.T) {
	reg := rpc.NewRegistry(nil)
	roles := map[string]catalog.Role{"koe": catalog.RoleOrchestrator}
	jobs := fakeJobs{"j-1": {ID: "j-1", Role: plans.AgentWorker, PlanID: "p", WorkStepID: "t"}}
	tl := Register(reg, Deps{Jobs: jobs, SessionRole: func(id string) catalog.Role { return roles[id] }})
	var seen []Call
	for _, name := range []string{"delete_plan", "get_plan", "create_task"} {
		tl.funcs[name] = func(c Call, args Args) *koewire.McpCallResult {
			seen = append(seen, c)
			return Text("ok")
		}
	}
	call := func(p *rpc.Principal, tool string, args map[string]any) (*koewire.RPCResult, *koewire.McpCallResult) {
		t.Helper()
		r := rpctest.Dispatch(t, reg, p, mcpCall("1", tool, args))
		if r.Error != nil {
			return r, nil
		}
		res, err := koewire.RPCMcpCall.ParseResult(r)
		if err != nil {
			t.Fatalf("%s: %+v %v", tool, r, err)
		}
		return r, res
	}
	notAvailable := func(who, tool string, res *koewire.McpCallResult) {
		t.Helper()
		if res == nil || res.IsError == nil || !*res.IsError || *res.Content[0].Text != catalog.NotAvailable(tool) {
			t.Errorf("%s calling %s: %+v", who, tool, res)
		}
	}
	std := &rpc.Principal{Role: rpc.RoleSession, Session: "s-1"}
	koe := &rpc.Principal{Role: rpc.RoleSession, Session: "koe"}
	worker := &rpc.Principal{Role: rpc.RoleSession, Job: "j-1"}

	// A standard session: delete_plan is the orchestrator's.
	_, res := call(std, "delete_plan", map[string]any{"plan": "x"})
	notAvailable("standard", "delete_plan", res)
	if len(seen) != 0 {
		t.Fatalf("a tool ran: %+v", seen)
	}
	// Koe may; the role comes from its session, whatever it sends.
	if _, res := call(koe, "delete_plan", map[string]any{"plan": "x", "role": "standard"}); res == nil || res.IsError != nil {
		t.Errorf("orchestrator delete_plan: %+v", res)
	}
	// A plan agent: its job's role, only while the job is alive.
	if _, res := call(worker, "get_plan", nil); res == nil || res.IsError != nil {
		t.Errorf("worker get_plan: %+v", res)
	}
	_, res = call(worker, "create_task", map[string]any{"title": "x"})
	notAvailable("worker", "create_task", res)
	if len(seen) != 2 || seen[0].Role != catalog.RoleOrchestrator || seen[0].Session != "koe" || seen[0].Job != "" ||
		seen[1].Role != catalog.RoleWorker || seen[1].Job != "j-1" || seen[1].Session != "" {
		t.Errorf("calls: %+v", seen)
	}
	// Koe stops being the orchestrator: the next call is standard's.
	delete(roles, "koe")
	_, res = call(koe, "delete_plan", map[string]any{"plan": "x"})
	notAvailable("koe as standard", "delete_plan", res)
	// The job ends: the agent's connection is refused.
	delete(jobs, "j-1")
	if r, _ := call(worker, "get_plan", nil); r.Error == nil || r.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Errorf("ended job: %+v", r)
	}
	// Without Jobs, no job is alive; without SessionRole, every session is
	// standard.
	reg2 := rpc.NewRegistry(nil)
	tl2 := Register(reg2, Deps{})
	tl2.funcs["delete_plan"] = func(Call, Args) *koewire.McpCallResult { return Text("ok") }
	if r := rpctest.Dispatch(t, reg2, &rpc.Principal{Role: rpc.RoleSession, Job: "j-2"}, mcpCall("1", "get_plan", nil)); r.Error == nil || r.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Errorf("job without Jobs: %+v", r)
	}
	r := rpctest.Dispatch(t, reg2, koe, mcpCall("1", "delete_plan", map[string]any{"plan": "x"}))
	res2, err := koewire.RPCMcpCall.ParseResult(r)
	if err != nil {
		t.Fatal(err)
	}
	notAvailable("session without SessionRole", "delete_plan", res2)
	if len(seen) != 2 {
		t.Errorf("a tool ran: %+v", seen)
	}
}
