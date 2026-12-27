// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// On the real engine: koe.agent reads Koe's
// agent, the one Koe's session runs on; asking for it again changes
// nothing; an agent that cannot run Koe is refused; a script may read it
// but not change it.
func TestServeKoeAgent(t *testing.T) {
	r := startServeTCP(t, script.Script{Turns: [][]script.Step{{script.Say("Hecho"), script.Stop()}}}, nil)
	// Koe's folder and the files its agent is told it is trusted in are
	// under the engine's home: a scratch one, set once the test binaries
	// are built, as TestServeKoe does.
	testutil.SetHome(t, t.TempDir())
	app := r.dialDeviceKoeWire(t, "iPhone")
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, app.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	if koe.Provider == nil {
		t.Fatalf("Koe without a provider: %+v", koe)
	}
	got := rpctest.Decode[koewire.KoeAgentResult](t, app.Call(koewire.MethodKoeAgent, &koewire.KoeAgentParams{}))
	if got.Agent == nil || *got.Agent != string(*koe.Provider) {
		t.Fatalf("koe.agent %v, Koe runs %s", got.Agent, *koe.Provider)
	}
	same := rpctest.Decode[koewire.KoeUpdateAgentResult](t, app.Call(koewire.MethodKoeUpdateAgent, &koewire.KoeUpdateAgentParams{Agent: *got.Agent}))
	if same.Changed || same.Agent != *got.Agent {
		t.Fatalf("same agent: %+v", same)
	}
	if res := app.Call(koewire.MethodKoeUpdateAgent, &koewire.KoeUpdateAgentParams{Agent: "no-such-agent"}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("unknown agent: %+v", res.Error)
	}
	if after := rpctest.Decode[koewire.KoeAgentResult](t, app.Call(koewire.MethodKoeAgent, &koewire.KoeAgentParams{})); after.Agent == nil || *after.Agent != *got.Agent {
		t.Fatalf("after the refusal: %v", after.Agent)
	}

	// A script reads Koe's agent but does not change it.
	script := r.dialKoeWire(t)
	if res := script.Call(koewire.MethodKoeUpdateAgent, &koewire.KoeUpdateAgentParams{Agent: *got.Agent}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("koe.update_agent from a script: %+v", res.Error)
	}
	rpctest.Decode[koewire.KoeAgentResult](t, script.Call(koewire.MethodKoeAgent, &koewire.KoeAgentParams{}))
}
