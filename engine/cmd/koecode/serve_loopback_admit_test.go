// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/devserver/devservertest"
)

// dialRecorder is the tunnels' dialer in a test: the system's, recording
// every address the engine dials.
type dialRecorder struct {
	mu    sync.Mutex
	addrs []string
}

func (d *dialRecorder) dial(ctx context.Context, network, address string) (net.Conn, error) {
	d.mu.Lock()
	d.addrs = append(d.addrs, address)
	d.mu.Unlock()
	return (&net.Dialer{}).DialContext(ctx, network, address)
}

// take returns the addresses dialled since the last take.
func (d *dialRecorder) take() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.addrs
	d.addrs = nil
	return out
}

// startRecordingDials is startTCPLoopback whose tunnels dial through the
// recorder it returns, with edit's other changes.
func startRecordingDials(t *testing.T, edit func(*serveHooks)) (*serveRun, *dialRecorder) {
	t.Helper()
	rec := &dialRecorder{}
	r := startTCPLoopback(t, func(h *serveHooks) {
		h.tunnels.Dial = rec.dial
		if edit != nil {
			edit(h)
		}
	})
	return r, rec
}

// forbidden checks that CONNECT target answers 403 and closes.
func (d *loopbackDevice) forbidden(t *testing.T, target string) {
	t.Helper()
	code, tn := d.connect(t, target)
	if code != http.StatusForbidden {
		t.Fatalf("CONNECT %s answered %d, want 403", target, code)
	}
	tn.closedWithin(t, 5*time.Second, "CONNECT "+target)
}

// A page cannot leave the loopback through the tunnel: every host that is
// not one of the four loopback literals is refused with 403, also the odd
// forms of the loopback and a name that would resolve to 127.0.0.1 (DNS
// rebinding), and the engine neither dials nor resolves anything for them.
// The one dial it makes for an admitted target goes to an IP literal.
func TestLoopbackTunnelRefusesWhatIsNotLoopback(t *testing.T) {
	r, rec := startRecordingDials(t, nil)
	s := devservertest.Start(t)
	d := r.loopbackDevice(t, "iPhone")
	p := strconv.Itoa(s.PagePort)

	for _, host := range []string{
		"evil.com", "localhost.evil.com", "localhost.", "192.168.1.10", "[::ffff:10.0.0.1]",
		"[::ffff:127.0.0.1]", "127.0.0.2", "127.1", "2130706433", "0x7f.0.0.1",
		// Names that resolve to 127.0.0.1 in public DNS: a rebinding page's.
		"localtest.me", "127.0.0.1.nip.io",
		// The engine's machine by name.
		"mac.local",
	} {
		d.forbidden(t, host+":"+p)
	}
	if dials := rec.take(); len(dials) != 0 {
		t.Fatalf("the engine dialled %v for targets it refused", dials)
	}

	d.open(t, s.Page()).page(t, s.Page())
	dials := rec.take()
	if len(dials) == 0 {
		t.Fatal("the admitted tunnel dialled nothing the recorder saw")
	}
	for _, a := range dials {
		host, port, err := net.SplitHostPort(a)
		if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() || port != p {
			t.Fatalf("the engine dialled %q, want a loopback IP literal on %s", a, p)
		}
	}
}

// The engine's own ports are never the user's: its TCP port, 8765, any
// socket of the engine's process (its forwards, its hooks server) and the
// port of an agent's server it started (OpenCode, Codex) while that runs.
// None is dialled.
func TestLoopbackTunnelRefusesTheEnginesPorts(t *testing.T) {
	r, rec := startRecordingDials(t, func(h *serveHooks) {
		h.loopback = loopback.ListenersConfig{TTL: 50 * time.Millisecond}
	})
	d := r.loopbackDevice(t, "iPhone")

	_, tcpPort, err := net.SplitHostPort(r.tcpAddr(t))
	if err != nil {
		t.Fatal(err)
	}
	// A listener of the engine's process, as its forwards and its hooks
	// server are.
	own, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	ownPort := strconv.Itoa(own.Addr().(*net.TCPAddr).Port)
	for _, port := range []string{tcpPort, strconv.Itoa(pairlink.DefaultPort), ownPort} {
		d.forbidden(t, "localhost:"+port)
		d.forbidden(t, "127.0.0.1:"+port)
	}

	// An agent's server the engine started: a process of the user's,
	// kept while it runs, and the user's again once it ends.
	agent := devservertest.Start(t)
	release := loopback.EngineReserved.Keep(agent.PagePort)
	d.forbidden(t, agent.Page())
	if dials := rec.take(); len(dials) != 0 {
		t.Fatalf("the engine dialled %v for its own ports", dials)
	}
	release()
	testutil.Eventually(t, "the port admitted once released", 5*time.Second, func() bool {
		code, tn := d.connect(t, agent.Page())
		tn.Close()
		return code == http.StatusOK
	})
}
