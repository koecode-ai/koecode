// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// waitingCall is a call of the engine that waits for its answer.
type waitingCall struct {
	ch chan *koewire.RPCResult
}

// outgoing is the table of the calls the engine made to its clients (device
// rpcs) that wait for their rpc_result: by connection, then by id.
type outgoing struct {
	mu      sync.Mutex
	pending map[Conn]map[string]waitingCall
	// next numbers the ids, e1, e2…: the e keeps them apart from the
	// client's own ids on the same connection (ids are per direction).
	next atomic.Uint64
}

// Call calls m, a device rpc (x-callee client), on the client of conn, and
// waits for its rpc_result. params is the method's generated params type
// (*koewire.XParams), or nil when it takes none. The result is the method's
// generated result type (*koewire.XResult).
//
// It fails with:
//   - the client's error, as an *Error with its code (unknown_method when
//     the client cannot do the method);
//   - unavailable when the connection is closed, or closes before the
//     answer;
//   - unavailable when ctx ends first, while the call waits for room on the
//     connection or for its answer (its timeout is the call's); the error
//     is also (errors.Is) ctx's error;
//   - invalid_params or unknown_method when the call is wrong (the method is
//     not a device rpc, params are not its type): nothing is sent.
//
// The answer gets to Call through Resolve, which the connection's reader
// calls with each rpc_result the client sends.
func (reg *Registry) Call(ctx context.Context, conn Conn, m koewire.AnyRPCMethod, params any) (any, error) {
	method := m.Name()
	info, ok := reg.methods[method]
	if !ok || info.Callee != koewire.CalleeClient {
		return nil, Errorf(koewire.RPCErrorCodeUnknownMethod, "%s is not a method the client serves", method)
	}
	pm, err := m.EncodeParams(params)
	if err != nil {
		return nil, Errorf(koewire.RPCErrorCodeInvalidParams, "%v", err)
	}

	closed := conn.Context().Done()
	id := "e" + strconv.FormatUint(reg.out.next.Add(1), 10)
	ch := make(chan *koewire.RPCResult, 1)
	if !reg.out.add(conn, id, waitingCall{ch: ch}) {
		return nil, Errorf(koewire.RPCErrorCodeUnavailable, "%s: the connection is closed", method)
	}
	defer reg.out.remove(conn, id)
	// The call waits for room on the connection with ctx, as for its
	// answer.
	if err := conn.Send(ctx, &koewire.RPC{ID: id, Method: method, Params: pm}); err != nil {
		e := Errorf(koewire.RPCErrorCodeUnavailable, "%s: the call was not sent: %v", method, err)
		e.cause = err
		return nil, e
	}

	var res *koewire.RPCResult
	select {
	case res = <-ch:
	case <-closed:
		select {
		case res = <-ch: // it answered just before closing
		default:
			return nil, Errorf(koewire.RPCErrorCodeUnavailable, "%s: the connection closed before the answer", method)
		}
	case <-ctx.Done():
		e := Errorf(koewire.RPCErrorCodeUnavailable, "%s: no answer: %v", method, ctx.Err())
		e.cause = ctx.Err()
		return nil, e
	}

	if res.Error != nil {
		e := &Error{Code: res.Error.Code, Message: res.Error.Message, Detail: res.Error.Detail}
		if res.Error.RetryAfterMs != nil {
			e.RetryAfter = time.Duration(*res.Error.RetryAfterMs) * time.Millisecond
		}
		return nil, e
	}
	v, err := m.ParseResultAny(res)
	if err != nil {
		return nil, fmt.Errorf("rpc: %s: the client's result does not decode: %w", method, err)
	}
	return v, nil
}

// Resolve hands res, an rpc_result the client of conn sent, to the Call that
// waits for it. It reports false when no call waits for its id (it answered
// too late, or the id is not one the engine sent): the caller logs it and
// drops it.
func (reg *Registry) Resolve(conn Conn, res *koewire.RPCResult) bool {
	reg.out.mu.Lock()
	defer reg.out.mu.Unlock()
	calls := reg.out.pending[conn]
	w, ok := calls[res.ID]
	if !ok {
		return false
	}
	delete(calls, res.ID)
	if len(calls) == 0 {
		delete(reg.out.pending, conn)
	}
	w.ch <- res // buffered, and only this sends on it
	return true
}

// add puts a waiting call in the table; it reports false when conn is
// already closed. Checking under the lock that the connection is open is
// not needed for correctness (Call also waits for the close), only to fail
// fast.
func (o *outgoing) add(conn Conn, id string, w waitingCall) bool {
	if conn.Context().Err() != nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.pending == nil {
		o.pending = map[Conn]map[string]waitingCall{}
	}
	calls := o.pending[conn]
	if calls == nil {
		calls = map[string]waitingCall{}
		o.pending[conn] = calls
	}
	calls[id] = w
	return true
}

// remove drops a call from the table (once answered, or given up); a
// connection with no call left leaves it, so a closed one is not kept.
func (o *outgoing) remove(conn Conn, id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	calls := o.pending[conn]
	delete(calls, id)
	if len(calls) == 0 {
		delete(o.pending, conn)
	}
}
