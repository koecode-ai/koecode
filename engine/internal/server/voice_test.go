// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"context"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestKoeWireVoiceExchange: through a KoeWire client, session.voice_exchange
// marks the session as in a voice exchange (what the wake service asks
// before typing Koe's digest) until `false` or the connection closes; an
// unknown session is not_found.
func TestKoeWireVoiceExchange(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	rec, err := f.m.Create(context.Background(), session.CreateRequest{Cwd: f.cwd, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	voice := func(c *testclient.KoeWire, sid string, active bool) *koewire.RPCResult {
		t.Helper()
		return c.Call(koewire.MethodSessionVoiceExchange, &koewire.SessionVoiceExchangeParams{SessionID: sid, Active: active})
	}
	ok := func(res *koewire.RPCResult) {
		t.Helper()
		if _, err := koewire.RPCSessionVoiceExchange.ParseResult(res); err != nil {
			t.Fatalf("session.voice_exchange: %v (%+v)", err, res.Error)
		}
	}

	if f.d.VoiceActive(id) {
		t.Fatal("active before any call")
	}
	ok(voice(a, id, true))
	if !f.d.VoiceActive(id) {
		t.Fatal("not active after true")
	}
	ok(voice(a, id, false))
	if f.d.VoiceActive(id) {
		t.Fatal("active after false")
	}

	// The connection's close ends its exchange; another's stays.
	ok(voice(a, id, true))
	ok(voice(b, id, true))
	_ = a.Close()
	if !f.d.VoiceActive(id) {
		t.Fatal("b's exchange ended with a's connection")
	}
	ok(voice(b, id, false))
	eventually(t, "a's exchange to end with its connection", func() bool { return !f.d.VoiceActive(id) })
	ok(voice(b, id, true))
	_ = b.Close()
	eventually(t, "b's exchange to end with its connection", func() bool { return !f.d.VoiceActive(id) })

	c := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	if res := voice(c, "00000000-0000-0000-0000-000000000000", true); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Fatalf("unknown session: %+v", res)
	}
}
