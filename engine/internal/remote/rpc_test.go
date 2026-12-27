// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"sync"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// endedCallers records the calls whose connection the service ended
// (Config.EndCaller).
type endedCallers struct {
	mu    sync.Mutex
	calls []string
}

func (e *endedCallers) end(c rpc.Call) <-chan struct{} {
	e.mu.Lock()
	e.calls = append(e.calls, c.Method)
	e.mu.Unlock()
	c.Conn.Close()
	done := make(chan struct{})
	close(done)
	return done
}

func (e *endedCallers) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.calls)
}

// tunnelCall is call made by a paired device through the tunnel, on a
// connection of its own; it returns once the call and its AfterAnswer
// hooks have run.
func tunnelCall(t *testing.T, reg *rpc.Registry, call *koewire.RPC) {
	t.Helper()
	conn := rpctest.NewConn(t)
	p := rpctest.Principal(rpc.RoleDevice)
	p.DeviceID, p.NodeKey = "device-1", "nodekey:0123"
	reg.Dispatch(conn, p, call)
	if res := conn.Next(t); res.Error != nil {
		t.Fatalf("%s failed: %+v", call.Method, res.Error)
	}
	// The hooks run whether the connection is open or not (AfterAnswer):
	// once it is closed, Wait returns after the call's goroutine ended.
	conn.Close()
	reg.Wait()
}

// remote.set and remote.rotate end a tunnel caller's connection only when the
// call takes a tunnel down: a device that turns remote access on while it is
// on stays connected.
func TestTunnelCallerKeepsItsConnectionWhenNothingGoesDown(t *testing.T) {
	ended := &endedCallers{}
	s, _, _ := newTestService(t, func(c *Config) { c.EndCaller = ended.end })
	reg := rpc.NewRegistry(nil)
	Register(reg, s)

	// Rotation before the service started: no tunnel runs, none goes down.
	tunnelCall(t, reg, &koewire.RPC{ID: "1", Method: koewire.MethodRemoteRotate})
	if n := ended.count(); n != 0 {
		t.Fatalf("remote.rotate with no tunnel ended the caller (%d)", n)
	}

	s.Start()
	waitState(t, s, koewire.RemoteStateRunning)
	tunnelCall(t, reg, &koewire.RPC{ID: "2", Method: koewire.MethodRemoteSet, Params: map[string]any{"enabled": true}})
	if n := ended.count(); n != 0 {
		t.Fatalf("remote.set {enabled:true} while running ended the caller (%d)", n)
	}
	if st := s.Status().State; st != koewire.RemoteStateRunning {
		t.Fatalf("remote access is %s after remote.set on while on", st)
	}

	// What does take the tunnel down still ends the caller first, and off
	// while off does not.
	tunnelCall(t, reg, &koewire.RPC{ID: "3", Method: koewire.MethodRemoteSet, Params: map[string]any{"enabled": false}})
	if n := ended.count(); n != 1 {
		t.Fatalf("remote.set {enabled:false} while running ended %d callers, want 1", n)
	}
	tunnelCall(t, reg, &koewire.RPC{ID: "4", Method: koewire.MethodRemoteSet, Params: map[string]any{"enabled": false}})
	if n := ended.count(); n != 1 {
		t.Fatalf("remote.set {enabled:false} while off ended the caller (%d callers ended)", n)
	}
}

func TestRemoteSetInvalidPatch(t *testing.T) {
	s, _, _ := newTestService(t, func(c *Config) { c.Region = nil })
	reg := rpc.NewRegistry(nil)
	Register(reg, s)
	for _, patch := range []*koewire.RemoteSetParams{{}, {Enabled: new(false), Relay: &koewire.Relay{Kind: koewire.RelayKindOwn}}} {
		conn := rpctest.NewConn(t)
		reg.Dispatch(conn, rpctest.Principal(rpc.RoleCLI), koewire.RPCRemoteSet.NewCall("r", patch))
		res := conn.Next(t)
		conn.Close()
		reg.Wait()
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams || !s.Status().Enabled {
			t.Fatalf("invalid patch %+v: %+v", patch, res)
		}
	}
}
