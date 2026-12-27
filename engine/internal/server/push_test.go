// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The devices' push channels: the capability push_relay,
// device.register_push and device.unregister_push for apns (iPhone, iPad)
// and fcm (Android), against a fake push relay, in the in-memory transport.

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// relayFixture is a device fixture whose server has a push relay on a
// fake one.
type relayFixture struct {
	*deviceFixture
	fake  *pushrelaytest.Server
	relay *pushrelay.Relay
	// engine is the engine's fingerprint, which the relay binds permits to.
	engine string
}

func newRelayFixture(t *testing.T) *relayFixture {
	t.Helper()
	f := newDeviceFixture(t, 0)
	fake := pushrelaytest.New(t)
	id, err := identity.New("relay test")
	if err != nil {
		t.Fatal(err)
	}
	r, err := pushrelay.Open(pushrelay.Options{
		Config: pushrelay.Config{BaseURL: fake.URL(), Audience: pushrelaytest.Audience},
		Dir:    t.TempDir(), Identity: id, EngineID: id.EngineID,
		HTTP: fake.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	f.srv.SetPushRelay(r)
	_, cert := id.Current()
	return &relayFixture{deviceFixture: f, fake: fake, relay: r, engine: pushrelaytest.EngineOf(cert)}
}

// permitted is p with the relay's permit the phone got for this engine, as
// the app sends it.
func (f *relayFixture) permitted(p *koewire.DeviceRegisterPushParams) *koewire.DeviceRegisterPushParams {
	platform, env := "fcm", ""
	if p.Provider == koewire.PushProviderApns {
		platform, env = "apns", "production"
		if p.Environment != nil && *p.Environment == koewire.ApnsEnvironmentDevelopment {
			env = "sandbox"
		}
	}
	permit := f.fake.Permit(f.engine, platform, env, *p.Token)
	p.RelayPermit = &permit
	return p
}

// android connects a paired Android device.
func (f *relayFixture) android(t *testing.T, name string) (*testclient.KoeWire, string) {
	t.Helper()
	cert, id := pairedCert(t, f.fixture, name)
	c := helloKoeWireDevice(t, f.dialTLS(t, &cert), koewire.DeviceCapabilityOpenURL)
	if !slices.Contains(c.Welcome.Capabilities, koewire.CapabilityPushRelay) {
		t.Fatalf("welcome capabilities %v, want push_relay", c.Welcome.Capabilities)
	}
	return c, id
}

// iphone connects a paired iPhone.
func (f *relayFixture) iphone(t *testing.T, name string) (*testclient.KoeWire, string) {
	t.Helper()
	cert, id := pairedCert(t, f.fixture, name)
	c := helloKoeWirePhone(t, f.dialTLS(t, &cert), koewire.DeviceCapabilityOpenURL)
	if !slices.Contains(c.Welcome.Capabilities, koewire.CapabilityPushRelay) {
		t.Fatalf("welcome capabilities %v, want push_relay", c.Welcome.Capabilities)
	}
	return c, id
}

func fcmParams(p *pushrelaytest.Phone) *koewire.DeviceRegisterPushParams {
	return &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderFcm, Token: &p.Token, Keys: &koewire.PushKeys{P256dh: p.P256dh(), Auth: p.Auth()}}
}

func apnsParams(p *pushrelaytest.Phone, env koewire.ApnsEnvironment) *koewire.DeviceRegisterPushParams {
	return &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderApns, Token: &p.Token, Environment: &env,
		Keys: &koewire.PushKeys{P256dh: p.P256dh(), Auth: p.Auth()}}
}

// apnsToken is an APNs device token as the iPhone app sends it: hex.
var apnsToken = strings.Repeat("c3", 32)

func TestPushRelayCapability(t *testing.T) {
	plain := newDeviceFixture(t, 0)
	if w := testclient.ConnectKoeWire(t, plain.dialLocal(t), true).Welcome; slices.Contains(w.Capabilities, koewire.CapabilityPushRelay) {
		t.Fatalf("push_relay without a relay: %v", w.Capabilities)
	}
	f := newRelayFixture(t)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	info, err := koewire.RPCEngineInfo.ParseResult(c.Call(koewire.MethodEngineInfo, nil))
	if err != nil || !slices.Contains(info.Capabilities, koewire.CapabilityPushRelay) {
		t.Fatalf("engine.info capabilities %+v (%v), want push_relay", info, err)
	}
	// An engine without a relay refuses fcm and apns; any engine refuses
	// a provider it does not know.
	cert, _ := pairedCert(t, plain.fixture, "Pixel")
	phone := helloKoeWireDevice(t, plain.dialTLS(t, &cert))
	for name, params := range map[string]*koewire.DeviceRegisterPushParams{
		"fcm":  fcmParams(pushrelaytest.NewPhone(t, "tok")),
		"apns": apnsParams(pushrelaytest.NewPhone(t, apnsToken), koewire.ApnsEnvironmentProduction),
	} {
		res := phone.Call(koewire.MethodDeviceRegisterPush, params)
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable || res.Error.Detail == nil || res.Error.Detail.Code != "push_provider_unavailable" {
			t.Fatalf("%s without a relay: %+v", name, res.Error)
		}
	}
	iphone, _ := f.iphone(t, "iPhone")
	tok := "token"
	res := iphone.Call(koewire.MethodDeviceRegisterPush, &koewire.DeviceRegisterPushParams{Provider: "carrier_pigeon", Token: &tok})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable {
		t.Fatalf("an unknown provider: %+v", res.Error)
	}
}

func TestRegisterAPNsCycle(t *testing.T) {
	f := newRelayFixture(t)
	c, id := f.iphone(t, "iPhone")
	p := pushrelaytest.NewPhone(t, apnsToken)
	f.fake.AddPhone(p)
	if res := c.Call(koewire.MethodDeviceRegisterPush, f.permitted(apnsParams(p, koewire.ApnsEnvironmentDevelopment))); res.Error != nil {
		t.Fatalf("device.register_push: %+v", res.Error)
	}
	if st := f.relay.Status()[id]; st.Provider != koewire.PushProviderApns || st.Environment != koewire.ApnsEnvironmentDevelopment {
		t.Fatalf("status %+v", st)
	}
	res, err := f.relay.Post("alert-1", koewire.Alert{Family: koewire.AlertFamilyInformsYou, Reason: koewire.AlertReasonKoeMessage,
		Title: koewire.Text{Code: "x", Text: "x"}, Body: koewire.Text{Code: "x", Text: "x"}, Since: 1}).Wait(ctxT(t))
	if err != nil || res.Sent() != 1 {
		t.Fatalf("post: %+v %v", res, err)
	}
	if ps := f.fake.Pushes(); len(ps) != 1 || ps[0].Platform != "apns" || ps[0].Environment != "sandbox" || ps[0].Token != apnsToken {
		t.Fatalf("pushes %+v", ps)
	}
	// An Android's unregister names fcm: the iPhone's apns stays.
	fcm, apns := koewire.PushProviderFcm, koewire.PushProviderApns
	if res := c.Call(koewire.MethodDeviceUnregisterPush, &koewire.DeviceUnregisterPushParams{Provider: &fcm}); res.Error != nil || len(f.relay.Devices()) != 1 {
		t.Fatalf("device.unregister_push fcm: %+v, devices %v", res.Error, f.relay.Devices())
	}
	if res := c.Call(koewire.MethodDeviceUnregisterPush, &koewire.DeviceUnregisterPushParams{Provider: &apns}); res.Error != nil || len(f.relay.Devices()) != 0 {
		t.Fatalf("device.unregister_push apns: %+v, devices %v", res.Error, f.relay.Devices())
	}
}

func TestRegisterAPNsErrors(t *testing.T) {
	f := newRelayFixture(t)
	c, _ := f.iphone(t, "iPhone")
	p := pushrelaytest.NewPhone(t, apnsToken)
	fcmToken, staging := "cZ3:APA91b_x-y", koewire.ApnsEnvironment("staging")
	cases := []struct {
		name   string
		edit   func(*koewire.DeviceRegisterPushParams)
		detail string
	}{
		{"an FCM token", func(q *koewire.DeviceRegisterPushParams) { q.Token = &fcmToken }, "push_relay_bad_token"},
		{"no token", func(q *koewire.DeviceRegisterPushParams) { q.Token = nil }, "push_relay_bad_token"},
		{"no environment", func(q *koewire.DeviceRegisterPushParams) { q.Environment = nil }, "push_no_environment"},
		{"unknown environment", func(q *koewire.DeviceRegisterPushParams) { q.Environment = &staging }, "push_bad_environment"},
		{"no keys", func(q *koewire.DeviceRegisterPushParams) { q.Keys = nil }, "push_relay_bad_keys"},
	}
	for _, tc := range cases {
		params := apnsParams(p, koewire.ApnsEnvironmentProduction)
		tc.edit(params)
		res := c.Call(koewire.MethodDeviceRegisterPush, params)
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams || res.Error.Detail == nil || res.Error.Detail.Code != tc.detail {
			t.Errorf("%s: %+v, want invalid_params %s", tc.name, res.Error, tc.detail)
		}
		if res.Error != nil && (strings.Contains(res.Error.Message, p.Auth()) || strings.Contains(res.Error.Message, apnsToken)) {
			t.Errorf("%s: the error carries a secret", tc.name)
		}
	}
	if d := f.relay.Devices(); len(d) != 0 {
		t.Fatalf("a refused registration was kept: %v", d)
	}
}

func TestRegisterRelayPushCycle(t *testing.T) {
	f := newRelayFixture(t)
	c, id := f.android(t, "Pixel")
	p := pushrelaytest.NewPhone(t, "fcm-token:A1_b-2")
	f.fake.AddPhone(p)
	if res := c.Call(koewire.MethodDeviceRegisterPush, fcmParams(p)); res.Error != nil {
		t.Fatalf("device.register_push: %+v", res.Error)
	}
	if d := f.relay.Devices(); !reflect.DeepEqual(d, []string{id}) {
		t.Fatalf("devices %v, want %s", d, id)
	}
	// The same token and keys again take no new permit.
	if res := c.Call(koewire.MethodDeviceRegisterPush, fcmParams(p)); res.Error != nil {
		t.Fatalf("device.register_push again: %+v", res.Error)
	}
	// Every alert reaches every registered device.
	res, err := f.relay.Post("alert-1", koewire.Alert{Family: koewire.AlertFamilyInformsYou, Reason: koewire.AlertReasonPlanFinished,
		Title: koewire.Text{Code: "x", Text: "x"}, Body: koewire.Text{Code: "x", Text: "x"}, Since: 1}).Wait(ctxT(t))
	if err != nil || len(res.Deliveries) != 1 {
		t.Fatalf("a finished plan did not reach the device: %+v %v", res, err)
	}
	if n := f.fake.Registered(p.Token); n > 1 {
		t.Fatalf("%d permits for one token", n)
	}
	// unregister_push without a provider removes it too.
	if res := c.Call(koewire.MethodDeviceUnregisterPush, &koewire.DeviceUnregisterPushParams{}); res.Error != nil {
		t.Fatalf("device.unregister_push: %+v", res.Error)
	}
	if d := f.relay.Devices(); len(d) != 0 {
		t.Fatalf("devices %v after unregister", d)
	}
	fcm := koewire.PushProviderFcm
	if res := c.Call(koewire.MethodDeviceRegisterPush, fcmParams(p)); res.Error != nil {
		t.Fatal(res.Error)
	}
	if res := c.Call(koewire.MethodDeviceUnregisterPush, &koewire.DeviceUnregisterPushParams{Provider: &fcm}); res.Error != nil || len(f.relay.Devices()) != 0 {
		t.Fatalf("device.unregister_push fcm: %+v, devices %v", res.Error, f.relay.Devices())
	}
}

func TestRegisterRelayPushErrors(t *testing.T) {
	f := newRelayFixture(t)
	c, _ := f.android(t, "Pixel")
	p := pushrelaytest.NewPhone(t, "good")
	bad, long, empty := "a b", strings.Repeat("a", 4097), ""
	shortAuth := "AAAA"
	cases := []struct {
		name   string
		params *koewire.DeviceRegisterPushParams
		detail string
	}{
		{"no token", &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderFcm, Keys: fcmParams(p).Keys}, "push_relay_bad_token"},
		{"empty token", &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderFcm, Token: &empty, Keys: fcmParams(p).Keys}, "push_relay_bad_token"},
		{"token with a space", &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderFcm, Token: &bad, Keys: fcmParams(p).Keys}, "push_relay_bad_token"},
		{"token too long", &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderFcm, Token: &long, Keys: fcmParams(p).Keys}, "push_relay_bad_token"},
		{"no keys", &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderFcm, Token: &p.Token}, "push_relay_bad_keys"},
		{"short auth", &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderFcm, Token: &p.Token, Keys: &koewire.PushKeys{P256dh: p.P256dh(), Auth: shortAuth}}, "push_relay_bad_keys"},
		{"not a point", &koewire.DeviceRegisterPushParams{Provider: koewire.PushProviderFcm, Token: &p.Token, Keys: &koewire.PushKeys{P256dh: "BAAA", Auth: p.Auth()}}, "push_relay_bad_keys"},
	}
	for _, tc := range cases {
		res := c.Call(koewire.MethodDeviceRegisterPush, tc.params)
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams || res.Error.Detail == nil || res.Error.Detail.Code != tc.detail {
			t.Errorf("%s: %+v, want invalid_params %s", tc.name, res.Error, tc.detail)
		}
		if res.Error != nil && strings.Contains(res.Error.Message, p.Auth()) {
			t.Errorf("%s: the error carries the secret", tc.name)
		}
	}
	if d := f.relay.Devices(); len(d) != 0 {
		t.Fatalf("a refused registration was kept: %v", d)
	}
	// Only devices register: the cli gets unauthorized.
	cli := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	if res := cli.Call(koewire.MethodDeviceRegisterPush, fcmParams(p)); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("cli device.register_push: %+v", res.Error)
	}
}

// A device registers only its own channel: another device's registration
// stays as it was, and unpairing one forgets only it.
func TestRelayPushIsPerDevice(t *testing.T) {
	f := newRelayFixture(t)
	a, idA := f.android(t, "Pixel A")
	b, idB := f.android(t, "Pixel B")
	pa, pb := pushrelaytest.NewPhone(t, "token-a"), pushrelaytest.NewPhone(t, "token-b")
	f.fake.AddPhone(pa)
	f.fake.AddPhone(pb)
	if res := a.Call(koewire.MethodDeviceRegisterPush, f.permitted(fcmParams(pa))); res.Error != nil {
		t.Fatal(res.Error)
	}
	// B registers and unregisters: A's registration stays.
	if res := b.Call(koewire.MethodDeviceRegisterPush, f.permitted(fcmParams(pb))); res.Error != nil {
		t.Fatal(res.Error)
	}
	if res := b.Call(koewire.MethodDeviceUnregisterPush, &koewire.DeviceUnregisterPushParams{}); res.Error != nil {
		t.Fatal(res.Error)
	}
	if d := f.relay.Devices(); !reflect.DeepEqual(d, []string{idA}) {
		t.Fatalf("devices %v: B's unregister touched A", d)
	}
	if res := b.Call(koewire.MethodDeviceRegisterPush, f.permitted(fcmParams(pb))); res.Error != nil {
		t.Fatal(res.Error)
	}
	// Unpairing B forgets only B.
	if res := b.Call(koewire.MethodDeviceUnpair, nil); res.Error != nil {
		t.Fatalf("device.unpair: %+v", res.Error)
	}
	if cl, _ := testclient.ExpectKoeWire[koewire.Close](t, b, nil); cl.Code != koewire.CloseCodeRevoked {
		t.Fatalf("close after device.unpair %+v", cl)
	}
	if d := f.relay.Devices(); !reflect.DeepEqual(d, []string{idA}) {
		t.Fatalf("devices %v after unpairing %s", d, idB)
	}
	res, err := f.relay.Post("alert-1", koewire.Alert{Family: koewire.AlertFamilyInformsYou, Reason: koewire.AlertReasonKoeMessage,
		Title: koewire.Text{Code: "x", Text: "x"}, Body: koewire.Text{Code: "x", Text: "x"}, Since: 1}).Wait(ctxT(t))
	if err != nil || res.Sent() != 1 {
		t.Fatalf("post: %+v %v", res, err)
	}
	for _, p := range f.fake.Pushes() {
		if p.Token != "token-a" {
			t.Fatalf("a push reached %s", p.Token)
		}
	}
}

// A device registered with the relay's permit gets the alert with that
// permit; one without (an older app) is kept, gets nothing through the
// relay, and the engine never asks the relay itself. A permit that is not
// JSON text is refused.
func TestRegisterPushWithTheRelayPermit(t *testing.T) {
	f := newRelayFixture(t)
	withPermit, idA := f.iphone(t, "iPhone")
	older, idB := f.iphone(t, "iPad")
	pa := pushrelaytest.NewPhone(t, apnsToken)
	pb := pushrelaytest.NewPhone(t, strings.Repeat("d4", 32))
	f.fake.AddPhone(pa)
	f.fake.AddPhone(pb)
	if res := withPermit.Call(koewire.MethodDeviceRegisterPush, f.permitted(apnsParams(pa, koewire.ApnsEnvironmentProduction))); res.Error != nil {
		t.Fatalf("device.register_push: %+v", res.Error)
	}
	if res := older.Call(koewire.MethodDeviceRegisterPush, apnsParams(pb, koewire.ApnsEnvironmentProduction)); res.Error != nil {
		t.Fatalf("device.register_push without a permit: %+v", res.Error)
	}
	st, err := koewire.RPCAlertStatus.ParseResult(testclient.ConnectKoeWire(t, f.dialLocal(t), true).Call(koewire.MethodAlertStatus, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range st.Devices {
		has := d.RelayPermit != nil && *d.RelayPermit
		if (d.DeviceID == idA) != has {
			t.Fatalf("alert.status %s: relay_permit %v", d.DeviceID, d.RelayPermit)
		}
	}
	res, err := f.relay.Post("alert-1", koewire.Alert{Family: koewire.AlertFamilyInformsYou, Reason: koewire.AlertReasonKoeMessage,
		Title: koewire.Text{Code: "x", Text: "x"}, Body: koewire.Text{Code: "x", Text: "x"}, Since: 1}).Wait(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range res.Deliveries {
		got[d.DeviceID] = d.Result
	}
	if got[idA] != pushrelay.ResultSent || got[idB] != pushrelay.ResultNoPermit {
		t.Fatalf("deliveries %v", got)
	}
	if ps := f.fake.Pushes(); len(ps) != 1 || ps[0].Token != pa.Token {
		t.Fatalf("pushes %+v", ps)
	}
	if n := f.fake.Registrations(); n != 0 {
		t.Fatalf("the engine called /v1/register %d times", n)
	}
	bad := "{not json"
	params := apnsParams(pb, koewire.ApnsEnvironmentProduction)
	params.RelayPermit = &bad
	r := older.Call(koewire.MethodDeviceRegisterPush, params)
	if r.Error == nil || r.Error.Code != koewire.RPCErrorCodeInvalidParams || r.Error.Detail == nil || r.Error.Detail.Code != "push_relay_bad_permit" {
		t.Fatalf("a permit that is not JSON: %+v", r.Error)
	}
}
