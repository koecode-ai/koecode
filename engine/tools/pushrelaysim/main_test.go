// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/engine/internal/wire/koewire"
)

// The engine's relay client registers the made-up iPhone with the tool
// and pushes to it; /_sim/pushes shows the decrypted alert, never the
// token.
func TestPushesReachThePhone(t *testing.T) {
	sim, phone, err := start()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux(sim, phone))
	t.Cleanup(srv.Close)
	id, err := identity.New("sim test")
	if err != nil {
		t.Fatal(err)
	}
	r, err := pushrelay.Open(pushrelay.Options{Config: pushrelay.Config{BaseURL: srv.URL, Audience: "push.test"},
		Dir: t.TempDir(), Identity: id, EngineID: id.EngineID, HTTP: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	if err := r.Register("iphone", pushrelay.Registration{Provider: koewire.PushProviderApns, Environment: koewire.ApnsEnvironmentProduction,
		Token: phone.Token, P256dh: phone.P256dh(), Auth: phone.Auth(), Permit: simPermit(t, srv.URL, id, "production", phone.Token)}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := r.Post("alert-1", simAlert(koewire.Text{Code: "alert_turn_ended", Text: "Finished its turn."})).Wait(ctx)
	if err != nil || res.Sent() != 1 {
		t.Fatalf("post: %+v %v", res, err)
	}
	resp, err := http.Get(srv.URL + "/_sim/pushes")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got []push
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Platform != "apns" || got[0].Environment != "production" || got[0].Token != "<token>" ||
		got[0].Kind != "alert" || !strings.Contains(string(got[0].Plain), `"alert_turn_ended"`) {
		t.Fatalf("pushes %+v", got)
	}
}

// With -any, a token that is not the made-up iPhone's gets the push too,
// as its ciphertext only.
func TestAnyTokenKeepsTheCiphertext(t *testing.T) {
	sim, phone, err := start()
	if err != nil {
		t.Fatal(err)
	}
	sim.AcceptAnyToken()
	srv := httptest.NewServer(mux(sim, phone))
	t.Cleanup(srv.Close)
	id, err := identity.New("sim test")
	if err != nil {
		t.Fatal(err)
	}
	r, err := pushrelay.Open(pushrelay.Options{Config: pushrelay.Config{BaseURL: srv.URL, Audience: "push.test"},
		Dir: t.TempDir(), Identity: id, EngineID: id.EngineID, HTTP: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	other, err := pushrelaytest.MakePhone(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Register("ipad", pushrelay.Registration{Provider: koewire.PushProviderApns, Environment: koewire.ApnsEnvironmentDevelopment,
		Token: other.Token, P256dh: other.P256dh(), Auth: other.Auth(), Permit: simPermit(t, srv.URL, id, "sandbox", other.Token)}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if res, err := r.Post("alert-2", simAlert(koewire.Text{Code: "x", Text: "x"})).Wait(ctx); err != nil || res.Sent() != 1 {
		t.Fatalf("post: %+v %v", res, err)
	}
	resp, err := http.Get(srv.URL + "/_sim/pushes")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got []push
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Token != other.Token || got[0].Environment != "sandbox" || got[0].Payload == "" || string(got[0].Plain) != "null" {
		t.Fatalf("pushes %+v", got)
	}
	plain, err := other.Open(mustDecode(t, got[0].Payload))
	if err != nil || !strings.Contains(string(plain), `"alert-2"`) {
		t.Fatalf("the ciphertext does not open with the device's keys: %v", err)
	}
}

func mustDecode(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// simAlert is a turn end of a session called Build, with body.
func simAlert(body koewire.Text) koewire.Alert {
	return koewire.Alert{Family: koewire.AlertFamilyInformsYou, Reason: koewire.AlertReasonTurnEnded,
		Title: koewire.Text{Code: "push_title", Text: "Build", Args: map[string]any{"title": "Build"}}, Body: body, Since: 1}
}

// simPermit is the permit /_sim/permit gives a phone of token for the
// engine id, in the APNs environment env, as the app would get it.
func simPermit(t *testing.T, base string, id *identity.Identity, env, token string) string {
	t.Helper()
	_, cert := id.Current()
	body, _ := json.Marshal(map[string]string{"engine": pushrelaytest.EngineOf(cert), "platform": "apns", "environment": env, "token": token})
	resp, err := http.Post(base+"/_sim/permit", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		RelayPermit string `json:"relay_permit"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK || out.RelayPermit == "" {
		t.Fatalf("/_sim/permit: %d %v", resp.StatusCode, err)
	}
	return out.RelayPermit
}
