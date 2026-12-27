// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// wait bounds how long a test waits for something that should happen.
const wait = 5 * time.Second

var errClosed = errors.New("connection closed")

// fakeConn records every rpc_result sent to it, also after it closed (Send
// then fails), so a test can check each call got exactly one.
type fakeConn struct {
	ctx    context.Context
	cancel context.CancelFunc
	out    chan *koewire.RPCResult
}

func newConn(t *testing.T) *fakeConn {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &fakeConn{ctx: ctx, cancel: cancel, out: make(chan *koewire.RPCResult, 1024)}
}

func (c *fakeConn) Send(_ context.Context, msg koewire.Message) error {
	c.out <- msg.(*koewire.RPCResult)
	if c.ctx.Err() != nil {
		return errClosed
	}
	return nil
}

func (c *fakeConn) Close()                   { c.cancel() }
func (c *fakeConn) Context() context.Context { return c.ctx }

// next is the next rpc_result sent to c.
func (c *fakeConn) next(t *testing.T) *koewire.RPCResult {
	t.Helper()
	select {
	case r := <-c.out:
		return r
	case <-time.After(wait):
		t.Fatal("no rpc_result")
		return nil
	}
}

// none checks nothing more was sent to c.
func (c *fakeConn) none(t *testing.T) {
	t.Helper()
	select {
	case r := <-c.out:
		t.Fatalf("unexpected rpc_result %+v", r)
	case <-time.After(20 * time.Millisecond):
	}
}

// syncBuffer is a log sink the handlers' goroutines may write to.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// newTestRegistry is a registry over a copy of koewire.Methods that edit may
// change, and its log.
func newTestRegistry(t *testing.T, edit func(map[string]koewire.MethodInfo)) (*Registry, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	reg := NewRegistry(slog.New(slog.NewTextHandler(logs, nil)))
	if edit != nil {
		reg.methods = maps.Clone(koewire.Methods)
		edit(reg.methods)
	}
	t.Cleanup(reg.Wait)
	return reg, logs
}

var device = &Principal{Role: RoleDevice, ClientID: "c1", DeviceID: "d1"}

func call(id, method string, params map[string]any) *koewire.RPC {
	return &koewire.RPC{ID: id, Method: method, Params: params}
}

func wantError(t *testing.T, r *koewire.RPCResult, id string, code koewire.RPCErrorCode) {
	t.Helper()
	if r.ID != id {
		t.Fatalf("rpc_result id %q, want %q", r.ID, id)
	}
	if r.Error == nil {
		t.Fatalf("rpc_result %s: result %v, want error %s", id, r.Result, code)
	}
	if r.Error.Code != code {
		t.Fatalf("rpc_result %s: error %s (%s), want %s", id, r.Error.Code, r.Error.Message, code)
	}
}

func wantResult(t *testing.T, r *koewire.RPCResult, id string) map[string]any {
	t.Helper()
	if r.ID != id {
		t.Fatalf("rpc_result id %q, want %q", r.ID, id)
	}
	if r.Error != nil {
		t.Fatalf("rpc_result %s: error %s (%s)", id, r.Error.Code, r.Error.Message)
	}
	if r.Result == nil {
		t.Fatalf("rpc_result %s: no result", id)
	}
	return r.Result
}

// mustPanic checks fn panics with a message that contains want.
func mustPanic(t *testing.T, want string, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		v := recover()
		if v == nil {
			t.Fatalf("no panic, want one with %q", want)
		}
		if msg := fmt.Sprint(v); !strings.Contains(msg, want) {
			t.Fatalf("panic %q, want it to contain %q", msg, want)
		}
	}()
	fn()
}

func ping(Call, *koewire.EnginePingParams) (*koewire.EnginePingResult, error) {
	return &koewire.EnginePingResult{Ts: 42}, nil
}

func TestDispatchAnswersTheCall(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := newConn(t)
	var got Call
	Handle(reg, koewire.RPCEnginePing, func(c Call, _ *koewire.EnginePingParams) (*koewire.EnginePingResult, error) {
		got = c
		return &koewire.EnginePingResult{Ts: 42}, nil
	})
	reg.Dispatch(conn, device, call("1", koewire.MethodEnginePing, nil))
	res := wantResult(t, conn.next(t), "1")
	if res["ts"] != int64(42) {
		t.Errorf("result %v, want ts 42", res)
	}
	if got.Ctx != conn.ctx || got.Conn != Conn(conn) || got.Principal != device || got.Method != koewire.MethodEnginePing || got.ID != "1" {
		t.Errorf("handler got %+v", got)
	}
	conn.none(t)
}

// roomConn is a fakeConn that keeps the context each Send waits for room
// with.
type roomConn struct {
	*fakeConn
	ctxs chan context.Context
}

func (c roomConn) Send(ctx context.Context, msg koewire.Message) error {
	c.ctxs <- ctx
	return c.fakeConn.Send(ctx, msg)
}

// An answer waits for room on its connection until the connection closes:
// it is sent with the connection's context.
func TestAnswerWaitsForRoomWithTheConnectionsContext(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := roomConn{fakeConn: newConn(t), ctxs: make(chan context.Context, 1)}
	Handle(reg, koewire.RPCEnginePing, ping)
	reg.Dispatch(conn, device, call("1", koewire.MethodEnginePing, nil))
	wantResult(t, conn.next(t), "1")
	if ctx := <-conn.ctxs; ctx != conn.ctx {
		t.Errorf("the answer waited for room with %v, not the connection's context", ctx)
	}
}

// answerer is a fakeConn that answers internal instead of a result that
// says "too large", as the server's connection does with a result larger
// than a frame. Its answers are written at once, unless held is set: each
// answer's written report is then handed to the test, which reports it.
type answerer struct {
	*fakeConn
	held chan chan<- bool
}

func (a answerer) Answer(ctx context.Context, res *koewire.RPCResult) (*koewire.RPCResult, <-chan bool, error) {
	if res.Error == nil && res.Result["ts"] == int64(-1) {
		res = koewire.NewRPCError(res.ID, koewire.RPCErrorCodeInternal, "too large")
	}
	written := make(chan bool, 1)
	err := a.Send(ctx, res)
	if a.held != nil && err == nil {
		a.held <- written
	} else {
		written <- err == nil
	}
	return res, written, err
}

func TestAfterAnswerRunsInOrderWithWhatWasSent(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := answerer{fakeConn: newConn(t)}
	var mu sync.Mutex
	var ran []string
	hook := func(name string) func(*koewire.RPCResult, bool) {
		return func(res *koewire.RPCResult, _ bool) {
			mu.Lock()
			ran = append(ran, name+":"+string(errCode(res)))
			mu.Unlock()
		}
	}
	Handle(reg, koewire.RPCEnginePing, func(c Call, _ *koewire.EnginePingParams) (*koewire.EnginePingResult, error) {
		c.AfterAnswer(hook("a"))
		c.AfterAnswer(hook("b"))
		return &koewire.EnginePingResult{Ts: 42}, nil
	})
	Handle(reg, koewire.RPCChatHistory, func(c Call, p *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		c.AfterAnswer(hook("big"))
		if p.SessionID == "fail" {
			return nil, Errorf(koewire.RPCErrorCodeNotFound, "no session")
		}
		return &koewire.ChatHistoryResult{Items: []koewire.ChatItem{}}, nil
	})
	reg.Dispatch(conn, device, call("1", koewire.MethodEnginePing, nil)) // inline: answered and hooked by now
	mu.Lock()
	if len(ran) != 2 || len(conn.out) != 1 {
		t.Errorf("after the inline call: hooks %q, %d answers sent", ran, len(conn.out))
	}
	mu.Unlock()
	wantResult(t, conn.next(t), "1")
	reg.Dispatch(conn, device, history("2", "fail")) // ordered
	wantError(t, conn.next(t), "2", koewire.RPCErrorCodeNotFound)
	conn.cancel()
	reg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"a:", "b:", "big:not_found"}; !slices.Equal(ran, want) {
		t.Errorf("hooks ran %q, want %q", ran, want)
	}
}

func TestAfterAnswerGetsTheAnswerSent(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := answerer{fakeConn: newConn(t)}
	got := make(chan *koewire.RPCResult, 1)
	Handle(reg, koewire.RPCEnginePing, func(c Call, _ *koewire.EnginePingParams) (*koewire.EnginePingResult, error) {
		c.AfterAnswer(func(res *koewire.RPCResult, _ bool) { got <- res })
		return &koewire.EnginePingResult{Ts: -1}, nil
	})
	reg.Dispatch(conn, device, call("1", koewire.MethodEnginePing, nil))
	wantError(t, conn.next(t), "1", koewire.RPCErrorCodeInternal)
	if res := <-got; res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInternal {
		t.Errorf("the hook got %+v, want the internal error the client got", res)
	}
}

// hooked is what one AfterAnswer hook got.
type hooked struct {
	res     *koewire.RPCResult
	written bool
}

// The hooks run once the answer is written, not when it is queued: while
// the writer holds the answer they have not run, and they run once with
// written true after it, in the goroutine that answered (an ordered call
// here, so the test's goroutine is free).
func TestAfterAnswerWaitsForTheWrite(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := answerer{fakeConn: newConn(t), held: make(chan chan<- bool, 1)}
	got := make(chan hooked, 2)
	Handle(reg, koewire.RPCChatHistory, func(c Call, _ *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		c.AfterAnswer(func(res *koewire.RPCResult, written bool) { got <- hooked{res, written} })
		return &koewire.ChatHistoryResult{Items: []koewire.ChatItem{}}, nil
	})
	reg.Dispatch(conn, device, history("1", "s"))
	wantResult(t, conn.next(t), "1") // queued
	var written chan<- bool
	select {
	case written = <-conn.held:
	case <-time.After(wait):
		t.Fatal("the answer was never handed to the writer")
	}
	select {
	case h := <-got:
		t.Fatalf("a hook ran with %+v before the answer was written", h)
	default:
	}
	written <- true
	select {
	case h := <-got:
		if !h.written || h.res.ID != "1" || h.res.Error != nil {
			t.Errorf("the hook got %+v, want the written answer 1", h)
		}
	case <-time.After(wait):
		t.Fatal("the hook did not run after the answer was written")
	}
	conn.cancel()
	reg.Wait()
	if len(got) != 0 {
		t.Errorf("a hook ran twice")
	}
}

// An answer that is not written (the connection closed first) still runs
// the hooks, once, with written false; so does one the connection refused.
func TestAfterAnswerRunsWhenNotWritten(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := answerer{fakeConn: newConn(t), held: make(chan chan<- bool, 1)}
	got := make(chan hooked, 4)
	Handle(reg, koewire.RPCChatHistory, func(c Call, _ *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		c.AfterAnswer(func(res *koewire.RPCResult, written bool) { got <- hooked{res, written} })
		return &koewire.ChatHistoryResult{Items: []koewire.ChatItem{}}, nil
	})
	reg.Dispatch(conn, device, history("1", "s"))
	conn.next(t)
	written := <-conn.held
	conn.cancel()
	written <- false
	reg.Wait()
	if h := <-got; h.written || h.res.ID != "1" {
		t.Errorf("the hook got %+v, want answer 1 not written", h)
	}

	// The connection is closed: Send fails, the report is false at once.
	closed := answerer{fakeConn: newConn(t)}
	closed.cancel()
	Handle(reg, koewire.RPCEnginePing, func(c Call, _ *koewire.EnginePingParams) (*koewire.EnginePingResult, error) {
		c.AfterAnswer(func(res *koewire.RPCResult, written bool) { got <- hooked{res, written} })
		return &koewire.EnginePingResult{Ts: 1}, nil
	})
	reg.Dispatch(closed, device, call("2", koewire.MethodEnginePing, nil))
	if h := <-got; h.written || h.res.ID != "2" {
		t.Errorf("the hook got %+v, want answer 2 not written", h)
	}
	if len(got) != 0 {
		t.Errorf("a hook ran twice")
	}
}

// errCode is res's error code, "" for a result.
func errCode(res *koewire.RPCResult) koewire.RPCErrorCode {
	if res.Error == nil {
		return ""
	}
	return res.Error.Code
}

func TestDispatchDecodesTypedParams(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := newConn(t)
	got := make(chan koewire.ChatHistoryParams, 1)
	Handle(reg, koewire.RPCChatHistory, func(_ Call, p *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		got <- *p
		return &koewire.ChatHistoryResult{Items: []koewire.ChatItem{}, HasMore: true}, nil
	})
	reg.Dispatch(conn, device, call("7", koewire.MethodChatHistory, map[string]any{"session_id": "s1", "before": "c9"}))
	res := wantResult(t, conn.next(t), "7")
	if res["has_more"] != true {
		t.Errorf("result %v, want has_more", res)
	}
	p := <-got
	if p.SessionID != "s1" || p.Before == nil || *p.Before != "c9" {
		t.Errorf("params %+v", p)
	}
}

// A result says the last event there was when its handler began, so one that
// comes while it runs has a later seq; an error says none.
func TestResultSaysTheEventItIsCurrentAt(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	seq := uint64(7)
	reg.SetSeq(func() uint64 { return seq })
	conn := newConn(t)
	var fail error
	Handle(reg, koewire.RPCSessionDismiss, func(Call, *koewire.SessionDismissParams) (*koewire.SessionDismissResult, error) {
		seq++
		return nil, fail
	})
	dismiss := func() *koewire.RPCResult {
		reg.Dispatch(conn, device, call("1", koewire.MethodSessionDismiss, map[string]any{"session_id": "s1"}))
		return conn.next(t)
	}
	if res := dismiss(); res.AsOfSeq == nil || *res.AsOfSeq != 7 {
		t.Errorf("as_of_seq %v, want 7", res.AsOfSeq)
	}
	fail = errors.New("no")
	if res := dismiss(); res.Error == nil || res.AsOfSeq != nil {
		t.Errorf("error %+v with as_of_seq %v, want none", res.Error, res.AsOfSeq)
	}
}

func TestDispatchNilResultIsEmpty(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := newConn(t)
	Handle(reg, koewire.RPCSessionDismiss, func(Call, *koewire.SessionDismissParams) (*koewire.SessionDismissResult, error) {
		return nil, nil
	})
	reg.Dispatch(conn, device, call("1", koewire.MethodSessionDismiss, map[string]any{"session_id": "s1"}))
	if res := wantResult(t, conn.next(t), "1"); len(res) != 0 {
		t.Errorf("result %v, want empty", res)
	}
}

func TestHandleRejects(t *testing.T) {
	reg, _ := newTestRegistry(t, func(m map[string]koewire.MethodInfo) {
		info := m[koewire.MethodSessionList]
		info.Callee = koewire.CalleeClient
		m[koewire.MethodSessionList] = info
	})
	mustPanic(t, "not one the engine serves", func() {
		Handle(reg, koewire.RPCSessionList, func(Call, *koewire.SessionListParams) (*koewire.SessionListResult, error) { return nil, nil })
	})
	mustPanic(t, "nil handler", func() {
		Handle[koewire.EnginePingParams, koewire.EnginePingResult](reg, koewire.RPCEnginePing, nil)
	})
	Handle(reg, koewire.RPCEnginePing, ping)
	mustPanic(t, "already registered", func() {
		Handle(reg, koewire.RPCEnginePing, ping)
	})
}

func TestDispatchInvalidParams(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := newConn(t)
	called := false
	Handle(reg, koewire.RPCChatHistory, func(Call, *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		called = true
		return nil, nil
	})
	reg.Dispatch(conn, device, call("1", koewire.MethodChatHistory, map[string]any{"session_id": 5}))
	wantError(t, conn.next(t), "1", koewire.RPCErrorCodeInvalidParams)
	reg.Dispatch(conn, device, call("2", koewire.MethodChatHistory, nil)) // session_id is required
	wantError(t, conn.next(t), "2", koewire.RPCErrorCodeInvalidParams)
	conn.none(t)
	if called {
		t.Error("the handler ran with invalid params")
	}
}

func TestDispatchChecksTheRole(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := newConn(t)
	Handle(reg, koewire.RPCEnginePing, ping)
	Handle(reg, koewire.RPCSessionList, func(Call, *koewire.SessionListParams) (*koewire.SessionListResult, error) {
		return &koewire.SessionListResult{Sessions: []koewire.Session{}}, nil
	})
	Handle(reg, koewire.RPCDeviceList, func(Call, *koewire.DeviceListParams) (*koewire.DeviceListResult, error) {
		return &koewire.DeviceListResult{Devices: []koewire.PairedDevice{}}, nil
	})

	cases := []struct {
		role   Role
		method string
		ok     bool
	}{
		{RoleDevice, koewire.MethodSessionList, true},
		{RoleMacApp, koewire.MethodDeviceList, true},
		{RoleUnauthenticated, koewire.MethodEnginePing, true},
		// A process of a session reaches no client method.
		{RoleSession, koewire.MethodSessionList, false},
		{RoleSession, koewire.MethodEnginePing, false},
		{RoleDevice, koewire.MethodDeviceList, false},
		{RoleUnauthenticated, koewire.MethodSessionList, false},
	}
	for i, tc := range cases {
		id := strconv.Itoa(i)
		reg.Dispatch(conn, &Principal{Role: tc.role}, call(id, tc.method, nil))
		r := conn.next(t)
		if tc.ok {
			wantResult(t, r, id)
		} else {
			wantError(t, r, id, koewire.RPCErrorCodeUnauthorized)
		}
	}
	// No principal is unauthenticated.
	reg.Dispatch(conn, nil, call("nil", koewire.MethodSessionList, nil))
	wantError(t, conn.next(t), "nil", koewire.RPCErrorCodeUnauthorized)
	reg.Dispatch(conn, nil, call("nil-ping", koewire.MethodEnginePing, nil))
	wantResult(t, conn.next(t), "nil-ping")
	conn.none(t)
}

func TestDispatchChecksTheCapability(t *testing.T) {
	reg, _ := newTestRegistry(t, func(m map[string]koewire.MethodInfo) {
		info := m[koewire.MethodEnginePing]
		info.Capability = koewire.CapabilityDeviceRPC
		m[koewire.MethodEnginePing] = info
	})
	conn := newConn(t)
	Handle(reg, koewire.RPCEnginePing, ping)
	reg.Dispatch(conn, device, call("1", koewire.MethodEnginePing, nil))
	wantError(t, conn.next(t), "1", koewire.RPCErrorCodeUnknownMethod)
	withCap := &Principal{Role: RoleDevice, Caps: []koewire.Capability{koewire.CapabilityDeviceRPC}}
	reg.Dispatch(conn, withCap, call("2", koewire.MethodEnginePing, nil))
	wantResult(t, conn.next(t), "2")
}

// Capabilities are those of the methods with a handler, once each.
func TestCapabilitiesOfTheHandledMethods(t *testing.T) {
	reg, _ := newTestRegistry(t, func(m map[string]koewire.MethodInfo) {
		for _, name := range []string{koewire.MethodEnginePing, koewire.MethodEngineInfo} {
			info := m[name]
			info.Capability = koewire.CapabilityDeviceRPC
			m[name] = info
		}
	})
	if got := reg.Capabilities(); len(got) != 0 {
		t.Fatalf("no handler: %v", got)
	}
	Handle(reg, koewire.RPCEnginePing, ping)
	Handle(reg, koewire.RPCEngineInfo, func(Call, *koewire.EngineInfoParams) (*koewire.EngineInfoResult, error) { return nil, nil })
	Handle(reg, koewire.RPCSessionList, func(Call, *koewire.SessionListParams) (*koewire.SessionListResult, error) { return nil, nil })
	if got := reg.Capabilities(); len(got) != 1 || got[0] != koewire.CapabilityDeviceRPC {
		t.Fatalf("capabilities %v, want [device_rpc]", got)
	}
}

func TestDispatchUnknownMethod(t *testing.T) {
	reg, _ := newTestRegistry(t, func(m map[string]koewire.MethodInfo) {
		info := m[koewire.MethodSessionList]
		info.Callee = koewire.CalleeClient
		m[koewire.MethodSessionList] = info
	})
	conn := newConn(t)
	// Not in the schema; served by the client; in the schema without handler.
	for i, m := range []string{"nope.nothing", koewire.MethodSessionList, koewire.MethodEngineInfo} {
		id := strconv.Itoa(i)
		reg.Dispatch(conn, device, call(id, m, nil))
		wantError(t, conn.next(t), id, koewire.RPCErrorCodeUnknownMethod)
	}
	conn.none(t)
}

func TestDispatchPanicIsInternal(t *testing.T) {
	reg, logs := newTestRegistry(t, nil)
	conn := newConn(t)
	Handle(reg, koewire.RPCEnginePing, func(Call, *koewire.EnginePingParams) (*koewire.EnginePingResult, error) {
		panic("boom in ping")
	})
	Handle(reg, koewire.RPCChatHistory, func(Call, *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		panic("boom in history")
	})
	reg.Dispatch(conn, device, call("1", koewire.MethodEnginePing, nil)) // inline
	r := conn.next(t)
	wantError(t, r, "1", koewire.RPCErrorCodeInternal)
	if strings.Contains(r.Error.Message, "boom") {
		t.Errorf("the panic reached the client: %q", r.Error.Message)
	}
	reg.Dispatch(conn, device, call("2", koewire.MethodChatHistory, map[string]any{"session_id": "s"})) // ordered
	wantError(t, conn.next(t), "2", koewire.RPCErrorCodeInternal)
	for _, want := range []string{"boom in ping", "boom in history", "stack="} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
	// The queue survives the panic.
	reg.Dispatch(conn, device, call("3", koewire.MethodChatHistory, map[string]any{"session_id": "s"}))
	wantError(t, conn.next(t), "3", koewire.RPCErrorCodeInternal)
	conn.none(t)
}

// blocking registers an ordered (chat.history) and a parallel
// (session.cancel) handler that, for the session id "block", say they
// started and wait for release (or the connection's end).
func blocking(reg *Registry, release chan struct{}) (orderedStarted, parallelStarted chan struct{}) {
	orderedStarted = make(chan struct{}, 1)
	parallelStarted = make(chan struct{}, ParallelLimit+1)
	wait := func(c Call, started chan struct{}) {
		started <- struct{}{}
		select {
		case <-release:
		case <-c.Ctx.Done():
		}
	}
	Handle(reg, koewire.RPCChatHistory, func(c Call, p *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		if p.SessionID == "block" {
			wait(c, orderedStarted)
		}
		return &koewire.ChatHistoryResult{Items: []koewire.ChatItem{}}, nil
	})
	Handle(reg, koewire.RPCSessionCancel, func(c Call, p *koewire.SessionCancelParams) (*koewire.SessionCancelResult, error) {
		if p.SessionID == "block" {
			wait(c, parallelStarted)
		}
		return nil, nil
	})
	return orderedStarted, parallelStarted
}

func started(t *testing.T, ch chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(wait):
		t.Fatal("the handler did not start")
	}
}

func history(id, session string) *koewire.RPC {
	return call(id, koewire.MethodChatHistory, map[string]any{"session_id": session})
}

func cancelCall(id, session string) *koewire.RPC {
	return call(id, koewire.MethodSessionCancel, map[string]any{"session_id": session})
}

func TestOrderedQueueFull(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := newConn(t)
	release := make(chan struct{})
	ordered, _ := blocking(reg, release)

	reg.Dispatch(conn, device, history("running", "block"))
	started(t, ordered)
	for i := range OrderedQueueSize {
		reg.Dispatch(conn, device, history(strconv.Itoa(i), "s"))
	}
	reg.Dispatch(conn, device, history("full", "s"))
	wantError(t, conn.next(t), "full", koewire.RPCErrorCodeUnavailable)
	close(release)
	wantResult(t, conn.next(t), "running")
	for i := range OrderedQueueSize {
		wantResult(t, conn.next(t), strconv.Itoa(i))
	}
	conn.none(t)
}

func TestOrderedKeepsTheOrder(t *testing.T) {
	const n = 100
	reg, _ := newTestRegistry(t, nil)
	// All n are queued before the worker may run any: none may be refused
	// for a full queue.
	reg.queueSize = n
	conn := newConn(t)
	var mu sync.Mutex
	var ran []string
	Handle(reg, koewire.RPCChatHistory, func(_ Call, p *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		mu.Lock()
		ran = append(ran, p.SessionID)
		mu.Unlock()
		return &koewire.ChatHistoryResult{Items: []koewire.ChatItem{}}, nil
	})
	for i := range n {
		reg.Dispatch(conn, device, history(strconv.Itoa(i), strconv.Itoa(i)))
	}
	for i := range n {
		wantResult(t, conn.next(t), strconv.Itoa(i))
	}
	mu.Lock()
	defer mu.Unlock()
	for i, s := range ran {
		if s != strconv.Itoa(i) {
			t.Fatalf("call %d ran as %s: %v", i, s, ran)
		}
	}
}

func TestParallelDoesNotBlockOrdered(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	Handle(reg, koewire.RPCEnginePing, ping)
	conn := newConn(t)
	release := make(chan struct{})
	ordered, parallel := blocking(reg, release)

	// A parallel call that does not end lets ordered and inline ones run.
	reg.Dispatch(conn, device, cancelCall("p", "block"))
	started(t, parallel)
	reg.Dispatch(conn, device, history("o", "s"))
	wantResult(t, conn.next(t), "o")

	// An ordered call that does not end lets parallel and inline ones run.
	reg.Dispatch(conn, device, history("o-block", "block"))
	started(t, ordered)
	reg.Dispatch(conn, device, cancelCall("p2", "s"))
	wantResult(t, conn.next(t), "p2")
	reg.Dispatch(conn, device, call("i", koewire.MethodEnginePing, nil))
	wantResult(t, conn.next(t), "i")

	close(release)
	got := map[string]bool{}
	for range 2 {
		r := conn.next(t)
		wantResult(t, r, r.ID)
		got[r.ID] = true
	}
	if !got["p"] || !got["o-block"] {
		t.Errorf("answers %v, want p and o-block", got)
	}
	conn.none(t)
}

func TestParallelLimit(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := newConn(t)
	release := make(chan struct{})
	_, parallel := blocking(reg, release)
	for i := range ParallelLimit {
		reg.Dispatch(conn, device, cancelCall(strconv.Itoa(i), "block"))
		started(t, parallel)
	}
	reg.Dispatch(conn, device, cancelCall("over", "block"))
	wantError(t, conn.next(t), "over", koewire.RPCErrorCodeUnavailable)
	close(release)
	ids := map[string]bool{}
	for range ParallelLimit {
		r := conn.next(t)
		wantResult(t, r, r.ID)
		ids[r.ID] = true
	}
	if len(ids) != ParallelLimit {
		t.Errorf("answers %v, want %d distinct", ids, ParallelLimit)
	}
	conn.none(t)
}

func TestCloseCancelsTheContext(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	conn := newConn(t)
	release := make(chan struct{})
	defer close(release)
	ordered, parallel := blocking(reg, release)
	var mu sync.Mutex
	var queuedCtxErr error
	Handle(reg, koewire.RPCSessionDelete, func(c Call, _ *koewire.SessionDeleteParams) (*koewire.SessionDeleteResult, error) {
		mu.Lock()
		queuedCtxErr = c.Ctx.Err()
		mu.Unlock()
		return nil, nil
	})

	reg.Dispatch(conn, device, cancelCall("p", "block"))
	started(t, parallel)
	reg.Dispatch(conn, device, history("o", "block"))
	started(t, ordered)
	reg.Dispatch(conn, device, call("queued", koewire.MethodSessionDelete, map[string]any{"session_id": "s"}))

	conn.Close()
	// Both blocked handlers see the cancellation and end; the call queued
	// behind them still runs, with the context cancelled. Each is answered once, though nobody gets it.
	got := map[string]bool{}
	for range 3 {
		got[conn.next(t).ID] = true
	}
	for _, id := range []string{"p", "o", "queued"} {
		if !got[id] {
			t.Errorf("no answer to %s: %v", id, got)
		}
	}
	reg.Wait()
	mu.Lock()
	if !errors.Is(queuedCtxErr, context.Canceled) {
		t.Errorf("queued call ran with ctx error %v, want canceled", queuedCtxErr)
	}
	mu.Unlock()
	reg.mu.Lock()
	n := len(reg.conns)
	reg.mu.Unlock()
	if n != 0 {
		t.Errorf("%d connections kept after close", n)
	}
	conn.none(t)
}

// budgetConn is a fakeConn whose frames are bounded (Budgeter).
type budgetConn struct {
	*fakeConn
	budget int
}

func (c *budgetConn) ResultBudget() int { return c.budget }

// TestCallResultBudget: a call gets its connection's result budget less
// what its id takes; a connection without a budget gives none (0). Call.Ctx
// outlives the answer: it ends when the connection closes (watches of a
// connection are released with it).
func TestCallResultBudget(t *testing.T) {
	reg, _ := newTestRegistry(t, nil)
	got := make(chan Call, 4)
	Handle(reg, koewire.RPCEnginePing, func(c Call, _ *koewire.EnginePingParams) (*koewire.EnginePingResult, error) {
		got <- c
		return &koewire.EnginePingResult{Ts: 1}, nil
	})

	plain := newConn(t)
	reg.Dispatch(plain, device, call("1", koewire.MethodEnginePing, nil))
	wantResult(t, plain.next(t), "1")
	if c := <-got; c.ResultBudget != 0 {
		t.Errorf("budget without a limit = %d, want 0", c.ResultBudget)
	}

	bounded := &budgetConn{fakeConn: newConn(t), budget: 1000}
	reg.Dispatch(bounded, device, call("abc", koewire.MethodEnginePing, nil))
	wantResult(t, bounded.next(t), "abc")
	c := <-got
	if c.ResultBudget != 1000-2*len("abc") {
		t.Errorf("budget = %d, want %d", c.ResultBudget, 1000-2*len("abc"))
	}
	if c.Ctx.Err() != nil {
		t.Fatal("Call.Ctx ended with the answer, not with the connection")
	}
	bounded.Close()
	select {
	case <-c.Ctx.Done():
	case <-time.After(wait):
		t.Fatal("Call.Ctx did not end when the connection closed")
	}

	tiny := &budgetConn{fakeConn: newConn(t), budget: 4}
	reg.Dispatch(tiny, device, call("long-id", koewire.MethodEnginePing, nil))
	wantResult(t, tiny.next(t), "long-id")
	if c := <-got; c.ResultBudget != 1 {
		t.Errorf("budget smaller than the id = %d, want 1", c.ResultBudget)
	}
}
