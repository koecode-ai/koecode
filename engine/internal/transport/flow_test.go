// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/transport"
)

// stall holds c's writer on a first frame, so that what is sent next stays
// queued until held.Release.
func stall(t *testing.T, held interface {
	Hold()
	Blocked() <-chan struct{}
}, c *transport.Conn) {
	t.Helper()
	held.Hold()
	if err := c.Send([]byte("first"), false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-held.Blocked():
	case <-time.After(10 * time.Second):
		t.Fatal("the writer never wrote")
	}
}

// fillWindow queues a whole waiting window on c without waiting.
func fillWindow(t *testing.T, c *transport.Conn) {
	t.Helper()
	ctx := testutil.Context(t, 10*time.Second)
	for i := range transport.WaitWindow {
		if err := c.SendWait(ctx, fmt.Appendf(nil, "w%d", i), false, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// sendResult is what a SendWait running on its own goroutine returned.
type sendResult struct {
	err     error
	written chan bool
}

// goSendWait runs SendWait(ctx, data) on its own goroutine.
func goSendWait(ctx context.Context, c *transport.Conn, data string) chan sendResult {
	out := make(chan sendResult, 1)
	go func() {
		written, ch := report()
		err := c.SendWait(ctx, []byte(data), false, written)
		out <- sendResult{err: err, written: ch}
	}()
	return out
}

func waitResult(t *testing.T, what string, ch chan sendResult) sendResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: SendWait never returned", what)
		return sendResult{}
	}
}

// readAll reads the client's frames until the connection ends, as strings.
func readAll(ctx context.Context, ws *websocket.Conn) (frames []string, err error) {
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return frames, err
		}
		frames = append(frames, string(data))
	}
}

// A sender that may wait blocks while the waiting window is full, without
// closing the connection, and is woken by the writer once a frame of the
// window is taken: its frame then goes out after the ones before it.
func TestWaitingSendWakesOnRoom(t *testing.T) {
	held, dial := heldServer(t)
	ws, c := dial()
	stall(t, held, c)
	fillWindow(t, c)

	res := goSendWait(testutil.Context(t, 10*time.Second), c, "late")
	testutil.Eventually(t, "the sender waits for room", 10*time.Second, func() bool { return c.Waiters() == 1 })
	select {
	case r := <-res:
		t.Fatalf("SendWait returned %v with the window full", r.err)
	default:
	}
	if c.Closing() {
		t.Fatal("a full waiting window closed the connection")
	}

	held.Release()
	r := waitResult(t, "released", res)
	if r.err != nil {
		t.Fatalf("SendWait after room freed: %v", r.err)
	}
	wantReport(t, "late", r.written, true)
	ctx := testutil.Context(t, 10*time.Second)
	want := []string{"first"}
	for i := range transport.WaitWindow {
		want = append(want, fmt.Sprintf("w%d", i))
	}
	want = append(want, "late")
	for i, w := range want {
		_, data, err := ws.Read(ctx)
		if err != nil || string(data) != w {
			t.Fatalf("frame %d: read %q, %v; want %q", i, data, err, w)
		}
	}
}

// A waiting sender whose context ends returns its context's error, and its
// frame is reported not written and never sent.
func TestWaitingSendReturnsOnContext(t *testing.T) {
	held, dial := heldServer(t)
	_, c := dial()
	stall(t, held, c)
	fillWindow(t, c)

	ctx, cancel := context.WithCancel(t.Context())
	res := goSendWait(ctx, c, "given up")
	testutil.Eventually(t, "the sender waits for room", 10*time.Second, func() bool { return c.Waiters() == 1 })
	cancel()
	r := waitResult(t, "cancelled", res)
	if !errors.Is(r.err, context.Canceled) {
		t.Fatalf("SendWait with its context cancelled: %v", r.err)
	}
	wantReport(t, "given up", r.written, false)
	if c.Waiters() != 0 {
		t.Errorf("%d senders still waiting", c.Waiters())
	}
	if c.Closing() {
		t.Error("a sender giving up closed the connection")
	}
	held.Release()
}

// Every sender waiting for room returns once the connection closes, with
// ErrConnClosed and its frame reported not written.
func TestWaitingSendersReturnOnClose(t *testing.T) {
	held, dial := heldServer(t)
	ws, c := dial()
	stall(t, held, c)
	fillWindow(t, c)

	const n = 8
	results := make([]chan sendResult, n)
	for i := range results {
		results[i] = goSendWait(t.Context(), c, fmt.Sprintf("waiting %d", i))
	}
	testutil.Eventually(t, "every sender waits", 10*time.Second, func() bool { return c.Waiters() == n })

	ws.CloseNow() // the client goes away; the held write fails
	for i, ch := range results {
		r := waitResult(t, fmt.Sprintf("sender %d", i), ch)
		if !errors.Is(r.err, transport.ErrConnClosed) {
			t.Errorf("sender %d: %v, want ErrConnClosed", i, r.err)
		}
		wantReport(t, fmt.Sprintf("sender %d", i), r.written, false)
	}
	if c.Waiters() != 0 {
		t.Errorf("%d senders still waiting after the close", c.Waiters())
	}
	held.Release()
}

// A connection closed by the engine (a close order behind the queue) also
// lets its waiting senders go.
func TestWaitingSendersReturnOnCloseOrder(t *testing.T) {
	held, dial := heldServer(t)
	_, c := dial()
	stall(t, held, c)
	fillWindow(t, c)
	res := goSendWait(t.Context(), c, "waiting")
	testutil.Eventually(t, "the sender waits", 10*time.Second, func() bool { return c.Waiters() == 1 })
	c.Close()
	r := waitResult(t, "closed", res)
	if !errors.Is(r.err, transport.ErrConnClosed) {
		t.Errorf("SendWait on a closing connection: %v", r.err)
	}
	wantReport(t, "waiting", r.written, false)
	held.Release()
}

// Pushed frames (events) still have their limit: one more than it closes
// the connection as a slow consumer. Frames of waiting senders and terminal
// frames do not count against it.
func TestEventLimitClosesAsSlowConsumer(t *testing.T) {
	held, dial := heldServer(t)
	_, c := dial() // unauthenticated: the pre-authentication limit
	stall(t, held, c)
	fillWindow(t, c)
	for i := range 3 * transport.PreAuthQueueSize {
		if err := c.SendTerminal(fmt.Appendf(nil, "t%d", i), false, nil); err != nil {
			t.Fatalf("terminal frame %d: %v", i, err)
		}
	}
	for i := range transport.PreAuthQueueSize {
		if err := c.Send(fmt.Appendf(nil, "e%d", i), false); err != nil {
			t.Fatalf("event %d within the limit: %v", i, err)
		}
	}
	if c.Closing() {
		t.Fatal("the connection closed within its event limit")
	}
	if err := c.Send([]byte("one too many"), false); !errors.Is(err, transport.ErrQueueFull) {
		t.Fatalf("event past the limit: %v, want ErrQueueFull", err)
	}
	if !c.Closing() {
		t.Error("the connection is not closing as a slow consumer")
	}
	held.Release()
	select {
	case <-c.Ended():
	case <-time.After(10 * time.Second):
		t.Fatal("the slow consumer never ended")
	}
}

// Terminal frames are never dropped by the transport, however many are
// queued: the client reads every one of them, in order.
func TestTerminalFramesAreNeverDropped(t *testing.T) {
	held, dial := heldServer(t)
	ws, c := dial()
	stall(t, held, c)
	const n = 4 * transport.EventLimit
	for i := range n {
		if err := c.SendTerminal(fmt.Appendf(nil, "t%d", i), false, nil); err != nil {
			t.Fatalf("terminal frame %d: %v", i, err)
		}
	}
	held.Release()
	ctx := testutil.Context(t, 30*time.Second)
	if _, data, err := ws.Read(ctx); err != nil || string(data) != "first" {
		t.Fatalf("read %q, %v", data, err)
	}
	for i := range n {
		_, data, err := ws.Read(ctx)
		if want := fmt.Sprintf("t%d", i); err != nil || string(data) != want {
			t.Fatalf("terminal frame %d: read %q, %v; want %q", i, data, err, want)
		}
	}
}

// A close order always fits, however full the queue: the frame before it
// and the close follow everything queued, and its report says written.
func TestCloseOrderAlwaysFits(t *testing.T) {
	held, dial := heldServer(t)
	ws, c := dial()
	stall(t, held, c)
	fillWindow(t, c)
	for i := range transport.PreAuthQueueSize {
		if err := c.Send(fmt.Appendf(nil, "e%d", i), false); err != nil {
			t.Fatal(err)
		}
	}
	written, ch := report()
	c.SendAndCloseTracked([]byte("bye"), false, written)
	wantNoReport(t, "held", ch)
	read := make(chan []string, 1)
	go func() {
		frames, _ := readAll(t.Context(), ws)
		read <- frames
	}()
	held.Release()
	wantReport(t, "close", ch, true)
	frames := <-read
	if n := 1 + transport.WaitWindow + transport.PreAuthQueueSize + 1; len(frames) != n || frames[len(frames)-1] != "bye" {
		t.Errorf("client read %d frames ending %q, want %d ending \"bye\"", len(frames), frames[len(frames)-1:], n)
	}
}
