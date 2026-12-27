// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// sampleRegistry is a registry over a small schema of four methods: two the
// engine serves with a handler (engine.ping, session.dismiss), one it serves
// without one (chat.history) and one the client serves (engine.info).
func sampleRegistry(t *testing.T) *Registry {
	reg, _ := newTestRegistry(t, func(m map[string]koewire.MethodInfo) {
		for name := range m {
			switch name {
			case koewire.MethodEnginePing, koewire.MethodSessionDismiss, koewire.MethodChatHistory:
			case koewire.MethodEngineInfo:
				info := m[name]
				info.Callee = koewire.CalleeClient
				m[name] = info
			default:
				delete(m, name)
			}
		}
	})
	Handle(reg, koewire.RPCEnginePing, ping)
	Handle(reg, koewire.RPCSessionDismiss, func(Call, *koewire.SessionDismissParams) (*koewire.SessionDismissResult, error) {
		return nil, nil
	})
	return reg
}

func TestUnhandled(t *testing.T) {
	if got := sampleRegistry(t).Unhandled(); !slices.Equal(got, []string{koewire.MethodChatHistory}) {
		t.Fatalf("unhandled %q, want only chat.history (engine.info is the client's)", got)
	}
}

// A pending method is not unhandled, answers unknown_method and does not
// make the engine announce its capability; a later Handle serves it.
func TestPending(t *testing.T) {
	reg, _ := newTestRegistry(t, func(m map[string]koewire.MethodInfo) {
		for name := range m {
			if name != koewire.MethodEnginePing {
				delete(m, name)
			}
		}
		info := m[koewire.MethodEnginePing]
		info.Capability = koewire.CapabilityPushRelay
		m[koewire.MethodEnginePing] = info
	})
	reg.Pending(koewire.MethodEnginePing)
	if u := reg.Unhandled(); len(u) != 0 {
		t.Fatalf("unhandled %q, want none", u)
	}
	if c := reg.Capabilities(); len(c) != 0 {
		t.Fatalf("capabilities %q of a pending method, want none", c)
	}
	p := &Principal{Role: RoleCLI, Local: true, Caps: []koewire.Capability{koewire.CapabilityPushRelay}}
	c := newConn(t)
	reg.Dispatch(c, p, &koewire.RPC{ID: "1", Method: koewire.MethodEnginePing})
	if res := c.next(t); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnknownMethod || res.Result != nil {
		t.Fatalf("pending method answered %+v, want unknown_method", res)
	}
	Handle(reg, koewire.RPCEnginePing, ping)
	if c := reg.Capabilities(); !slices.Equal(c, []koewire.Capability{koewire.CapabilityPushRelay}) {
		t.Fatalf("capabilities %q once handled", c)
	}
}

// The registry knows nothing of the transport or the sessions; only of
// the generated KoeWire types.
func TestImports(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-test", "-json=ImportPath", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	forbidden := []string{
		"koecode.ai/engine/internal/transport",
		"koecode.ai/engine/internal/session",
	}
	const koewire = "koecode.ai/engine/internal/wire/koewire"
	dec := json.NewDecoder(strings.NewReader(string(out)))
	sawKoeWire := false
	for dec.More() {
		var pkg struct{ ImportPath string }
		if err := dec.Decode(&pkg); err != nil {
			t.Fatal(err)
		}
		path := pkg.ImportPath
		if path == koewire {
			sawKoeWire = true
		}
		for _, f := range forbidden {
			if path == f || strings.HasPrefix(path, f+"/") {
				t.Errorf("internal/rpc depends on %s", path)
			}
		}
	}
	if !sawKoeWire {
		t.Fatal("go list did not list internal/wire/koewire, which internal/rpc uses")
	}
}
