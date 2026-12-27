// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// stranger dials with a certificate the engine does not trust and reads its
// pairing_required.
func (f *fixture) stranger(t *testing.T) *testclient.Client {
	t.Helper()
	cert, err := testclient.NewCertificate("stranger")
	if err != nil {
		t.Fatal(err)
	}
	c := f.dialTLS(t, &cert)
	if st, _ := authStatus(t, c); st.Authenticated || st.Reason == nil || *st.Reason != koewire.AuthStatusReasonPairingRequired {
		t.Fatalf("auth_status %+v, want pairing_required", st)
	}
	return c
}

func TestUnauthenticatedTimerStopsWithTheConnection(t *testing.T) {
	f := newFixture(t, nil)
	c := f.stranger(t)
	// The transport arms it after the handler opened the connection, which
	// has sent auth_status by then: it may come a moment after.
	testutil.Eventually(t, "the auth timer armed", 5*time.Second, func() bool { return f.srv.AuthTimers() == 1 })
	c.Close()
	// The timer (and the connection its closure holds) goes with the
	// connection, not 10 minutes later.
	testutil.Eventually(t, "no auth timer left", 5*time.Second, func() bool { return f.srv.AuthTimers() == 0 })
}

func TestOversizeFrameBeforeAuthenticationCloses(t *testing.T) {
	f := newFixture(t, nil)
	c := f.stranger(t)
	big := `{"type":"hello","pad":"` + strings.Repeat("x", server.PreAuthReadLimit) + `"}`
	if err := c.SendRaw(ctxT(t), []byte(big), false); err != nil {
		t.Fatal(err)
	}
	code, err := c.WaitClosed(ctxT(t))
	if err != nil {
		t.Fatal("connection not closed:", err)
	}
	if code != websocket.StatusMessageTooBig {
		t.Errorf("close code %v, want %v", code, websocket.StatusMessageTooBig)
	}

	// An authenticated client may send frames that size.
	known, err := testclient.NewCertificate("phone")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.devices.Add("phone", known.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []*testclient.Client{f.dialTLS(t, &known), f.dialLocal(t)} {
		if st, _ := authStatus(t, raw); !st.Authenticated {
			t.Fatalf("auth_status %+v", st)
		}
		d := welcomeKoeWire(t, raw, false)
		call := `{"type":"rpc","id":"big","method":"engine.ping","params":{},"pad":"` + strings.Repeat("x", 2*server.PreAuthReadLimit) + `"}`
		if err := d.SendRaw(ctxT(t), []byte(call), false); err != nil {
			t.Fatal(err)
		}
		if res, _ := testclient.ExpectKoeWire(t, d, func(r *koewire.RPCResult) bool { return r.ID == "big" }); res.Error != nil {
			t.Fatalf("large frame of an authenticated client: %+v", res.Error)
		}
	}
}

// A pairing peer's hello does not raise its read limit to max_frame_bytes:
// until it is authenticated it may send PreAuthReadLimit at most.
func TestOversizeFrameAfterUnauthenticatedHelloCloses(t *testing.T) {
	f := newFixture(t, nil)
	c := welcomeKoeWire(t, f.stranger(t), false)
	if c.Welcome.Authenticated {
		t.Fatalf("welcome %+v, want unauthenticated", c.Welcome)
	}
	ping := `{"type":"rpc","id":"1","method":"engine.ping","params":{},"pad":"` + strings.Repeat("x", server.PreAuthReadLimit) + `"}`
	if err := c.SendRaw(ctxT(t), []byte(ping), false); err != nil {
		t.Fatal(err)
	}
	if code, err := c.WaitClosed(ctxT(t)); err != nil || code != websocket.StatusMessageTooBig {
		t.Errorf("closed with %v, %v; want message too big", code, err)
	}
}

func TestUnauthenticatedConnectionsAreCapped(t *testing.T) {
	for _, tc := range []struct {
		name          string
		global, perIP int
	}{
		{"per address", 10, 2},
		{"global", 2, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, func(c *server.Config) {
				c.MaxUnauthenticated, c.MaxUnauthenticatedPerIP = tc.global, tc.perIP
			})
			first := f.stranger(t)
			f.stranger(t)
			cert, err := testclient.NewCertificate("third")
			if err != nil {
				t.Fatal(err)
			}
			if c, err := testclient.Dial(ctxT(t), testclient.Options{Addr: f.tcpAddr(t), Certificate: &cert, FP: f.id.FingerprintHex()}); err == nil {
				c.Close()
				t.Fatal("a third unauthenticated connection was accepted")
			}
			// A client without certificate counts too.
			if c, err := testclient.Dial(ctxT(t), testclient.Options{Addr: f.tcpAddr(t), FP: f.id.FingerprintHex()}); err == nil {
				c.Close()
				t.Fatal("a connection without certificate was accepted over the cap")
			}

			// A trusted device is never refused.
			known, err := testclient.NewCertificate("phone")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.devices.Add("phone", known.Certificate[0], "ios"); err != nil {
				t.Fatal(err)
			}
			if st, _ := authStatus(t, f.dialTLS(t, &known)); !st.Authenticated {
				t.Fatalf("trusted device: %+v", st)
			}

			// A place freed is taken again.
			first.Close()
			testutil.Eventually(t, "the closed connection to free its place", 5*time.Second, func() bool {
				return f.srv.UnauthenticatedPlaces() == 1
			})
			c, err := testclient.Dial(ctxT(t), testclient.Options{Addr: f.tcpAddr(t), Certificate: &cert, FP: f.id.FingerprintHex()})
			if err != nil {
				t.Fatalf("a freed place refused a new connection: %v", err)
			}
			c.Close()
		})
	}
}

// An authenticated KoeWire client may not send frames above welcome's
// max_frame_bytes.
func TestKoeWireReadLimitIsMaxFrameBytes(t *testing.T) {
	f := newFixture(t, nil)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	ping := `{"type":"rpc","id":"1","method":"engine.ping","params":{},"pad":"` + strings.Repeat("x", server.KoeWireMaxFrameBytes) + `"}`
	if err := c.SendRaw(ctxT(t), []byte(ping), false); err != nil {
		t.Fatal(err)
	}
	if code, err := c.WaitClosed(ctxT(t)); err != nil || code != websocket.StatusMessageTooBig {
		t.Errorf("closed with %v, %v; want message too big", code, err)
	}
}

// The bound holds from an authenticated client's first frame, its hello,
// not only from the welcome on.
func TestKoeWireHelloIsBoundedByMaxFrameBytes(t *testing.T) {
	f := newFixture(t, nil)
	c := f.dialLocal(t)
	if st, _ := authStatus(t, c); !st.Authenticated {
		t.Fatalf("auth_status %+v", st)
	}
	const maxFrame = 1 << 20 // welcome.max_frame_bytes, as the schema says
	if server.KoeWireMaxFrameBytes != maxFrame {
		t.Fatalf("max_frame_bytes is %d, the schema says %d", server.KoeWireMaxFrameBytes, maxFrame)
	}
	hello := `{"type":"hello","protocol_version":5,"min_protocol_version":5,"pad":"` + strings.Repeat("x", maxFrame) + `"}`
	if err := c.SendRaw(ctxT(t), []byte(hello), false); err != nil {
		t.Fatal(err)
	}
	if code, err := c.WaitClosed(ctxT(t)); err != nil || code != websocket.StatusMessageTooBig {
		t.Errorf("closed with %v, %v; want message too big", code, err)
	}
}
