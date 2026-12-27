// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package jsonrpc is a bidirectional JSON-RPC 2.0 connection over a pair of
// byte streams, one message per line (JSONL), as the agents run over stdio
// speak it (`codex app-server`, ACP agents): the engine sends requests
// (with an id and a time limit) and notifications, and reads responses,
// notifications and the agent's own requests, which it always answers.
//
// What is read is one ordered stream: notifications, the other side's
// requests and the responses to the engine's calls are taken in the order
// they were read. A response resolves its call only once every notification
// and request read before it went through the handler, so when a call
// returns the handler has seen everything the other side wrote before its
// answer. The one exception is a call the handler makes itself (Handler).
//
// The "jsonrpc" member is written only when Options.Version is set (Codex
// neither sends nor needs it; ACP requires it), and never required on
// what is read.
package jsonrpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider/agentkit/idle"
)

// DefaultTimeout is how long a call whose context has no deadline waits
// with nothing coming from the other side (Options.Timeout).
const DefaultTimeout = 60 * time.Second

// DefaultMaxMessage is the largest message read: a longer line is dropped
// and logged. A thread's history (thread/read) is the largest message.
const DefaultMaxMessage = 64 << 20

// logExcerpt is how much of a dropped line the log shows.
const logExcerpt = 200

// JSON-RPC error codes.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

// ErrClosed is returned by calls on a connection whose input ended.
var ErrClosed = errors.New("jsonrpc: connection closed")

// ErrTimeout is returned by a call that got no response in time.
var ErrTimeout = errors.New("jsonrpc: no response in time")

// Error is a JSON-RPC error response.
type Error struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("jsonrpc error %d: %s", e.Code, e.Message)
}

// Handler gets what the other side sends on its own, in the order it was
// sent, one at a time, on a goroutine of the connection. It must not block
// for long: what comes next waits for it, the responses to the
// connection's calls included.
//
// Each method gets the connection's handler context. A call made with it,
// or with a context derived from it, is a handler-side call: its response
// resolves it the moment it is read ("answered meanwhile"), ahead of the
// notifications and requests the other side wrote before that response,
// which the handler gets after it returns (it is the one that would have
// to handle them first); and it fails with ErrClosed as soon as the input
// ends (Done), not once everything read was served. A call made from the
// handler with any other context waits behind the message being handled
// and never returns. Handing the handler context to another goroutine only
// gives up the ordering of that goroutine's calls.
type Handler interface {
	// Notification is a notification.
	Notification(ctx context.Context, method string, params json.RawMessage)
	// Request is a request; it must be answered, now or later, with
	// Reply or Fail.
	Request(ctx context.Context, req *Request)
}

// handlerKey marks the handler context of a connection (Handler).
type handlerKey struct{}

// Options configure a connection.
type Options struct {
	// Handler gets notifications and requests; nil answers every request
	// with "method not found" and drops notifications.
	Handler Handler
	// Logger gets what is dropped (lines that are not JSON-RPC, messages
	// over MaxMessage, late responses); nil discards.
	Logger *slog.Logger
	// Timeout is how long a call whose context has no deadline waits
	// while nothing comes from the other side: no byte read and no message
	// handed to the handler, counted from the call. A call whose answer
	// comes after a long stream (ACP's session/load replays the whole
	// conversation first), or is itself long, waits as long as it keeps
	// coming. Zero is DefaultTimeout.
	Timeout time.Duration
	// MaxMessage is the largest message read; zero is DefaultMaxMessage.
	MaxMessage int
	// Name prefixes the log lines ("codex", "acp"); empty is "jsonrpc".
	Name string
	// Version is the "jsonrpc" member written with every message ("2.0");
	// empty leaves it out.
	Version string
}

// Conn is a connection. Its reading ends with the input (EOF or error):
// Done is closed, what was read is still handed over in order, and then
// (Served) every call waiting fails with ErrClosed.
type Conn struct {
	w    io.Writer
	opts Options
	log  *slog.Logger
	// hctx is the handler context (Handler).
	hctx context.Context
	// activity is when the other side last made progress: a byte read or
	// a message handed over (Options.Timeout).
	activity idle.Clock

	writeMu sync.Mutex

	mu      sync.Mutex
	nextID  int64
	pending map[string]*waiter
	err     error

	// queue is what serve has still to take, in the order it was read:
	// notifications and requests for the handler, responses for their
	// calls. Unbounded, so that the reader never waits for the handler (a
	// handler-side call is answered by the reader); wake tells serve it
	// grew.
	queueMu sync.Mutex
	queue   []incoming
	wake    chan struct{}
	done    chan struct{}
	served  chan struct{}
}

// response is a response to one of the connection's calls.
type response struct {
	result json.RawMessage
	err    *Error
}

// waiter is a call waiting for its response; direct for a handler-side
// call, which the reader resolves at once.
type waiter struct {
	ch     chan response
	direct bool
}

// incoming is a message read, in its place in the queue: a notification
// or request for the handler, or a response for the call of id key.
type incoming struct {
	method string
	params json.RawMessage
	id     json.RawMessage // a request's; nil for a notification
	resp   *response
	key    string
}

// message is any JSON-RPC message.
type message struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// New starts a connection that reads r and writes w. The caller ends the
// input (the process's stdout reaches EOF when it exits) to end it.
func New(r io.Reader, w io.Writer, opts Options) *Conn {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.MaxMessage <= 0 {
		opts.MaxMessage = DefaultMaxMessage
	}
	if opts.Name == "" {
		opts.Name = "jsonrpc"
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	c := &Conn{
		w:       w,
		opts:    opts,
		log:     log,
		pending: map[string]*waiter{},
		wake:    make(chan struct{}, 1),
		done:    make(chan struct{}),
		served:  make(chan struct{}),
	}
	c.hctx = context.WithValue(context.Background(), handlerKey{}, c)
	go c.serve()
	go c.read(c.activity.Reader(r))
	return c
}

// Done is closed once the input ended.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Served is closed once everything that was read was handed over, to the
// handler or to its call (after Done).
func (c *Conn) Served() <-chan struct{} { return c.served }

// Err is why the input ended (nil for EOF), valid after Done.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Call sends a request and decodes its result into result (when not nil).
// It returns once the handler got every notification and request the other
// side wrote before the response (unless it is a handler-side call, see
// Handler). It fails with *Error when the other side answers with an
// error, with ErrTimeout when no response comes before ctx's deadline (or,
// when ctx has none, once nothing came from the other side for the
// connection's Timeout), with ctx's error when ctx is cancelled, and with
// ErrClosed when the connection ends first.
//
// Since its result waits for the handler, a call must not be made while
// holding something the handler waits for: it would wait for ever, or
// until its time limit.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = idle.WithTimeout(ctx, &c.activity, c.opts.Timeout)
		defer cancel()
	}
	return c.call(ctx, method, params, result, nil)
}

// CallUntilAnswered is Call with no timeout of the connection's own: it
// waits for the answer until ctx ends or the connection does. It is for a
// request that lasts as long as the other side works on it (ACP's
// session/prompt answers when the turn ends). written (when not nil) is
// called once the request is written, before the answer is waited for: a
// message about the request (ACP's session/cancel) goes after it. It is not
// called when the request was not written.
func (c *Conn) CallUntilAnswered(ctx context.Context, method string, params, result any, written func()) error {
	return c.call(ctx, method, params, result, written)
}

// call is Call with ctx as it is, and written called once the request is
// written.
func (c *Conn) call(ctx context.Context, method string, params, result any, written func()) error {
	owner, _ := ctx.Value(handlerKey{}).(*Conn)
	w := &waiter{ch: make(chan response, 1), direct: owner == c}
	// An ordered call's response reaches it through serve, which hands
	// over what was read before the end until Served; a handler-side
	// call's through the reader, before Done.
	end := c.served
	if w.direct {
		end = c.done
	}
	c.mu.Lock()
	if c.isDone() {
		c.mu.Unlock()
		return ErrClosed
	}
	c.nextID++
	id := strconv.FormatInt(c.nextID, 10)
	c.pending[id] = w
	c.mu.Unlock()
	forget := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}
	raw, err := marshalParams(params)
	if err != nil {
		forget()
		return fmt.Errorf("jsonrpc: %s params: %w", method, err)
	}
	if err := c.write(message{ID: json.RawMessage(id), Method: method, Params: raw}); err != nil {
		forget()
		return fmt.Errorf("jsonrpc: %s: %w", method, err)
	}
	if written != nil {
		written()
	}
	select {
	case r := <-w.ch:
		return r.decode(method, result)
	case <-end:
		forget()
		// A response read before the end still counts.
		select {
		case r := <-w.ch:
			return r.decode(method, result)
		default:
		}
		return fmt.Errorf("jsonrpc: %s: %w", method, ErrClosed)
	case <-ctx.Done():
		forget()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || idle.Expired(ctx) {
			return fmt.Errorf("jsonrpc: %s: %w", method, ErrTimeout)
		}
		return fmt.Errorf("jsonrpc: %s: %w", method, ctx.Err())
	}
}

// decode is the call's outcome: its error, or its result decoded into
// result (when not nil).
func (r response) decode(method string, result any) error {
	if r.err != nil {
		return r.err
	}
	if result != nil {
		if err := json.Unmarshal(r.result, result); err != nil {
			return fmt.Errorf("jsonrpc: %s result: %w", method, err)
		}
	}
	return nil
}

// Notify sends a notification.
func (c *Conn) Notify(method string, params any) error {
	raw, err := marshalParams(params)
	if err != nil {
		return fmt.Errorf("jsonrpc: %s params: %w", method, err)
	}
	return c.write(message{Method: method, Params: raw})
}

// Request is a request of the other side.
type Request struct {
	c      *Conn
	ID     json.RawMessage
	Method string
	Params json.RawMessage

	once sync.Once
}

// Reply answers the request with result. Only the first answer is sent.
func (r *Request) Reply(result any) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return r.Fail(CodeInternalError, err.Error())
	}
	return r.answer(message{ID: r.ID, Result: raw})
}

// Fail answers the request with an error. Only the first answer is sent.
func (r *Request) Fail(code int64, msg string) error {
	return r.answer(message{ID: r.ID, Error: &Error{Code: code, Message: msg}})
}

func (r *Request) answer(m message) error {
	err := errors.New("jsonrpc: request already answered")
	r.once.Do(func() { err = r.c.write(m) })
	return err
}

func marshalParams(params any) (json.RawMessage, error) {
	if params == nil {
		return nil, nil
	}
	if raw, ok := params.(json.RawMessage); ok {
		return raw, nil
	}
	return json.Marshal(params)
}

func (c *Conn) write(m message) error {
	m.JSONRPC = c.opts.Version
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.w.Write(b)
	return err
}

// isDone reports whether the input ended; c.mu held.
func (c *Conn) isDone() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// read reads messages until the input ends.
func (c *Conn) read(r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	var err error
	for {
		var line, dropped []byte
		line, dropped, err = c.readLine(br)
		if line != nil {
			c.dispatch(line)
		}
		if dropped != nil {
			c.oversize(dropped)
		}
		if err != nil {
			break
		}
	}
	c.mu.Lock()
	if !errors.Is(err, io.EOF) {
		c.err = err
	}
	close(c.done)
	c.mu.Unlock()
}

// oversizeHead is how much of a line over MaxMessage is kept to find its
// id and method.
const oversizeHead = 4 << 10

// readLine is the next line without its end. A line over MaxMessage is
// dropped and logged: line is nil and dropped is its start (oversizeHead).
func (c *Conn) readLine(br *bufio.Reader) (line, dropped []byte, err error) {
	over := false
	for {
		chunk, err := br.ReadSlice('\n')
		if !over {
			if len(line)+len(chunk) > c.opts.MaxMessage+1 {
				over = true
				c.log.Warn(c.opts.Name+": message over the size limit dropped", "limit", c.opts.MaxMessage, "start", excerpt(append(line, chunk...)))
				dropped = append(line, chunk...)
				if len(dropped) > oversizeHead {
					dropped = dropped[:oversizeHead:oversizeHead]
				}
				dropped = append([]byte(nil), dropped...)
				line = nil
			} else {
				line = append(line, chunk...)
			}
		}
		switch {
		case err == nil:
			if over {
				return nil, dropped, nil
			}
			return trimEOL(line), nil, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			if over {
				return nil, dropped, err
			}
			if len(line) == 0 {
				return nil, nil, err
			}
			return trimEOL(line), nil, err
		}
	}
}

// oversize answers a message dropped for its size, from its start: a
// request of the server gets an invalid-request error, so it does
// not wait for ever; a response fails the call that waits for it, at its
// place (answer), not after its time limit. A notification, or a message
// whose id comes after its params, is only logged.
func (c *Conn) oversize(head []byte) {
	id, method := headOf(head)
	if id == nil {
		return
	}
	tooLarge := &Error{Code: CodeInvalidRequest, Message: fmt.Sprintf("message over %d bytes", c.opts.MaxMessage)}
	if method != "" {
		go func() {
			if err := c.write(message{ID: id, Error: tooLarge}); err != nil {
				c.log.Debug(c.opts.Name+": the answer to a message too large was not sent", "err", err)
			}
		}()
		return
	}
	c.answer(idKey(id), response{err: tooLarge})
}

// idKey is the pending key of a response's id (a string id unquoted).
func idKey(id json.RawMessage) string {
	key := string(id)
	if s, err := strconv.Unquote(key); err == nil {
		key = s
	}
	return key
}

// answer takes a response read: a handler-side call's resolves it at once
// (the handler is waiting for it, so what came before it cannot be handed
// first); any other takes its place in the queue (resolve).
func (c *Conn) answer(key string, r response) {
	c.mu.Lock()
	w := c.pending[key]
	if w != nil && w.direct {
		delete(c.pending, key)
		c.mu.Unlock()
		w.ch <- r
		return
	}
	c.mu.Unlock()
	c.enqueue(incoming{key: key, resp: &r})
}

// resolve hands a response to its call, from serve; one whose call is gone
// (its context ended) is logged and dropped.
func (c *Conn) resolve(key string, r response) {
	c.mu.Lock()
	w := c.pending[key]
	delete(c.pending, key)
	c.mu.Unlock()
	if w == nil {
		c.log.Warn(c.opts.Name+": response to no waiting call ignored", "id", key)
		return
	}
	w.ch <- r
}

// headOf finds the id and the method among the members of a message's
// start that come before its params, result or error.
func headOf(head []byte) (id json.RawMessage, method string) {
	dec := json.NewDecoder(bytes.NewReader(head))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, ""
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			break
		}
		key, _ := t.(string)
		switch key {
		case "id":
			var raw json.RawMessage
			if dec.Decode(&raw) != nil {
				return id, method
			}
			id = raw
		case "method":
			if dec.Decode(&method) != nil {
				return id, ""
			}
		case "params", "result", "error":
			// What is too large.
			return id, method
		default:
			var skip json.RawMessage
			if dec.Decode(&skip) != nil {
				return id, method
			}
		}
	}
	return id, method
}

func trimEOL(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

func excerpt(b []byte) string {
	if len(b) > logExcerpt {
		b = b[:logExcerpt]
	}
	return string(b)
}

// dispatch takes one line: a response to answer, the rest to the queue.
func (c *Conn) dispatch(line []byte) {
	if len(line) == 0 {
		return
	}
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		c.log.Warn(c.opts.Name+": line that is not JSON-RPC ignored", "line", excerpt(line))
		return
	}
	switch {
	case m.Method != "" && m.ID != nil:
		c.enqueue(incoming{method: m.Method, params: m.Params, id: m.ID})
	case m.Method != "":
		c.enqueue(incoming{method: m.Method, params: m.Params})
	case m.ID != nil && (m.Result != nil || m.Error != nil):
		c.answer(idKey(m.ID), response{result: m.Result, err: m.Error})
	default:
		c.log.Warn(c.opts.Name+": message that is not JSON-RPC ignored", "line", excerpt(line))
	}
}

func (c *Conn) enqueue(in incoming) {
	c.queueMu.Lock()
	c.queue = append(c.queue, in)
	c.queueMu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// next is the oldest message for the handler; false once the input ended
// and everything was handed over.
func (c *Conn) next() (incoming, bool) {
	for {
		c.queueMu.Lock()
		if len(c.queue) > 0 {
			in := c.queue[0]
			c.queue[0] = incoming{}
			c.queue = c.queue[1:]
			c.queueMu.Unlock()
			return in, true
		}
		c.queueMu.Unlock()
		select {
		case <-c.wake:
		case <-c.done:
			c.queueMu.Lock()
			empty := len(c.queue) == 0
			c.queueMu.Unlock()
			if empty {
				return incoming{}, false
			}
		}
	}
}

// serve takes the queue in order: notifications and requests to the
// handler, responses to their calls.
func (c *Conn) serve() {
	defer close(c.served)
	for {
		in, ok := c.next()
		if !ok {
			return
		}
		// A message handed over is progress: a call's answer may wait in
		// the queue behind many (a replay) while the handler takes them.
		c.activity.Touch()
		if in.resp != nil {
			c.resolve(in.key, *in.resp)
			continue
		}
		h := c.opts.Handler
		if in.id == nil {
			if h != nil {
				h.Notification(c.hctx, in.method, in.params)
			}
			continue
		}
		req := &Request{c: c, ID: in.id, Method: in.method, Params: in.params}
		if h == nil {
			_ = req.Fail(CodeMethodNotFound, "method not found: "+in.method)
			continue
		}
		h.Request(c.hctx, req)
	}
}
