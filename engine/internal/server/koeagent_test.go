// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// fakeKoeAgents is Koe's agent as the session manager keeps it: the saved
// agent, and the refusal ChangeKoeAgent gives for each other id.
type fakeKoeAgents struct {
	current string
	refuse  map[string]error
	changes int
}

func (f *fakeKoeAgents) KoeAgents(context.Context) []session.KoeAgentOption {
	return []session.KoeAgentOption{
		{Info: provider.AgentInfo{ID: "claude_code", Name: "Claude Code", Kind: koewire.AgentProviderClaudeCode}, State: session.KoeAgentAvailable},
		{Info: provider.AgentInfo{ID: "codex", Name: "Codex", Kind: koewire.AgentProviderCodex}, State: session.KoeAgentSignedOut},
	}
}

func (f *fakeKoeAgents) CurrentKoeAgent() string { return f.current }

func (f *fakeKoeAgents) KoeAgentStateOf(_ context.Context, id string) session.KoeAgentState {
	if id == "gone" {
		return session.KoeAgentUnknown
	}
	return session.KoeAgentAvailable
}

func (f *fakeKoeAgents) ChangeKoeAgent(_ context.Context, id string) (bool, error) {
	if id == f.current {
		return false, nil
	}
	if err := f.refuse[id]; err != nil {
		return false, err
	}
	f.current = id
	f.changes++
	return true, nil
}

func newKoeAgentRegistry(f *fakeKoeAgents) *rpc.Registry {
	reg := rpc.NewRegistry(slog.New(slog.NewTextHandler(io.Discard, nil)))
	RegisterKoeAgent(context.Background(), reg, f, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return reg
}

func koeAgentCall(t *testing.T, reg *rpc.Registry, role rpc.Role, call *koewire.RPC) *koewire.RPCResult {
	t.Helper()
	return rpctest.Dispatch(t, reg, rpctest.Principal(role), call)
}

// koe.agent lists the agents that could run Koe with their states, and
// Koe's agent with its own; every client role reads it.
func TestKoeAgentRead(t *testing.T) {
	reg := newKoeAgentRegistry(&fakeKoeAgents{current: "claude_code"})
	for _, role := range []rpc.Role{rpc.RoleDevice, rpc.RoleCLI, rpc.RoleDesktopApp, rpc.RoleMacApp} {
		res := rpctest.Decode[koewire.KoeAgentResult](t, koeAgentCall(t, reg, role, koewire.RPCKoeAgent.NewCall("1", &koewire.KoeAgentParams{})))
		if res.Agent == nil || *res.Agent != "claude_code" || res.State == nil || *res.State != koewire.KoeAgentStateAvailable {
			t.Fatalf("%s: agent %v state %v", role, res.Agent, res.State)
		}
		if len(res.Agents) != 2 || res.Agents[1] != (koewire.KoeAgentOption{Agent: "codex", Name: "Codex", Provider: koewire.AgentProviderCodex, State: koewire.KoeAgentStateSignedOut}) {
			t.Fatalf("%s: agents %+v", role, res.Agents)
		}
	}
	// None saved yet: no agent, and an agent the catalogue lost reads as
	// not installed.
	res := rpctest.Decode[koewire.KoeAgentResult](t, koeAgentCall(t, newKoeAgentRegistry(&fakeKoeAgents{}), rpc.RoleMacApp, koewire.RPCKoeAgent.NewCall("1", &koewire.KoeAgentParams{})))
	if res.Agent != nil || res.State != nil {
		t.Fatalf("none saved: %v %v", res.Agent, res.State)
	}
	res = rpctest.Decode[koewire.KoeAgentResult](t, koeAgentCall(t, newKoeAgentRegistry(&fakeKoeAgents{current: "gone"}), rpc.RoleMacApp, koewire.RPCKoeAgent.NewCall("1", &koewire.KoeAgentParams{})))
	if res.State == nil || *res.State != koewire.KoeAgentStateNotInstalled {
		t.Fatalf("gone: %v", res.State)
	}
}

// koe.update_agent: only the user's clients change Koe's agent; a script
// (cli) and a session, Koe's own tools included, are refused and nothing
// changes.
func TestKoeUpdateAgentRoles(t *testing.T) {
	for _, c := range []struct {
		role rpc.Role
		ok   bool
	}{{rpc.RoleDevice, true}, {rpc.RoleDesktopApp, true}, {rpc.RoleMacApp, true}, {rpc.RoleCLI, false}, {rpc.RoleSession, false}} {
		f := &fakeKoeAgents{current: "claude_code"}
		res := koeAgentCall(t, newKoeAgentRegistry(f), c.role, koewire.RPCKoeUpdateAgent.NewCall("1", &koewire.KoeUpdateAgentParams{Agent: "codex"}))
		if !c.ok {
			if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized || f.current != "claude_code" || f.changes != 0 {
				t.Errorf("%s: %+v, agent %s", c.role, res.Error, f.current)
			}
			continue
		}
		got := rpctest.Decode[koewire.KoeUpdateAgentResult](t, res)
		if !got.Changed || got.Agent != "codex" || f.current != "codex" {
			t.Errorf("%s: %+v, agent %s", c.role, got, f.current)
		}
	}
}

// Each refusal is its error code and localized reason, and changes
// nothing; the agent Koe already has is no change.
func TestKoeUpdateAgentRefusals(t *testing.T) {
	refuse := map[string]error{
		"nope":     &session.KoeAgentError{ID: "nope", State: session.KoeAgentUnknown},
		"gemini":   &session.KoeAgentError{ID: "gemini", Name: "Gemini CLI", State: session.KoeAgentNotEligible, AutoKind: provider.AutoSandbox},
		"opencode": &session.KoeAgentError{ID: "opencode", Name: "OpenCode", State: session.KoeAgentNotEligible, AutoKind: provider.AutoRules},
		"nomcp":    &session.KoeAgentError{ID: "nomcp", Name: "No MCP", State: session.KoeAgentNotEligible, AutoKind: provider.AutoClassifier},
		"absent":   &session.KoeAgentError{ID: "absent", Name: "Absent", State: session.KoeAgentNotInstalled},
		"codex":    &session.KoeAgentError{ID: "codex", Name: "Codex", State: session.KoeAgentSignedOut},
		"busy":     &session.KoeBusyError{Reason: "working on a turn"},
	}
	want := map[string]struct {
		code   koewire.RPCErrorCode
		detail string
	}{
		"nope":     {koewire.RPCErrorCodeInvalidParams, texts.CodeKoeAgentUnknown},
		"gemini":   {koewire.RPCErrorCodeInvalidParams, texts.CodeKoeAgentAutoModeSandbox},
		"opencode": {koewire.RPCErrorCodeInvalidParams, texts.CodeKoeAgentAutoModeRules},
		"nomcp":    {koewire.RPCErrorCodeInvalidParams, texts.CodeKoeAgentNotEligible},
		"absent":   {koewire.RPCErrorCodeInvalidParams, texts.CodeKoeAgentNotInstalled},
		"codex":    {koewire.RPCErrorCodeInvalidParams, texts.CodeKoeAgentSignedOut},
		"busy":     {koewire.RPCErrorCodeConflict, texts.CodeKoeAgentBusy},
	}
	for id, w := range want {
		f := &fakeKoeAgents{current: "claude_code", refuse: refuse}
		res := koeAgentCall(t, newKoeAgentRegistry(f), rpc.RoleMacApp, koewire.RPCKoeUpdateAgent.NewCall("1", &koewire.KoeUpdateAgentParams{Agent: id}))
		if res.Error == nil || res.Error.Code != w.code || res.Error.Detail == nil || res.Error.Detail.Code != w.detail {
			t.Errorf("%s: %+v", id, res.Error)
		}
		if f.current != "claude_code" || f.changes != 0 {
			t.Errorf("%s: agent %s after a refusal", id, f.current)
		}
	}
	// The same agent again: no change, no error.
	f := &fakeKoeAgents{current: "claude_code", refuse: refuse}
	got := rpctest.Decode[koewire.KoeUpdateAgentResult](t, koeAgentCall(t, newKoeAgentRegistry(f), rpc.RoleDevice, koewire.RPCKoeUpdateAgent.NewCall("1", &koewire.KoeUpdateAgentParams{Agent: "claude_code"})))
	if got.Changed || got.Agent != "claude_code" || f.changes != 0 {
		t.Fatalf("same agent: %+v", got)
	}
}
