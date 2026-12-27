// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package testclient

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// KoeWire is a test client that speaks KoeWire once its hello is sent, on a raw
// Client: it fails the test on what it cannot write or read.
type KoeWire struct {
	*Client
	t      *testing.T
	binary bool
	// Welcome is the engine's welcome (ConnectKoeWire reads it).
	Welcome *koewire.Welcome
	next    int
}

// ctx is the deadline of one of the client's waits.
func (c *KoeWire) ctx() context.Context { return testutil.Context(c.t, CallWait) }

// CallWait is how long Call waits for an answer.
const CallWait = 10 * time.Second

// SendKoeWire writes a KoeWire frame in the client's encoding (MessagePack or JSON).
func (c *KoeWire) SendKoeWire(msg koewire.Message) {
	c.t.Helper()
	f := koewire.NewFrame(msg)
	var (
		data []byte
		err  error
	)
	if c.binary {
		data, err = koewire.Encode(f)
	} else {
		data, err = koewire.EncodeJSON(f)
	}
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.SendRaw(c.ctx(), data, c.binary); err != nil {
		c.t.Fatal(err)
	}
}

// Frame is the next frame from the engine, read as KoeWire (one that does not
// decode fails the test).
func (c *KoeWire) Frame(ctx context.Context) (koewire.Frame, Received, error) {
	r, err := c.Next(ctx)
	if err != nil {
		return koewire.Frame{}, r, err
	}
	f, derr := koewire.Decode(r.Data)
	if f.Msg == nil {
		c.t.Fatalf("frame unreadable as KoeWire: %v (%s)", derr, r.Data)
	}
	if derr != nil {
		c.t.Fatalf("frame %s does not decode as KoeWire: %v", f.Type, derr)
	}
	return f, r, nil
}

// ExpectKoeWire returns the next frame whose message is a T that ok (nil: any)
// accepts, skipping the others.
func ExpectKoeWire[T any](t *testing.T, c *KoeWire, ok func(*T) bool) (*T, koewire.Frame) {
	t.Helper()
	ctx := c.ctx()
	for {
		f, _, err := c.Frame(ctx)
		if err != nil {
			t.Fatalf("waiting for %T: %v", *new(T), err)
		}
		if m, is := any(f.Msg).(*T); is && (ok == nil || ok(m)) {
			return m, f
		}
	}
}

// Call calls method with params (a generated params struct, a map as it
// goes on the wire, or nil) and returns its rpc_result; the frames before
// it are skipped.
func (c *KoeWire) Call(method string, params any) *koewire.RPCResult {
	c.t.Helper()
	res, _ := c.CallKeep(method, params)
	return res
}

// CallKeep is Call that also returns the frames that came before the
// rpc_result: an event the call caused may come first.
func (c *KoeWire) CallKeep(method string, params any) (*koewire.RPCResult, []koewire.Frame) {
	c.t.Helper()
	return c.CallKeepWithin(CallWait, method, params)
}

// CallKeepWithin is CallKeep that waits d for the answer, for a call the
// engine may answer later than CallWait by a limit of its own (an agent's
// start).
func (c *KoeWire) CallKeepWithin(d time.Duration, method string, params any) (*koewire.RPCResult, []koewire.Frame) {
	c.t.Helper()
	m, raw := params.(map[string]any)
	if params != nil && !raw {
		var ok bool
		if m, ok = koewire.ToMap(params); !ok {
			c.t.Fatalf("params %T", params)
		}
	}
	return c.callMap(testutil.Context(c.t, d), method, m)
}

// callMap is CallKeep with the params as a map, waiting for the answer
// until ctx ends.
func (c *KoeWire) callMap(ctx context.Context, method string, params map[string]any) (*koewire.RPCResult, []koewire.Frame) {
	c.t.Helper()
	c.next++
	id := "c" + strconv.Itoa(c.next)
	c.SendKoeWire(&koewire.RPC{ID: id, Method: method, Params: params})
	var before []koewire.Frame
	for {
		f, _, err := c.Frame(ctx)
		if err != nil {
			c.t.Fatalf("waiting for the result of %s: %v", method, err)
		}
		if m, is := f.Msg.(*koewire.RPCResult); is && m.ID == id {
			return m, before
		}
		before = append(before, f)
	}
}

// ExpectKoeWireAfter is ExpectKoeWire that looks first in frames (CallKeep's).
func ExpectKoeWireAfter[T any](t *testing.T, c *KoeWire, frames []koewire.Frame, ok func(*T) bool) (*T, koewire.Frame) {
	t.Helper()
	for _, f := range frames {
		if m, is := any(f.Msg).(*T); is && (ok == nil || ok(m)) {
			return m, f
		}
	}
	return ExpectKoeWire(t, c, ok)
}

// NewKoeWire speaks KoeWire on raw without reading or sending anything yet.
func NewKoeWire(t *testing.T, raw *Client, binary bool) *KoeWire {
	return &KoeWire{Client: raw, t: t, binary: binary}
}

// HelloKoeWire reads auth_status (the schema's versions) and says a KoeWire hello as an
// Android client that watches every chat; it returns the auth_status and leaves
// the welcome unread.
func HelloKoeWire(t *testing.T, raw *Client, binary bool) (*KoeWire, *koewire.AuthStatus) {
	t.Helper()
	return HelloKoeWireWith(t, raw, binary)
}

// HelloKoeWireWith is HelloKoeWire announcing the capabilities caps.
func HelloKoeWireWith(t *testing.T, raw *Client, binary bool, caps ...koewire.Capability) (*KoeWire, *koewire.AuthStatus) {
	t.Helper()
	c := NewKoeWire(t, raw, binary)
	f, _, err := c.Frame(c.ctx())
	if err != nil {
		t.Fatal(err)
	}
	st, ok := f.Msg.(*koewire.AuthStatus)
	if !ok {
		t.Fatalf("first frame %s, want auth_status", f.Type)
	}
	if st.ProtocolVersion != koewire.ProtocolVersion || st.MinProtocolVersion != koewire.MinProtocolVersion || st.Engine == nil {
		t.Fatalf("auth_status %+v, want protocol 5 (min 5) with the engine", st)
	}
	c.SendKoeWire(client.NewHello(client.Options{Kind: koewire.ClientKindAndroid, DeviceName: "Pixel de prueba", AppVersion: "1.0", Capabilities: caps, Watch: &koewire.ChatWatch{All: new(true)}}))
	return c, st
}

// ConnectKoeWire is HelloKoeWire and its welcome.
func ConnectKoeWire(t *testing.T, raw *Client, binary bool) *KoeWire {
	t.Helper()
	return ConnectKoeWireWith(t, raw, binary)
}

// ConnectKoeWireWith is ConnectKoeWire announcing the capabilities caps.
func ConnectKoeWireWith(t *testing.T, raw *Client, binary bool, caps ...koewire.Capability) *KoeWire {
	t.Helper()
	c, _ := HelloKoeWireWith(t, raw, binary, caps...)
	c.Welcome, _ = ExpectKoeWire[koewire.Welcome](t, c, nil)
	return c
}

// ClaimRequest is what a client claims a pairing with: the PIN the engine
// shows, or the token of its pairing link.
type ClaimRequest struct {
	PIN, Token, DeviceName string
}

// Claim runs the app's pairing flow in KoeWire on a TLS connection (opts must
// carry a certificate the engine does not trust yet): auth_status
// pairing_required, hello, an unauthenticated welcome and, as an iOS
// client, pairing.claim with the token or pairing.pin_exchange and
// pairing.pin_confirm with the PIN. It returns the result once the engine
// closed the connection, or the engine's error. The client then reconnects with the
// same certificate.
func Claim(t *testing.T, opts Options, req ClaimRequest) (*koewire.PairingClaimResult, *koewire.RPCError) {
	t.Helper()
	raw, err := Dial(testutil.Context(t, 10*time.Second), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	c, st := HelloKoeWire(t, raw, true)
	if st.Authenticated || st.Reason == nil || *st.Reason != koewire.AuthStatusReasonPairingRequired {
		t.Fatalf("auth_status %+v, want pairing_required", st)
	}
	if c.Welcome, _ = ExpectKoeWire[koewire.Welcome](t, c, nil); c.Welcome.Authenticated {
		t.Fatalf("welcome %+v, want unauthenticated", c.Welcome)
	}
	info := koewire.ClientInfo{Kind: koewire.ClientKindIos, DeviceName: req.DeviceName, AppVersion: "1.0"}
	var out koewire.PairingClaimResult
	if req.Token != "" {
		res := c.Call(koewire.MethodPairingClaim, &koewire.PairingClaimParams{DeviceName: req.DeviceName, Client: info, Token: req.Token})
		if res.Error != nil {
			return nil, res.Error
		}
		claimed, err := koewire.RPCPairingClaim.ParseResult(res)
		if err != nil {
			t.Fatal(err)
		}
		out = *claimed
	} else {
		var rerr *koewire.RPCError
		if out, rerr = c.ClaimPIN(req.PIN, info); rerr != nil {
			return nil, rerr
		}
	}
	if _, err := c.WaitClosed(c.ctx()); err != nil {
		t.Fatalf("the engine did not close the connection after pairing: %v", err)
	}
	return &out, nil
}

// ClaimPIN is pairing.pin_exchange and pairing.pin_confirm with pin on the
// unauthenticated connection c (client.PINExchange), bound to the
// certificates of its TLS: the engine's as TLS showed it and the client's
// own. It checks the engine's Tb and that engine_certificate is the
// certificate TLS showed, as the apps do before pinning it, and returns the
// result as pairing.claim's (the engine then closes the connection) or the
// engine's error.
func (c *KoeWire) ClaimPIN(pin string, info koewire.ClientInfo) (koewire.PairingClaimResult, *koewire.RPCError) {
	t := c.t
	t.Helper()
	shown, own := c.PeerCertificate(), c.OwnCertificate()
	if shown == nil || own == nil {
		t.Fatal("testclient: pairing by PIN needs TLS with a client certificate")
	}
	rt := func(_ context.Context, method string, params map[string]any) (*koewire.RPCResult, error) {
		res, _ := c.callMap(c.ctx(), method, params)
		return res, nil
	}
	ok, err := client.PINExchange(c.ctx(), rt, pin, shown, own, koewire.PairingClaimParams{DeviceName: info.DeviceName, Client: info})
	var refused *client.PairingError
	switch {
	case errors.As(err, &refused):
		return koewire.PairingClaimResult{}, refused.Err
	case err != nil:
		t.Fatal(err)
	}
	return koewire.PairingClaimResult{DeviceID: ok.DeviceID, EngineCertificate: ok.EngineCertificate, Engine: ok.Engine}, nil
}
