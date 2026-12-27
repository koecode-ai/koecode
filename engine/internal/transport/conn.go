// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
)

// Kind is the listener a connection came through.
type Kind string

const (
	KindLocal Kind = "local"
	KindTCP   Kind = "tcp"
	// KindTailcat is a TLS client that came through the Tailcat tunnel
	// (WrapTunnel).
	KindTailcat Kind = "tailcat"
)

// Peer is what admission found about a connection; it does not change
// afterwards.
type Peer struct {
	// Kind says whether the client came by the local socket or by TCP.
	Kind Kind
	// Remote is the client's address ("unix:pid=N" on the local socket).
	Remote string
	// Cred and Signing are the local client's credentials and code-signing
	// role (local connections only).
	Cred    platform.PeerCred
	Signing platform.PeerRole
	// CertificateDER is the client certificate a TLS client presented, if
	// any.
	CertificateDER []byte
	// ServedCertificateDER is the leaf certificate the engine served in
	// this TLS connection's handshake (nil on the local socket): the one
	// the client saw, which the PIN exchange binds (pairing.pin_exchange),
	// even if identity.import replaced the identity since.
	ServedCertificateDER []byte
	// Device is the trusted device behind a TLS connection.
	Device *identity.Device
	// Principal is who the connection is for the rpc registry: its role
	// (device, mac_app, session, cli or unauthenticated), device, session
	// and client id. What hello announces is the protocol's to add.
	Principal rpc.Principal
}

// ErrQueueFull is returned by Send when the connection's event limit is
// reached; the connection is then being closed as a slow consumer.
var ErrQueueFull = errors.New("transport: outgoing queue full")

// ErrConnClosed is returned by a send on a closed connection.
var ErrConnClosed = errors.New("transport: connection closed")

// frameClass is what a queued frame counts against.
type frameClass uint8

const (
	// classPush frames come from senders that cannot wait (events and
	// other broadcasts, the opening frame): they count against the event
	// limit, and one past it closes the connection as a slow consumer.
	classPush frameClass = iota
	// classWait frames come from senders that wait for room (SendWait):
	// they count against the waiting window.
	classWait
	// classFree frames count against neither: terminal frames, bounded by
	// their senders (one subscription has at most one unwritten), and a
	// close order with the frame before it, one per connection.
	classFree
)

// outFrame is one queued frame, or the order to close after the frames
// queued before it.
type outFrame struct {
	encode func([]byte) []byte
	data   []byte
	binary bool
	class  frameClass

	close       bool
	closeCode   websocket.StatusCode
	closeReason string

	// written, when set, is the writer's report on the frame: called once,
	// with true once the frame (or, for a close order, the close) is done
	// on the socket, false when it is not (the write failed, the
	// connection ended first). It runs on the writer's goroutine, so it
	// only signals.
	written func(ok bool)
}

// report hands f's outcome to its sender, if it asked for it.
func (f outFrame) report(ok bool) {
	if f.written != nil {
		f.written(ok)
	}
}

// Conn is one client connection: a read goroutine (the HTTP handler's), a
// write goroutine fed by the connection's queue, and a keep-alive goroutine
// once authenticated.
type Conn struct {
	srv    *Server
	ws     *websocket.Conn
	id     string
	opened time.Time
	// peer is set by admission, read-only afterwards.
	peer Peer
	// served is the identity a TLS connection's handshake presented (nil
	// on the local socket), set before the connection is registered.
	served  *tls.Certificate
	handler ConnHandler

	ctx    context.Context
	cancel context.CancelFunc

	// outMu guards the queue: out, in order, with how many of its frames
	// count against the event limit (pushed) and the waiting window
	// (waiting). Once writerGone is set, out is drained and nothing more
	// goes into it.
	outMu        sync.Mutex
	encodeBinary func([]byte) []byte
	out          []outFrame
	pushed       int
	waiting      int
	queuedLen    int // bytes of the queued frames
	eventLimit   int
	writerGone   bool
	// room is closed, and replaced, each time a frame of the waiting
	// window leaves the queue and when the connection starts closing: the
	// signal SendWait waits on.
	room chan struct{}
	// wake tells the writer a frame was queued.
	wake chan struct{}
	// waiters counts the SendWait calls waiting for room (for tests).
	waiters atomic.Int32

	mu         sync.Mutex
	slowNotice outFrame // what a slow consumer is told before the close

	download    chan struct{} // guarded by mu, closed when the large message finishes
	lastReceive atomic.Int64  // elapsed since opened, in nanoseconds
	closing     atomic.Bool
	// halted is set once the client must no longer be acted on (Halt).
	halted atomic.Bool
	// keyAdmitted is limitConn.keyAdmitted of a tunnel's connection.
	keyAdmitted func() bool
	writerDone  chan struct{}
	finishOnce  sync.Once
	// ended is closed once finish is done (Ended).
	ended chan struct{}
}

func newConn(s *Server, remote string, eventLimit int) *Conn {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Conn{
		srv:        s,
		id:         ids.UUID(),
		opened:     time.Now(),
		peer:       Peer{Remote: remote},
		ctx:        ctx,
		cancel:     cancel,
		eventLimit: eventLimit,
		room:       make(chan struct{}),
		wake:       make(chan struct{}, 1),
		writerDone: make(chan struct{}),
		ended:      make(chan struct{}),
	}
	c.peer.Principal.ClientID = c.id
	return c
}

// ID is the id the engine gives this connection for its lifetime
// (client_id).
func (c *Conn) ID() string { return c.id }

// Peer is what admission found.
func (c *Conn) Peer() Peer { return c.peer }

// KeyAdmitted reports whether the Tailcat tunnel still admits the
// connection's node key; true for one that did not come through the tunnel.
func (c *Conn) KeyAdmitted() bool { return c.keyAdmitted == nil || c.keyAdmitted() }

// Authenticated reports whether admission authenticated the connection
// (any role but unauthenticated).
func (c *Conn) Authenticated() bool {
	return c.peer.Principal.Role != "" && c.peer.Principal.Role != rpc.RoleUnauthenticated
}

// Context is cancelled when the connection closes.
func (c *Conn) Context() context.Context { return c.ctx }

// Closing reports whether the connection is being closed.
func (c *Conn) Closing() bool { return c.closing.Load() }

// Halt marks the connection's client as one that lost its trust: nothing
// it sends from then on is acted on. Its frames are no longer handed to the
// handler, as on a closing connection, and the calls it sent before that
// have not started do not run (Halted, rpc.Halter). It is for a client
// whose connection still has a frame to send before its close (a device
// that unpaired itself and is owed the answer); SendFirstAndClose halts
// the connection too. It cannot be undone.
func (c *Conn) Halt() { c.halted.Store(true) }

// Halted reports whether the connection's client lost its trust (Halt).
// A connection closing for another reason (its client went away, a slow
// consumer, a close of the engine's) is not halted: the calls its client
// queued before still run.
func (c *Conn) Halted() bool { return c.halted.Load() }

// Ended is closed once the connection has ended: its goroutines stopped,
// it left the server and its handler was told. A connection being closed
// always ends, within the write deadline and the close handshake's.
func (c *Conn) Ended() <-chan struct{} { return c.ended }

// QueuedBytes is how many bytes of frames wait in the connection's queue
// for its writer (the frame being written is no longer counted).
func (c *Conn) QueuedBytes() int {
	c.outMu.Lock()
	defer c.outMu.Unlock()
	return c.queuedLen
}

// SetSlowConsumerNotice is the frame written before a connection that went
// past its event limit is closed (the protocol's slow_consumer error).
func (c *Conn) SetSlowConsumerNotice(data []byte, binary bool) {
	c.mu.Lock()
	c.slowNotice = outFrame{data: data, binary: binary}
	c.mu.Unlock()
}

// Send queues an encoded frame (binary or text) for a sender that cannot
// wait: an event, a broadcast. It never blocks. Such frames count against
// the connection's event limit (EventLimit, PreAuthQueueSize before
// authentication): one past it closes the connection as a slow consumer
// and fails with ErrQueueFull.
func (c *Conn) Send(data []byte, binary bool) error {
	return c.enqueue(outFrame{data: data, binary: binary, class: classPush})
}

// SendWait queues an encoded frame for a sender that may wait (an rpc
// answer or call, a resync replay): while the connection's waiting window
// (WaitWindow) is full it waits, woken by the writer when a frame of the
// window leaves the queue, until its frame fits, the connection closes
// (ErrConnClosed) or ctx ends (ctx's error). It never closes the
// connection. written, when set, is the frame's report as in
// SendAndCloseTracked: called exactly once, from the writer with true once
// the frame is written to the socket, or with false when it is not; when
// SendWait fails it has already been called with false. written must only
// signal: it runs on the writer's goroutine.
func (c *Conn) SendWait(ctx context.Context, data []byte, binary bool, written func(ok bool)) error {
	f := outFrame{data: data, binary: binary, class: classWait, written: written}
	for {
		c.outMu.Lock()
		if c.writerGone || c.closing.Load() {
			c.outMu.Unlock()
			f.report(false)
			return ErrConnClosed
		}
		if c.waiting < WaitWindow {
			c.appendLocked(f)
			c.outMu.Unlock()
			return nil
		}
		room := c.room
		c.outMu.Unlock()
		c.waiters.Add(1)
		select {
		case <-room:
			c.waiters.Add(-1)
		case <-ctx.Done():
			c.waiters.Add(-1)
			f.report(false)
			return ctx.Err()
		}
	}
}

// SendTerminal queues a terminal frame. It never blocks and is never
// dropped: terminal frames count against neither the event limit nor the
// waiting window, so terminal output can never make the connection a slow
// consumer. Its sender bounds them, by sending the next frame once the
// last one's written report (as in SendWait) came.
func (c *Conn) SendTerminal(data []byte, binary bool, written func(ok bool)) error {
	return c.enqueue(outFrame{data: data, binary: binary, class: classFree, written: written})
}

// SendAndClose sends a frame and then closes the connection normally, after
// the frames queued before it.
func (c *Conn) SendAndClose(data []byte, binary bool) {
	c.SendAndCloseTracked(data, binary, nil)
}

// SendAndCloseTracked is SendAndClose with a written report (SendWait)
// that covers the frame and the close: true once the close is done after
// the frame was written, false when either is not. The frame and the close
// always fit, behind whatever is queued. On a connection already closing
// (a close, the writer gone, a slow consumer) it only reports false:
// closing it again would drop the frames of the close under way, such as
// another sender's close {revoked}.
func (c *Conn) SendAndCloseTracked(data []byte, binary bool, written func(ok bool)) {
	c.outMu.Lock()
	if c.writerGone || c.closing.Load() {
		c.outMu.Unlock()
		if written != nil {
			written(false)
		}
		return
	}
	c.appendLocked(outFrame{data: data, binary: binary, class: classFree})
	c.closeLocked(outFrame{close: true, closeCode: websocket.StatusNormalClosure, class: classFree, written: written})
	c.outMu.Unlock()
}

// SendFirstAndClose sends frames, in order, and then closes the connection
// normally, ahead of what is queued: the queued frames are dropped
// (reported not written) and the senders waiting for room fail. It is the
// close of a peer that lost its trust (close {revoked}, after the answer
// of the device.unpair that took it away): nothing else the connection
// still owed it is worth the wait, and its close must not wait behind a
// full queue that a client reading slowly takes its time over. Only the
// frame being written when it is called still goes first, within
// writeTimeout. The connection is halted (Halt), even when it was already
// closing. written, when set, is the report of the frames and the close,
// as in SendAndCloseTracked. On a connection already closing it only
// reports false and fails with ErrConnClosed, as SendAndCloseTracked.
func (c *Conn) SendFirstAndClose(binary bool, written func(ok bool), frames ...[]byte) error {
	c.Halt()
	c.outMu.Lock()
	if c.writerGone || c.closing.Load() {
		c.outMu.Unlock()
		if written != nil {
			written(false)
		}
		return ErrConnClosed
	}
	dropped := c.out
	c.out, c.pushed, c.waiting, c.queuedLen = nil, 0, 0, 0
	for _, data := range frames {
		c.appendLocked(outFrame{data: data, binary: binary, class: classFree})
	}
	c.closeLocked(outFrame{close: true, closeCode: websocket.StatusNormalClosure, class: classFree, written: written})
	c.outMu.Unlock()
	for _, f := range dropped {
		f.report(false)
	}
	return nil
}

// Close closes the connection after the frames already queued.
func (c *Conn) Close() {
	c.outMu.Lock()
	defer c.outMu.Unlock()
	if c.writerGone || c.closing.Load() {
		return
	}
	c.closeLocked(outFrame{close: true, closeCode: websocket.StatusNormalClosure, class: classFree})
}

// GoAway closes the connection now with going away (1001) and reason,
// dropping what is queued: what it was admitted with changed (CloseTLS).
func (c *Conn) GoAway(reason string) { c.closeWith(websocket.StatusGoingAway, closeReason(reason)) }

// enqueue queues f without waiting. A connection that is closing, or whose
// writer is gone, refuses it; a pushed frame past the event limit closes
// the connection as a slow consumer. A refused frame is reported not
// written.
func (c *Conn) enqueue(f outFrame) error {
	c.outMu.Lock()
	if c.writerGone || c.closing.Load() {
		c.outMu.Unlock()
		f.report(false)
		return ErrConnClosed
	}
	if f.class == classPush && c.pushed >= c.eventLimit {
		c.outMu.Unlock()
		c.slowConsumer()
		f.report(false)
		return ErrQueueFull
	}
	c.appendLocked(f)
	c.outMu.Unlock()
	return nil
}

// SetBinaryEncoder applies encode to subsequent binary frames on the writer.
// Capture it when queueing so a pending handshake stays in its original form.
// Shared frames must never be modified in place.
func (c *Conn) SetBinaryEncoder(encode func([]byte) []byte) {
	c.outMu.Lock()
	c.encodeBinary = encode
	c.outMu.Unlock()
}

// appendLocked puts f at the end of the queue and wakes the writer. outMu
// is held.
func (c *Conn) appendLocked(f outFrame) {
	if f.binary {
		f.encode = c.encodeBinary
	}
	c.out = append(c.out, f)
	c.queuedLen += len(f.data)
	switch f.class {
	case classPush:
		c.pushed++
	case classWait:
		c.waiting++
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// closeLocked marks the connection closing and puts the close order f
// behind the queued frames. outMu is held.
func (c *Conn) closeLocked(f outFrame) {
	c.closing.Store(true)
	c.appendLocked(f)
	c.signalRoomLocked()
}

// signalRoomLocked wakes the senders waiting for room (SendWait), which
// look at the queue again. outMu is held.
func (c *Conn) signalRoomLocked() {
	close(c.room)
	c.room = make(chan struct{})
}

// markClosing marks the connection closing and wakes the senders waiting
// for room, which then fail. It reports whether it was the first to.
func (c *Conn) markClosing() bool {
	c.outMu.Lock()
	defer c.outMu.Unlock()
	first := !c.closing.Swap(true)
	c.signalRoomLocked()
	return first
}

// closeWith closes now, dropping what is queued.
func (c *Conn) closeWith(code websocket.StatusCode, reason string) {
	c.markClosing()
	go c.ws.Close(code, reason)
}

// SlowConsumer closes the connection as one that went past its event
// limit, as Send does: for a sender that holds the connection's events
// before queuing them (a resync's replay) and counts them against that
// limit.
func (c *Conn) SlowConsumer() { c.slowConsumer() }

// slowConsumer closes a connection that went past its event limit: it
// writes the slow-consumer notice directly (the queue is past its limit)
// and closes with policy violation "slow_consumer". The client reconnects
// and resyncs.
func (c *Conn) slowConsumer() {
	if !c.markClosing() {
		return
	}
	c.srv.log.Warn("slow consumer, closing", "client", c.id, "remote", c.peer.Remote)
	c.mu.Lock()
	notice := c.slowNotice
	c.mu.Unlock()
	go func() {
		// The writer may be stuck on the full socket holding the write
		// lock: give the notice and the close frame a moment, then drop
		// the connection.
		if notice.data != nil {
			typ := websocket.MessageText
			if notice.binary {
				typ = websocket.MessageBinary
			}
			ctx, cancel := context.WithTimeout(c.ctx, time.Second)
			err := c.ws.Write(ctx, typ, notice.data)
			cancel()
			if err != nil {
				c.ws.CloseNow()
				return
			}
		}
		t := time.AfterFunc(2*time.Second, func() { c.ws.CloseNow() })
		c.ws.Close(websocket.StatusPolicyViolation, "slow_consumer")
		t.Stop()
	}()
}

// next takes the first queued frame, if any. A frame of the waiting window
// leaving the queue wakes the senders waiting for room.
func (c *Conn) next() (outFrame, bool) {
	c.outMu.Lock()
	defer c.outMu.Unlock()
	if len(c.out) == 0 {
		return outFrame{}, false
	}
	f := c.out[0]
	c.out[0] = outFrame{}
	c.out = c.out[1:]
	c.queuedLen -= len(f.data)
	switch f.class {
	case classPush:
		c.pushed--
	case classWait:
		c.waiting--
		c.signalRoomLocked()
	}
	return f, true
}

// writeLoop is the connection's only writer. It reports each frame that
// asked for it (outFrame.written) once its write returns, and when it ends,
// for any reason, the frames still queued (writerExit).
func (c *Conn) writeLoop() {
	defer c.writerExit()
	for {
		f, ok := c.next()
		if !ok {
			select {
			case <-c.ctx.Done():
				return
			case <-c.wake:
			}
			continue
		}
		if f.close {
			err := c.ws.Close(f.closeCode, f.closeReason)
			f.report(err == nil)
			return
		}
		if f.encode != nil {
			f.data = f.encode(f.data)
		}
		typ := websocket.MessageText
		if f.binary {
			typ = websocket.MessageBinary
		}
		err := c.writeMessage(typ, f.data)
		if err != nil {
			if c.ctx.Err() == nil {
				c.srv.log.Debug("write failed", "client", c.id, "err", err)
			}
			f.report(false)
			c.ws.CloseNow()
			return
		}
		f.report(true)
	}
}

// A control frame has only five seconds to acquire the WebSocket write
// lock. Yield it between fragments so peer pings can be answered. Only a
// completed fragment renews the write budget, never activity on the reader.
func (c *Conn) writeMessage(typ websocket.MessageType, data []byte) error {
	const chunk = 16 << 10
	if len(data) <= chunk {
		ctx, cancel := context.WithTimeout(c.ctx, writeTimeout)
		defer cancel()
		return c.ws.Write(ctx, typ, data)
	}
	done := make(chan struct{})
	c.mu.Lock()
	c.download = done
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.download = nil
		c.mu.Unlock()
		close(done)
	}()
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	timer := time.AfterFunc(writeTimeout, cancel)
	defer timer.Stop()
	w, err := c.ws.Writer(ctx, typ)
	if err != nil {
		return err
	}
	for len(data) > 0 {
		n, err := w.Write(data[:min(chunk, len(data))])
		if err != nil {
			return err
		}
		data = data[n:]
		timer.Reset(writeTimeout)
	}
	return w.Close()
}

// writerExit marks the connection closed, so that nothing more is queued,
// reports every frame still queued as not written and wakes the senders
// waiting for room, which then fail. It runs when the writer ends, not in
// finish: finish waits for the reader, and the reader may itself be waiting
// on a report (an inline call's AfterAnswer) or for room.
func (c *Conn) writerExit() {
	c.outMu.Lock()
	c.closing.Store(true)
	c.writerGone = true
	left := c.out
	c.out, c.pushed, c.waiting, c.queuedLen = nil, 0, 0, 0
	c.signalRoomLocked()
	c.outMu.Unlock()
	for _, f := range left {
		f.report(false)
	}
	close(c.writerDone)
}

// readLoop reads frames until the connection fails or closes, and hands them
// to the connection's handler while it is not closing nor halted. Once it
// is (its device revoked or unpaired, a close of the engine's, a slow
// consumer) a frame read is dropped: what its client sends then is not
// acted on, a revoked device's calls and terminal input included. The loop
// still reads, for the close handshake.
func (c *Conn) readLoop() {
	for {
		typ, data, err := c.ws.Read(c.ctx)
		if err != nil {
			if st := websocket.CloseStatus(err); st == -1 && c.ctx.Err() == nil && !c.closing.Load() {
				c.srv.log.Debug("read ended", "client", c.id, "err", err)
			}
			return
		}
		if c.closing.Load() || c.halted.Load() {
			continue
		}
		c.received()
		if c.handler != nil {
			c.handler.Frame(data, typ == websocket.MessageBinary)
		}
	}
}

func (c *Conn) received() {
	c.lastReceive.Store(int64(time.Since(c.opened)))
}

func (c *Conn) silence() time.Duration {
	return time.Since(c.opened) - time.Duration(c.lastReceive.Load())
}

// Keep one ping outstanding. If bytes arrived behind it, wait only
// the remaining silence budget from the most recent read.
func (c *Conn) ping(limit time.Duration) error {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	result := make(chan error, 1)
	go func() { result <- c.ws.Ping(c.ctx) }()
	for {
		select {
		case err := <-result:
			return err
		case <-timer.C:
			left := limit - c.silence()
			if left <= 0 {
				return context.DeadlineExceeded
			}
			timer.Reset(left)
		}
	}
}

// A write can succeed into a tunnel buffer long after the peer has left.
// Only traffic from the peer can postpone the next liveness check.
func (c *Conn) startKeepAlive() {
	ka := c.srv.cfg.KeepAlive
	go func() {
		t := time.NewTicker(ka.CheckInterval)
		defer t.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-t.C:
			}
			idle := c.silence()
			if idle < ka.InactivityTimeout {
				continue
			}
			// A ping queued behind a large frame can expire before it
			// reaches the wire. Wait for that bounded write, then recheck.
			c.mu.Lock()
			done := c.download
			c.mu.Unlock()
			if done != nil {
				<-done
			}
			if c.ctx.Err() != nil {
				return
			}
			if c.silence() < ka.InactivityTimeout {
				continue
			}
			err := c.ping(ka.PongTimeout)
			if c.ctx.Err() != nil {
				return
			}
			if err != nil {
				c.srv.log.Info("pong timeout, closing", "client", c.id, "remote", c.peer.Remote)
				c.markClosing()
				c.ws.CloseNow()
				return
			}
			c.received()
		}
	}()
}

// finish runs once the read loop ended: the connection leaves the registry,
// its goroutines stop and its handler is told.
func (c *Conn) finish() {
	c.finishOnce.Do(func() {
		c.markClosing()
		c.srv.unregister(c)
		c.cancel()
		c.ws.CloseNow()
		<-c.writerDone
		c.srv.log.Info("client disconnected", "client", c.id, "transport", c.peer.Kind, "remote", c.peer.Remote)
		if c.handler != nil {
			c.handler.Closed()
		}
		close(c.ended)
	})
}
