// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport

import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

type pipeUpgrade struct {
	*httptest.ResponseRecorder
	socket net.Conn
}

func (p pipeUpgrade) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return p.socket, bufio.NewReadWriter(bufio.NewReader(p.socket), bufio.NewWriter(p.socket)), nil
}

// An unbuffered socket makes each read by the peer observable as write progress.
func keepAlivePipe(t *testing.T) (*Conn, net.Conn) {
	server, peer := net.Pipe()
	t.Cleanup(func() { peer.Close() })
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "AAAAAAAAAAAAAAAAAAAAAA==")
	s := &Server{cfg: Config{KeepAlive: DefaultKeepAlive}, log: slog.New(slog.DiscardHandler)}
	c := newConn(s, "pipe", EventLimit)
	ws, err := c.upgrade(pipeUpgrade{httptest.NewRecorder(), server}, req)
	if err != nil {
		t.Fatal(err)
	}
	c.ws = ws
	go c.writeLoop()
	go func() {
		c.readLoop()
		c.finish()
	}()
	c.startKeepAlive()
	return c, peer
}

func TestPartialMessageWhileWaitingForPong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, peer := keepAlivePipe(t)
		// Read the first ping but withhold its pong.
		if _, err := peer.Read(make([]byte, 128)); err != nil {
			t.Fatal(err)
		}
		// A masked binary frame with an all-zero mask and eight payload bytes.
		if _, err := peer.Write([]byte{0x82, 0x88, 0, 0, 0, 0}); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			time.Sleep(20 * time.Second)
			if _, err := peer.Write([]byte{1}); err != nil {
				t.Fatal("closed while receiving a partial message", err)
			}
		}
		wantSilence(t, c, DefaultKeepAlive.PongTimeout)
	})
}

func TestDownloadDelaysPing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, peer := keepAlivePipe(t)
		if err := c.Send(make([]byte, 2<<20), true); err != nil {
			t.Fatal(err)
		}
		for range 10 {
			time.Sleep(10 * time.Second)
			if _, err := io.CopyN(io.Discard, peer, 64<<10); err != nil {
				t.Fatal("download interrupted", err)
			}
		}
		wantSilence(t, c, writeTimeout)
	})
}

func wantSilence(t *testing.T, c *Conn, limit time.Duration) {
	t.Helper()
	start := time.Now()
	<-c.Ended()
	if elapsed := time.Since(start); elapsed != limit {
		t.Fatalf("closed after %v of silence, want %v", elapsed, limit)
	}
}

func TestInputCannotKeepBlockedDownloadAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, peer := keepAlivePipe(t)
		if err := c.Send(make([]byte, 128<<10), true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Second)
		// Send a masked message without ever draining the download.
		if _, err := peer.Write([]byte{0x82, 0x81, 0, 0, 0, 0, 1}); err != nil {
			t.Fatal(err)
		}
		wantSilence(t, c, writeTimeout-20*time.Second)
	})
}
