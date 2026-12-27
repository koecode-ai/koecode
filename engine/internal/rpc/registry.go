// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"

	"koecode.ai/engine/internal/wire/koewire"
)

// OrderedQueueSize bounds the ordered calls one connection may have waiting
// for its serial queue; one more is answered unavailable.
const OrderedQueueSize = 64

// ParallelLimit bounds the parallel calls one connection may have running;
// one more is answered unavailable.
const ParallelLimit = 16

// Conn is the connection a call came in on, as the registry needs it. The
// transport implements it; it must be comparable (a pointer), since the
// registry keeps each connection's queue by it.
type Conn interface {
	// Send writes one frame to the client (an rpc_result, or an rpc the
	// engine calls). It waits while the connection has no room for it,
	// until it has, the connection closes or ctx ends; it fails once the
	// connection is closed, or with ctx's error.
	Send(ctx context.Context, msg koewire.Message) error
	// Close closes the connection.
	Close()
	// Context is done when the connection is closed.
	Context() context.Context
}

// Answerer is a Conn that may send another answer than the one it is given
// (the server's KoeWire connection answers internal instead of a result too
// large for a frame), and that knows when its answers are written. Dispatch
// calls Answer instead of Send for the rpc_results of such a connection,
// and hands what it sent, once written, to the call's AfterAnswer hooks.
type Answerer interface {
	Conn
	// Answer queues res, or what replaces it, waiting for room as Send
	// does, and returns what the client is sent and its written report:
	// written receives exactly one value, true once the answer is written
	// to the socket, false when it is not (the connection closed or the
	// write failed first, or the answer was not queued: err is then set).
	Answer(ctx context.Context, res *koewire.RPCResult) (sent *koewire.RPCResult, written <-chan bool, err error)
}

// Halter is a Conn whose client may lose its trust before the connection
// ends (a revoked device's, one that unpaired itself). Halted reports
// whether it has; a call of such a connection that has not started then
// (one waiting on its serial queue, or for its goroutine) does not run and
// is not answered, as the frames its client sends from then on are not.
type Halter interface {
	Halted() bool
}

// Budgeter is a Conn whose frames are bounded: ResultBudget is how many
// bytes the result of one call may take, encoded in the costliest encoding
// the connection may use (0 is no limit). Dispatch hands it to each call
// (Call.ResultBudget), less what the call's id takes.
type Budgeter interface {
	ResultBudget() int
}

// ErrBusy is what the answer of a call that found its connection's queue
// full, or too many parallel calls running, is (errors.Is): unavailable.
var ErrBusy = errors.New("too many calls")

// Call is what a handler gets besides its params.
type Call struct {
	// Ctx is cancelled when the connection closes (not when the call is
	// answered): a handler still running after a disconnect sees it.
	Ctx context.Context
	// Conn is the connection the call came in on.
	Conn Conn
	// Principal is the connection's: the same one for all its calls.
	Principal *Principal
	Method    string
	// ID is the rpc's id, for logs.
	ID string
	// ResultBudget is how many bytes the result may take once encoded
	// (base64 for x-encoding bin, JSON escapes for text: estimate with the
	// costliest), 0 when there is no limit. A handler whose result could
	// be large (a diff, a file) cuts it to fit and says so in the result;
	// one that does not fit anyway is answered internal by the connection
	// rather than sent.
	ResultBudget int

	// after is what runs once the answer is written (AfterAnswer); nil for
	// a Call that Dispatch did not make.
	after *afterHooks
}

// afterHooks are the AfterAnswer hooks of one call. Only the goroutine that
// runs the handler adds to them, and the one that answers runs them after
// it: the same goroutine.
type afterHooks struct {
	fns []func(res *koewire.RPCResult, written bool)
}

// AfterAnswer runs fn once the answer to the call is written to the
// socket, never when it is only queued, with what the client was sent (an
// internal error instead of a result too large for a frame, for one) and
// whether it was written. When the connection closes or the write fails
// first, fn still runs, once, with written false: a follow-up that must
// happen (closing a tunnel, an exit) runs either way. It may be called more
// than once; the hooks run in order, in the goroutine that answered, which
// waits for the written report (for an inline call, the connection's
// reader: flow control, bounded by the transport's write deadline). On a
// Call that Dispatch did not make (a test calling a handler) it does
// nothing.
func (c Call) AfterAnswer(fn func(res *koewire.RPCResult, written bool)) {
	if c.after != nil {
		c.after.fns = append(c.after.fns, fn)
	}
}

// invoker runs a handler with the params it was decoded with, and returns
// its successful rpc_result.
type invoker func(Call) (*koewire.RPCResult, error)

// decoder reads an rpc's params with the method's generated type.
type decoder func(r *koewire.RPC) (invoker, error)

// connState is what the registry keeps for one connection: its serial queue
// and the slots of its parallel calls.
type connState struct {
	jobs chan func()
	sem  chan struct{}
}

// Registry holds the handlers of the engine's methods and dispatches the
// calls of every connection.
type Registry struct {
	log *slog.Logger
	// methods is koewire.Methods (tests swap it).
	methods       map[string]koewire.MethodInfo
	queueSize     int
	parallelLimit int

	mu       sync.Mutex
	handlers map[string]decoder
	// pending is the methods declared as not served yet (Pending).
	pending map[string]bool
	conns   map[Conn]*connState
	wg      sync.WaitGroup

	// seq is the last event's (SetSeq); nil says none.
	seq func() uint64

	// out is the calls the engine made that wait for their answer (Call).
	out outgoing
}

// NewRegistry makes an empty registry; log gets the panics and the internal
// errors of the handlers (discarded when nil).
func NewRegistry(log *slog.Logger) *Registry {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Registry{
		log:           log,
		methods:       koewire.Methods,
		queueSize:     OrderedQueueSize,
		parallelLimit: ParallelLimit,
		handlers:      map[string]decoder{},
		pending:       map[string]bool{},
		conns:         map[Conn]*connState{},
	}
}

// SetSeq gives the registry the seq of the last event published, which every
// successful answer carries (rpc_result.as_of_seq). It is called before
// serving.
func (reg *Registry) SetSeq(fn func() uint64) { reg.seq = fn }

// Handle registers fn as the handler of m, a method of the schema that the
// engine serves (koewire.RPCSessionSend); its descriptor gives the params and
// result types fn takes. It panics, at startup, when the method is served by
// the client, fn is nil or the method is already registered.
//
// fn answers with a result, or an error that Code turns into the rpc error;
// a nil result is an empty one.
func Handle[P, R any](reg *Registry, m koewire.RPCMethod[P, R], fn func(Call, *P) (*R, error)) {
	method := m.Name()
	if info, ok := reg.methods[method]; !ok || info.Callee != koewire.CalleeEngine {
		panic(fmt.Sprintf("rpc: Handle(%q): the method is not one the engine serves (callee %q)", method, info.Callee))
	}
	if fn == nil {
		panic(fmt.Sprintf("rpc: Handle(%q): nil handler", method))
	}

	dec := func(r *koewire.RPC) (invoker, error) {
		params, err := m.ParseParams(r)
		if err != nil {
			return nil, err
		}
		return func(c Call) (*koewire.RPCResult, error) {
			res, err := fn(c, params)
			if err != nil {
				return nil, err
			}
			return m.NewResult(c.ID, res), nil
		}, nil
	}

	reg.mu.Lock()
	defer reg.mu.Unlock()
	if _, dup := reg.handlers[method]; dup {
		panic(fmt.Sprintf("rpc: Handle(%q): already registered", method))
	}
	reg.handlers[method] = dec
}

// Dispatch serves one rpc the client of conn sent, and answers it with
// exactly one rpc_result with its id:
//   - a method the engine does not serve, or one that needs a capability the
//     client did not announce, gets unknown_method;
//   - a role the method's x-auth does not list gets unauthorized;
//   - params that do not decode as the method's type get invalid_params;
//   - the handler runs as the method's x-concurrency says: inline on the
//     caller's goroutine (the connection's reader), ordered on the
//     connection's serial queue, or parallel on a goroutine of its own; a
//     full queue, or too many parallel calls, get unavailable;
//   - a handler that panics gets internal, and the panic is logged;
//   - a call whose connection is halted (Halter) before it starts is
//     not run, and gets no answer.
//
// Dispatch returns once the call is answered (inline) or queued. p is the
// connection's principal; nil is unauthenticated.
func (reg *Registry) Dispatch(conn Conn, p *Principal, r *koewire.RPC) {
	info, ok := reg.methods[r.Method]
	if !ok || info.Callee != koewire.CalleeEngine {
		reg.fail(conn, r.ID, Errorf(koewire.RPCErrorCodeUnknownMethod, "unknown method %q", r.Method))
		return
	}
	if role := p.role(); !info.Allows(role) {
		reg.fail(conn, r.ID, Errorf(koewire.RPCErrorCodeUnauthorized, "role %q may not call %s", role, r.Method))
		return
	}
	if info.Capability != "" && !p.HasCapability(info.Capability) {
		reg.fail(conn, r.ID, Errorf(koewire.RPCErrorCodeUnknownMethod, "%s needs capability %q, which the client did not announce", r.Method, info.Capability))
		return
	}
	reg.mu.Lock()
	dec := reg.handlers[r.Method]
	reg.mu.Unlock()
	if dec == nil {
		reg.fail(conn, r.ID, Errorf(koewire.RPCErrorCodeUnknownMethod, "method %s is not implemented", r.Method))
		return
	}
	invoke, err := dec(r)
	if err != nil {
		reg.fail(conn, r.ID, Errorf(koewire.RPCErrorCodeInvalidParams, "%s", err.Error()))
		return
	}

	call := Call{Ctx: conn.Context(), Conn: conn, Principal: p, Method: r.Method, ID: r.ID,
		ResultBudget: resultBudget(conn, r.ID), after: &afterHooks{}}
	job := func() {
		if h, ok := conn.(Halter); ok && h.Halted() {
			reg.log.Debug("call of a halted connection not run", "method", r.Method, "id", r.ID)
			return
		}
		sent, written := reg.reply(conn, reg.result(call, invoke))
		if len(call.after.fns) == 0 {
			return
		}
		ok := <-written
		for _, fn := range call.after.fns {
			fn(sent, ok)
		}
	}
	switch info.Concurrency {
	case koewire.ConcurrencyInline:
		job()
	case koewire.ConcurrencyParallel:
		if !reg.goParallel(conn, job) {
			e := Errorf(koewire.RPCErrorCodeUnavailable, "too many calls in progress (%d)", reg.parallelLimit)
			e.cause = ErrBusy
			reg.fail(conn, r.ID, e)
		}
	default:
		if !reg.enqueue(conn, job) {
			e := Errorf(koewire.RPCErrorCodeUnavailable, "too many calls waiting (%d)", reg.queueSize)
			e.cause = ErrBusy
			reg.fail(conn, r.ID, e)
		}
	}
}

// resultBudget is the result budget of a call with id on conn: the
// connection's, less the id (escaped in JSON, at worst twice its length);
// 0 when the connection has no limit.
func resultBudget(conn Conn, id string) int {
	b, ok := conn.(Budgeter)
	if !ok {
		return 0
	}
	n := b.ResultBudget()
	if n <= 0 {
		return 0
	}
	return max(n-2*len(id), 1)
}

// fail answers the call id with e, an error Dispatch found itself.
func (reg *Registry) fail(conn Conn, id string, e *Error) {
	w, _ := wireError(e)
	reg.reply(conn, &koewire.RPCResult{ID: id, Error: w})
}

// result runs a decoded call and is its answer: the handler's error as an
// rpc error, and a panic as internal.
func (reg *Registry) result(call Call, invoke invoker) (res *koewire.RPCResult) {
	defer func() {
		if v := recover(); v != nil {
			reg.log.Error("rpc handler panicked", "method", call.Method, "id", call.ID, "panic", v, "stack", string(debug.Stack()))
			res = koewire.NewRPCError(call.ID, koewire.RPCErrorCodeInternal, internalMessage)
		}
	}()
	// Read before the handler reads its state, so an event the result misses
	// has a later seq; one it already has is applied again, harmlessly.
	var asOf *int64
	if reg.seq != nil {
		n := int64(reg.seq()) //nolint:gosec // a sequence number, far below 2^63
		asOf = &n
	}
	res, err := invoke(call)
	if err == nil {
		res.AsOfSeq = asOf
		return res
	}
	e, known := wireError(err)
	if !known {
		reg.log.Error("rpc handler failed", "method", call.Method, "id", call.ID, "err", err)
	}
	return &koewire.RPCResult{ID: call.ID, Error: e}
}

// reply sends res, waiting for room on the connection until it closes,
// and is what the client is sent (an Answerer may send another) and its
// written report, which receives one value; a connection that closed
// meanwhile does not get it. A Conn that is not an Answerer cannot tell:
// its answer counts as written once Send took it.
func (reg *Registry) reply(conn Conn, res *koewire.RPCResult) (sent *koewire.RPCResult, written <-chan bool) {
	sent = res
	ctx := conn.Context()
	var err error
	if a, ok := conn.(Answerer); ok {
		sent, written, err = a.Answer(ctx, res)
	} else {
		err = conn.Send(ctx, res)
		ch := make(chan bool, 1)
		ch <- err == nil
		written = ch
	}
	if err != nil {
		reg.log.Debug("rpc_result not sent", "id", res.ID, "err", err)
	}
	return sent, written
}

// stateLocked is conn's state, made (with its worker) on its first call.
// reg.mu is held.
func (reg *Registry) stateLocked(conn Conn) *connState {
	st := reg.conns[conn]
	if st == nil {
		st = &connState{
			jobs: make(chan func(), reg.queueSize),
			sem:  make(chan struct{}, reg.parallelLimit),
		}
		reg.conns[conn] = st
		reg.wg.Add(1)
		go reg.work(conn, st)
	}
	return st
}

// Enqueue runs job on conn's serial queue, after the ordered calls queued
// before it, as one more of them; it reports false when the queue is full.
// It is a hook for tests: the server's tests hold a connection's queue with
// it (BlockWorker); the engine itself queues only through Dispatch.
func (reg *Registry) Enqueue(conn Conn, job func()) bool { return reg.enqueue(conn, job) }

// enqueue puts job on conn's serial queue; it reports false when the queue
// is full.
func (reg *Registry) enqueue(conn Conn, job func()) bool {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	select {
	case reg.stateLocked(conn).jobs <- job:
		return true
	default:
		return false
	}
}

// goParallel runs job on a goroutine of its own; it reports false when conn
// already has its limit of parallel calls running.
func (reg *Registry) goParallel(conn Conn, job func()) bool {
	reg.mu.Lock()
	st := reg.stateLocked(conn)
	reg.mu.Unlock()
	select {
	case st.sem <- struct{}{}:
	default:
		return false
	}
	reg.wg.Add(1)
	go func() {
		defer reg.wg.Done()
		defer func() { <-st.sem }()
		job()
	}()
	return true
}

// work runs conn's ordered calls one after another. When the connection
// closes, what it had queued still runs (with Call.Ctx cancelled, and
// answers that are not delivered), unless the connection is halted
// (Halter): the connection's reader, the only one that queues, has
// ended.
func (reg *Registry) work(conn Conn, st *connState) {
	defer reg.wg.Done()
	done := conn.Context().Done()
	for {
		select {
		case job := <-st.jobs:
			job()
		case <-done:
			// Jobs are queued under reg.mu: once the state is dropped, none
			// is added to it, and the ones already in it run here.
			reg.mu.Lock()
			if reg.conns[conn] == st {
				delete(reg.conns, conn)
			}
			reg.mu.Unlock()
			for {
				select {
				case job := <-st.jobs:
					job()
				default:
					return
				}
			}
		}
	}
}

// Wait waits for the calls still running on closed connections: their
// queues and their parallel calls. Call it when the connections are closed
// and nothing dispatches any more.
func (reg *Registry) Wait() {
	reg.wg.Wait()
}

// Capabilities lists, sorted, the KoeWire additions (x-capability) that have a
// registered handler: what the engine announces in welcome.
func (reg *Registry) Capabilities() []koewire.Capability {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	out := []koewire.Capability{}
	for method := range reg.handlers {
		if c := reg.methods[method].Capability; c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}
