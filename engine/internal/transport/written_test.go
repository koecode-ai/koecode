// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport_test

import (
	"net"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/heldnet"
	"koecode.ai/engine/internal/transport"
)

// opener hands out the connections it opens and lets them read in peace.
type opener struct{ conns chan *transport.Conn }

func (o *opener) Open(c *transport.Conn) transport.ConnHandler {
	o.conns <- c
	return quiet{}
}

type quiet struct{}

func (quiet) Frame([]byte, bool) {}
func (quiet) Closed()            {}

// heldServer serves plain TCP (unauthenticated connections) on a listener
// whose writes the test can hold; dial opens a client and is its
// connection on the server.
func heldServer(t *testing.T) (held *heldnet.Listener, dial func() (*websocket.Conn, *transport.Conn)) {
	t.Helper()
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "test-engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	o := &opener{conns: make(chan *transport.Conn, 4)}
	srv, err := transport.New(transport.Config{Identity: id, Devices: devices, Handler: o})
	if err != nil {
		t.Fatal(err)
	}
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	held = heldnet.Wrap(inner)
	go srv.Serve(held)
	t.Cleanup(func() { srv.Close() })
	dial = func() (*websocket.Conn, *transport.Conn) {
		t.Helper()
		ws, _, err := websocket.Dial(testutil.Context(t, 10*time.Second), "ws://"+inner.Addr().String()+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.CloseNow() })
		select {
		case c := <-o.conns:
			return ws, c
		case <-time.After(10 * time.Second):
			t.Fatal("no connection opened")
			return nil, nil
		}
	}
	return held, dial
}

// report is a written callback that hands its report to the test.
func report() (func(bool), chan bool) {
	ch := make(chan bool, 1)
	return func(ok bool) { ch <- ok }, ch
}

func wantReport(t *testing.T, what string, ch chan bool, want bool) {
	t.Helper()
	select {
	case ok := <-ch:
		if ok != want {
			t.Fatalf("%s: written %v, want %v", what, ok, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: no written report", what)
	}
}

func wantNoReport(t *testing.T, what string, ch chan bool) {
	t.Helper()
	select {
	case ok := <-ch:
		t.Fatalf("%s: reported written %v while the writer is held", what, ok)
	default:
	}
}

// The written report comes from the writer once the frame is on the
// socket: not while the write is held, and right after it is released.
func TestWrittenReportComesAfterTheWrite(t *testing.T) {
	held, dial := heldServer(t)
	ws, c := dial()
	held.Hold()
	written, ch := report()
	if err := c.SendWait(t.Context(), []byte("answer"), false, written); err != nil {
		t.Fatal(err)
	}
	select {
	case <-held.Blocked():
	case <-time.After(10 * time.Second):
		t.Fatal("the writer never wrote")
	}
	// The write is held: the frame is queued and taken, not written.
	wantNoReport(t, "held", ch)
	held.Release()
	wantReport(t, "released", ch, true)
	_, data, err := ws.Read(testutil.Context(t, 10*time.Second))
	if err != nil || string(data) != "answer" {
		t.Fatalf("client read %q, %v", data, err)
	}
}

// A connection that ends with frames still queued reports each of them as
// not written, once; a frame sent after that is reported not written at
// once and fails.
func TestWriterExitReportsQueuedFramesNotWritten(t *testing.T) {
	held, dial := heldServer(t)
	ws, c := dial()
	held.Hold()
	first, firstCh := report()
	second, secondCh := report()
	if err := c.SendWait(t.Context(), []byte("first"), false, first); err != nil {
		t.Fatal(err)
	}
	if err := c.SendWait(t.Context(), []byte("second"), false, second); err != nil {
		t.Fatal(err)
	}
	<-held.Blocked()
	wantNoReport(t, "first", firstCh)
	wantNoReport(t, "second", secondCh)
	// The client goes away: the reader ends, the held write fails.
	ws.CloseNow()
	wantReport(t, "first", firstCh, false)
	wantReport(t, "second", secondCh, false)
	<-c.Context().Done()
	late, lateCh := report()
	if err := c.SendWait(t.Context(), []byte("late"), false, late); err == nil {
		t.Error("a send on a closed connection did not fail")
	}
	wantReport(t, "late", lateCh, false)
	held.Release()
}

// A close order's report covers the frame before it and the close: it
// comes once the close is done.
func TestSendAndCloseReportsAfterTheClose(t *testing.T) {
	held, dial := heldServer(t)
	ws, c := dial()
	go func() { // the client reads until the close, as one should
		for {
			if _, _, err := ws.Read(t.Context()); err != nil {
				return
			}
		}
	}()
	held.Hold()
	written, ch := report()
	c.SendAndCloseTracked([]byte("bye"), false, written)
	<-held.Blocked()
	wantNoReport(t, "held", ch)
	held.Release()
	wantReport(t, "closed", ch, true)
	if !c.Closing() {
		t.Error("the connection is not closing after its close order")
	}
}
