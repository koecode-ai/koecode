// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/engine/internal/wire/koewire"
)

// An iPhone's token, as the app sends it: hex digits.
func apnsToken(b string) string { return strings.Repeat(b, 32) }

func TestAnAPNsDeviceIsPushedInItsEnvironment(t *testing.T) {
	h := newHarness(t)
	dev := pushrelaytest.NewPhone(t, apnsToken("0a"))
	prod := pushrelaytest.NewPhone(t, apnsToken("0b"))
	h.fake.AddPhone(dev)
	h.fake.AddPhone(prod)
	if err := h.relay.Register("iphone-debug", h.with(apnsRegOf(dev, koewire.ApnsEnvironmentDevelopment))); err != nil {
		t.Fatal(err)
	}
	if err := h.relay.Register("iphone", h.with(apnsRegOf(prod, koewire.ApnsEnvironmentProduction))); err != nil {
		t.Fatal(err)
	}
	h.phone("pixel", "token-a")
	h.settle()
	if res := h.post(escalationAlert("decision:1")); res.Sent() != 3 {
		t.Fatalf("results %v", results(res))
	}
	got := map[string]string{}
	for _, p := range h.fake.Pushes() {
		got[p.Token] = p.Platform + "/" + p.Environment
		if pl := decode[koewire.PushPayload](t, p.Plain); pl.Alert.Reason != koewire.AlertReasonEscalation {
			t.Fatalf("plaintext %s", p.Plain)
		}
	}
	// Development is the relay's sandbox; fcm has no environment.
	if got[dev.Token] != "apns/sandbox" || got[prod.Token] != "apns/production" || got["token-a"] != "fcm/" {
		t.Fatalf("destinations %v", got)
	}
}

func TestAnotherEnvironmentIsAnotherPermit(t *testing.T) {
	h := newHarness(t)
	p := pushrelaytest.NewPhone(t, apnsToken("0c"))
	h.fake.AddPhone(p)
	if err := h.relay.Register("iphone", h.with(apnsRegOf(p, koewire.ApnsEnvironmentDevelopment))); err != nil {
		t.Fatal(err)
	}
	// A TestFlight build of the same install says production, with the
	// permit the relay gave it for production: the push goes there.
	if err := h.relay.Register("iphone", h.with(apnsRegOf(p, koewire.ApnsEnvironmentProduction))); err != nil {
		t.Fatal(err)
	}
	h.post(escalationAlert(""))
	if ps := h.fake.Pushes(); len(ps) != 1 || ps[0].Environment != "production" {
		t.Fatalf("pushes %+v", ps)
	}
	if n := h.fake.Registrations(); n != 0 {
		t.Fatalf("the engine called /v1/register %d times", n)
	}
}

func TestUnregisterOnlyTheProviderNamed(t *testing.T) {
	h := newHarness(t)
	p := pushrelaytest.NewPhone(t, apnsToken("0d"))
	h.fake.AddPhone(p)
	if err := h.relay.Register("iphone", apnsRegOf(p, koewire.ApnsEnvironmentProduction)); err != nil {
		t.Fatal(err)
	}
	fcm, apns := koewire.PushProviderFcm, koewire.PushProviderApns
	if had, err := h.relay.Unregister("iphone", &fcm); err != nil || had {
		t.Fatalf("fcm removed an apns registration: %v %v", had, err)
	}
	if had, err := h.relay.Unregister("iphone", &apns); err != nil || !had || len(h.relay.Devices()) != 0 {
		t.Fatalf("apns: %v %v %v", had, err, h.relay.Devices())
	}
}

func TestStatusNamesProviderEnvironmentAndPermit(t *testing.T) {
	h := newHarness(t)
	p := pushrelaytest.NewPhone(t, apnsToken("0e"))
	h.fake.AddPhone(p)
	if err := h.relay.Register("iphone", h.with(apnsRegOf(p, koewire.ApnsEnvironmentDevelopment))); err != nil {
		t.Fatal(err)
	}
	pixel := pushrelaytest.NewPhone(t, "token-a")
	if err := h.relay.Register("pixel", regOf(pixel)); err != nil {
		t.Fatal(err)
	}
	st := h.relay.Status()
	i, a := st["iphone"], st["pixel"]
	if i.Provider != koewire.PushProviderApns || i.Environment != koewire.ApnsEnvironmentDevelopment || !i.Permit || i.At == 0 {
		t.Fatalf("iphone %+v", i)
	}
	// Registered without a permit: none.
	if a.Provider != koewire.PushProviderFcm || a.Environment != "" || a.Permit {
		t.Fatalf("pixel %+v", a)
	}
}

func TestAFileOfBeforeAPNsIsFCM(t *testing.T) {
	h := newHarness(t)
	h.phone("pixel", "token-a")
	h.settle()
	// Written by an engine that knew only fcm: no platform in the file.
	if err := h.relay.st.Update(func(s *state) error {
		s.Devices["pixel"].Platform = ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.relay.Close()
	h.open()
	if res := h.post(escalationAlert("")); res.Sent() != 1 {
		t.Fatalf("results %v", results(res))
	}
	if st := h.relay.Status()["pixel"]; st.Provider != koewire.PushProviderFcm {
		t.Fatalf("status %+v", st)
	}
}
