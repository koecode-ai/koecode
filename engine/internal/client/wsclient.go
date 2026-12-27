// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
)

// The WebSocket connection to an engine:
// its address (local socket or host:port), TLS with the engine's
// certificate pinned, and the raw frames. It knows no protocol: Conn
// (koewireclient.go) speaks KoeWire on it, and so does the tests' client
// (internal/testutil/testclient). This is the one place the engine's code
// dials the local socket.
//
// Over TCP the pin is mandatory: an engine is reached only with the SHA-256
// of its public key that its pairing link carried, or that pairing by PIN
// learned. The one exception is pairing by PIN itself (TrustFirst), which
// takes the certificate the engine shows and checks it against the one the
// engine sends in its pairing.pin_confirm result.

// ErrPinMismatch is returned when the engine's certificate is not the pinned
// one.
var ErrPinMismatch = errors.New("the engine's certificate does not match the pinned one")

// ErrNoPin is returned when a TCP dial has no pin to check the engine by.
var ErrNoPin = errors.New("no pinned certificate for the engine: pair with it first")

// ErrConnClosed is what WS.Read returns, wrapped with the cause, once the
// connection is gone.
var ErrConnClosed = errors.New("connection closed")

// defaultQueueSize is how many frames a connection holds unread.
const defaultQueueSize = 1024

// DialOptions say how to reach an engine.
type DialOptions struct {
	// Socket is the engine's local socket; when set, the TCP and TLS
	// options are ignored.
	Socket string
	// Addr is the engine's host:port.
	Addr string
	// Certificate is this client's identity, presented on TLS (none when
	// nil).
	Certificate *tls.Certificate
	// FP is the SHA-256 of the engine's public key (SPKI), in hex.
	FP string
	// PinnedDER is the engine's exact certificate in DER; it is checked
	// instead of FP when set.
	PinnedDER []byte
	// TrustFirst accepts any engine certificate (pairing by PIN, and tests
	// that do not pin); PeerCertificate keeps it. Without it a TCP dial
	// needs FP or PinnedDER (ErrNoPin).
	TrustFirst bool
	// NetDial opens the stream under TLS instead of TCP to Addr (for
	// example Tailcat's tunnel). Nil dials TCP.
	NetDial func(ctx context.Context, network, addr string) (net.Conn, error)
	// DERPMapURL is the relay map of a Tailcat address that carries only
	// its region's id ("" is Tailcat's default): the machine's own
	// (Config.DERPMapURL).
	DERPMapURL string
	// Header is sent with the WebSocket upgrade.
	Header http.Header
	// MaxTLS caps the TLS version offered (0: up to 1.3).
	MaxTLS uint16
	// NoPong stops answering WebSocket pings.
	NoPong bool
	// OnPing is called for each WebSocket ping received.
	OnPing func()
	// Paused leaves the frames unread until Resume.
	Paused bool
	// OnFrame is called with every frame as it came, before it is queued.
	OnFrame func(raw []byte)
	// QueueSize is how many frames are held unread (0: 1024).
	QueueSize int
}

// RawFrame is one frame from the engine, as it came.
type RawFrame struct {
	// Binary says whether it came as a binary (MessagePack) frame.
	Binary bool
	Data   []byte
}

// WS is one WebSocket connection. A goroutine reads it into a queue, so a
// reader that waits with a deadline does not close the connection when the
// deadline passes (the WebSocket library closes it when a Read is
// cancelled).
type WS struct {
	ws      *websocket.Conn
	onFrame func([]byte)
	// peerDER is the engine's certificate as TLS showed it, ownDER the
	// client's own (both nil on the local socket).
	peerDER, ownDER []byte

	frames chan RawFrame
	done   chan struct{}
	cancel context.CancelFunc
	resume chan struct{}
	once   sync.Once
	// onClose runs once after Close (the Tailcat client under a
	// connection through the tunnel).
	onClose     func()
	onCloseOnce sync.Once

	mu  sync.Mutex
	err error
}

// DialWS connects to the engine.
func DialWS(ctx context.Context, o DialOptions) (*WS, error) {
	c := &WS{}
	var (
		url       string
		transport *http.Transport
	)
	if o.Socket != "" {
		path := o.Socket
		url = "ws://koecode/"
		transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return platform.DialLocal(ctx, path)
			},
		}
	} else {
		if o.FP == "" && o.PinnedDER == nil && !o.TrustFirst {
			return nil, ErrNoPin
		}
		var peerMu sync.Mutex
		cfg := &tls.Config{
			MinVersion: tls.VersionTLS12,
			MaxVersion: o.MaxTLS,
			// The pin replaces chain verification: engines have
			// self-signed certificates.
			InsecureSkipVerify: true, //nolint:gosec // VerifyConnection checks the pinned certificate
			// VerifyConnection, not VerifyPeerCertificate: it also runs on
			// a resumed TLS session, so the pin is checked on every
			// connection.
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return ErrPinMismatch
				}
				der := cs.PeerCertificates[0].Raw
				peerMu.Lock()
				c.peerDER = append([]byte(nil), der...)
				peerMu.Unlock()
				return checkPin(der, o)
			},
		}
		if o.Certificate != nil {
			cfg.Certificates = []tls.Certificate{*o.Certificate}
			if len(o.Certificate.Certificate) > 0 {
				c.ownDER = o.Certificate.Certificate[0]
			}
		}
		url = "wss://" + o.Addr + "/"
		transport = &http.Transport{TLSClientConfig: cfg, DialContext: o.NetDial}
	}
	dialOpts := &websocket.DialOptions{HTTPClient: &http.Client{Transport: transport}, HTTPHeader: o.Header}
	if o.NoPong || o.OnPing != nil {
		dialOpts.OnPingReceived = func(context.Context, []byte) bool {
			if o.OnPing != nil {
				o.OnPing()
			}
			return !o.NoPong
		}
	}
	ws, _, err := websocket.Dial(ctx, url, dialOpts)
	if err != nil {
		if errors.Is(err, ErrPinMismatch) {
			return nil, ErrPinMismatch
		}
		return nil, err
	}
	ws.SetReadLimit(koewire.MaxFrameBytes)
	size := o.QueueSize
	if size <= 0 {
		size = defaultQueueSize
	}
	rctx, cancel := context.WithCancel(context.Background())
	c.ws, c.cancel, c.onFrame = ws, cancel, o.OnFrame
	c.frames = make(chan RawFrame, size)
	c.done = make(chan struct{})
	c.resume = make(chan struct{})
	if !o.Paused {
		close(c.resume)
	}
	go c.readLoop(rctx)
	return c, nil
}

// checkPin checks the engine's certificate der against o's pin.
func checkPin(der []byte, o DialOptions) error {
	switch {
	case o.PinnedDER != nil:
		if !bytes.Equal(der, o.PinnedDER) {
			return ErrPinMismatch
		}
	case o.FP != "":
		got, err := identity.FingerprintOfDER(der)
		if err != nil {
			return err
		}
		if !strings.EqualFold(got, o.FP) {
			return ErrPinMismatch
		}
	}
	// Otherwise TrustFirst: DialWS refuses a dial with no pin without it.
	return nil
}

func (c *WS) readLoop(ctx context.Context) {
	defer close(c.done)
	defer close(c.frames)
	select {
	case <-c.resume:
	case <-ctx.Done():
		return
	}
	for {
		typ, data, err := c.ws.Read(ctx)
		if err != nil {
			c.mu.Lock()
			c.err = err
			c.mu.Unlock()
			return
		}
		if c.onFrame != nil {
			c.onFrame(data)
		}
		select {
		case c.frames <- RawFrame{Binary: typ == websocket.MessageBinary, Data: data}:
		case <-ctx.Done():
			return
		}
	}
}

// Read is the next frame. Once the connection is gone it returns an error
// that wraps ErrConnClosed.
func (c *WS) Read(ctx context.Context) (RawFrame, error) {
	select {
	case f, ok := <-c.frames:
		if !ok {
			if err := c.Err(); err != nil {
				return RawFrame{}, fmt.Errorf("%w: %v", ErrConnClosed, err)
			}
			return RawFrame{}, ErrConnClosed
		}
		return f, nil
	case <-ctx.Done():
		return RawFrame{}, ctx.Err()
	}
}

// Write sends one frame, binary (MessagePack) or text (JSON).
func (c *WS) Write(ctx context.Context, data []byte, binary bool) error {
	typ := websocket.MessageText
	if binary {
		typ = websocket.MessageBinary
	}
	return c.ws.Write(ctx, typ, data)
}

// Resume starts reading on a connection dialled with DialOptions.Paused.
func (c *WS) Resume() {
	c.once.Do(func() {
		select {
		case <-c.resume:
		default:
			close(c.resume)
		}
	})
}

// PeerCertificate is the engine's certificate (DER) as TLS showed it; nil
// on the local socket.
func (c *WS) PeerCertificate() []byte { return c.peerDER }

// OwnCertificate is the client certificate (DER) presented on TLS; nil
// without one and on the local socket.
func (c *WS) OwnCertificate() []byte { return c.ownDER }

// Done is closed when the connection ends.
func (c *WS) Done() <-chan struct{} { return c.done }

// Err is why the connection ended (nil while it is open).
func (c *WS) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close closes the connection and waits for the reader.
func (c *WS) Close() error {
	c.Resume()
	err := c.ws.Close(websocket.StatusNormalClosure, "")
	c.cancel()
	<-c.done
	if c.onClose != nil {
		c.onCloseOnce.Do(c.onClose)
	}
	return err
}
