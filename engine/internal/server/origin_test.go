// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// Who may speak as the user:
// a prompt of a paired device over TLS has the device's origin; one of a local cli client (the user's terminal, or a
// session's process that left its ancestry: setsid after a double fork on
// macOS) is local, which never opens a turn as the user's.
func TestPromptOriginByPrincipal(t *testing.T) {
	turn := []script.Step{script.Say("ok"), script.Stop()}
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{turn, turn, turn}})
	local := helloKoeWireDevice(t, f.dialLocal(t))
	id := f.createSessionKoeWire(t, local, koewireCreateProject(t, local, f.cwd))
	// origin waits for the agent to accept the next prompt (the fake's
	// prompt hook) and answers what opened its turn.
	var last provenance.Origin
	origin := func(text string) session.TurnOpening {
		t.Helper()
		var op session.TurnOpening
		eventually(t, "the turn of «"+text+"»", func() bool {
			var ok bool
			op, ok = f.m.TurnOpening(id)
			return ok && op.Origin != last
		})
		last = op.Origin
		return op
	}

	// A local client (role cli).
	if res := local.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "desde la terminal"}); res.Error != nil {
		t.Fatalf("session.send: %+v", res.Error)
	}
	if o := origin("desde la terminal"); o.Origin.Kind != provenance.KindLocal || o.Origin.DeviceID != local.Welcome.ClientID || o.ByUser() {
		t.Errorf("cli session.send opened %+v, want local with the connection", o)
	}
	// A paired device.
	pixelCert, pixelID := pairedCert(t, f.fixture, "Pixel")
	pixel := helloKoeWireDevice(t, f.dialTLS(t, &pixelCert))
	if res := pixel.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M4", Text: "desde el Pixel"}); res.Error != nil {
		t.Fatalf("session.send: %+v", res.Error)
	}
	if o := origin("desde el Pixel"); o.Origin != provenance.Device(pixelID, "Pixel") || !o.ByUser() {
		t.Errorf("device session.send opened %+v, want the Pixel", o)
	}
}
