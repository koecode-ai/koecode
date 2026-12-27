// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// voiceClient is a connected client of voiceDevices: its target, whether it
// announced voice_end and whether its voice mode is on in the session asked.
type voiceClient struct {
	target   devices.Target
	canEnd   bool
	voiceOn  bool
	failWith error
}

// voiceDevices is a Devices over fixed clients, most recent first, that
// records every voice.end made as "client session".
type voiceDevices struct {
	clients []voiceClient
	calls   []string
}

func (d *voiceDevices) Able(method string) []devices.Target {
	var out []devices.Target
	for _, c := range d.clients {
		if method == koewire.MethodVoiceEnd && c.canEnd {
			out = append(out, c.target)
		}
	}
	return out
}

func (d *voiceDevices) Resolve(_, method string, _ devices.Where) (devices.Target, error) {
	if a := d.Able(method); len(a) > 0 {
		return a[0], nil
	}
	return devices.Target{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "none")
}

func (d *voiceDevices) Call(ctx context.Context, sessionID, method string, params any) (any, devices.Target, error) {
	tg, _ := d.Resolve(sessionID, method, devices.Where{})
	return d.CallOn(ctx, sessionID, method, tg.ClientID, params)
}

func (d *voiceDevices) CallOn(_ context.Context, sessionID, method, clientID string, _ any) (any, devices.Target, error) {
	for _, c := range d.clients {
		if c.target.ClientID != clientID || !c.canEnd || method != koewire.MethodVoiceEnd {
			continue
		}
		d.calls = append(d.calls, clientID+" "+sessionID)
		if c.failWith != nil {
			return nil, c.target, c.failWith
		}
		return &koewire.VoiceEndResult{Ended: c.voiceOn}, c.target, nil
	}
	return nil, devices.Target{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "client %s is not connected", clientID)
}

// voiceRecord is a Voice: the last prompt of each session, and the lines
// written, as "session: reason".
type voiceRecord struct {
	last  map[string]session.LastPrompt
	lines []string
}

func (v *voiceRecord) LastPrompt(id string) (session.LastPrompt, bool) {
	p, ok := v.last[id]
	return p, ok
}

func (v *voiceRecord) VoiceEndedByAgent(id, reason string) bool {
	v.lines = append(v.lines, id+": "+reason)
	return true
}

const (
	voiceSesA = "aaaaaaaa-0000-4000-8000-000000000001"
	voiceSesB = "aaaaaaaa-0000-4000-8000-000000000002"
	voiceSesC = "aaaaaaaa-0000-4000-8000-000000000003"
)

func voiceTarget(clientID, identity string, kind koewire.ClientKind, name string) devices.Target {
	return devices.Target{ClientID: clientID, Identity: identity, Kind: kind, Name: name, Role: koewire.RoleDevice}
}

// end_voice_mode closes voice mode on the device that sent the calling
// session's last prompt, only when that prompt was spoken, and on no other
// device and for no other session.
func TestEndVoiceMode(t *testing.T) {
	iphone := voiceClient{target: voiceTarget("conn-iphone", "dev-iphone", koewire.ClientKindIos, "iPhone"), canEnd: true, voiceOn: true}
	ipad := voiceClient{target: voiceTarget("conn-ipad", "dev-ipad", koewire.ClientKindIos, "iPad"), canEnd: true, voiceOn: true}
	mac := voiceClient{target: voiceTarget("conn-mac", "conn-mac", koewire.ClientKindMacApp, "Mac"), canEnd: true, voiceOn: true}
	spoken := func(identity string) session.LastPrompt {
		return session.LastPrompt{Voice: true, Origin: provenance.Device(identity, "")}
	}
	typed := func(identity string) session.LastPrompt {
		return session.LastPrompt{Origin: provenance.Device(identity, "")}
	}
	all := []voiceClient{mac, ipad, iphone}

	for _, c := range []struct {
		name    string
		clients []voiceClient
		last    map[string]session.LastPrompt
		caller  string
		reason  string
		// calls are the voice.end made; says is in the answer; line is the
		// chat line written ("" none).
		calls  []string
		says   string
		failed bool
		line   string
	}{
		{
			name: "spoken from the iPhone: only the iPhone", clients: all,
			last:   map[string]session.LastPrompt{voiceSesA: spoken("dev-iphone"), voiceSesB: spoken("dev-ipad")},
			caller: voiceSesA, reason: "parecía la tele",
			calls: []string{"conn-iphone " + voiceSesA}, says: "Voice mode closed on iPhone (ios).", line: voiceSesA + ": parecía la tele",
		},
		{
			name: "another session, spoken from the iPad: only the iPad", clients: all,
			last:   map[string]session.LastPrompt{voiceSesA: spoken("dev-iphone"), voiceSesB: spoken("dev-ipad")},
			caller: voiceSesB, reason: "me lo has pedido",
			calls: []string{"conn-ipad " + voiceSesB}, says: "Voice mode closed on iPad (ios).", line: voiceSesB + ": me lo has pedido",
		},
		{
			name: "spoken from the Mac app, a local client named by its connection", clients: all,
			last:   map[string]session.LastPrompt{voiceSesA: spoken("conn-mac")},
			caller: voiceSesA, reason: "x",
			calls: []string{"conn-mac " + voiceSesA}, says: "Voice mode closed on Mac (mac_app).", line: voiceSesA + ": x",
		},
		{
			name: "last prompt typed: refused, though another session's was spoken", clients: all,
			last:   map[string]session.LastPrompt{voiceSesA: typed("dev-iphone"), voiceSesB: spoken("dev-iphone")},
			caller: voiceSesA, reason: "x", failed: true, says: notSpoken,
		},
		{
			name: "no prompt of this session: refused, though another session's was spoken", clients: all,
			last:   map[string]session.LastPrompt{voiceSesB: spoken("dev-iphone")},
			caller: voiceSesC, reason: "x", failed: true, says: notSpoken,
		},
		{
			name: "the engine's own message came last: refused", clients: all,
			last:   map[string]session.LastPrompt{voiceSesA: {Origin: provenance.Digest()}},
			caller: voiceSesA, reason: "x", failed: true, says: notSpoken,
		},
		{
			name: "a prompt the engine did not type came last: refused", clients: all,
			last:   map[string]session.LastPrompt{voiceSesA: {}},
			caller: voiceSesA, reason: "x", failed: true, says: notSpoken,
		},
		{
			name: "the device that spoke is gone: no other device is closed", clients: []voiceClient{mac, ipad},
			last:   map[string]session.LastPrompt{voiceSesA: spoken("dev-iphone")},
			caller: voiceSesA, reason: "x", failed: true, says: speakerGone,
		},
		{
			name:    "the device that spoke has an app without voice_end: no other device is closed",
			clients: []voiceClient{mac, ipad, {target: iphone.target, voiceOn: true}},
			last:    map[string]session.LastPrompt{voiceSesA: spoken("dev-iphone")},
			caller:  voiceSesA, reason: "x", failed: true, says: speakerGone,
		},
		{
			name:    "voice is no longer on there: refused, no line",
			clients: []voiceClient{mac, {target: iphone.target, canEnd: true}},
			last:    map[string]session.LastPrompt{voiceSesA: spoken("dev-iphone")},
			caller:  voiceSesA, reason: "x", failed: true,
			calls: []string{"conn-iphone " + voiceSesA}, says: voiceNotOnHere,
		},
		{
			name: "the device does not answer: the failure, no line",
			clients: []voiceClient{mac, {target: iphone.target, canEnd: true, voiceOn: true,
				failWith: rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the client did not answer")}},
			last:   map[string]session.LastPrompt{voiceSesA: spoken("dev-iphone")},
			caller: voiceSesA, reason: "x", failed: true,
			calls: []string{"conn-iphone " + voiceSesA}, says: "the client did not answer",
		},
		{
			name: "two connections of the device: the most recent",
			clients: []voiceClient{
				{target: voiceTarget("conn-iphone-2", "dev-iphone", koewire.ClientKindIos, "iPhone"), canEnd: true, voiceOn: true}, iphone, mac},
			last:   map[string]session.LastPrompt{voiceSesA: spoken("dev-iphone")},
			caller: voiceSesA, reason: "x",
			calls: []string{"conn-iphone-2 " + voiceSesA}, says: "Voice mode closed on iPhone (ios).", line: voiceSesA + ": x",
		},
		{
			name: "a blank reason: refused", clients: all,
			last:   map[string]session.LastPrompt{voiceSesA: spoken("dev-iphone")},
			caller: voiceSesA, reason: "   ", failed: true, says: "Missing required parameter: reason",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			dev := &voiceDevices{clients: c.clients}
			rec := &voiceRecord{last: c.last}
			tl := New(Deps{Devices: dev, Voice: rec})
			res := tl.Run(Call{Ctx: context.Background(), Session: c.caller}, agenttext.VoiceEndTool, Args{"reason": c.reason})
			text, failed := resultText(t, res)
			if failed != c.failed || !strings.Contains(text, c.says) {
				t.Errorf("answer (error %v): %q, want (error %v) one saying %q", failed, text, c.failed, c.says)
			}
			if !slices.Equal(dev.calls, c.calls) {
				t.Errorf("voice.end calls %q, want %q", dev.calls, c.calls)
			}
			var lines []string
			if c.line != "" {
				lines = []string{c.line}
			}
			if !slices.Equal(rec.lines, lines) {
				t.Errorf("chat lines %q, want %q", rec.lines, lines)
			}
		})
	}
}

// Without device rpcs or the sessions' record the tool says so and closes
// nothing.
func TestEndVoiceModeUnavailable(t *testing.T) {
	for name, deps := range map[string]Deps{
		"no devices": {Voice: &voiceRecord{}},
		"no record":  {Devices: &voiceDevices{}},
	} {
		res := New(deps).Run(Call{Ctx: context.Background(), Session: voiceSesA}, agenttext.VoiceEndTool, Args{"reason": "x"})
		if text, failed := resultText(t, res); !failed || !strings.Contains(text, noDevices) {
			t.Errorf("%s: %q (error %v)", name, text, failed)
		}
	}
}
