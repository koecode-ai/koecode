// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/transport"
)

// echo is a Handler that answers every frame with the same bytes and
// reports each connection's peer.
type echo struct{ peers chan transport.Peer }

func (e *echo) Open(c *transport.Conn) transport.ConnHandler {
	e.peers <- c.Peer()
	return &echoConn{c: c}
}

type echoConn struct{ c *transport.Conn }

func (e *echoConn) Frame(data []byte, binary bool) { e.c.Send(data, binary) }
func (e *echoConn) Closed()                        {}

func newServer(t *testing.T, sessionOf func(int) (string, bool)) (*echo, string) {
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
	h := &echo{peers: make(chan transport.Peer, 4)}
	srv, err := transport.New(transport.Config{Identity: id, Devices: devices, SessionOf: sessionOf, Handler: h})
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(testutil.SocketDir(t), "run", "koecode.sock")
	l, err := srv.ListenUnix(sock)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return h, sock
}

func dialUnix(t *testing.T, sock string) *websocket.Conn {
	t.Helper()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return platform.DialLocal(ctx, sock)
	}}
	ws, _, err := websocket.Dial(testutil.Context(t, 10*time.Second), "ws://koecode/", &websocket.DialOptions{HTTPClient: &http.Client{Transport: tr}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	return ws
}

func nextPeer(t *testing.T, h *echo) transport.Peer {
	t.Helper()
	select {
	case p := <-h.peers:
		return p
	case <-time.After(10 * time.Second):
		t.Fatal("no connection opened")
		return transport.Peer{}
	}
}

// A local client of the same user is cli (or mac_app when signed by the
// app), and its frames reach the handler raw, in both kinds.
func TestLocalClientIsCLIAndFramesAreRaw(t *testing.T) {
	h, sock := newServer(t, nil)
	ws := dialUnix(t, sock)
	p := nextPeer(t, h)
	if p.Kind != transport.KindLocal || p.Cred.PID != os.Getpid() {
		t.Errorf("peer %+v", p)
	}
	if p.Principal.Role != rpc.RoleCLI || p.Principal.ClientID == "" {
		t.Errorf("principal %+v, want cli with a client id", p.Principal)
	}
	ctx := testutil.Context(t, 10*time.Second)
	for _, typ := range []websocket.MessageType{websocket.MessageText, websocket.MessageBinary} {
		if err := ws.Write(ctx, typ, []byte("frame")); err != nil {
			t.Fatal(err)
		}
		got, data, err := ws.Read(ctx)
		if err != nil || got != typ || string(data) != "frame" {
			t.Fatalf("echo %v %q %v, want %v", got, data, err, typ)
		}
	}
}

// A process of a session is admitted with the session role (it is no
// longer refused at admission: the registry denies it the clients'
// methods).
func TestSessionProcessHasTheSessionRole(t *testing.T) {
	h, sock := newServer(t, func(pid int) (string, bool) { return "s-1", pid == os.Getpid() })
	dialUnix(t, sock)
	p := nextPeer(t, h)
	if p.Principal.Role != rpc.RoleSession || p.Principal.Session != "s-1" {
		t.Errorf("principal %+v, want session s-1", p.Principal)
	}
}
