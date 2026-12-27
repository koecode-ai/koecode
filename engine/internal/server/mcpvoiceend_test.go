// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// end_voice_mode on the real server: the prompts come through session.send
// from KoeWire clients, the session's agent accepts them, and the tool's
// voice.end reaches the client that spoke last and no other.

import (
	"context"
	"slices"
	"testing"
	"time"

	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// say sends a prompt of c to the fixture's session, spoken or typed, and
// waits until it is the last one the session's agent accepted.
func (f *toolFixture) say(t *testing.T, c *testclient.KoeWire, messageID, text string, spoken bool) session.LastPrompt {
	t.Helper()
	p := &koewire.SessionSendParams{SessionID: f.id, MessageID: messageID, Text: text}
	if spoken {
		p.Voice = &koewire.VoiceOptions{Language: "es-ES"}
	}
	before, _ := f.m.LastPrompt(f.id)
	if res := c.Call(koewire.MethodSessionSend, p); res.Error != nil {
		t.Fatalf("session.send: %+v", res.Error)
	}
	var last session.LastPrompt
	eventually(t, "prompt "+messageID+" accepted", func() bool {
		got, ok := f.m.LastPrompt(f.id)
		last = got
		return ok && got != before
	})
	if last.Voice != spoken {
		t.Fatalf("last prompt %+v, want spoken %v", last, spoken)
	}
	return last
}

func TestMcpEndVoiceMode(t *testing.T) {
	f := newDeviceFixture(t, 3)
	tf := &toolFixture{deviceFixture: f, tools: mcptools.New(mcptools.Deps{
		Sessions: f.m, Lifecycle: f.m, Devices: f.svc, WebViews: f.m, Voice: f.m,
	})}
	withVoice := append(slices.Clone(iPhoneCaps), koewire.DeviceCapabilityVoiceEnd)
	cert, phoneID := pairedCert(t, f.fixture, "iPhone")
	phone := helloKoeWirePhone(t, f.dialTLS(t, &cert), withVoice...)
	f.listed(t, phone.Welcome.ClientID)
	pixel, _ := f.koewireDevice(t, "Pixel", koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilityVoiceEnd)
	mac := tf.macApp(t, koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilityVoiceEnd)
	quiet := func(cs ...*testclient.KoeWire) {
		t.Helper()
		for _, c := range cs {
			noRPC(t, c, 100*time.Millisecond)
		}
	}
	end := func() <-chan *koewire.McpCallResult {
		return tf.goTool(agenttext.VoiceEndTool, mcptools.Args{"reason": "parecía la tele"})
	}

	// No prompt yet: refused, and no device hears of it.
	wantToolError(t, awaitTool(t, end()), "not spoken by the user")
	quiet(phone, pixel, mac)

	// Spoken from the iPhone: its paired device is who the prompt's record
	// names, and voice.end goes to it alone.
	if last := tf.say(t, phone, "0b8f3c1e-2d4a-4f6b-9c8d-000000000001", "qué tal va", true); last.Origin.DeviceID != phoneID {
		t.Fatalf("the spoken prompt is of %q, want the iPhone %q", last.Origin.DeviceID, phoneID)
	}
	call := end()
	r := deviceRPC(t, phone, koewire.MethodVoiceEnd)
	if r.Params["session_id"] != f.id || len(r.Params) != 1 {
		t.Errorf("voice.end %v", r.Params)
	}
	answer(phone, r, map[string]any{"ended": true})
	wantToolOK(t, awaitTool(t, call), "Voice mode closed on iPhone (ios)")
	quiet(pixel, mac)
	page, err := f.m.ChatHistory(context.Background(), f.id, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(page.Items, func(it koewire.ChatItem) bool {
		return it.Status != nil && it.Status.Code == koewire.ChatStatusCodeVoiceEnded && it.Status.Message != nil &&
			it.Status.Message.Args["reason"] == "parecía la tele"
	}) {
		t.Error("no voice_ended line in the session's chat")
	}

	// The iPhone says voice is not on there: refused.
	call = end()
	answer(phone, deviceRPC(t, phone, koewire.MethodVoiceEnd), map[string]any{"ended": false})
	wantToolError(t, awaitTool(t, call), "no longer on for this session")
	quiet(pixel, mac)

	// Typed from the Mac app afterwards: refused, no device hears of it.
	tf.say(t, mac, "0b8f3c1e-2d4a-4f6b-9c8d-000000000002", "sigue", false)
	wantToolError(t, awaitTool(t, end()), "not spoken by the user")
	quiet(phone, pixel, mac)

	// Spoken from the Mac app, a local client: its connection is who the
	// record names.
	if last := tf.say(t, mac, "0b8f3c1e-2d4a-4f6b-9c8d-000000000003", "ahora por voz", true); last.Origin.DeviceID != mac.Welcome.ClientID {
		t.Fatalf("the spoken prompt is of %q, want the Mac app's connection %q", last.Origin.DeviceID, mac.Welcome.ClientID)
	}
	call = end()
	answer(mac, deviceRPC(t, mac, koewire.MethodVoiceEnd), map[string]any{"ended": true})
	wantToolOK(t, awaitTool(t, call), "Voice mode closed on Mac (mac_app)")
	quiet(phone, pixel)
}

// A device whose app does not announce voice_end (an app from before it)
// gets nothing and goes on as it was: the tool is refused.
func TestMcpEndVoiceModeOlderApp(t *testing.T) {
	f := newDeviceFixture(t, 1)
	tf := &toolFixture{deviceFixture: f, tools: mcptools.New(mcptools.Deps{
		Sessions: f.m, Lifecycle: f.m, Devices: f.svc, WebViews: f.m, Voice: f.m,
	})}
	phone, _ := f.koewirePhone(t, "iPhone")
	mac := tf.macApp(t, koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilityVoiceEnd)
	tf.say(t, phone, "0b8f3c1e-2d4a-4f6b-9c8d-000000000004", "qué tal va", true)
	wantToolError(t, awaitTool(t, tf.goTool(agenttext.VoiceEndTool, mcptools.Args{"reason": "x"})), "cannot close voice mode until it is updated")
	noRPC(t, phone, 100*time.Millisecond)
	noRPC(t, mac, 100*time.Millisecond)
	// It still serves what it did.
	if res := phone.Call(koewire.MethodEnginePing, &koewire.EnginePingParams{}); res.Error != nil {
		t.Fatalf("engine.ping after the refusal: %+v", res.Error)
	}
}
