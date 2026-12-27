// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package loopback

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/platform"
)

// The tunnels: a paired device's TLS connection, after its CONNECT,
// becomes a stream of bytes with one admitted port of this computer's
// loopback (../protocol/schema/koewire/README.md, «Loopback tunnel»). Tunnels is their one
// registry: who may open one is the caller's to say (authorized), and
// everything else is here, the request's checks, the caps, the rate, the
// admission rule, the dial, the copy of the bytes, the idle close, the
// close of a device's tunnels and of all of them, and the log.

const (
	// MaxTunnelsPerDevice is how many tunnels one device may have open at
	// once, and MaxTunnels how many all devices together: one more is
	// answered 503. Both stay below the transport's caps (MaxTCPConns,
	// the Tailcat tunnel's MaxTunnelConns), so tunnels never keep a
	// device's KoeWire connection out.
	MaxTunnelsPerDevice = 32
	MaxTunnels          = 64
	// MaxOpensPerWindow is how many CONNECTs one device may make in
	// OpenWindow once it is authorized, refused ones included (a sweep of
	// ports is one per port): one more is answered 429.
	MaxOpensPerWindow = 120
	OpenWindow        = time.Minute
	// MaxRequestBytes bounds a CONNECT request, its line and headers: a
	// larger one is answered 431.
	MaxRequestBytes = 4 << 10
	// DialTimeout is how long each family (::1, then 127.0.0.1) has to
	// answer the dial; when none does, 502.
	DialTimeout = 3 * time.Second
	// IdleTimeout closes a tunnel with no byte in either direction for
	// that long. There is no cap on a tunnel's bytes: they are counted.
	IdleTimeout = 10 * time.Minute
	// OfflineGrace is how long a device's tunnels outlive its last KoeWire
	// connection with the capability (Offline): it closes them unless the
	// device is back (Online) first.
	OfflineGrace = 60 * time.Second
	// answerTimeout bounds the write of an answer to a CONNECT.
	answerTimeout = 10 * time.Second
	// copyBuffer is the size of each direction's buffer.
	copyBuffer = 32 << 10
)

// Why a tunnel is refused or closed, for the log.
const (
	whyUnauthorized = "unauthorized"
	whyTooLarge     = "request_too_large"
	whyMalformed    = "malformed"
	whyNotLoopback  = "not_loopback"
	whyRate         = "rate"
	whyDeviceCap    = "device_cap"
	whyTotalCap     = "total_cap"
	whyNoAnswer     = "no_answer"
	whyClosed       = "closed"
	whyIdle         = "idle"
	// WhyRevoked, WhyIdentity and WhyStopping are the reasons a caller
	// gives CloseDevice and CloseAll.
	WhyRevoked  = "revoked"
	WhyIdentity = "identity_changed"
	WhyStopping = "stopping"
	whyOffline  = "offline"
)

// TunnelsConfig sets up Tunnels.
type TunnelsConfig struct {
	// Listeners is the admission rule's read of the listening sockets
	// (required).
	Listeners *Listeners
	// Dial dials a port of loopback, always an IP literal ("[::1]:p" on
	// tcp6, "127.0.0.1:p" on tcp4); net.Dialer's when nil.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// Now is the clock of the rate's window (time.Now when nil).
	Now func() time.Time
	// DialTimeout, IdleTimeout and OfflineGrace replace the constants
	// when set (tests).
	DialTimeout  time.Duration
	IdleTimeout  time.Duration
	OfflineGrace time.Duration
	// Logger (discarded when nil). It never receives a tunnel's bytes.
	Logger *slog.Logger
}

// Request is one CONNECT of a trusted device, its connection taken over
// from the HTTP server.
type Request struct {
	// Device is the id of the device whose certificate the connection
	// presented.
	Device string
	// Conn is the connection, with no deadline; Reader reads it, with what
	// the HTTP server already read past the request.
	Conn   net.Conn
	Reader *bufio.Reader
	// HTTP is the request as read.
	HTTP *http.Request
	// Remote is the client's address, for the log.
	Remote string
}

// Tunnels is the engine's one registry of loopback tunnels.
type Tunnels struct {
	listeners *Listeners
	dial      func(ctx context.Context, network, address string) (net.Conn, error)
	now       func() time.Time
	dialFor   time.Duration
	idle      time.Duration
	grace     time.Duration
	log       *slog.Logger

	mu       sync.Mutex
	closed   bool
	byDevice map[string]map[*tunnel]struct{}
	// open counts the tunnels past the caps (opening or open), in all and
	// by device.
	open         int
	openByDevice map[string]int
	// opens are the times of each device's CONNECTs within OpenWindow.
	opens map[string][]time.Time
	// offline are the grace timers of the devices with no KoeWire connection.
	offline map[string]*time.Timer
}

// NewTunnels returns an empty registry.
func NewTunnels(cfg TunnelsConfig) *Tunnels {
	t := &Tunnels{
		listeners:    cfg.Listeners,
		dial:         cfg.Dial,
		now:          cfg.Now,
		dialFor:      cfg.DialTimeout,
		idle:         cfg.IdleTimeout,
		grace:        cfg.OfflineGrace,
		log:          cfg.Logger,
		byDevice:     map[string]map[*tunnel]struct{}{},
		openByDevice: map[string]int{},
		opens:        map[string][]time.Time{},
		offline:      map[string]*time.Timer{},
	}
	if t.dial == nil {
		var d net.Dialer
		t.dial = d.DialContext
	}
	if t.now == nil {
		t.now = time.Now
	}
	if t.dialFor <= 0 {
		t.dialFor = DialTimeout
	}
	if t.idle <= 0 {
		t.idle = IdleTimeout
	}
	if t.grace <= 0 {
		t.grace = OfflineGrace
	}
	if t.log == nil {
		t.log = slog.New(slog.DiscardHandler)
	}
	return t
}

// tunnel is one CONNECT, from its arrival to its close.
type tunnel struct {
	device string
	client net.Conn
	ctx    context.Context
	cancel context.CancelFunc

	// counted: it is on the caps' count.
	counted bool

	mu       sync.Mutex
	upstream net.Conn
	killed   string // why it was closed from outside, "" while not

	last atomic.Int64 // unix nanos of the last byte either way
}

// kill closes the tunnel from outside (revoked, idle, the engine
// stopping): both connections at once, without waiting on a TLS close
// alert. It reports whether it was the first to.
func (t *tunnel) kill(why string) bool {
	t.mu.Lock()
	if t.killed != "" {
		t.mu.Unlock()
		return false
	}
	t.killed = why
	up := t.upstream
	t.mu.Unlock()
	t.cancel()
	forceClose(t.client)
	if up != nil {
		_ = up.Close()
	}
	return true
}

// killedWhy is why the tunnel was closed from outside, "" when it was not.
func (t *tunnel) killedWhy() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.killed
}

// setUpstream records the dialled connection; false when the tunnel was
// killed meanwhile (the connection is then closed).
func (t *tunnel) setUpstream(c net.Conn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.killed != "" {
		_ = c.Close()
		return false
	}
	t.upstream = c
	return true
}

// forceClose closes c and, under a TLS connection, the connection it runs
// on: a peer that does not read cannot hold the close.
func forceClose(c net.Conn) {
	if nc, ok := c.(interface{ NetConn() net.Conn }); ok {
		_ = nc.NetConn().Close()
	}
	_ = c.Close()
}

// Serve runs one CONNECT until its tunnel ends; it closes req.Conn.
// authorized says whether the device may have tunnels now; it is asked
// once the CONNECT is on the registry, so a CloseDevice that runs after
// the device lost that right cannot miss it. An unauthorized CONNECT is
// closed without an answer.
func (ts *Tunnels) Serve(req Request, authorized func() bool) {
	ctx, cancel := context.WithCancel(context.Background())
	t := &tunnel{device: req.Device, client: req.Conn, ctx: ctx, cancel: cancel}
	defer cancel()
	t.last.Store(time.Now().UnixNano())
	if !ts.add(t) {
		ts.refused(req, 0, whyClosed)
		t.kill(whyClosed)
		return
	}
	defer ts.remove(t)

	if !authorized() {
		ts.refused(req, 0, whyUnauthorized)
		ts.drop(t, whyUnauthorized)
		return
	}
	if !ts.rate(req.Device) {
		ts.answer(t, req, 0, http.StatusTooManyRequests, whyRate)
		return
	}
	if requestBytes(req.HTTP) > MaxRequestBytes {
		ts.answer(t, req, 0, http.StatusRequestHeaderFieldsTooLarge, whyTooLarge)
		return
	}
	port, err := checkRequest(req.HTTP)
	if err != nil {
		code, why := http.StatusBadRequest, whyMalformed
		if errors.Is(err, ErrNotLoopback) {
			code, why = http.StatusForbidden, whyNotLoopback
		}
		ts.answer(t, req, 0, code, why)
		return
	}
	if why := ts.count(t); why != "" {
		ts.answer(t, req, port, http.StatusServiceUnavailable, why)
		return
	}
	fams, reason := ts.listeners.AdmitPort(port)
	if len(fams) == 0 {
		ts.answer(t, req, port, http.StatusForbidden, string(reason))
		return
	}
	up, fam := ts.dialPort(t, port, fams)
	if up == nil {
		if why := t.killedWhy(); why != "" {
			ts.refused(req, port, why)
			return
		}
		ts.answer(t, req, port, http.StatusBadGateway, whyNoAnswer)
		return
	}
	if !t.setUpstream(up) {
		ts.refused(req, port, t.killedWhy())
		return
	}
	if !writeDeadline(req.Conn, "HTTP/1.1 200 OK\r\n\r\n") {
		ts.drop(t, whyClosed)
		ts.refused(req, port, whyClosed)
		return
	}
	opened := time.Now()
	toServer, toDevice := ts.pipe(t, req.Reader, up)
	why := t.killedWhy()
	if why == "" {
		why = whyClosed
	}
	ts.log.Info("loopback tunnel closed", "device", req.Device, "remote", req.Remote, "port", port, "family", fam.String(),
		"bytes_to_server", toServer, "bytes_to_device", toDevice, "duration", time.Since(opened).Round(time.Millisecond), "why", why)
}

// refused logs a refused CONNECT: the device, the port when known, and
// why. Never its contents.
func (ts *Tunnels) refused(req Request, port int, why string) {
	args := []any{"device", req.Device, "remote", req.Remote, "why", why}
	if port > 0 {
		args = append(args, "port", port)
	}
	ts.log.Info("loopback tunnel refused", args...)
}

// answer refuses a CONNECT with code, logs it and closes the connection.
// The tunnel leaves the registry before the answer goes.
func (ts *Tunnels) answer(t *tunnel, req Request, port, code int, why string) {
	ts.refused(req, port, why)
	ts.remove(t)
	writeDeadline(req.Conn, fmt.Sprintf("HTTP/1.1 %d %s\r\nConnection: close\r\nContent-Length: 0\r\n\r\n", code, http.StatusText(code)))
	t.kill(why)
}

// drop takes a refused tunnel off the registry, then closes its
// connection: a client that sees the close finds it gone from Open.
func (ts *Tunnels) drop(t *tunnel, why string) {
	ts.remove(t)
	t.kill(why)
}

// writeDeadline writes s to c within answerTimeout.
func writeDeadline(c net.Conn, s string) bool {
	_ = c.SetWriteDeadline(time.Now().Add(answerTimeout))
	_, err := io.WriteString(c, s)
	_ = c.SetWriteDeadline(time.Time{})
	return err == nil
}

// requestBytes is the size of r's request line and headers as sent.
func requestBytes(r *http.Request) int {
	n := len(r.Method) + 1 + len(r.RequestURI) + 1 + len(r.Proto) + 2
	if r.Host != "" {
		n += len("Host: ") + len(r.Host) + 2
	}
	for k, vs := range r.Header {
		for _, v := range vs {
			n += len(k) + 2 + len(v) + 2
		}
	}
	return n + 2
}

// checkRequest checks r is a CONNECT to a loopback literal in HTTP/1.1
// with no body, and returns its port: ErrMalformed or ErrNotLoopback when
// it is not.
func checkRequest(r *http.Request) (int, error) {
	if r.Method != http.MethodConnect || r.ProtoMajor != 1 || r.ProtoMinor != 1 ||
		r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		return 0, ErrMalformed
	}
	return ParseTarget(r.RequestURI)
}

// add puts t on the registry; false once it is closed.
func (ts *Tunnels) add(t *tunnel) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed {
		return false
	}
	set := ts.byDevice[t.device]
	if set == nil {
		set = map[*tunnel]struct{}{}
		ts.byDevice[t.device] = set
	}
	set[t] = struct{}{}
	return true
}

// remove takes t off the registry and its caps.
func (ts *Tunnels) remove(t *tunnel) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.dropLocked(t)
}

func (ts *Tunnels) dropLocked(t *tunnel) {
	if set := ts.byDevice[t.device]; set != nil {
		if _, ok := set[t]; ok {
			delete(set, t)
			if len(set) == 0 {
				delete(ts.byDevice, t.device)
			}
		}
	}
	if t.counted {
		t.counted = false
		ts.open--
		if ts.openByDevice[t.device]--; ts.openByDevice[t.device] <= 0 {
			delete(ts.openByDevice, t.device)
		}
	}
}

// rate counts one CONNECT of device in its window: false when it already
// made MaxOpensPerWindow in the last OpenWindow.
func (ts *Tunnels) rate(device string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	now := ts.now()
	times := ts.opens[device]
	keep := 0
	for _, at := range times {
		if now.Sub(at) < OpenWindow {
			times[keep] = at
			keep++
		}
	}
	times = times[:keep]
	if len(times) >= MaxOpensPerWindow {
		ts.opens[device] = times
		return false
	}
	ts.opens[device] = append(times, now)
	return true
}

// count puts t on the caps' count; it returns why not when a cap is
// reached (or t was killed meanwhile).
func (ts *Tunnels) count(t *tunnel) string {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	switch {
	case ts.closed || t.ctx.Err() != nil:
		return whyClosed
	case ts.openByDevice[t.device] >= MaxTunnelsPerDevice:
		return whyDeviceCap
	case ts.open >= MaxTunnels:
		return whyTotalCap
	}
	t.counted = true
	ts.open++
	ts.openByDevice[t.device]++
	return ""
}

// dialPort dials port on each admitted family in turn, never by a name,
// each within the dial timeout; nil when none answers.
func (ts *Tunnels) dialPort(t *tunnel, port int, fams []platform.SocketFamily) (net.Conn, platform.SocketFamily) {
	for _, f := range fams {
		network, addr := "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
		if f == platform.FamilyV6 {
			network, addr = "tcp6", net.JoinHostPort("::1", strconv.Itoa(port))
		}
		ctx, cancel := context.WithTimeout(t.ctx, ts.dialFor)
		c, err := ts.dial(ctx, network, addr)
		cancel()
		if err == nil {
			return c, f
		}
		if t.ctx.Err() != nil {
			break
		}
	}
	return nil, 0
}

// pipe copies bytes both ways until both are done, or the tunnel is
// killed, and closes both connections. It returns how many went each
// way. Each side's end of stream is passed on as a half close, so a peer
// that finished sending still gets the answer.
func (ts *Tunnels) pipe(t *tunnel, client io.Reader, up net.Conn) (toServer, toDevice int64) {
	watch := ts.watchIdle(t)
	defer watch.Stop()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		toServer = ts.copyHalf(t, up, client)
	}()
	go func() {
		defer wg.Done()
		toDevice = ts.copyHalf(t, t.client, up)
	}()
	wg.Wait()
	_ = up.Close()
	_ = t.client.Close()
	return toServer, toDevice
}

// copyHalf copies src to dst, marking the tunnel active on every read.
// At src's end it half-closes dst; on any failure it kills the tunnel.
func (ts *Tunnels) copyHalf(t *tunnel, dst net.Conn, src io.Reader) int64 {
	buf := make([]byte, copyBuffer)
	var n int64
	for {
		r, err := src.Read(buf)
		if r > 0 {
			t.last.Store(time.Now().UnixNano())
			w, werr := dst.Write(buf[:r])
			n += int64(w)
			if werr != nil {
				t.kill(whyClosed)
				return n
			}
		}
		if err == io.EOF {
			if cw, ok := dst.(interface{ CloseWrite() error }); !ok || cw.CloseWrite() != nil {
				t.kill(whyClosed)
			}
			return n
		}
		if err != nil {
			t.kill(whyClosed)
			return n
		}
	}
}

// watchIdle kills t once no byte went either way for the idle timeout.
func (ts *Tunnels) watchIdle(t *tunnel) *time.Timer {
	var timer *time.Timer
	var mu sync.Mutex
	check := func() {
		if t.ctx.Err() != nil {
			return
		}
		quiet := time.Since(time.Unix(0, t.last.Load()))
		if quiet >= ts.idle {
			t.kill(whyIdle)
			return
		}
		mu.Lock()
		timer.Reset(ts.idle - quiet)
		mu.Unlock()
	}
	mu.Lock()
	timer = time.AfterFunc(ts.idle, check)
	mu.Unlock()
	return timer
}

// Online tells the registry device has a KoeWire connection with the capability
// again: its grace, if any, is over and its tunnels stay.
func (ts *Tunnels) Online(device string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if tm := ts.offline[device]; tm != nil {
		tm.Stop()
		delete(ts.offline, device)
	}
}

// Offline tells the registry device's last KoeWire connection with the
// capability closed: its tunnels are closed after the grace unless Online
// comes first.
func (ts *Tunnels) Offline(device string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed || ts.offline[device] != nil {
		return
	}
	var tm *time.Timer
	tm = time.AfterFunc(ts.grace, func() {
		ts.mu.Lock()
		mine := ts.offline[device] == tm
		if mine {
			delete(ts.offline, device)
		}
		ts.mu.Unlock()
		if mine {
			if n := ts.CloseDevice(device, whyOffline); n > 0 {
				ts.log.Info("loopback tunnels of a device without a KoeWire connection closed", "device", device, "tunnels", n)
			}
		}
	})
	ts.offline[device] = tm
}

// CloseDevice closes every tunnel of device, at once, and returns how
// many there were: when it returns, none of them is open.
func (ts *Tunnels) CloseDevice(device, why string) int {
	ts.mu.Lock()
	var kill []*tunnel
	for t := range ts.byDevice[device] {
		kill = append(kill, t)
		ts.dropLocked(t)
	}
	ts.mu.Unlock()
	for _, t := range kill {
		t.kill(why)
	}
	return len(kill)
}

// CloseAll closes every tunnel, at once, and returns how many there were.
func (ts *Tunnels) CloseAll(why string) int {
	ts.mu.Lock()
	var kill []*tunnel
	for _, set := range ts.byDevice {
		for t := range set {
			kill = append(kill, t)
		}
	}
	for _, t := range kill {
		ts.dropLocked(t)
	}
	ts.mu.Unlock()
	for _, t := range kill {
		t.kill(why)
	}
	return len(kill)
}

// Close closes every tunnel and refuses the ones that come after: the
// engine is stopping.
func (ts *Tunnels) Close() {
	ts.mu.Lock()
	ts.closed = true
	for d, tm := range ts.offline {
		tm.Stop()
		delete(ts.offline, d)
	}
	ts.mu.Unlock()
	ts.CloseAll(WhyStopping)
}

// Open is how many CONNECTs of device are on the registry (opening or
// open); with device "", of all devices.
func (ts *Tunnels) Open(device string) int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if device != "" {
		return len(ts.byDevice[device])
	}
	n := 0
	for _, set := range ts.byDevice {
		n += len(set)
	}
	return n
}
