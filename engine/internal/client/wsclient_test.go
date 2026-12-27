// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestDialChecksThePin: the client takes an engine only with the pinned
// certificate, on every connection, a resumed TLS session included
// (VerifyConnection).
func TestDialChecksThePin(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		<-r.Context().Done()
		_ = ws.CloseNow()
	}))
	srv.StartTLS()
	t.Cleanup(srv.Close)
	addr := strings.TrimPrefix(srv.URL, "https://")
	fp, err := identity.FingerprintOfDER(srv.Certificate().Raw)
	if err != nil {
		t.Fatal(err)
	}
	dialWith := func(o DialOptions) (*WS, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		o.Addr = addr
		c, err := DialWS(ctx, o)
		if err == nil {
			t.Cleanup(func() { _ = c.ws.CloseNow() })
		}
		return c, err
	}
	dial := func(fp string) error {
		_, err := dialWith(DialOptions{FP: fp})
		return err
	}
	if err := dial(strings.Repeat("ab", 32)); !errors.Is(err, ErrPinMismatch) {
		t.Fatalf("another fingerprint: %v, want ErrPinMismatch", err)
	}
	for i := range 2 {
		if err := dial(fp); err != nil {
			t.Fatalf("the pinned fingerprint, connection %d: %v", i+1, err)
		}
	}

	// No pin at all is refused before dialling; TrustFirst takes any
	// certificate and keeps it.
	if err := dial(""); !errors.Is(err, ErrNoPin) {
		t.Fatalf("no pin: %v, want ErrNoPin", err)
	}
	c, err := dialWith(DialOptions{TrustFirst: true})
	if err != nil || !bytes.Equal(c.PeerCertificate(), srv.Certificate().Raw) || c.OwnCertificate() != nil {
		t.Fatalf("TrustFirst: %v, peer %x, own %x", err, c.PeerCertificate(), c.OwnCertificate())
	}

	// The exact certificate pinned instead of the fingerprint.
	if _, err := dialWith(DialOptions{PinnedDER: srv.Certificate().Raw}); err != nil {
		t.Fatalf("the pinned certificate: %v", err)
	}
	if _, err := dialWith(DialOptions{PinnedDER: []byte("another"), FP: fp}); !errors.Is(err, ErrPinMismatch) {
		t.Fatalf("another certificate pinned: %v, want ErrPinMismatch", err)
	}
}

// A paused connection reads nothing until Resume; OnFrame sees every frame
// as it came, and the frame keeps its kind.
func TestPausedConnectionAndOnFrame(t *testing.T) {
	sock := filepath.Join(testutil.SocketDir(t), "s")
	l, _, err := platform.ListenLocal(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			ctx := r.Context()
			_ = ws.Write(ctx, websocket.MessageText, []byte("one"))
			_ = ws.Write(ctx, websocket.MessageBinary, []byte("two"))
			<-ctx.Done()
			_ = ws.CloseNow()
		}))
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var seen atomic.Int32
	c, err := DialWS(ctx, DialOptions{Socket: sock, Paused: true, QueueSize: 1, OnFrame: func([]byte) { seen.Add(1) }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	short, done := context.WithTimeout(ctx, 100*time.Millisecond)
	defer done()
	if f, err := c.Read(short); !errors.Is(err, context.DeadlineExceeded) || seen.Load() != 0 {
		t.Fatalf("a paused connection read %+v, %v (%d frames seen)", f, err, seen.Load())
	}
	c.Resume()
	if f, err := c.Read(ctx); err != nil || f.Binary || string(f.Data) != "one" {
		t.Fatalf("first frame %+v, %v", f, err)
	}
	if f, err := c.Read(ctx); err != nil || !f.Binary || string(f.Data) != "two" || seen.Load() != 2 {
		t.Fatalf("second frame %+v, %v (%d frames seen)", f, err, seen.Load())
	}
}

// The client reads frames up to welcome.max_frame_bytes and refuses a
// larger one, as the engine does.
func TestReadIsBoundedByMaxFrameBytes(t *testing.T) {
	sock := filepath.Join(testutil.SocketDir(t), "s")
	l, _, err := platform.ListenLocal(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			ctx := r.Context()
			_ = ws.Write(ctx, websocket.MessageBinary, make([]byte, koewire.MaxFrameBytes))
			_ = ws.Write(ctx, websocket.MessageBinary, make([]byte, koewire.MaxFrameBytes+1))
			<-ctx.Done()
			_ = ws.CloseNow()
		}))
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := DialWS(ctx, DialOptions{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.ws.CloseNow() }()
	if f, err := c.Read(ctx); err != nil || len(f.Data) != koewire.MaxFrameBytes {
		t.Fatalf("a frame of max_frame_bytes: %d bytes, %v", len(f.Data), err)
	}
	if _, err := c.Read(ctx); err == nil || !errors.Is(c.Err(), websocket.ErrMessageTooBig) {
		t.Fatalf("a larger frame: %v (%v)", err, c.Err())
	}
}

func TestPongBetweenFragments(t *testing.T) {
	ctx := testutil.Context(t, 5*time.Second)
	prefix := bytes.Repeat([]byte("x"), 16<<10)
	ready := make(chan struct{})
	resume := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		ws.CloseRead(ctx) // answer the client's ping while the writer is open
		writer, err := ws.Writer(ctx, websocket.MessageBinary)
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := writer.Write(prefix); err != nil {
			t.Error(err)
			return
		}
		close(ready)
		select {
		case <-ctx.Done():
			return
		case <-resume:
		}
		if _, err := writer.Write([]byte("B")); err != nil {
			t.Error(err)
			return
		}
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	client, err := DialWS(ctx, DialOptions{Addr: strings.TrimPrefix(server.URL, "https://"), TrustFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	defer client.ws.CloseNow()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := client.ws.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	close(resume)
	frame, err := client.Read(ctx)
	if err != nil || !frame.Binary || !bytes.Equal(frame.Data, append(prefix, 'B')) {
		t.Fatalf("fragmented message: binary=%v length=%d err=%v", frame.Binary, len(frame.Data), err)
	}
}
