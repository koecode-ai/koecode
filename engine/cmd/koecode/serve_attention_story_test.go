// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The engine's alerts on the real engine, with fakeclaude as every agent
// and a fake push relay: a session's permission is one alert with one id
// on the connection and in each phone's push, withdrawn once wherever it
// went whatever ends it, and the same across a restart.

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// alertsSeen is what a client's frames said of the alerts.
type alertsSeen struct {
	upserts  map[string]int
	removed  map[string]int
	waiting  []koewire.WaitingChanged
	settings []koewire.AlertSettings
}

func seenAlerts(t *testing.T, log *frameLog) alertsSeen {
	t.Helper()
	s := alertsSeen{upserts: map[string]int{}, removed: map[string]int{}}
	for _, raw := range log.all() {
		f, err := koewire.Decode(raw)
		if err != nil {
			continue
		}
		switch m := f.Msg.(type) {
		case *koewire.AlertUpsert:
			s.upserts[m.Alert.ID]++
		case *koewire.AlertRemoved:
			s.removed[m.AlertID]++
		case *koewire.WaitingChanged:
			s.waiting = append(s.waiting, *m)
		case *koewire.AlertSettingsChanged:
			s.settings = append(s.settings, m.Settings)
		}
	}
	return s
}

// dialDeviceLogged is dialDeviceKoeWire whose frames also go to log.
func (r *serveRun) dialDeviceLogged(t *testing.T, name string, log *frameLog) *testclient.KoeWire {
	t.Helper()
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.Add(name, cert.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{
		Addr: r.tcpAddr(t), Certificate: &cert, FP: r.engine.id.FingerprintHex(), OnFrame: log.add})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	return testclient.ConnectKoeWire(t, raw, true)
}

// pushesAbout counts the fake relay's pushes about id, by kind.
func pushesAbout(t *testing.T, fake *pushrelaytest.Server, id string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, p := range fake.Pushes() {
		if kind, got := pushOf(t, p); got == id {
			out[kind]++
		}
	}
	return out
}

func alertIDs(list []koewire.Alert) []string {
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, a.ID)
	}
	return out
}

func listAlerts(t *testing.T, c *testclient.KoeWire) []koewire.Alert {
	t.Helper()
	return rpctest.Decode[koewire.AlertListResult](t, c.Call(koewire.MethodAlertList, &koewire.AlertListParams{})).Alerts
}

func listWaiting(t *testing.T, c *testclient.KoeWire) []koewire.Alert {
	t.Helper()
	return rpctest.Decode[koewire.WaitingListResult](t, c.Call(koewire.MethodWaitingList, &koewire.WaitingListParams{})).Alerts
}

// alertOf is the alert in list of session id for reason; false if none.
func alertOf(list []koewire.Alert, sessionID string, reason koewire.AlertReason) (koewire.Alert, bool) {
	for _, a := range list {
		if a.Reason == reason && a.SessionID != nil && *a.SessionID == sessionID {
			return a, true
		}
	}
	return koewire.Alert{}, false
}

// One permission is one alert, the same id on A's connection (connected and
// registered) and in the push to A's and B's phones (B only registered);
// repeated reconciliations send nothing more; a client that connects gets it
// in alert.list; it is withdrawn once from each phone and removed on A when
// it is answered by a client, in the agent's terminal, when its session stops
// and when its session is deleted; the engine's resyncs of the bus change
// none of it. Across a restart an open escalation keeps its id with no new
// push, and a permission that ended with the engine is withdrawn from the
// phones it reached. The switches survive the restart.
func TestServeAlertsPermissionStory(t *testing.T) {
	fake := pushrelaytest.New(t)
	data, cwd := t.TempDir(), t.TempDir()
	sc := script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"borra": {
				{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "rm -rf build"}, Permission: true}},
				script.Say("Borrado"), script.Stop(),
			},
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}}
	edit := func(h *serveHooks) {
		h.pushRelay = func(o *pushrelay.Options) {
			o.Config, o.HTTP = pushrelay.Config{BaseURL: fake.URL(), Audience: pushrelaytest.Audience}, fake.Client()
			_, cert := o.Identity.Current()
			fake.SetEngine(pushrelaytest.EngineOf(cert))
		}
	}
	r := startServeFlags(t, data, cwd, sc, edit, []string{serveTCP})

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
	var logA frameLog
	a := r.dialDeviceLogged(t, "iPhone", &logA)
	registerAPNs(t, fake, a, phoneA, koewire.ApnsEnvironmentProduction)

	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	s1 := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "s1", "--permission-mode", "default")
	s2 := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "s2", "--permission-mode", "default")
	cli := r.dialKoeWire(t)

	// ask has session id ask for a permission and returns its alert's id,
	// once A has it and both phones got it by push.
	n := 0
	ask := func(id string) string {
		t.Helper()
		n++
		if res := cli.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: fmt.Sprintf("M%d", n), Text: "borra"}); res.Error != nil {
			t.Fatalf("session.send: %+v", res.Error)
		}
		var alert koewire.Alert
		testutil.Eventually(t, "the permission's alert", alertWithin, func() bool {
			var ok bool
			alert, ok = alertOf(listAlerts(t, cli), id, koewire.AlertReasonPermission)
			return ok
		})
		if alert.Family != koewire.AlertFamilyNeedsYou || alert.Reply == nil || alert.Reply.Kind != koewire.AlertReplyKindPermission {
			t.Fatalf("permission alert %+v", alert)
		}
		testutil.Eventually(t, "the permission on A and in both pushes", alertWithin, func() bool {
			return seenAlerts(t, &logA).upserts[alert.ID] >= 1 && pushesAbout(t, fake, alert.ID)["alert"] == 2
		})
		return alert.ID
	}
	// withdrawn waits for id's removal on A and its withdrawal from both
	// phones, and checks it was alerted once by push.
	withdrawn := func(id, what string) {
		t.Helper()
		testutil.Eventually(t, what+": the alert withdrawn everywhere", alertWithin, func() bool {
			return seenAlerts(t, &logA).removed[id] == 1 && pushesAbout(t, fake, id)["resolved"] == 2
		})
		if got := pushesAbout(t, fake, id); got["alert"] != 2 || got["resolved"] != 2 {
			t.Fatalf("%s: pushes about %s %v", what, id, got)
		}
		if slices.Contains(alertIDs(listAlerts(t, cli)), id) {
			t.Fatalf("%s: %s still in alert.list", what, id)
		}
	}

	// Answered by a client.
	x := ask(s1.ID)
	before := len(fake.Pushes())
	for range 3 {
		r.engine.attentionResync()
		r.engine.alerts.Reconcile()
	}
	if got := alertIDs(listAlerts(t, cli)); !slices.Equal(got, []string{x}) {
		t.Fatalf("alert.list after the resyncs %v, want [%s]", got, x)
	}
	var logC frameLog
	c := r.dialDeviceLogged(t, "iPad", &logC)
	if got := alertIDs(listAlerts(t, c)); !slices.Equal(got, []string{x}) {
		t.Fatalf("alert.list after hello %v, want [%s]", got, x)
	}
	time.Sleep(200 * time.Millisecond)
	if got := len(fake.Pushes()); got != before {
		t.Fatalf("%d pushes after the reconciliations, want %d", got, before)
	}
	if res := cli.Call(koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: s1.ID, RequestID: openRequest(t, r, s1.ID), Decision: koewire.PermissionAnswerParamsDecisionAllow}); res.Error != nil {
		t.Fatalf("permission.answer: %+v", res.Error)
	}
	withdrawn(x, "answered")
	testutil.Eventually(t, "C told of the withdrawal", alertWithin, func() bool { return seenAlerts(t, &logC).removed[x] == 1 })

	// Answered in the agent's own terminal: the engine learns it from the
	// agent, and withdraws it all the same.
	waitState(t, r, s1.ID, "ready")
	x = ask(s1.ID)
	tm, err := r.engine.mgr.Terminal(s1.ID, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	r.engine.mgr.TerminalInput(s1.ID, term.SlotAgent, provenance.Local("mac", "Mac"), []byte("1"))
	if err := tm.Write([]byte("1")); err != nil {
		t.Fatal(err)
	}
	withdrawn(x, "answered in the terminal")

	// Its session stopped.
	waitState(t, r, s1.ID, "ready")
	x = ask(s1.ID)
	if res := cli.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: s1.ID}); res.Error != nil {
		t.Fatalf("session.close: %+v", res.Error)
	}
	withdrawn(x, "stopped")

	// Its session deleted.
	x = ask(s2.ID)
	if res := cli.Call(koewire.MethodSessionDelete, &koewire.SessionDeleteParams{SessionID: s2.ID}); res.Error != nil {
		t.Fatalf("session.delete: %+v", res.Error)
	}
	withdrawn(x, "deleted")

	// Before the restart: a permission open, an escalation open and the
	// session reply switch on.
	open := ask(s1.ID)
	esc, _, err := r.engine.decisions.Post(autonomy.Decision{Kind: autonomy.DecisionAction, Title: "Firma la versión", Context: "Hace falta tu firma", Urgency: autonomy.UrgencyNormal})
	if err != nil {
		t.Fatal(err)
	}
	var escID string
	testutil.Eventually(t, "the escalation's alert", alertWithin, func() bool {
		for _, al := range listAlerts(t, cli) {
			if al.DecisionID != nil && strings.EqualFold(*al.DecisionID, esc.ID) {
				escID = al.ID
			}
		}
		return escID != "" && pushesAbout(t, fake, escID)["alert"] == 2
	})
	set := rpctest.Decode[koewire.AlertUpdateSettingsResult](t, a.Call(koewire.MethodAlertUpdateSettings, &koewire.AlertUpdateSettingsParams{TurnEnded: ptr(true)}))
	if !set.Settings.NeedsYou || !*set.Settings.TurnEnded {
		t.Fatalf("settings %+v", set.Settings)
	}
	testutil.Eventually(t, "C told of the switch", alertWithin, func() bool {
		ss := seenAlerts(t, &logC).settings
		return len(ss) == 1 && *ss[0].TurnEnded
	})

	r.stopServe(t)
	r = startServeFlags(t, data, cwd, sc, edit, []string{serveTCP})
	cli = r.dialKoeWire(t)
	testutil.Eventually(t, "the ended permission withdrawn from both phones", alertWithin, func() bool {
		return pushesAbout(t, fake, open)["resolved"] == 2
	})
	if got := alertIDs(listAlerts(t, cli)); !slices.Contains(got, escID) || slices.Contains(got, open) {
		t.Fatalf("alert.list after the restart %v: want %s, not %s", got, escID, open)
	}
	if got := pushesAbout(t, fake, escID); got["alert"] != 2 || got["resolved"] != 0 {
		t.Fatalf("pushes about the open escalation after the restart %v", got)
	}
	if got := rpctest.Decode[koewire.AlertSettingsResult](t, cli.Call(koewire.MethodAlertSettings, &koewire.AlertSettingsParams{})).Settings; !got.NeedsYou || !*got.TurnEnded {
		t.Fatalf("settings after the restart %+v", got)
	}
}

// «What waits for you» is the sessions waiting for the user and Koe's open
// escalations, newest first, the same through waiting.list and
// waiting.changed; the four switches only say what sounds: with both off a
// permission waits and sounds nothing, and an escalation still sounds. A
// local cli client reads them and cannot change them; the change reaches
// every client (their persistence across a restart is in
// TestServeAlertsPermissionStory).
func TestServeAlertsWaitingAndSwitches(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"borra": {
				{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "rm -rf build"}, Permission: true}},
				script.Say("Borrado"), script.Stop(),
			},
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}}
	r := startServeFlags(t, t.TempDir(), t.TempDir(), sc, nil, []string{serveTCP})
	var logA frameLog
	a := r.dialDeviceLogged(t, "iPhone", &logA)
	cli := r.dialKoeWire(t)

	// The defaults: waiting alerts on, session replies off; cli reads them and
	// may not change them.
	if got := rpctest.Decode[koewire.AlertSettingsResult](t, cli.Call(koewire.MethodAlertSettings, &koewire.AlertSettingsParams{})).Settings; !got.NeedsYou || *got.TurnEnded {
		t.Fatalf("default settings %+v", got)
	}
	if res := cli.Call(koewire.MethodAlertUpdateSettings, &koewire.AlertUpdateSettingsParams{NeedsYou: ptr(false)}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("alert.update_settings from cli: %+v, want unauthorized", res.Error)
	}
	if len(listWaiting(t, a)) != 0 {
		t.Fatal("something waits for the user at the start")
	}

	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	s1 := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "s1", "--permission-mode", "default")
	if res := cli.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: s1.ID, MessageID: "M1", Text: "borra"}); res.Error != nil {
		t.Fatalf("session.send: %+v", res.Error)
	}
	var perm koewire.Alert
	testutil.Eventually(t, "the permission waiting for the user", alertWithin, func() bool {
		var ok bool
		perm, ok = alertOf(listWaiting(t, cli), s1.ID, koewire.AlertReasonPermission)
		return ok
	})
	if _, ok := alertOf(listAlerts(t, a), s1.ID, koewire.AlertReasonPermission); !ok {
		t.Fatal("the permission does not sound with waiting alerts on")
	}
	testutil.Eventually(t, "waiting.changed with the permission", alertWithin, func() bool {
		w := seenAlerts(t, &logA).waiting
		return len(w) > 0 && slices.Equal(alertIDs(w[len(w)-1].Alerts), []string{perm.ID})
	})

	// Waiting and reply switches off, told to every client: the permission stops
	// sounding and still waits.
	set := rpctest.Decode[koewire.AlertUpdateSettingsResult](t, a.Call(koewire.MethodAlertUpdateSettings, &koewire.AlertUpdateSettingsParams{NeedsYou: ptr(false), TurnEnded: ptr(false)}))
	if set.Settings.NeedsYou || *set.Settings.TurnEnded {
		t.Fatalf("settings %+v", set.Settings)
	}
	testutil.Eventually(t, "the permission silenced", alertWithin, func() bool {
		_, sounds := alertOf(listAlerts(t, cli), s1.ID, koewire.AlertReasonPermission)
		return !sounds && seenAlerts(t, &logA).removed[perm.ID] == 1
	})
	if got := alertIDs(listWaiting(t, cli)); !slices.Equal(got, []string{perm.ID}) {
		t.Fatalf("waiting with the switches off %v, want [%s]", got, perm.ID)
	}
	if got := rpctest.Decode[koewire.AlertSettingsResult](t, cli.Call(koewire.MethodAlertSettings, &koewire.AlertSettingsParams{})).Settings; got.NeedsYou || *got.TurnEnded {
		t.Fatalf("settings read by cli %+v", got)
	}

	// An escalation sounds with both off, and waits first, the newest.
	esc, _, err := r.engine.decisions.Post(autonomy.Decision{Kind: autonomy.DecisionAction, Title: "Firma", Context: "Tu firma", Urgency: autonomy.UrgencyNormal})
	if err != nil {
		t.Fatal(err)
	}
	isEsc := func(al koewire.Alert) bool {
		return al.Family == koewire.AlertFamilyEscalation && al.DecisionID != nil && strings.EqualFold(*al.DecisionID, esc.ID)
	}
	var escAlert koewire.Alert
	testutil.Eventually(t, "the escalation sounding and waiting", alertWithin, func() bool {
		list := listAlerts(t, cli)
		if len(list) != 1 || !isEsc(list[0]) {
			return false
		}
		escAlert = list[0]
		w := listWaiting(t, cli)
		return len(w) == 2 && isEsc(w[0]) && w[1].ID == perm.ID
	})
	// Without a topic, Koe's name is its title and its whole title the body.
	if escAlert.Title.Text != "Koe" || escAlert.Body.Code != "alert_action" || escAlert.Body.Text != "Your turn: Firma" {
		t.Fatalf("escalation's title %+v and body %+v", escAlert.Title, escAlert.Body)
	}
	testutil.Eventually(t, "waiting.changed with both", alertWithin, func() bool {
		w := seenAlerts(t, &logA).waiting
		return len(w) > 0 && slices.Equal(alertIDs(w[len(w)-1].Alerts), []string{escAlert.ID, perm.ID})
	})

	// Answered, the permission leaves «what waits for you».
	if res := cli.Call(koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: s1.ID, RequestID: openRequest(t, r, s1.ID), Decision: koewire.PermissionAnswerParamsDecisionAllow}); res.Error != nil {
		t.Fatalf("permission.answer: %+v", res.Error)
	}
	testutil.Eventually(t, "waiting.changed without the permission", alertWithin, func() bool {
		w := seenAlerts(t, &logA).waiting
		return len(w) > 0 && slices.Equal(alertIDs(w[len(w)-1].Alerts), []string{escAlert.ID}) &&
			slices.Equal(alertIDs(listWaiting(t, cli)), []string{escAlert.ID})
	})
}
