// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
)

// goneConn is a client connection that is already closed.
type goneConn struct{ ctx context.Context }

func (goneConn) Send(context.Context, koewire.Message) error { return nil }
func (goneConn) Close()                                      {}
func (c goneConn) Context() context.Context                  { return c.ctx }

// A forward opened by a connection that is already gone closes at once,
// without a data race between its opening and its closing (go test -race).
func TestForwardOfAGoneConnection(t *testing.T) {
	s := New(Config{ConfigDir: t.TempDir(), StateDir: t.TempDir()})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ci := tailcat.ConnInfo{ServerPublic: tailcat.NodePublic{NodePublic: key.NewNode().Public()}, RegionID: tailcfg.DERPRegionID(1)}
	call := rpc.Call{Principal: &rpc.Principal{Local: true}, Conn: goneConn{ctx}}
	// As many as one connection may hold: the closes run on their own, so
	// more could meet the cap before the first ones closed.
	for range MaxForwardsPerConn {
		if _, err := s.fwd.open(call, &koewire.RemoteForwardParams{Address: string(ci.Addr())}); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.fwd.mu.Lock()
		n := len(s.fwd.byID)
		s.fwd.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d forwards of a gone connection still open", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.Close()
}

// A forward whose port stops taking connections without being closed (its
// Accept fails) closes for good: it leaves the table, its place and its
// client are freed, and its port refuses instead of holding connections
// nobody carries, so the client that asked for it asks for a new one.
func TestForwardWhosePortStopsServingCloses(t *testing.T) {
	s := New(Config{ConfigDir: t.TempDir(), StateDir: t.TempDir()})
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ci := tailcat.ConnInfo{ServerPublic: tailcat.NodePublic{NodePublic: key.NewNode().Public()}, RegionID: tailcfg.DERPRegionID(1)}
	call := rpc.Call{Principal: &rpc.Principal{Local: true}, Conn: goneConn{ctx}}
	res, err := s.fwd.open(call, &koewire.RemoteForwardParams{Address: string(ci.Addr())})
	if err != nil {
		t.Fatal(err)
	}
	s.fwd.mu.Lock()
	fw := s.fwd.byID[res.ForwardID]
	s.fwd.mu.Unlock()
	if fw == nil {
		t.Fatal("the forward is not in the table")
	}

	// Its listener fails under it, as Accept does when the process runs
	// out of descriptors.
	fw.l.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		s.fwd.mu.Lock()
		n, clients := len(s.fwd.byID), len(s.fwd.clients)
		s.fwd.mu.Unlock()
		if n == 0 && clients == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a forward that serves no more stays open: %d forwards, %d clients", n, clients)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The forward leaves the table first and is shut right after.
	select {
	case <-fw.ctx.Done():
	case <-time.After(time.Until(deadline)):
		t.Fatal("its connections were not stopped")
	}
}

// remote.forward_key is for the local socket only, its errors are KoeWire's
// (a bad identity, the cap), and a forward with an empty identity is one
// that names none.
func TestForwardKey(t *testing.T) {
	s := New(Config{ConfigDir: t.TempDir(), StateDir: t.TempDir()})
	defer s.Close()
	id := func(n int) string { return fmt.Sprintf("%064x", n+1) }
	local := rpc.Call{Principal: &rpc.Principal{Local: true}}
	wantCode := func(what string, err error, code koewire.RPCErrorCode) {
		t.Helper()
		var e *rpc.Error
		if !errors.As(err, &e) || e.Code != code {
			t.Fatalf("%s: %v, want %s", what, err, code)
		}
	}
	_, err := s.fwd.forwardKey(rpc.Call{Principal: &rpc.Principal{}}, &koewire.RemoteForwardKeyParams{Identity: id(0)})
	wantCode("over TCP", err, koewire.RPCErrorCodeUnauthorized)
	_, err = s.fwd.forwardKey(local, &koewire.RemoteForwardKeyParams{Identity: "nothex"})
	wantCode("a bad identity", err, koewire.RPCErrorCodeInvalidParams)
	legacy, err := tailcatnet.ClientKey(s.cfg.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range tailcatnet.MaxClientIdentities {
		r, err := s.fwd.forwardKey(local, &koewire.RemoteForwardKeyParams{Identity: id(i)})
		if err != nil {
			t.Fatalf("identity %d: %v", i+1, err)
		}
		if adopted := r.NodeKey == legacy.Public().String(); adopted != (i == 0) {
			t.Fatalf("identity %d has the legacy key: %v", i+1, adopted)
		}
	}
	_, err = s.fwd.forwardKey(local, &koewire.RemoteForwardKeyParams{Identity: id(tailcatnet.MaxClientIdentities)})
	wantCode("past the cap", err, koewire.RPCErrorCodeRateLimited)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ci := tailcat.ConnInfo{ServerPublic: tailcat.NodePublic{NodePublic: key.NewNode().Public()}, RegionID: tailcfg.DERPRegionID(1)}
	empty := ""
	if _, err := s.fwd.open(rpc.Call{Principal: &rpc.Principal{Local: true}, Conn: goneConn{ctx}},
		&koewire.RemoteForwardParams{Address: string(ci.Addr()), Identity: &empty}); err != nil {
		t.Fatalf("a forward with an empty identity: %v", err)
	}
}

func TestForwardRouteTracksPeer(t *testing.T) {
	owner := goneConn{context.Background()}
	call := rpc.Call{Principal: &rpc.Principal{Local: true}, Conn: owner}
	fw := &forward{owner: owner, streams: 1}
	f := &forwards{byID: map[string]*forward{"id": fw}}
	for _, tc := range []struct {
		direct, known bool
		want          koewire.ForwardRoute
	}{
		{false, false, koewire.ForwardRouteUndetermined},
		{false, true, koewire.ForwardRouteRelay},
		{true, true, koewire.ForwardRouteDirect},
		{true, false, koewire.ForwardRouteUndetermined},
	} {
		fw.direct = func() (bool, bool) { return tc.direct, tc.known }
		got, err := f.route(call, &koewire.RemoteForwardRouteParams{ForwardID: "id"})
		if err != nil || got.Route != tc.want {
			t.Fatalf("got %v, %v; want %s", got, err, tc.want)
		}
	}
}
