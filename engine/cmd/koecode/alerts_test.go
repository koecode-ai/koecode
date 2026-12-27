// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// koecode alerts against the real engine and a fake push relay: the status
// of each paired device's registration, the test alert to each device, an
// engine without the relay, and no token, key nor permit anywhere but in
// the file that keeps them (0600 in 0700).

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// An iPhone's APNs token, hex as the app sends it.
var iphoneToken = strings.Repeat("a1", 32)

// frameLog keeps every frame the test's clients received.
type frameLog struct {
	mu     sync.Mutex
	frames [][]byte
}

func (l *frameLog) add(raw []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.frames = append(l.frames, bytes.Clone(raw))
}

func (l *frameLog) all() [][]byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.frames)
}

// startAlertsServe is an engine (its TCP port open for the phones) whose
// push relay is fake.
func startAlertsServe(t *testing.T) (*serveRun, *pushrelaytest.Server) {
	t.Helper()
	fake := pushrelaytest.New(t)
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.pushRelay = func(o *pushrelay.Options) {
			o.Config, o.HTTP = pushrelay.Config{BaseURL: fake.URL(), Audience: pushrelaytest.Audience}, fake.Client()
			_, cert := o.Identity.Current()
			fake.SetEngine(pushrelaytest.EngineOf(cert))
		}
	})
	return r, fake
}

// dialPhone pairs an iPhone with the engine and connects it over mTLS as a
// KoeWire device; every frame it receives goes to log.
func (r *serveRun) dialPhone(t *testing.T, name string, log *frameLog) (*testclient.KoeWire, string) {
	t.Helper()
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := r.engine.devices.Add(name, cert.Certificate[0], "ios")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{
		Addr: r.tcpAddr(t), Certificate: &cert, FP: r.engine.id.FingerprintHex(), OnFrame: log.add})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	c := testclient.NewKoeWire(t, raw, true)
	if _, _, err := c.Frame(testutil.Context(t, 5*time.Second)); err != nil { // auth_status
		t.Fatal(err)
	}
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client:             koewire.ClientInfo{Kind: koewire.ClientKindIos, DeviceName: name, AppVersion: "1.0"},
		Capabilities:       []koewire.Capability{koewire.CapabilityDeviceRPC},
		DeviceCapabilities: []koewire.DeviceCapability{koewire.DeviceCapabilityOpenURL}})
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	return c, dev.ID
}

// registerAPNs registers phone's token, keys and the relay's permit for
// this engine on c, as the iPhone app does on each connection.
func registerAPNs(t *testing.T, fake *pushrelaytest.Server, c *testclient.KoeWire, phone *pushrelaytest.Phone, env koewire.ApnsEnvironment) {
	t.Helper()
	relayEnv := "production"
	if env == koewire.ApnsEnvironmentDevelopment {
		relayEnv = "sandbox"
	}
	permit := fake.PhonePermit("apns", relayEnv, phone.Token)
	res := c.Call(koewire.MethodDeviceRegisterPush, &koewire.DeviceRegisterPushParams{
		Provider: koewire.PushProviderApns, Token: &phone.Token, Environment: &env,
		Keys: &koewire.PushKeys{P256dh: phone.P256dh(), Auth: phone.Auth()}, RelayPermit: &permit,
	})
	if res.Error != nil {
		t.Fatalf("device.register_push: %+v", res.Error)
	}
}

// koecode alerts status and test: before and after an iPhone registers,
// the test alert's result per device, and both refused to a device.
func TestAlertsCommands(t *testing.T) {
	r, fake := startAlertsServe(t)
	var log frameLog
	phone, devID := r.dialPhone(t, "iPhone", &log)
	if !slices.Contains(phone.Welcome.Capabilities, koewire.CapabilityPushRelay) {
		t.Fatal("no push_relay announced with a relay")
	}

	code, out, _ := r.cli(t, "alerts", "status")
	if code != 0 || !strings.Contains(out, "Alerts through KoeCode's push relay") || !strings.Contains(out, devID+"  iPhone  not registered") ||
		!strings.Contains(out, "open the KoeCode app on it") {
		t.Fatalf("status before registering: %d\n%s", code, out)
	}
	// The engine’s four switches, with their defaults, instead of each
	// device's settings; a change from a device shows with its time.
	if !strings.Contains(out, "Waiting for you   on (default)") || !strings.Contains(out, "Session replied   off (default)") ||
		strings.Contains(out, "shows:") {
		t.Fatalf("status without the switches:\n%s", out)
	}
	on := true
	if res := phone.Call(koewire.MethodAlertUpdateSettings, &koewire.AlertUpdateSettingsParams{TurnEnded: &on}); res.Error != nil {
		t.Fatalf("alert.update_settings: %+v", res.Error)
	}
	code, out, _ = r.cli(t, "alerts", "status")
	if code != 0 || !strings.Contains(out, "Waiting for you   on (default)") || !strings.Contains(out, "Session replied   on · changed ") {
		t.Fatalf("status after a change: %d\n%s", code, out)
	}
	if code, out, _ := r.cli(t, "alerts", "test"); code != 1 || !strings.Contains(out, "Not sent: no device is registered") {
		t.Fatalf("test with no device: %d\n%s", code, out)
	}

	p := pushrelaytest.NewPhone(t, iphoneToken)
	fake.AddPhone(p)
	registerAPNs(t, fake, phone, p, koewire.ApnsEnvironmentDevelopment)
	code, out, _ = r.cli(t, "alerts", "status")
	if code != 0 || !strings.Contains(out, devID+"  iPhone  APNs (development build)") || !strings.Contains(out, "relay permit from the device") {
		t.Fatalf("status: %d\n%s", code, out)
	}
	// The test alert goes even with the device connected.
	code, out, _ = r.cli(t, "alerts", "test")
	if code != 0 || !strings.Contains(out, "Sent to device "+devID+" through the push relay") {
		t.Fatalf("test: %d\n%s", code, out)
	}
	pushes := fake.Pushes()
	if len(pushes) != 1 || pushes[0].Platform != "apns" || pushes[0].Environment != "sandbox" {
		t.Fatalf("pushes %+v", pushes)
	}
	var pl koewire.PushPayload
	if err := json.Unmarshal(pushes[0].Plain, &pl); err != nil {
		t.Fatal(err)
	}
	if pl.V != 2 || pl.Alert.Reason != koewire.AlertReasonTest || pl.Alert.Body.Code != "alerts_test_push" || pl.Alert.Title.Text != "Test alert" {
		t.Fatalf("test alert %+v", pl)
	}

	// A device may not read nor test the engine's alerts.
	if res := phone.Call(koewire.MethodAlertStatus, &koewire.AlertStatusParams{}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Errorf("alert.status from a device: %+v", res.Error)
	}
	if res := phone.Call(koewire.MethodAlertTest, &koewire.AlertTestParams{}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Errorf("alert.test from a device: %+v", res.Error)
	}
}

// An engine built without the relay says so, announces no push_relay,
// refuses a registration as unavailable, and its test sends nothing.
func TestAlertsWithoutTheRelay(t *testing.T) {
	r := startServeTCP(t, script.Script{}, nil)
	var log frameLog
	phone, _ := r.dialPhone(t, "iPhone", &log)
	if slices.Contains(phone.Welcome.Capabilities, koewire.CapabilityPushRelay) {
		t.Fatal("push_relay announced without a relay")
	}
	p := pushrelaytest.NewPhone(t, iphoneToken)
	env := koewire.ApnsEnvironmentProduction
	res := phone.Call(koewire.MethodDeviceRegisterPush, &koewire.DeviceRegisterPushParams{
		Provider: koewire.PushProviderApns, Token: &p.Token, Environment: &env, Keys: &koewire.PushKeys{P256dh: p.P256dh(), Auth: p.Auth()}})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable {
		t.Fatalf("register without a relay: %+v", res.Error)
	}
	code, out, _ := r.cli(t, "alerts", "status")
	if code != 0 || !strings.Contains(out, noRelayText) || strings.Contains(out, "open the KoeCode app") {
		t.Fatalf("status: %d\n%s", code, out)
	}
	if code, out, _ := r.cli(t, "alerts", "test"); code != 1 || !strings.Contains(out, "Not sent. "+noRelayText) {
		t.Fatalf("test: %d\n%s", code, out)
	}
}

// No token, key nor permit in the engine's log, serve's output, the
// commands' output or any frame the clients received; the file that keeps
// them is 0600 in 0700; revoking the device deletes them from disk.
func TestAlertsKeepTheirSecrets(t *testing.T) {
	r, fake := startAlertsServe(t)
	var log frameLog
	var outputs []string
	run := func(args ...string) string {
		t.Helper()
		code, out, errOut := r.cli(t, args...)
		outputs = append(outputs, out, errOut)
		if code != 0 {
			t.Fatalf("%v: %d %q %q", args, code, out, errOut)
		}
		return out
	}

	// A local client watching everything the engine broadcasts.
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{Socket: r.sock, OnFrame: log.add})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	testclient.ConnectKoeWire(t, raw, true)

	phone, devID := r.dialPhone(t, "iPhone", &log)
	p := pushrelaytest.NewPhone(t, iphoneToken)
	fake.AddPhone(p)
	registerAPNs(t, fake, phone, p, koewire.ApnsEnvironmentProduction)
	for range 3 {
		run("alerts", "test")
	}
	run("alerts", "status")
	run("devices", "list")

	path := r.engine.relay.Path()
	private.Check(t, path, filepath.Dir(path))
	state, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var kept struct {
		Devices map[string]struct {
			Permit []byte `json:"permit"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(state, &kept); err != nil || len(kept.Devices[devID].Permit) == 0 || !bytes.Contains(state, []byte(p.Token)) {
		t.Fatalf("the file does not keep the device's token and permit: %v", err)
	}
	permit := kept.Devices[devID].Permit
	secrets := []string{p.Token, p.Auth(), string(permit), base64.StdEncoding.EncodeToString(permit)}

	// Revoking the device deletes them from disk.
	run("devices", "revoke", devID)
	if state, err = os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(state, []byte(p.Token)) || bytes.Contains(state, []byte(devID)) {
		t.Fatal("the revoked device's registration is still on disk")
	}

	engineLog, err := os.ReadFile(r.engine.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(engineLog, []byte("push relay: device registered")) || !bytes.Contains(engineLog, []byte("push relay: test alert")) {
		t.Fatalf("the engine's log has no line of the alerts:\n%s", engineLog)
	}
	places := map[string][]byte{"the engine's log": engineLog, "serve's output": []byte(r.stderr.String()),
		"the commands' output": []byte(strings.Join(outputs, "\n"))}
	for where, b := range places {
		for _, s := range secrets {
			if bytes.Contains(b, []byte(s)) {
				t.Errorf("a secret in %s", where)
			}
		}
	}
	frames := log.all()
	if len(frames) < 5 {
		t.Fatalf("only %d frames received: the clients saw nothing", len(frames))
	}
	for _, f := range frames {
		for _, s := range secrets {
			if bytes.Contains(f, []byte(s)) {
				t.Errorf("a secret in a frame to a client: %.200q", f)
			}
		}
	}
}
