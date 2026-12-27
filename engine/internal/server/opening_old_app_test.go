// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/vmihailenco/msgpack/v5"

	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/wire/koewire"
)

// An app of an older protocol (1 to 4) learns it is too old from the
// auth_status the engine opens the connection with. Those apps read it as a MessagePack map, from
// its keys type, protocol_version and min_protocol_version, and stop with
// their own «update the app» when their protocol is below
// min_protocol_version, without connecting again. These tests hold the
// engine to that, and to giving them the time to read it.

// newestOldProtocol is the newest protocol the engine no longer speaks.
const newestOldProtocol = 4

// records keeps the server's log records, to check what was logged by the
// records' level and attributes.
type records struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (r *records) Enabled(context.Context, slog.Level) bool { return true }
func (r *records) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	r.recs = append(r.recs, rec.Clone())
	r.mu.Unlock()
	return nil
}
func (r *records) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r *records) WithGroup(string) slog.Handler      { return r }

// refusals are the refused openings logged at level (event
// refused_opening), with their attributes.
func (r *records) refusals(level slog.Level) []map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []map[string]string
	for _, rec := range r.recs {
		if rec.Level != level {
			continue
		}
		attrs := map[string]string{}
		rec.Attrs(func(a slog.Attr) bool {
			attrs[a.Key] = a.Value.String()
			return true
		})
		if attrs["event"] == "refused_opening" {
			out = append(out, attrs)
		}
	}
	return out
}

// openingFixture is a pairing fixture whose refused openings wait grace
// for the client to hang up, with its log kept.
func openingFixture(t *testing.T, grace time.Duration) (*pairingFixture, *records) {
	t.Helper()
	log := &records{}
	f := newPairingFixtureServer(t, func(pc *pairing.Config) { pc.Logger = slog.New(log) },
		func(cfg *server.Config) { cfg.OpeningGrace = grace })
	return f, log
}

// pairDevice pairs a new device and returns its certificate.
func pairDevice(t *testing.T, f *pairingFixture, name string) tls.Certificate {
	t.Helper()
	win := f.openWindow(t)
	cert := newCert(t, name)
	if _, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: win.Pin, DeviceName: name}); e != nil {
		t.Fatal(e)
	}
	f.pairing.Close()
	return cert
}

// sendOld writes a frame of the Mac app's protocol: MessagePack, binary.
func sendOld(t *testing.T, c *testclient.Client, frame map[string]any) {
	t.Helper()
	data, err := msgpack.Marshal(frame)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SendRaw(ctxT(t), data, true); err != nil {
		t.Fatal(err)
	}
}

// oldAuthStatus reads the engine's first frame as the older apps read it:
// a MessagePack map.
func oldAuthStatus(t *testing.T, c *testclient.Client) map[string]any {
	t.Helper()
	r, err := c.Next(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Binary || len(r.Data) == 0 || !(r.Data[0] >= 0x80 && r.Data[0] <= 0x8f || r.Data[0] == 0xde || r.Data[0] == 0xdf) {
		t.Fatalf("auth_status is not a binary MessagePack map: % x", r.Data[:min(len(r.Data), 8)])
	}
	var m map[string]any
	if err := msgpack.Unmarshal(r.Data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// asInt is a MessagePack integer as an older app reads it.
func asInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	}
	return 0, false
}

// noFrame checks that, for d, the engine neither writes c a frame nor
// closes it.
func noFrame(t *testing.T, c *testclient.Client, d time.Duration, what string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	if r, err := c.Next(ctx); err == nil {
		t.Fatalf("%s: a frame came: % x", what, r.Data[:min(len(r.Data), 16)])
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%s: %v, want the connection open and quiet", what, err)
	}
}

// gone checks that the server has no authenticated connection left within
// d: the device's connection ended when it hung up.
func gone(t *testing.T, f *pairingFixture, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for len(f.srv.Conns()) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%d connections still open %v after the client hung up", len(f.srv.Conns()), d)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// closedWithin checks that the engine closes c within d.
func closedWithin(t *testing.T, c *testclient.Client, d time.Duration, what string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	if _, err := c.WaitClosed(ctx); err != nil {
		t.Fatalf("%s: still open after %v", what, d)
	}
}

// A paired iPad with an app of protocol 3 gets, first, the auth_status that
// tells it to update; its own frame, written before it read it, gets close
// {protocol_incompatible}, and the engine keeps the connection until the
// app hangs up (as it does once it has read auth_status), or closes it
// after the grace. What it writes meanwhile is dropped. It is logged once
// at warning level, with the device, however many times it tries again.
func TestOlderAppIsToldToUpdate(t *testing.T) {
	const grace = 4 * time.Second
	f, log := openingFixture(t, grace)
	cert := pairDevice(t, f, "iPad antiguo")
	deviceID := f.devices.List()[0].ID

	for attempt := range 3 {
		c := f.dialTLS(t, &cert)
		// The app writes before it has read anything (a resync after a
		// reconnection), as the older apps do.
		sendOld(t, c, map[string]any{"type": "resync", "last_seq": 42})

		st := oldAuthStatus(t, c)
		if st["type"] != "auth_status" {
			t.Fatalf("first frame %v, want auth_status", st["type"])
		}
		minProto, ok := asInt(st["min_protocol_version"])
		if !ok || minProto <= newestOldProtocol {
			t.Fatalf("auth_status min_protocol_version %v, want above %d: the older apps would not stop", st["min_protocol_version"], newestOldProtocol)
		}
		if proto, ok := asInt(st["protocol_version"]); !ok || proto < minProto {
			t.Fatalf("auth_status protocol_version %v", st["protocol_version"])
		}
		if auth, _ := st["authenticated"].(bool); !auth {
			// An older app that reads authenticated false forgets the
			// engine: it must stop for the version, not for the pairing.
			t.Fatalf("auth_status of a paired device not authenticated: %v", st)
		}

		p := testclient.NewKoeWire(t, c, true)
		cl, _ := testclient.ExpectKoeWire[koewire.Close](t, p, nil)
		if cl.Code != koewire.CloseCodeProtocolIncompatible {
			t.Fatalf("close %+v, want protocol_incompatible", cl)
		}

		if attempt == 0 {
			// It writes on: nothing comes back, and the connection stays.
			sendOld(t, c, map[string]any{"type": "user_message", "text": "hola", "message_id": "m1", "source": "ios"})
			sendOld(t, c, map[string]any{"type": "hello", "protocol_version": 3, "min_protocol_version": 1, "app_version": "2.1.0", "platform": "iOS"})
			noFrame(t, c, grace/4, "an older app that has not hung up")
			closedWithin(t, c, grace+3*time.Second, "an older app that never hangs up")
			continue
		}
		// It hangs up, as an older app does after reading auth_status, and
		// the engine lets it go well before the grace.
		c.Close()
		gone(t, f, grace/2)
	}

	warned := log.refusals(slog.LevelWarn)
	if len(warned) != 1 {
		t.Fatalf("%d warnings for three attempts of one device, want 1: %v", len(warned), warned)
	}
	w := warned[0]
	if w["reason"] != "not_hello" || w["device_id"] != deviceID || w["frame"] != "resync" || w["via"] != string(transport.KindTCP) {
		t.Fatalf("warning %v", w)
	}
	if n := len(log.refusals(slog.LevelDebug)); n != 2 {
		t.Fatalf("%d debug lines for the next attempts, want 2", n)
	}
}

// What an attacker gets out of a first frame the engine refuses: a client
// with no device's certificate, with a malformed or truncated frame, an
// older protocol's pairing, or a KoeWire hello after its refused opening, gets
// close {protocol_incompatible} and nothing else (no welcome, no pairing),
// and the connection goes within the grace; a first frame over the size
// allowed before authentication closes the connection at once. The window
// stays open and the other clients go on.
func TestRefusedOpeningGivesNothing(t *testing.T) {
	const grace = time.Second
	f, log := openingFixture(t, grace)
	other := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	win := f.openWindow(t)

	malformed := map[string][]byte{
		"garbage":            bytes.Repeat([]byte{0xc1}, 64),
		"truncated map":      {0x85, 0xa4, 't', 'y'},
		"map with huge len":  {0xdf, 0xff, 0xff, 0xff, 0xff},
		"string of 4 GB":     {0x81, 0xa4, 't', 'y', 'p', 'e', 0xdb, 0xff, 0xff, 0xff, 0xff},
		"not a map":          {0x93, 0x01, 0x02, 0x03},
		"empty":              {},
		"deeply nested":      append(bytes.Repeat([]byte{0x91}, 10000), 0xc0),
		"json in binary":     []byte(`{"type":"hello"}`),
		"cbor-looking bytes": {0xa1, 0x64, 't', 'y', 'p', 'e', 0x65, 'h', 'e', 'l', 'l', 'o'},
	}
	for name, data := range malformed {
		t.Run(name, func(t *testing.T) {
			c := f.dialTLS(t, ptr(newCert(t, "stranger")))
			authStatus(t, c)
			if err := c.SendRaw(ctxT(t), data, true); err != nil {
				t.Fatal(err)
			}
			p := testclient.NewKoeWire(t, c, true)
			if cl, _ := testclient.ExpectKoeWire[koewire.Close](t, p, nil); cl.Code != koewire.CloseCodeProtocolIncompatible {
				t.Fatalf("close %+v, want protocol_incompatible", cl)
			}
			closedWithin(t, c, grace+3*time.Second, name)
		})
	}

	t.Run("older pairing, then a KoeWire hello", func(t *testing.T) {
		c := f.dialTLS(t, ptr(newCert(t, "old-iphone")))
		authStatus(t, c)
		sendOld(t, c, map[string]any{"type": "pairing_verify", "pin": win.Pin, "device_name": "iPhone"})
		hello, err := koewire.Encode(koewire.NewFrame(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
			Client: koewire.ClientInfo{Kind: koewire.ClientKindIos, DeviceName: "x", AppVersion: "9"}}))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.SendRaw(ctxT(t), hello, true); err != nil {
			t.Fatal(err)
		}
		p := testclient.NewKoeWire(t, c, true)
		if cl, _ := testclient.ExpectKoeWire[koewire.Close](t, p, nil); cl.Code != koewire.CloseCodeProtocolIncompatible {
			t.Fatalf("close %+v, want protocol_incompatible", cl)
		}
		// Nothing more comes: no welcome for the hello after the refusal.
		ctx, cancel := context.WithTimeout(context.Background(), grace+3*time.Second)
		defer cancel()
		if r, err := c.Next(ctx); err == nil {
			t.Fatalf("a frame after the refused opening: %s", r.Data)
		} else if !errors.Is(err, testclient.ErrClosed) {
			t.Fatalf("after the refused opening: %v, want the connection closed", err)
		}
	})

	t.Run("over the size before authentication", func(t *testing.T) {
		c := f.dialTLS(t, ptr(newCert(t, "big")))
		authStatus(t, c)
		big := append([]byte{0xdb, 0x00, 0x10, 0x00, 0x00}, bytes.Repeat([]byte{'a'}, transport.PreAuthReadLimit+1)...)
		_ = c.SendRaw(ctxT(t), big, true)
		closedWithin(t, c, grace/2, "a first frame over the limit")
	})

	if ds := f.devices.List(); len(ds) != 0 {
		t.Errorf("devices %+v paired by refused openings", ds)
	}
	if _, open := f.pairing.Current(); !open {
		t.Error("the pairing window closed: a refused opening reached it")
	}
	if res := other.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Errorf("the other client after the refused ones: %+v", res.Error)
	}
	// Strangers are told apart by their address: all of them came from
	// 127.0.0.1, so one warning.
	if w := log.refusals(slog.LevelWarn); len(w) != 1 || w[0]["device_id"] != "" {
		t.Errorf("warnings %v, want one, without a device", w)
	}
}
