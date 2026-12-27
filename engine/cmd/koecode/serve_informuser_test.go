// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/alerts"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// What Koe tells the user, on the real engine with fakeclaude as Koe: its
// inform_user gives one informational alert, koe_message, that opens Koe's
// chat, in alert.list but not in «what waits for you». A message of the
// engine to Koe does not withdraw it; the user writing to Koe does, from a
// device and from a local client alike. A Koe turn that ends in silence
// alerts nothing.
func TestServeAlertsInformUser(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	inform := func(text string) []script.Step {
		return []script.Step{
			{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "inform_user",
				Arguments: map[string]any{"text": text}}}}},
			script.Say("Avisado"), script.Stop(),
		}
	}
	r := startServeTCP(t, script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"Informa uno": inform("El plan va bien"),
			"Informa dos": inform("Ya está la rama"),
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}}, nil)
	testutil.SetHome(t, t.TempDir())

	var logA frameLog
	a := r.dialDeviceLogged(t, "iPhone", &logA)
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, a.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")
	if res := a.Call(koewire.MethodAlertUpdateSettings, &koewire.AlertUpdateSettingsParams{KoeMessage: ptr(true)}); res.Error != nil {
		t.Fatal(res.Error)
	}
	n := 0
	send := func(text string) {
		t.Helper()
		n++
		if res := a.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: koe.ID, MessageID: fmt.Sprintf("M%d", n), Text: text}); res.Error != nil {
			t.Fatalf("session.send: %+v", res.Error)
		}
	}
	koeIdle := func(reply string) {
		t.Helper()
		waitFor(t, 20*time.Second, "Koe's turn "+reply, func() bool {
			s, _ := r.engine.mgr.Session(koe.ID)
			if s.Activity != koewire.SessionActivityIdle {
				return false
			}
			for _, it := range r.engine.mgr.RecentChat(koe.ID) {
				if it.Kind == koewire.ChatItemKindAssistant && it.Assistant != nil && it.Assistant.Text == reply {
					return true
				}
			}
			return false
		})
	}
	koeAlerts := func() []koewire.Alert {
		t.Helper()
		var got []koewire.Alert
		for _, al := range listAlerts(t, a) {
			if al.SessionID != nil && *al.SessionID == koe.ID {
				got = append(got, al)
			}
		}
		return got
	}
	// told waits for Koe's message, the only alert of Koe's session.
	told := func(body string) koewire.Alert {
		t.Helper()
		var got koewire.Alert
		waitFor(t, alertWithin, "Koe's message "+body, func() bool {
			list := koeAlerts()
			if len(list) != 1 {
				return false
			}
			got = list[0]
			return true
		})
		if got.Reason != koewire.AlertReasonKoeMessage || got.Family != koewire.AlertFamilyInformsYou || !reflect.DeepEqual(got.Body, alerts.KoeMessageBody(body)) {
			t.Fatalf("Koe's message alert %+v", got)
		}
		if _, ok := alertOf(listWaiting(t, a), koe.ID, koewire.AlertReasonKoeMessage); ok {
			t.Fatal("Koe's message waits for the user")
		}
		return got
	}
	gone := func(why string) {
		t.Helper()
		waitFor(t, alertWithin, "Koe's message withdrawn "+why, func() bool { return len(koeAlerts()) == 0 })
	}

	// A Koe turn ended in silence alerts nothing.
	send("Hola")
	koeIdle("Hecho: Hola")
	r.engine.alerts.Reconcile()
	if got := koeAlerts(); len(got) != 0 {
		t.Fatalf("Koe's silent turn alerted: %+v", got)
	}

	// inform_user: one informational alert opening Koe's chat.
	send("Informa uno")
	koeIdle("Avisado")
	first := told("El plan va bien")

	// A message of the engine to Koe is not the user's: it stays.
	if err := r.engine.mgr.SendPrompt(context.Background(), koe.ID, session.Prompt{Text: "Del motor", Origin: provenance.App()}); err != nil {
		t.Fatal(err)
	}
	koeIdle("Hecho: Del motor")
	r.engine.alerts.Reconcile()
	if got := koeAlerts(); len(got) != 1 || got[0].ID != first.ID {
		t.Fatalf("after the engine's message to Koe: %+v", got)
	}

	// The user writes to Koe from a device: withdrawn.
	send("Gracias")
	gone("by a device")
	koeIdle("Hecho: Gracias")

	// Again, and the user writes from a local client: withdrawn.
	send("Informa dos")
	koeIdle("Avisado")
	second := told("Ya está la rama")
	if second.ID == first.ID {
		t.Fatal("a new message kept the old alert's id")
	}
	if code, _, errOut := r.clientCLI(t, "send", koe.ID, "Vale"); code != 0 {
		t.Fatalf("client send: %d %s", code, errOut)
	}
	gone("by a local client")
	koeIdle("Hecho: Vale")
}
