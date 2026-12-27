// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// waiting is how many calls wait on conn.
func (o *outgoing) waiting(conn Conn) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.pending[conn])
}

// callConn is the connection of a client the engine calls: it records the
// rpcs sent to it, and fails to send once closed (or when failSend is set).
type callConn struct {
	ctx      context.Context
	cancel   context.CancelFunc
	out      chan *koewire.RPC
	failSend bool
	// noRoom makes Send wait for room that never comes: it returns when
	// its ctx ends.
	noRoom bool
}

func newCallConn(t *testing.T) *callConn {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &callConn{ctx: ctx, cancel: cancel, out: make(chan *koewire.RPC, 1024)}
}

func (c *callConn) Send(ctx context.Context, msg koewire.Message) error {
	if c.noRoom {
		<-ctx.Done()
		return ctx.Err()
	}
	if c.failSend || c.ctx.Err() != nil {
		return errClosed
	}
	c.out <- msg.(*koewire.RPC)
	return nil
}

func (c *callConn) Close()                   { c.cancel() }
func (c *callConn) Context() context.Context { return c.ctx }

// next is the next rpc sent to c.
func (c *callConn) next(t *testing.T) *koewire.RPC {
	t.Helper()
	select {
	case r := <-c.out:
		return r
	case <-time.After(wait):
		t.Fatal("no rpc sent")
		return nil
	}
}

// none checks no rpc was sent to c.
func (c *callConn) none(t *testing.T) {
	t.Helper()
	select {
	case r := <-c.out:
		t.Fatalf("unexpected rpc %+v", r)
	default:
	}
}

// newCallRegistry is a test registry where chat.history is a device rpc (the
// schema has none yet): the client serves it.
func newCallRegistry(t *testing.T) *Registry {
	reg, _ := newTestRegistry(t, func(m map[string]koewire.MethodInfo) {
		info := m[koewire.MethodChatHistory]
		info.Callee = koewire.CalleeClient
		m[koewire.MethodChatHistory] = info
	})
	return reg
}

// callResult is what a Call returned.
type callResult struct {
	v   any
	err error
}

// goCall runs a Call of chat.history on its own goroutine.
func goCall(ctx context.Context, reg *Registry, conn Conn, session string) <-chan callResult {
	done := make(chan callResult, 1)
	go func() {
		v, err := reg.Call(ctx, conn, koewire.RPCChatHistory, &koewire.ChatHistoryParams{SessionID: session})
		done <- callResult{v, err}
	}()
	return done
}

func await(t *testing.T, ch <-chan callResult) callResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(wait):
		t.Fatal("Call did not return")
		return callResult{}
	}
}

func wantCode(t *testing.T, err error, code koewire.RPCErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %s", code)
	}
	if got := Code(err); got != code {
		t.Fatalf("error %v (code %s), want %s", err, got, code)
	}
}

func TestCallRoutesResultsByID(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)

	// Many calls at once, answered in reverse order: each gets its own.
	const n = 50
	calls := make([]<-chan callResult, n)
	for i := range n {
		calls[i] = goCall(t.Context(), reg, conn, fmt.Sprintf("s%d", i))
	}
	sent := make([]*koewire.RPC, n)
	ids := map[string]bool{}
	for i := range n {
		r := conn.next(t)
		if r.Method != koewire.MethodChatHistory || !strings.HasPrefix(r.ID, "e") || ids[r.ID] {
			t.Fatalf("rpc %+v: want chat.history with a new e<n> id", r)
		}
		ids[r.ID] = true
		sent[i] = r
	}
	for i := n - 1; i >= 0; i-- {
		r := sent[i]
		res := &koewire.RPCResult{ID: r.ID, Result: map[string]any{"items": []any{}, "has_more": true, "cursor": r.Params["session_id"]}}
		if !reg.Resolve(conn, res) {
			t.Fatalf("Resolve(%s) found no call", r.ID)
		}
	}
	for i := range n {
		got := await(t, calls[i])
		if got.err != nil {
			t.Fatalf("call %d: %v", i, got.err)
		}
		res, ok := got.v.(*koewire.ChatHistoryResult)
		if !ok {
			t.Fatalf("call %d: result %T, want *koewire.ChatHistoryResult", i, got.v)
		}
		if !res.HasMore || res.Cursor == nil || *res.Cursor != fmt.Sprintf("s%d", i) {
			t.Fatalf("call %d got result %+v (cursor %v)", i, res, res.Cursor)
		}
	}
	if w := reg.out.waiting(conn); w != 0 {
		t.Errorf("%d calls still in the table", w)
	}
}

func TestCallReturnsTheClientError(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	done := goCall(t.Context(), reg, conn, "s1")
	r := conn.next(t)
	ms := int64(1500)
	reg.Resolve(conn, &koewire.RPCResult{ID: r.ID, Error: &koewire.RPCError{Code: koewire.RPCErrorCodeRateLimited, Message: "slow down", RetryAfterMs: &ms,
		Detail: &koewire.Text{Code: "test_slow", Text: "Slow down."}}})
	got := await(t, done)
	wantCode(t, got.err, koewire.RPCErrorCodeRateLimited)
	e, _ := errors.AsType[*Error](got.err)
	if e.Message != "slow down" || e.RetryAfter != 1500*time.Millisecond || e.Detail == nil || e.Detail.Code != "test_slow" {
		t.Errorf("error %+v", e)
	}
}

func TestCallResultThatDoesNotDecode(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	done := goCall(t.Context(), reg, conn, "s1")
	r := conn.next(t)
	reg.Resolve(conn, &koewire.RPCResult{ID: r.ID, Result: map[string]any{"items": "nope", "has_more": true}})
	got := await(t, done)
	wantCode(t, got.err, koewire.RPCErrorCodeInternal)
}

func TestCallTimesOutWithItsContext(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := await(t, goCall(ctx, reg, conn, "s1"))
	wantCode(t, got.err, koewire.RPCErrorCodeUnavailable)
	if !errors.Is(got.err, context.DeadlineExceeded) {
		t.Errorf("error %v is not context.DeadlineExceeded", got.err)
	}
	if d := time.Since(start); d > wait/2 {
		t.Errorf("Call took %v", d)
	}
	if w := reg.out.waiting(conn); w != 0 {
		t.Errorf("%d calls still in the table", w)
	}
	// The answer that comes too late finds no call.
	r := conn.next(t)
	if reg.Resolve(conn, &koewire.RPCResult{ID: r.ID, Result: map[string]any{}}) {
		t.Error("Resolve of a call that timed out found it")
	}
}

func TestCallFailsWhenTheConnectionCloses(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	const n = 5
	calls := make([]<-chan callResult, n)
	for i := range n {
		calls[i] = goCall(t.Context(), reg, conn, "s1")
	}
	for range n {
		conn.next(t)
	}
	conn.Close()
	for i := range n {
		wantCode(t, await(t, calls[i]).err, koewire.RPCErrorCodeUnavailable)
	}
	if w := reg.out.waiting(conn); w != 0 {
		t.Errorf("%d calls still in the table", w)
	}
	reg.out.mu.Lock()
	_, kept := reg.out.pending[conn]
	reg.out.mu.Unlock()
	if kept {
		t.Error("the closed connection is still in the table")
	}
}

func TestCallOnAClosedConnection(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	conn.Close()
	wantCode(t, await(t, goCall(t.Context(), reg, conn, "s1")).err, koewire.RPCErrorCodeUnavailable)
	conn.none(t)
}

func TestCallThatCannotBeSent(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	conn.failSend = true
	wantCode(t, await(t, goCall(t.Context(), reg, conn, "s1")).err, koewire.RPCErrorCodeUnavailable)
	if w := reg.out.waiting(conn); w != 0 {
		t.Errorf("%d calls still in the table", w)
	}
}

// A call waits for room on its connection with its own context: when the
// context ends first, the call was never sent and fails unavailable with
// the context's error.
func TestCallWaitsForRoomWithItsContext(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	conn.noRoom = true
	ctx, cancel := context.WithCancel(t.Context())
	done := goCall(ctx, reg, conn, "s1")
	select {
	case got := <-done:
		t.Fatalf("Call returned %v while it waited for room", got.err)
	default:
	}
	cancel()
	got := await(t, done)
	wantCode(t, got.err, koewire.RPCErrorCodeUnavailable)
	if !errors.Is(got.err, context.Canceled) {
		t.Errorf("error %v is not context.Canceled", got.err)
	}
	if w := reg.out.waiting(conn); w != 0 {
		t.Errorf("%d calls still in the table", w)
	}
}

func TestCallOfAWrongMethodOrParams(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	ctx := t.Context()

	_, err := reg.Call(ctx, conn, koewire.RPCEnginePing, &koewire.EnginePingParams{})
	wantCode(t, err, koewire.RPCErrorCodeUnknownMethod) // the engine serves it
	_, err = reg.Call(ctx, conn, koewire.RPCChatHistory, &koewire.EnginePingParams{})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
	_, err = reg.Call(ctx, conn, koewire.RPCChatHistory, koewire.ChatHistoryParams{SessionID: "s1"})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams) // a value, not a pointer
	conn.none(t)
}

func TestCallWithoutParams(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	done := make(chan callResult, 1)
	go func() {
		v, err := reg.Call(t.Context(), conn, koewire.RPCChatHistory, nil)
		done <- callResult{v, err}
	}()
	r := conn.next(t)
	if r.Params != nil {
		t.Errorf("params %v, want none", r.Params)
	}
	reg.Resolve(conn, &koewire.RPCResult{ID: r.ID, Result: map[string]any{"items": []any{}, "has_more": false}})
	if got := await(t, done); got.err != nil {
		t.Fatal(got.err)
	}
}

func TestResolveOfAnUnknownID(t *testing.T) {
	reg := newCallRegistry(t)
	conn := newCallConn(t)
	if reg.Resolve(conn, &koewire.RPCResult{ID: "e999", Result: map[string]any{}}) {
		t.Error("Resolve found a call nobody made")
	}
	// An id of another connection is not this one's.
	other := newCallConn(t)
	done := goCall(t.Context(), reg, other, "s1")
	r := other.next(t)
	if reg.Resolve(conn, &koewire.RPCResult{ID: r.ID, Result: map[string]any{}}) {
		t.Error("Resolve found another connection's call")
	}
	other.Close()
	wantCode(t, await(t, done).err, koewire.RPCErrorCodeUnavailable)
}

// The calls of many connections, answered, timed out and closed at once.
func TestCallConcurrently(t *testing.T) {
	reg := newCallRegistry(t)
	var wg sync.WaitGroup
	for c := range 8 {
		conn := newCallConn(t)
		wg.Go(func() {
			// The client answers every call it gets, until it closes.
			for {
				select {
				case r := <-conn.out:
					reg.Resolve(conn, &koewire.RPCResult{ID: r.ID, Result: map[string]any{"items": []any{}, "has_more": false}})
				case <-conn.ctx.Done():
					return
				}
			}
		})
		wg.Go(func() {
			var calls sync.WaitGroup
			for i := range 20 {
				calls.Go(func() {
					ctx := t.Context()
					if i%5 == 0 {
						var cancel context.CancelFunc
						ctx, cancel = context.WithTimeout(ctx, time.Microsecond)
						defer cancel()
					}
					_, err := reg.Call(ctx, conn, koewire.RPCChatHistory, &koewire.ChatHistoryParams{SessionID: "s"})
					if err != nil && Code(err) != koewire.RPCErrorCodeUnavailable {
						t.Errorf("conn %d call %d: %v", c, i, err)
					}
				})
			}
			if c%2 == 0 {
				conn.Close()
			}
			calls.Wait()
			conn.Close()
		})
	}
	wg.Wait()
	reg.out.mu.Lock()
	defer reg.out.mu.Unlock()
	if len(reg.out.pending) != 0 {
		t.Errorf("%d connections still in the table", len(reg.out.pending))
	}
}
