// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"net/http"
	"sync/atomic"
	"testing"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestClientDesktopAppIsTheClientKind: the header value the transport
// admits as the desktop app is the ClientKind the app says in hello. The
// transport spells it out because it knows no protocol.
func TestClientDesktopAppIsTheClientKind(t *testing.T) {
	if got, want := transport.ClientDesktopApp, string(koewire.ClientKindDesktopApp); got != want {
		t.Fatalf("transport.ClientDesktopApp = %q, want koewire.ClientKindDesktopApp %q", got, want)
	}
}

// countingShutdowner counts the engine.shutdown calls it answers.
type countingShutdowner struct{ calls atomic.Int32 }

func (s *countingShutdowner) Shutdown(rpc.Call) error {
	s.calls.Add(1)
	return nil
}

// The desktop app's words: a client admitted as desktop_app on Linux
// speaks as the user (origin device, as the Mac app) when the engine runs
// with delegated cgroups, and is local, as a cli, when it does not (the
// engine started as the app's child); in both cases it keeps desktop_app's
// methods. It holds for session.send and for a line typed in a session's
// agent terminal.
func TestDesktopAppOriginByCgroups(t *testing.T) {
	old := platform.GrantsDesktopApp
	platform.GrantsDesktopApp = true
	t.Cleanup(func() { platform.GrantsDesktopApp = old })

	for _, tc := range []struct {
		name      string
		delegated bool
		want      provenance.Kind
	}{
		{"delegated cgroups", true, provenance.KindDevice},
		{"no delegated cgroups", false, provenance.KindLocal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := []script.Step{script.Say("ok"), script.Stop()}
			f := newDispatchFixtureServer(t, script.Script{Turns: [][]script.Step{turn, turn}}, nil, nil,
				func(c *server.Config) { c.DelegatedCgroups = tc.delegated })
			sd := &countingShutdowner{}
			server.RegisterShutdown(f.srv.Registry(), sd)
			raw, err := testclient.Dial(ctxT(t), testclient.Options{Socket: f.socket,
				Header: http.Header{transport.HeaderClient: {transport.ClientDesktopApp}}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { raw.Close() })
			app := helloKoeWireDevice(t, raw)
			id := f.createSessionKoeWire(t, app, koewireCreateProject(t, app, f.cwd))

			// session.send.
			if res := app.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "desde la app"}); res.Error != nil {
				t.Fatalf("session.send: %+v", res.Error)
			}
			var op session.TurnOpening
			eventually(t, "the turn of «desde la app»", func() bool {
				var ok bool
				op, ok = f.m.TurnOpening(id)
				return ok && op.Origin.Kind != ""
			})
			if op.Origin.Kind != tc.want || op.Origin.DeviceID != app.Welcome.ClientID || op.ByUser() != (tc.want == provenance.KindDevice) {
				t.Errorf("session.send opened %+v, want %s with the connection", op, tc.want)
			}

			// A line typed in the agent terminal: the engine takes note
			// of who typed it before it reaches the terminal, and the
			// agent's acceptance of it opens the next turn with it.
			app.SendKoeWire(&koewire.TerminalIn{SessionID: id, Slot: "agent", Data: []byte("tecleado en la app\r")})
			first := op.At
			eventually(t, "the turn of «tecleado en la app»", func() bool {
				var ok bool
				op, ok = f.m.TurnOpening(id)
				return ok && op.At.After(first) && op.Origin.Kind != ""
			})
			if op.Origin.Kind != tc.want || op.Origin.DeviceID != app.Welcome.ClientID {
				t.Errorf("the typed line opened %+v, want %s with the connection", op, tc.want)
			}

			// Its methods are desktop_app's either way: engine.shutdown,
			// which a cli may not call, answers it.
			if res := app.Call(koewire.MethodEngineShutdown, &koewire.EngineShutdownParams{}); res.Error != nil {
				t.Errorf("engine.shutdown as desktop_app: %+v", res.Error)
			}
			if sd.calls.Load() != 1 {
				t.Errorf("the engine was asked to shut down %d times, want 1", sd.calls.Load())
			}
		})
	}
}
