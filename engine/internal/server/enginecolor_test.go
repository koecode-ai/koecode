// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"testing"

	"koecode.ai/engine/internal/enginename"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// setColor calls engine.set_color with color (nil: absent).
func setColor(t *testing.T, c *testclient.KoeWire, color *koewire.EngineColor) (*koewire.EngineSetColorResult, *koewire.RPCError, []koewire.Frame) {
	t.Helper()
	res, before := c.CallKeep(koewire.MethodEngineSetColor, &koewire.EngineSetColorParams{Color: color})
	if res.Error != nil {
		return nil, res.Error, before
	}
	out, err := koewire.RPCEngineSetColor.ParseResult(res)
	if err != nil {
		t.Fatal(err)
	}
	return out, nil, before
}

// colorOf is an EngineInfo's colour, "" when it has none.
func colorOf(info koewire.EngineInfo) koewire.EngineColor {
	if info.EngineColor == nil {
		return ""
	}
	return *info.EngineColor
}

// engine.set_color: every engine has a colour, its own (from its id) until
// one is chosen; the chosen one reaches the result, engine.changed and the next welcome; a value outside the
// palette changes nothing; an absent one goes back to the engine's own.
func TestEngineSetColor(t *testing.T) {
	f := newPairingFixture(t, nil)
	c, _ := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	w, _ := testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	own := koewire.EngineColor(enginename.OwnColor(f.id.EngineID()))
	if colorOf(w.Engine) != own {
		t.Fatalf("welcome colour %q, want the engine's own %q", colorOf(w.Engine), own)
	}
	chosen := koewire.EngineColorMint
	if own == chosen {
		chosen = koewire.EngineColorBrown
	}
	res, rerr, before := setColor(t, c, &chosen)
	if rerr != nil {
		t.Fatalf("set_color: %+v", rerr)
	}
	if colorOf(res.Engine) != chosen || res.Engine.EngineName != "test-engine" {
		t.Fatalf("result %+v, want %q and the same name", res.Engine, chosen)
	}
	ev, _ := testclient.ExpectKoeWireAfter[koewire.EngineChanged](t, c, before, nil)
	if colorOf(ev.Engine) != chosen {
		t.Fatalf("engine.changed %+v", ev.Engine)
	}

	// The same colour again changes nothing: no event.
	if _, rerr, before = setColor(t, c, &chosen); rerr != nil {
		t.Fatalf("same colour: %+v", rerr)
	}
	noRenamed(t, c, before)

	// A new connection sees it in welcome.
	fresh, _ := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	fw, _ := testclient.ExpectKoeWire[koewire.Welcome](t, fresh, nil)
	if colorOf(fw.Engine) != chosen {
		t.Fatalf("welcome colour %q, want %q", colorOf(fw.Engine), chosen)
	}

	// A colour outside the palette: invalid_params, no change.
	bad := koewire.EngineColor("red")
	if _, rerr, before = setColor(t, c, &bad); rerr == nil || rerr.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("set_color red: %+v, want invalid_params", rerr)
	}
	noRenamed(t, c, before)

	// A rename keeps the colour.
	if res, rerr, _ := rename(t, c, new("Studio")); rerr != nil || colorOf(res.Engine) != chosen {
		t.Fatalf("rename: %+v, %+v; want the colour kept", res, rerr)
	}

	// Absent goes back to the engine's own, and says so.
	res, rerr, before = setColor(t, c, nil)
	if rerr != nil || colorOf(res.Engine) != own {
		t.Fatalf("reset: %+v, %+v", res, rerr)
	}
	ev, _ = testclient.ExpectKoeWireAfter[koewire.EngineChanged](t, c, before, nil)
	if colorOf(ev.Engine) != own {
		t.Fatalf("engine.changed after reset %+v", ev.Engine)
	}
}
