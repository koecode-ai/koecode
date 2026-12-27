// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package testclient is a protocol client for tests only: it connects to an
// engine by its local socket or by TLS with a client certificate, checking
// the engine by the SHA-256 of its public key (the `fp` of the pairing
// link), and sends and reads raw frames (Client) or KoeWire ones (KoeWire, in koewire.go).
// It is built on the production client's connection (internal/client).
package testclient

import (
	"context"
	"crypto/tls"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/identity"
)

// Options say how to reach the engine (client.DialOptions). Over TCP the
// engine is checked by FP or PinnedDER; a test that does not care says
// TrustFirst. Header is sent with the WebSocket upgrade (Koe-Client:
// desktop_app, with which the desktop app declares itself); QueueSize is
// 8192 when 0.
type Options = client.DialOptions

// queueSize is how many frames a test client holds unread: more than the
// production client, for the tests that read late.
const queueSize = 8192

// Received is one frame from the engine, as it came.
type Received = client.RawFrame

// Client is a connection to an engine.
type Client struct {
	*client.WS
}

// ErrPinMismatch is returned when the engine's certificate is not the pinned
// one.
var ErrPinMismatch = client.ErrPinMismatch

// ErrClosed is wrapped by what Next returns once the connection is gone;
// Err says how.
var ErrClosed = client.ErrConnClosed

// Dial connects to the engine.
func Dial(ctx context.Context, opts Options) (*Client, error) {
	if opts.QueueSize == 0 {
		opts.QueueSize = queueSize
	}
	ws, err := client.DialWS(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Client{ws}, nil
}

// SendRaw writes bytes as they are, as a binary or a text frame.
func (c *Client) SendRaw(ctx context.Context, data []byte, binary bool) error {
	return c.Write(ctx, data, binary)
}

// Next returns the next frame from the engine.
func (c *Client) Next(ctx context.Context) (Received, error) { return c.Read(ctx) }

// WaitClosed waits until the engine closes the connection and returns its
// close status (-1 when it ended without a close frame).
func (c *Client) WaitClosed(ctx context.Context) (websocket.StatusCode, error) {
	select {
	case <-c.Done():
		return websocket.CloseStatus(c.Err()), nil
	case <-ctx.Done():
		return -1, ctx.Err()
	}
}

// NewCertificate makes a self-signed P-256 client certificate, as the apps
// generate theirs.
func NewCertificate(name string) (tls.Certificate, error) {
	id, err := identity.New(name)
	if err != nil {
		return tls.Certificate{}, err
	}
	return id.TLSCertificate(), nil
}
