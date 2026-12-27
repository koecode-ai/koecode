// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// rename calls engine.rename with name (nil: absent).
func rename(t *testing.T, c *testclient.KoeWire, name *string) (*koewire.EngineRenameResult, *koewire.RPCError, []koewire.Frame) {
	t.Helper()
	res, before := c.CallKeep(koewire.MethodEngineRename, &koewire.EngineRenameParams{Name: name})
	if res.Error != nil {
		return nil, res.Error, before
	}
	out, err := koewire.RPCEngineRename.ParseResult(res)
	if err != nil {
		t.Fatal(err)
	}
	return out, nil, before
}

// noRenamed fails when frames, or the frames up to a ping's result, carry
// an engine.changed.
func noRenamed(t *testing.T, c *testclient.KoeWire, frames []koewire.Frame) {
	t.Helper()
	_, more := c.CallKeep(koewire.MethodEnginePing, nil)
	for _, f := range append(frames, more...) {
		if _, is := f.Msg.(*koewire.EngineChanged); is {
			t.Fatalf("unexpected engine.changed: %+v", f.Msg)
		}
	}
}

// engine.rename: the new name reaches the result, engine.changed, the next welcome and auth_status, and
// the pairing links made from then on; an invalid name changes nothing;
// an empty one goes back to the default name.
func TestEngineRename(t *testing.T) {
	f := newPairingFixture(t, nil)
	c, _ := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	res, rerr, before := rename(t, c, new("  Studio "))
	if rerr != nil {
		t.Fatalf("rename: %+v", rerr)
	}
	if res.Engine.EngineName != "Studio" || res.Engine.EngineID != f.id.EngineID() {
		t.Fatalf("result %+v, want Studio with the same engine_id", res.Engine)
	}
	ev, _ := testclient.ExpectKoeWireAfter[koewire.EngineChanged](t, c, before, nil)
	if ev.Engine.EngineName != "Studio" {
		t.Fatalf("engine.changed %+v", ev.Engine)
	}

	// The same name again changes nothing: no event.
	if _, rerr, before = rename(t, c, new("Studio")); rerr != nil {
		t.Fatalf("same name: %+v", rerr)
	}
	noRenamed(t, c, before)

	// A new connection sees it in auth_status and welcome.
	fresh, st := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	fw, _ := testclient.ExpectKoeWire[koewire.Welcome](t, fresh, nil)
	if st.Engine.EngineName != "Studio" || fw.Engine.EngineName != "Studio" {
		t.Fatalf("auth_status %q, welcome %q, want Studio", st.Engine.EngineName, fw.Engine.EngineName)
	}

	// A pairing link made now carries it.
	link, err := pairlink.ParseLink(f.openWindow(t).Link)
	if err != nil {
		t.Fatal(err)
	}
	if link.Name != "Studio" {
		t.Fatalf("link name %q, want Studio", link.Name)
	}

	// Invalid names: invalid_params with engine_name_invalid, no change.
	for _, bad := range []string{"two\nlines", strings.Repeat("x", 65)} {
		_, rerr, before := rename(t, c, &bad)
		if rerr == nil || rerr.Code != koewire.RPCErrorCodeInvalidParams || rerr.Detail == nil || rerr.Detail.Code != "engine_name_invalid" {
			t.Fatalf("rename %q: %+v, want invalid_params engine_name_invalid", bad, rerr)
		}
		noRenamed(t, c, before)
	}

	// Empty goes back to the default name, and says so.
	res, rerr, before = rename(t, c, nil)
	if rerr != nil || res.Engine.EngineName != "test-engine" {
		t.Fatalf("reset: %+v, %+v", res, rerr)
	}
	ev, _ = testclient.ExpectKoeWireAfter[koewire.EngineChanged](t, c, before, nil)
	if ev.Engine.EngineName != "test-engine" {
		t.Fatalf("engine.changed after reset %+v", ev.Engine)
	}
	link, err = pairlink.ParseLink(f.openWindow(t).Link)
	if err != nil || link.Name != "test-engine" {
		t.Fatalf("link after reset: %+v, %v", link, err)
	}
}
