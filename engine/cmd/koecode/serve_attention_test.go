// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The engine's alerts end to end: one event, one id, the same on the
// connection of a device that is connected and in the push to every
// device registered, and one withdrawal on each once it is resolved.

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// alertWithin is the bound for each alert to reach the relay.
const alertWithin = 5 * time.Second

// pushOf opens a push of the fake relay: an alert's id, or a withdrawal's.
func pushOf(t *testing.T, p pushrelaytest.Push) (kind, id string) {
	t.Helper()
	var v struct {
		ID    string         `json:"id"`
		Alert *koewire.Alert `json:"alert"`
	}
	if err := json.Unmarshal(p.Plain, &v); err != nil {
		t.Fatal(err)
	}
	if v.Alert != nil {
		return p.Kind, v.Alert.ID
	}
	return p.Kind, v.ID
}

// An escalation Koe opens reaches device A, connected and registered, as
// alert.upsert and in waiting.list, and both A's and B's phones by push,
// all with the same id; answering it removes it from A's connection and
// withdraws it from both phones once. Its topic is the alert's title, and
// its question without it the body (one without a topic: the story's
// TestServeAlertsWaitingAndSwitches). The switches are the user's: cli may
// not change them, and the escalation stays with both off.
func TestServeAlertsOneIDOnEveryDevice(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	fake := pushrelaytest.New(t)
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	r := startServeTCP(t, script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"Ask": {
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "post_decision", Arguments: map[string]any{
					"topic": "Telemetry", "title": "MQTT or HTTP?", "context": "telemetry", "options": []any{"MQTT", "HTTP"}, "recommendation": 0,
				}}}}},
				script.Say("Asked"), script.Stop(),
			},
		},
		Default: []script.Step{script.Say("Done: {{prompt}}"), script.Stop()},
	}}}}, func(h *serveHooks) {
		h.pushRelay = func(o *pushrelay.Options) {
			o.Config, o.HTTP = pushrelay.Config{BaseURL: fake.URL(), Audience: pushrelaytest.Audience}, fake.Client()
			_, cert := o.Identity.Current()
			fake.SetEngine(pushrelaytest.EngineOf(cert))
		}
	})
	testutil.SetHome(t, t.TempDir())

	// B registers and goes away; A stays connected.
	phoneB := pushrelaytest.NewPhone(t, "fcm-token:B")
	fake.AddPhone(phoneB)
	b := r.dialDeviceKoeWire(t, "Pixel")
	permitB := fake.PhonePermit("fcm", "", phoneB.Token)
	if res := b.Call(koewire.MethodDeviceRegisterPush, &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderFcm,
		Token: &phoneB.Token, Keys: &koewire.PushKeys{P256dh: phoneB.P256dh(), Auth: phoneB.Auth()}, RelayPermit: &permitB}); res.Error != nil {
		t.Fatal(res.Error)
	}
	b.Close()
	phoneA := pushrelaytest.NewPhone(t, iphoneToken)
	fake.AddPhone(phoneA)
	a := r.dialDeviceKoeWire(t, "iPhone")
	registerAPNs(t, fake, a, phoneA, koewire.ApnsEnvironmentProduction)
	if got := rpctest.Decode[koewire.AlertListResult](t, a.Call(koewire.MethodAlertList, &koewire.AlertListParams{})); len(got.Alerts) != 0 {
		t.Fatalf("alerts before any event: %+v", got.Alerts)
	}

	// The switches: cli may read them, not change them; a device turns
	// both off, which an escalation ignores.
	cli := r.dialKoeWire(t)
	if res := cli.Call(koewire.MethodAlertUpdateSettings, &koewire.AlertUpdateSettingsParams{NeedsYou: ptr(false)}); res.Error == nil ||
		res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("alert.update_settings from cli: %+v", res.Error)
	}
	set := rpctest.Decode[koewire.AlertUpdateSettingsResult](t, a.Call(koewire.MethodAlertUpdateSettings,
		&koewire.AlertUpdateSettingsParams{NeedsYou: ptr(false), TurnEnded: ptr(false)}))
	if set.Settings.NeedsYou || *set.Settings.TurnEnded {
		t.Fatalf("settings %+v", set.Settings)
	}
	if got := rpctest.Decode[koewire.AlertSettingsResult](t, cli.Call(koewire.MethodAlertSettings, &koewire.AlertSettingsParams{})); !reflect.DeepEqual(got.Settings, set.Settings) {
		t.Fatalf("alert.settings %+v, want %+v", got.Settings, set.Settings)
	}

	koe := rpctest.Decode[koewire.KoeEnsureResult](t, cli.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")
	if turn := clientJSON[client.Turn](t, r, "send", koe.ID, "Ask", "--wait"); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("Koe's turn %+v", turn)
	}
	readMCPCalls(t, out, "Ask", 1)

	up, _ := testclient.ExpectKoeWire[koewire.AlertUpsert](t, a, nil)
	id := up.Alert.ID
	if up.Alert.Family != koewire.AlertFamilyEscalation || up.Alert.DecisionID == nil || id == "" {
		t.Fatalf("alert %+v", up.Alert)
	}
	if up.Alert.Title.Text != "Telemetry" || up.Alert.Body.Code != "alert_decision" || up.Alert.Body.Text != "Decide: MQTT or HTTP?" {
		t.Fatalf("alert's title %+v and body %+v", up.Alert.Title, up.Alert.Body)
	}
	var pushes []pushrelaytest.Push
	testutil.Eventually(t, "a push to each phone", alertWithin, func() bool {
		pushes = fake.Pushes()
		return len(pushes) >= 2
	})
	for _, p := range pushes {
		if kind, got := pushOf(t, p); kind != "alert" || got != id {
			t.Fatalf("push %s %s, want alert %s", kind, got, id)
		}
	}
	if got := rpctest.Decode[koewire.AlertListResult](t, a.Call(koewire.MethodAlertList, &koewire.AlertListParams{})); len(got.Alerts) != 1 || got.Alerts[0].ID != id {
		t.Fatalf("alert.list %+v", got.Alerts)
	}
	if got := rpctest.Decode[koewire.WaitingListResult](t, a.Call(koewire.MethodWaitingList, &koewire.WaitingListParams{})); len(got.Alerts) != 1 || got.Alerts[0].ID != id {
		t.Fatalf("waiting.list %+v", got.Alerts)
	}

	// Answered: removed from A, withdrawn once from each phone, and no
	// second alert by push.
	// The removal may come before the call's result.
	res, before := a.CallKeep(koewire.MethodDecisionAnswer, &koewire.DecisionAnswerParams{DecisionID: *up.Alert.DecisionID, OptionIndex: ptr(int64(0))})
	if res.Error != nil {
		t.Fatalf("decision.answer: %+v", res.Error)
	}
	removed, _ := testclient.ExpectKoeWireAfter[koewire.AlertRemoved](t, a, before, nil)
	if removed.AlertID != id {
		t.Fatalf("removed %q, want %q", removed.AlertID, id)
	}
	testutil.Eventually(t, "a withdrawal from each phone", alertWithin, func() bool {
		pushes = fake.Pushes()
		return len(pushes) >= 4
	})
	time.Sleep(200 * time.Millisecond)
	pushes = fake.Pushes()
	kinds := map[string]int{}
	for _, p := range pushes {
		kind, got := pushOf(t, p)
		if got != id {
			t.Fatalf("push about %q, want %q", got, id)
		}
		kinds[kind]++
	}
	if kinds["alert"] != 2 || kinds["resolved"] != 2 || len(pushes) != 4 {
		t.Fatalf("pushes by kind %v", kinds)
	}
	if got := rpctest.Decode[koewire.WaitingListResult](t, a.Call(koewire.MethodWaitingList, &koewire.WaitingListParams{})); len(got.Alerts) != 0 {
		t.Fatalf("waiting.list after the answer %+v", got.Alerts)
	}
}
