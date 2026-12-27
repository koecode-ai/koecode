// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"net"
	"testing"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// freeTCPAddr is an address on 127.0.0.1 nothing listens on now.
func freeTCPAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

// macCall calls method on the engine as the Mac app over the local socket,
// on a connection of its own that it closes after the answer (one left open
// would hold the registry when the test restarts the engine).
func (r *serveRun) macCall(t *testing.T, method string, params map[string]any) *koewire.RPCResult {
	t.Helper()
	c := rpctest.NewConn(t)
	defer c.Close()
	r.engine.srv.Registry().Dispatch(c, rpctest.Principal(rpc.RoleMacApp), &koewire.RPC{ID: "mac", Method: method, Params: params})
	return c.Next(t)
}

// tcpStatus is engine.tcp_status as the Mac app reads it.
func (r *serveRun) tcpStatus(t *testing.T) koewire.TcpStatus {
	t.Helper()
	return rpctest.Decode[koewire.EngineTcpStatusResult](t, r.macCall(t, koewire.MethodEngineTcpStatus, nil)).Tcp
}

// wantRefused checks that nothing listens on addr.
func wantRefused(t *testing.T, what, addr string) {
	t.Helper()
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		t.Fatalf("%s: something listens on %s", what, addr)
	}
}
