// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package rpctest calls the handlers of an rpc.Registry without a server,
// for the tests of the packages that register them (internal/domain/*).
package rpctest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// wait bounds how long Next waits for an answer: generous, as a handler
// may wait on git or on a CLI (mcp_config's ListTimeout) before answering.
const wait = 30 * time.Second

// Conn is an rpc.Conn that keeps the rpc_results sent to it.
type Conn struct {
	ctx    context.Context
	cancel context.CancelFunc
	out    chan *koewire.RPCResult
}

// NewConn is an open Conn, closed when the test ends.
func NewConn(t testing.TB) *Conn {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &Conn{ctx: ctx, cancel: cancel, out: make(chan *koewire.RPCResult, 64)}
}

// Send keeps an rpc_result; anything else is dropped. It never waits.
func (c *Conn) Send(_ context.Context, msg koewire.Message) error {
	if r, ok := msg.(*koewire.RPCResult); ok {
		c.out <- r
	}
	return nil
}

// Close closes the connection (its Context is done).
func (c *Conn) Close() { c.cancel() }

// Context is done once the connection is closed.
func (c *Conn) Context() context.Context { return c.ctx }

// Next is the next rpc_result sent to c; the test fails when none comes.
func (c *Conn) Next(t testing.TB) *koewire.RPCResult {
	t.Helper()
	select {
	case r := <-c.out:
		return r
	case <-time.After(wait):
		t.Fatal("rpctest: no rpc_result")
		return nil
	}
}

// HeldConn is a Conn whose answers are never written until the test says
// so: an rpc.Answerer whose written reports the test holds (Held), as a
// connection whose writer is blocked.
type HeldConn struct {
	*Conn
	held chan chan<- bool
}

// NewHeldConn is an open HeldConn, closed when the test ends.
func NewHeldConn(t testing.TB) *HeldConn {
	return &HeldConn{Conn: NewConn(t), held: make(chan chan<- bool, 64)}
}

// Answer keeps res, as Send does, and hands its written report to Held.
func (c *HeldConn) Answer(ctx context.Context, res *koewire.RPCResult) (*koewire.RPCResult, <-chan bool, error) {
	written := make(chan bool, 1)
	if err := c.Send(ctx, res); err != nil {
		written <- false
		return res, written, err
	}
	c.held <- written
	return res, written, nil
}

// Held is the written report of the next answer, for the test to send
// true (written) or false (not written: the connection closed first); the
// test fails when no answer comes.
func (c *HeldConn) Held(t testing.TB) chan<- bool {
	t.Helper()
	select {
	case w := <-c.held:
		return w
	case <-time.After(wait):
		t.Fatal("rpctest: no answer to hold")
		return nil
	}
}

// Principal is a client of role with the capabilities caps. It is local
// (the Unix socket) unless role is device or unauthenticated, which only
// come by TCP; TCP makes any principal a TCP one.
func Principal(role rpc.Role, caps ...koewire.Capability) *rpc.Principal {
	local := role != rpc.RoleDevice && role != rpc.RoleUnauthenticated
	return &rpc.Principal{Role: role, Local: local, ClientID: "rpctest", Caps: caps}
}

// TCP is p as if it came by TCP.
func TCP(p *rpc.Principal) *rpc.Principal {
	p.Local = false
	return p
}

// Dispatch sends call to reg on a new connection as p and returns its
// answer.
func Dispatch(t testing.TB, reg *rpc.Registry, p *rpc.Principal, call *koewire.RPC) *koewire.RPCResult {
	t.Helper()
	c := NewConn(t)
	reg.Dispatch(c, p, call)
	return c.Next(t)
}

// Decode is res's result as R (a generated *koewire.XResult's type), through
// its JSON; the test fails when res is an error or does not decode.
func Decode[R any](t testing.TB, res *koewire.RPCResult) R {
	t.Helper()
	var out R
	if res.Error != nil {
		t.Fatalf("rpc %s: error %s %q", res.ID, res.Error.Code, res.Error.Message)
	}
	b, err := json.Marshal(res.Result)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
