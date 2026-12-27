// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"crypto/tls"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/testutil/testclient"
)

// tunnelKeyServer serves the fixture as the Tailcat tunnel does, every
// connection with one paired device's node key. admits answers whether that
// key is still admitted, given how many times it was asked before.
func tunnelKeyServer(t *testing.T, admits func(asked int32) bool) (*fixture, testclient.Options) {
	t.Helper()
	f := newFixture(t, nil)
	cert, _ := pairedCert(t, f, "phone")
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	go f.srv.Serve(f.srv.WrapTunnel(raw, func(net.Addr) string { return "nodekey:phone" },
		func(string) bool { return true }, func(string) bool { return admits(asked.Add(1) - 1) }))
	return f, testclient.Options{Addr: raw.Addr().String(), Certificate: &cert, FP: f.id.FingerprintHex()}
}

// A tunnel outlives its node key's admission, until the connections in it
// got their close: a connection of the key goes no further from then on,
// wherever it was. A new one gets no TLS, one waiting with its handshake
// done gets no answer to its request, and one whose upgrade was under way is
// closed before anything it sends is acted on.
func TestTunnelKeyNoLongerAdmitted(t *testing.T) {
	t.Run("new connection", func(t *testing.T) {
		_, opts := tunnelKeyServer(t, func(int32) bool { return false })
		c, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", opts.Addr, &tls.Config{InsecureSkipVerify: true})
		if err == nil {
			c.Close()
			t.Fatal("a TLS handshake with a key no longer admitted")
		}
	})
	t.Run("handshake done", func(t *testing.T) {
		var gone atomic.Bool
		_, opts := tunnelKeyServer(t, func(int32) bool { return !gone.Load() })
		c, err := tls.Dial("tcp", opts.Addr, &tls.Config{InsecureSkipVerify: true, Certificates: []tls.Certificate{*opts.Certificate}})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		gone.Store(true)
		if _, err := io.WriteString(c, "GET / HTTP/1.1\r\nHost: engine\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		if b, err := io.ReadAll(c); len(b) > 0 || err != nil {
			t.Fatalf("answered %q, %v; want the connection closed", b, err)
		}
	})
	t.Run("upgrade under way", func(t *testing.T) {
		// Admitted when accepted and when it asks for the upgrade.
		f, opts := tunnelKeyServer(t, func(asked int32) bool { return asked < 2 })
		c, err := testclient.Dial(ctxT(t), opts)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		// The device is still paired (it may have replaced its key): going
		// away, which tells it to reconnect, never revoked.
		if code, err := c.WaitClosed(ctxT(t)); err != nil || code != websocket.StatusGoingAway {
			t.Fatalf("close %v, %v; want going away", code, err)
		}
		eventually(t, "the connection gone from the server", func() bool { return len(f.srv.Conns()) == 0 })
	})
}
