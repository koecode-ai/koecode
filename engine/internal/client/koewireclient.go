// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"tailscale.com/types/key"

	"koecode.ai/engine/internal/wire/koewire"
)

// The KoeWire client (../protocol/schema/koewire/README.md §Connection): it reads the engine's
// auth_status, says hello and gets the welcome; then Call
// makes typed rpc calls (checked against koewire.Methods), Next hands on the
// events and streams in order, and Resync asks for what a previous
// connection missed, by seq and boot_id.

// Options say which engine to connect to and how this client presents
// itself.
type Options struct {
	// Socket is the engine's local socket. When set, Engine is ignored.
	Socket string
	// Engine is a paired engine, reached by TCP with mTLS (its FP pinned).
	Engine *Engine
	// Certificate is this client's identity (Config.Identity), for TLS.
	Certificate *tls.Certificate
	// NodeKey is this client's Tailcat node key (Config.NodeKey): with it,
	// an Engine with a Tailcat address is also tried through Tailcat
	// (TailcatDelay); without it, only by its addresses.
	NodeKey key.NodePrivate
	// DERPMapURL is the relay map for the Tailcat dial
	// (DialOptions.DERPMapURL).
	DERPMapURL string
	// Kind goes in hello.client.kind (cli when empty).
	Kind koewire.ClientKind
	// DeviceName goes in hello.client.device_name.
	DeviceName string
	// AppVersion goes in hello.client.app_version.
	AppVersion string
	// Unauthenticated accepts an engine that does not trust this client
	// yet (pairing): the connection then only takes pairing.claim and
	// engine.ping.
	Unauthenticated bool
	// Watch goes in hello.watch: the chats the connection watches; none when nil.
	Watch *koewire.ChatWatch
	// Capabilities go in hello.capabilities: what this client can do beyond KoeWire's base (localhost_tunnel…); none when empty.
	Capabilities []koewire.Capability
	// DeviceCapabilities go in hello.device_capabilities: the device rpcs
	// (x-callee client) this client answers; none when empty.
	DeviceCapabilities []koewire.DeviceCapability
}

// RejectedError is an auth_status that did not authenticate.
type RejectedError struct {
	Reason string
}

func (e *RejectedError) Error() string {
	switch e.Reason {
	case "pairing_required", "unknown_device", "no_certificate":
		return "the engine does not trust this client (" + e.Reason + "): pair again with `koecode client pair`"
	}
	return "the engine refused the connection (" + e.Reason + ")"
}

// CloseError is the close frame the engine ended the connection with.
type CloseError struct {
	Code    koewire.CloseCode
	Message string
}

func (e *CloseError) Error() string {
	return "the engine closed the connection (" + string(e.Code) + "): " + e.Message
}

// Conn is a KoeWire connection to an engine. Call and Send may be used from any
// goroutine; Next from one at a time.
type Conn struct {
	ws *WS
	// Auth is the engine's auth_status.
	Auth *koewire.AuthStatus
	// Welcome is the engine's welcome.
	Welcome *koewire.Welcome
	// Addr is the TCP address that answered ("" on the local socket).
	Addr string

	mu      sync.Mutex
	next    int
	pending map[string]chan *koewire.RPCResult
	queue   []koewire.Frame
	closed  *CloseError
	notify  chan struct{}
	done    chan struct{}
	err     error
	sendMu  sync.Mutex
	stopped bool
}

// Dial connects, reads the engine's auth_status, says hello and waits for
// the welcome. A paired engine is tried by its addresses and, with
// Options.NodeKey, through Tailcat (TailcatDelay): the first connection to
// reach welcome is kept.
func Dial(ctx context.Context, o Options) (*Conn, error) {
	if o.Socket != "" {
		ws, err := DialWS(ctx, DialOptions{Socket: o.Socket})
		if err != nil {
			return nil, fmt.Errorf("cannot reach the engine at %s: %w", o.Socket, err)
		}
		return handshake(ctx, ws, o)
	}
	if o.Engine == nil {
		return nil, errors.New("no engine to connect to")
	}
	return connectEngine(ctx, o.Engine.Addrs(), o.Engine.Tailcat, o.NodeKey,
		DialOptions{Certificate: o.Certificate, FP: o.Engine.FP, DERPMapURL: o.DERPMapURL},
		func(ctx context.Context, ws *WS) (*Conn, error) { return handshake(ctx, ws, o) })
}

// handshake runs auth_status, hello and welcome on a new connection and
// starts its reader.
func handshake(ctx context.Context, ws *WS, o Options) (*Conn, error) {
	fail := func(err error) (*Conn, error) {
		_ = ws.Close()
		return nil, err
	}
	raw, err := ws.Read(ctx)
	if err != nil {
		return fail(fmt.Errorf("no auth_status from the engine: %w", err))
	}
	f, err := koewire.Decode(raw.Data)
	if err != nil {
		return fail(fmt.Errorf("bad auth_status from the engine: %w", err))
	}
	st, ok := f.Msg.(*koewire.AuthStatus)
	if !ok {
		return fail(fmt.Errorf("the engine's first frame is %s, not auth_status", f.Type))
	}
	if st.ProtocolVersion < koewire.ProtocolVersion {
		return fail(fmt.Errorf("the engine speaks protocol %d, this client needs %d", st.ProtocolVersion, koewire.ProtocolVersion))
	}
	// A process of one of the engine's sessions reads session_process (the
	// auth_status goes out before the protocol is known): KoeWire admits it with
	// the session role, which the client methods refuse as unauthorized.
	sessionRole := st.Reason != nil && *st.Reason == koewire.AuthStatusReasonSessionProcess
	if !st.Authenticated && !o.Unauthenticated && !sessionRole {
		reason := ""
		if st.Reason != nil {
			reason = string(*st.Reason)
		}
		return fail(&RejectedError{Reason: reason})
	}
	hello := NewHello(o)
	c := &Conn{ws: ws, Auth: st, pending: map[string]chan *koewire.RPCResult{}, notify: make(chan struct{}, 1), done: make(chan struct{})}
	if err := c.Send(ctx, hello); err != nil {
		return fail(err)
	}
	for {
		raw, err := ws.Read(ctx)
		if err != nil {
			return fail(fmt.Errorf("no welcome from the engine: %w", err))
		}
		f, derr := koewire.Decode(raw.Data)
		switch m := f.Msg.(type) {
		case *koewire.Welcome:
			c.Welcome = m
			go c.readLoop() //nolint:gosec // the read loop lives as long as the connection, not the dial
			return c, nil
		case *koewire.Close:
			return fail(&CloseError{Code: m.Code, Message: m.Message})
		case nil:
			return fail(fmt.Errorf("bad frame from the engine: %w", derr))
		}
	}
}

// NewHello is the KoeWire hello this client sends.
func NewHello(o Options) *koewire.Hello {
	v := o.AppVersion
	if v == "" {
		v = "dev"
	}
	name := o.DeviceName
	if name == "" {
		name = DefaultDeviceName()
	}
	kind := o.Kind
	if kind == "" {
		kind = koewire.ClientKindCLI
	}
	osName := runtime.GOOS
	caps := slices.Clone(o.Capabilities)
	if len(o.DeviceCapabilities) > 0 && !slices.Contains(caps, koewire.CapabilityDeviceRPC) {
		// Serving device rpcs at all is the device_rpc addition.
		caps = append(caps, koewire.CapabilityDeviceRPC)
	}
	return &koewire.Hello{
		ProtocolVersion:    koewire.ProtocolVersion,
		MinProtocolVersion: koewire.MinProtocolVersion,
		Client:             koewire.ClientInfo{Kind: kind, DeviceName: name, AppVersion: v, OSVersion: &osName},
		Capabilities:       caps,
		DeviceCapabilities: o.DeviceCapabilities,
		Watch:              o.Watch,
	}
}

// readLoop hands rpc results to their calls and queues the rest for Next.
func (c *Conn) readLoop() {
	defer func() {
		c.mu.Lock()
		c.stopped = true
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.mu.Unlock()
		close(c.done)
	}()
	for {
		raw, err := c.ws.Read(context.Background())
		if err != nil {
			c.mu.Lock()
			c.err = err
			c.mu.Unlock()
			return
		}
		f, _ := koewire.Decode(raw.Data)
		if f.Msg == nil {
			continue // not a frame: nothing to hand on
		}
		c.mu.Lock()
		switch m := f.Msg.(type) {
		case *koewire.RPCResult:
			if ch, ok := c.pending[m.ID]; ok {
				delete(c.pending, m.ID)
				ch <- m
			}
			c.mu.Unlock()
			continue
		case *koewire.Close:
			c.closed = &CloseError{Code: m.Code, Message: m.Message}
		}
		c.queue = append(c.queue, f)
		c.mu.Unlock()
		select {
		case c.notify <- struct{}{}:
		default:
		}
	}
}

// Send writes a message as MessagePack.
func (c *Conn) Send(ctx context.Context, msg koewire.Message) error {
	data, err := koewire.Encode(koewire.NewFrame(msg))
	if err != nil {
		return err
	}
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	return c.ws.Write(ctx, data, true)
}

// Next is the next event, stream or control frame from the engine (rpc
// results go to their calls).
func (c *Conn) Next(ctx context.Context) (koewire.Frame, error) {
	for {
		c.mu.Lock()
		if len(c.queue) > 0 {
			f := c.queue[0]
			c.queue = c.queue[1:]
			c.mu.Unlock()
			return f, nil
		}
		stopped := c.stopped
		c.mu.Unlock()
		if stopped {
			return koewire.Frame{}, c.Err()
		}
		select {
		case <-c.notify:
		case <-c.done:
		case <-ctx.Done():
			return koewire.Frame{}, ctx.Err()
		}
	}
}

// RPC sends method with params (a generated params map) and waits for its
// rpc_result.
func (c *Conn) RPC(ctx context.Context, method string, params map[string]any) (*koewire.RPCResult, error) {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return nil, c.Err()
	}
	c.next++
	id := "c" + strconv.Itoa(c.next)
	ch := make(chan *koewire.RPCResult, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	if err := c.Send(ctx, &koewire.RPC{ID: id, Method: method, Params: params}); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case res, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("waiting for the answer to %s: %w", method, c.Err())
		}
		return res, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, fmt.Errorf("waiting for the answer to %s: %w", method, ctx.Err())
	}
}

// RoundTrip sends an rpc and waits for its rpc_result: (*Conn).RPC, or a
// test client's.
type RoundTrip func(ctx context.Context, method string, params map[string]any) (*koewire.RPCResult, error)

// Call calls m with params (nil for none) and returns its result. An error
// answer is a *koewire.RPCError.
func Call[P, R any](ctx context.Context, c *Conn, m koewire.RPCMethod[P, R], params *P) (*R, error) {
	return callOver(ctx, c.RPC, m, params)
}

// callOver is Call over any RoundTrip.
func callOver[P, R any](ctx context.Context, rt RoundTrip, m koewire.RPCMethod[P, R], params *P) (*R, error) {
	res, err := rt(ctx, m.Name(), m.NewCall("", params).Params)
	if err != nil {
		return nil, err
	}
	if res.Error != nil {
		return nil, res.Error
	}
	r, err := m.ParseResult(res)
	if err != nil {
		return nil, fmt.Errorf("%s: bad result: %w", m.Name(), err)
	}
	return r, nil
}

// Resync asks for the events after lastSeq of the engine boot bootID (as a
// previous welcome gave them) and returns the frames read until its
// resync_complete: the replayed events, with any live ones among them.
// gap in the answer means the engine cannot replay (it restarted, or the
// events are beyond its buffer): the client reloads its state.
func (c *Conn) Resync(ctx context.Context, lastSeq int64, bootID string) (*koewire.ResyncComplete, []koewire.Frame, error) {
	r := &koewire.Resync{LastSeq: lastSeq}
	if bootID != "" {
		r.BootID = &bootID
	}
	if err := c.Send(ctx, r); err != nil {
		return nil, nil, err
	}
	var frames []koewire.Frame
	for {
		f, err := c.Next(ctx)
		if err != nil {
			return nil, frames, fmt.Errorf("waiting for resync_complete: %w", err)
		}
		if done, ok := f.Msg.(*koewire.ResyncComplete); ok {
			return done, frames, nil
		}
		frames = append(frames, f)
	}
}

// DropEvents forgets the frames queued for Next, for a caller that only
// makes calls.
func (c *Conn) DropEvents() {
	c.mu.Lock()
	c.queue = nil
	c.mu.Unlock()
}

// BootID is the welcome's boot_id ("" when the engine sent none).
func (c *Conn) BootID() string {
	if c.Welcome == nil || c.Welcome.BootID == nil {
		return ""
	}
	return *c.Welcome.BootID
}

// Done is closed when the connection ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err says why the connection ended: the engine's close frame when it sent
// one.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed != nil {
		return c.closed
	}
	if c.err != nil {
		return c.err
	}
	return ErrConnClosed
}

// PeerCertificate is the engine's certificate (DER) as TLS showed it; nil
// on the local socket.
func (c *Conn) PeerCertificate() []byte { return c.ws.PeerCertificate() }

// OwnCertificate is this client's certificate (DER) presented on TLS.
func (c *Conn) OwnCertificate() []byte { return c.ws.OwnCertificate() }

// Close closes the connection.
func (c *Conn) Close() error { return c.ws.Close() }

// dialAny tries each address in turn, the reachable one first (byReach),
// and returns the first connection.
func dialAny(ctx context.Context, addrs []string, base DialOptions) (*WS, string, error) {
	if len(addrs) == 0 {
		return nil, "", errors.New("the engine has no address")
	}
	var errs []string
	var pinErr error
	for _, a := range byReach(ctx, addrs) {
		o := base
		o.Addr = a
		c, err := DialWS(ctx, o)
		if err == nil {
			return c, a, nil
		}
		if errors.Is(err, ErrNoPin) {
			return nil, "", fmt.Errorf("%s: %w", a, err)
		}
		// A stale or forged address says nothing about the next one.
		// Keep the first mismatch for callers if no pinned route works.
		if errors.Is(err, ErrPinMismatch) && pinErr == nil {
			pinErr = fmt.Errorf("%s: %w", a, err)
		}
		errs = append(errs, a+": "+err.Error())
		if ctx.Err() != nil {
			break
		}
	}
	if pinErr != nil {
		return nil, "", pinErr
	}
	return nil, "", errors.New("cannot reach the engine: " + strings.Join(errs, "; "))
}
