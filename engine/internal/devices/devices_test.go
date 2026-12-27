// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package devices_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

const session = "5f0c6a52-6b1e-4d8a-9c3e-0a1b2c3d4e5f"

// conn is a client's connection: it keeps the rpcs the engine sends it and,
// unless silent, answers them through the registry with answer.
type conn struct {
	reg    *rpc.Registry
	ctx    context.Context
	cancel context.CancelFunc
	silent bool
	answer func(r *koewire.RPC) *koewire.RPCResult

	mu   sync.Mutex
	got  []*koewire.RPC
	sent chan *koewire.RPC
}

func newConn(t *testing.T, reg *rpc.Registry) *conn {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &conn{reg: reg, ctx: ctx, cancel: cancel, sent: make(chan *koewire.RPC, 16)}
}

func (c *conn) Send(_ context.Context, msg koewire.Message) error {
	r, ok := msg.(*koewire.RPC)
	if !ok {
		return nil
	}
	c.mu.Lock()
	c.got = append(c.got, r)
	c.mu.Unlock()
	c.sent <- r
	if c.silent {
		return nil
	}
	res := &koewire.RPCResult{ID: r.ID, Result: defaultResults[r.Method]}
	if c.answer != nil {
		res = c.answer(r)
		res.ID = r.ID
	}
	go c.reg.Resolve(c, res)
	return nil
}

// defaultResults are what a client answers when the test does not say.
var defaultResults = map[string]map[string]any{
	koewire.MethodClipboardCopy:     {"copied": true},
	koewire.MethodBrowserOpenURL:    {},
	koewire.MethodWebviewOpen:       {"url": "https://example.com"},
	koewire.MethodWebviewScreenshot: {"image": "iVBORw0KGgo=", "mime_type": "image/png"},
}

func (c *conn) Close()                   { c.cancel() }
func (c *conn) Context() context.Context { return c.ctx }

func (c *conn) calls() []*koewire.RPC {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.got)
}

// clients is the server as the Service sees it.
type clients struct {
	mu   sync.Mutex
	list []devices.Client
	last map[string]devices.Prompter
}

func (s *clients) DeviceClients() []devices.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.list)
}

func (s *clients) LastPrompt(id string) (devices.Prompter, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.last[strings.ToLower(id)]
	return v, ok
}

func (s *clients) add(c devices.Client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.ConnectedAt.IsZero() {
		c.ConnectedAt = time.Unix(1_000_000, 0).Add(time.Duration(len(s.list)) * time.Second)
	}
	s.list = append(s.list, c)
}

func (s *clients) prompt(identity string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last[session] = devices.Prompter{Identity: identity, Name: identity, Kind: koewire.ClientKindIpad}
}

type fixture struct {
	t   *testing.T
	reg *rpc.Registry
	cl  *clients
	svc *devices.Service
}

func newFixture(t *testing.T) *fixture {
	reg := rpc.NewRegistry(slog.New(slog.DiscardHandler))
	cl := &clients{last: map[string]devices.Prompter{}}
	return &fixture{t: t, reg: reg, cl: cl, svc: devices.New(cl, reg)}
}

// client connects a client of role device with the capabilities.
func (f *fixture) client(identity string, caps ...koewire.DeviceCapability) *conn {
	return f.clientAs(koewire.RoleDevice, identity, caps...)
}

func (f *fixture) clientAs(role koewire.Role, identity string, caps ...koewire.DeviceCapability) *conn {
	return f.named(role, koewire.ClientKindIos, identity, identity, caps...)
}

// computer connects the Mac app of the engine's computer.
func (f *fixture) computer(caps ...koewire.DeviceCapability) *conn {
	return f.named(koewire.RoleMacApp, koewire.ClientKindMacApp, "app:mac_app", "Studio", caps...)
}

// idOf is the connection id of c.
func (f *fixture) idOf(c *conn) string {
	for _, cl := range f.cl.DeviceClients() {
		if cl.Conn == c {
			return cl.ClientID
		}
	}
	return ""
}

func (f *fixture) named(role koewire.Role, kind koewire.ClientKind, identity, name string, caps ...koewire.DeviceCapability) *conn {
	c := newConn(f.t, f.reg)
	dev := identity
	if role != koewire.RoleDevice {
		dev = ""
	}
	f.cl.add(devices.Client{
		Identity: identity, ClientID: identity + "-conn" + time.Now().Format("150405.000000000"),
		DeviceID: dev, Role: role, Kind: kind, Name: name, Caps: caps, Conn: c,
	})
	return c
}

func wantCode(t *testing.T, err error, code koewire.RPCErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %s", code)
	}
	if got := rpc.Code(err); got != code {
		t.Fatalf("error %v has code %s, want %s", err, got, code)
	}
}

func copyParams() *koewire.ClipboardCopyParams {
	return &koewire.ClipboardCopyParams{Text: "hola"}
}

// The client of the last prompt gets the call, the other does
// not, with the text and the session's id.
func TestCallGoesToLastPrompt(t *testing.T) {
	f := newFixture(t)
	x := f.client("X", koewire.DeviceCapabilityClipboard)
	y := f.client("Y", koewire.DeviceCapabilityClipboard)
	f.cl.prompt("X")

	x.answer = func(*koewire.RPC) *koewire.RPCResult {
		return &koewire.RPCResult{Result: map[string]any{"copied": true}}
	}
	res, target, err := f.svc.Call(context.Background(), strings.ToUpper(session), koewire.MethodClipboardCopy, copyParams())
	if err != nil {
		t.Fatal(err)
	}
	if target.Identity != "X" || !target.LastPrompt {
		t.Fatalf("target %+v, want X as the last prompt's", target)
	}
	if r, ok := res.(*koewire.ClipboardCopyResult); !ok || !r.Copied {
		t.Fatalf("result %#v", res)
	}
	got := x.calls()
	if len(got) != 1 || len(y.calls()) != 0 {
		t.Fatalf("X got %d calls, Y %d; want 1 and 0", len(got), len(y.calls()))
	}
	if got[0].Method != koewire.MethodClipboardCopy || got[0].Params["text"] != "hola" || got[0].Params["session_id"] != session {
		t.Fatalf("X got %+v", got[0])
	}
}

// The last prompt's client lacks the capability, is gone, or there was no
// prompt: the app of the engine's computer gets the call, never another
// device because it connected later.
func TestCallFallsBackToTheComputer(t *testing.T) {
	open := func(f *fixture) (devices.Target, error) {
		_, target, err := f.svc.Call(context.Background(), session, koewire.MethodBrowserOpenURL, &koewire.BrowserOpenURLParams{SessionID: session, URL: "https://example.com"})
		return target, err
	}
	t.Run("no capability", func(t *testing.T) {
		f := newFixture(t)
		f.client("X", koewire.DeviceCapabilityClipboard)
		mac := f.computer(koewire.DeviceCapabilityOpenURL)
		newer := f.client("Z", koewire.DeviceCapabilityOpenURL)
		f.cl.prompt("X")
		target, err := open(f)
		if err != nil {
			t.Fatal(err)
		}
		if !target.Computer() || target.LastPrompt || len(mac.calls()) != 1 || len(newer.calls()) != 0 {
			t.Fatalf("target %+v, want this computer's app", target)
		}
		// The agent learns it went here and not where the user is.
		if want := (devices.Missed{Label: "X (ios)", Connected: true}); target.Missed == nil || *target.Missed != want {
			t.Fatalf("missed %+v, want %+v", target.Missed, want)
		}
	})
	t.Run("not connected", func(t *testing.T) {
		f := newFixture(t)
		mac := f.computer(koewire.DeviceCapabilityOpenURL)
		f.client("Y", koewire.DeviceCapabilityOpenURL)
		f.cl.prompt("X") // X is gone: the server does not list it
		target, err := open(f)
		if err != nil || !target.Computer() || len(mac.calls()) != 1 {
			t.Fatalf("target %+v, err %v; want this computer's app", target, err)
		}
		// Named as it said it was when it wrote.
		if want := (devices.Missed{Label: "X (ipad)"}); target.Missed == nil || *target.Missed != want {
			t.Fatalf("missed %+v, want %+v", target.Missed, want)
		}
	})
	t.Run("no prompt yet", func(t *testing.T) {
		f := newFixture(t)
		mac := f.computer(koewire.DeviceCapabilityClipboard)
		f.client("Z", koewire.DeviceCapabilityClipboard)
		_, target, err := f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, copyParams())
		if err != nil || !target.Computer() || len(mac.calls()) != 1 || target.Missed != nil {
			t.Fatalf("target %+v, err %v; want this computer's app, missing no one", target, err)
		}
	})
	t.Run("no computer app", func(t *testing.T) {
		f := newFixture(t)
		y := f.client("Y", koewire.DeviceCapabilityOpenURL)
		f.cl.prompt("X")
		_, err := open(f)
		wantCode(t, err, koewire.RPCErrorCodeUnavailable)
		if !strings.Contains(err.Error(), "Y (ios)") || !strings.Contains(err.Error(), string(koewire.DeviceCapabilityOpenURL)) {
			t.Fatalf("error %q does not name the capability and the clients that have it", err)
		}
		if len(y.calls()) != 0 {
			t.Fatal("a device that did not send the prompt got the call")
		}
	})
}

// A reconnection of the last prompt's client with another connection keeps
// it the preferred one: it is known by its device.
func TestCallFollowsReconnectedDevice(t *testing.T) {
	f := newFixture(t)
	// X sent the prompt on a connection that closed (the server no longer
	// lists it), then came back on a new one.
	f.client("Y", koewire.DeviceCapabilityClipboard)
	again := f.client("X", koewire.DeviceCapabilityClipboard)
	other := f.client("W", koewire.DeviceCapabilityClipboard) // more recent than X's new connection
	f.cl.prompt("X")

	_, target, err := f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, copyParams())
	if err != nil {
		t.Fatal(err)
	}
	if target.Identity != "X" || len(again.calls()) != 1 || len(other.calls()) != 0 {
		t.Fatalf("target %+v, want X's new connection", target)
	}
}

// With two connections of the last prompt's device, the most recent one
// gets the call.
func TestCallPicksLatestConnectionOfDevice(t *testing.T) {
	f := newFixture(t)
	old := f.client("X", koewire.DeviceCapabilityClipboard)
	latest := f.client("X", koewire.DeviceCapabilityClipboard)
	f.cl.prompt("X")
	if _, _, err := f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, copyParams()); err != nil {
		t.Fatal(err)
	}
	if len(latest.calls()) != 1 || len(old.calls()) != 0 {
		t.Fatal("the call did not go to the device's latest connection")
	}
}

// No connected client has the capability: unavailable, naming
// it; nothing is sent.
func TestCallWithoutCapability(t *testing.T) {
	f := newFixture(t)
	x := f.client("X", koewire.DeviceCapabilityClipboard)
	f.cl.prompt("X")
	_, target, err := f.svc.Call(context.Background(), session, koewire.MethodWebviewScreenshot, &koewire.WebviewScreenshotParams{})
	wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	if !strings.Contains(err.Error(), string(koewire.DeviceCapabilityScreenshot)) {
		t.Fatalf("error %q does not name the capability", err)
	}
	if target.ClientID != "" || len(x.calls()) != 0 {
		t.Fatalf("target %+v; calls %d", target, len(x.calls()))
	}
}

// No client connected at all.
func TestCallWithoutClients(t *testing.T) {
	f := newFixture(t)
	_, _, err := f.svc.Call(context.Background(), session, koewire.MethodEditorState, nil)
	wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	if !strings.Contains(err.Error(), string(koewire.DeviceCapabilityEditor)) {
		t.Fatalf("error %q does not name the capability", err)
	}
	if _, err := f.svc.Resolve(session, koewire.MethodEditorState, devices.Where{}); err == nil {
		t.Fatal("Resolve found a client")
	}
}

// A connection of role session is never a target, even as the
// last prompt's client.
func TestSessionRoleNeverTarget(t *testing.T) {
	f := newFixture(t)
	s := f.clientAs(koewire.RoleSession, "S", koewire.DeviceCapabilityClipboard)
	f.cl.prompt("S")
	_, _, err := f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, copyParams())
	wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	if len(s.calls()) != 0 {
		t.Fatal("a session connection got the call")
	}
	mac := f.computer(koewire.DeviceCapabilityClipboard)
	if _, target, err := f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, copyParams()); err != nil || !target.Computer() || len(mac.calls()) != 1 {
		t.Fatalf("target %+v, err %v; want this computer's app", target, err)
	}
}

// A client that does not answer: the call fails when the time
// runs out; one that closes fails it at once.
func TestCallTimeoutAndClose(t *testing.T) {
	if devices.DefaultTimeout != 30*time.Second {
		t.Fatalf("DefaultTimeout %v, want 30s", devices.DefaultTimeout)
	}
	t.Run("timeout", func(t *testing.T) {
		f := newFixture(t)
		x := f.client("X", koewire.DeviceCapabilityClipboard)
		f.cl.prompt("X")
		x.silent = true
		f.svc.Timeout = 50 * time.Millisecond
		start := time.Now()
		_, target, err := f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, copyParams())
		wantCode(t, err, koewire.RPCErrorCodeUnavailable)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error %v is not a timeout", err)
		}
		if target.Identity != "X" {
			t.Fatalf("target %+v, want X also on failure", target)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Fatalf("took %v", d)
		}
	})
	t.Run("close", func(t *testing.T) {
		f := newFixture(t)
		x := f.client("X", koewire.DeviceCapabilityClipboard)
		f.cl.prompt("X")
		x.silent = true
		go func() {
			<-x.sent
			x.Close()
		}()
		start := time.Now()
		_, _, err := f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, copyParams())
		wantCode(t, err, koewire.RPCErrorCodeUnavailable)
		if errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
			t.Fatalf("error %v after %v: want it at the close", err, time.Since(start))
		}
	})
}

// The client's own error comes back as it is; no other client is tried.
func TestCallClientErrorNoRetry(t *testing.T) {
	f := newFixture(t)
	other := f.client("Y", koewire.DeviceCapabilityClipboard)
	x := f.client("X", koewire.DeviceCapabilityClipboard)
	x.answer = func(*koewire.RPC) *koewire.RPCResult {
		return &koewire.RPCResult{Error: &koewire.RPCError{Code: koewire.RPCErrorCodeUnknownMethod, Message: "no"}}
	}
	f.cl.prompt("X")
	_, target, err := f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, copyParams())
	wantCode(t, err, koewire.RPCErrorCodeUnknownMethod)
	if target.Identity != "X" || len(other.calls()) != 0 {
		t.Fatalf("target %+v, other got %d calls", target, len(other.calls()))
	}
}

// Two calls at once on the same client: each gets its own answer.
func TestConcurrentCalls(t *testing.T) {
	f := newFixture(t)
	x := f.client("X", koewire.DeviceCapabilityWebview)
	f.cl.prompt("X")
	x.answer = func(r *koewire.RPC) *koewire.RPCResult {
		return &koewire.RPCResult{Result: map[string]any{"url": r.Params["url"]}}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			url := "https://example.com/" + string(rune('a'+i))
			res, _, err := f.svc.Call(context.Background(), session, koewire.MethodWebviewOpen, map[string]any{"url": url})
			if err != nil {
				errs <- err
				return
			}
			m, _ := koewire.ToMap(res)
			if m["url"] != url {
				errs <- errors.New("answer of another call: " + url)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// Params: a map gets the session's id, a wrong method or params are
// refused before anything is sent.
func TestCallParams(t *testing.T) {
	f := newFixture(t)
	x := f.client("X", koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilityWebview)
	f.cl.prompt("X")
	_, _, err := f.svc.Call(context.Background(), session, koewire.MethodSessionSend, nil)
	wantCode(t, err, koewire.RPCErrorCodeUnknownMethod)
	// Params of another method lack what this one requires (text).
	_, _, err = f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, &koewire.WebviewOpenParams{URL: "x"})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
	_, _, err = f.svc.Call(context.Background(), session, koewire.MethodWebviewOpen, map[string]any{"url": 3})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
	n := len(x.calls())
	if _, _, err := f.svc.Call(context.Background(), session, koewire.MethodClipboardCopy, map[string]any{"text": "a", "session_id": "other"}); err != nil {
		t.Fatal(err)
	}
	got := x.calls()
	if len(got) != n+1 || got[n].Params["session_id"] != session {
		t.Fatalf("call %+v: session_id is not the session's", got[len(got)-1])
	}
}

// The generated table has exactly the methods of x-callee client, so every
// device rpc can be called through the Service (koegen checks that each one
// names a DeviceCapability and that its description says the same).
func TestCapabilitiesMatchSchema(t *testing.T) {
	var client []string
	for name, m := range koewire.Methods {
		if m.Callee == koewire.CalleeClient {
			client = append(client, name)
		}
	}
	slices.Sort(client)
	var table []string
	for name := range koewire.DeviceCapabilities {
		table = append(table, name)
	}
	slices.Sort(table)
	if !slices.Equal(client, table) {
		t.Fatalf("x-callee client methods %v, table %v", client, table)
	}
}

// Able lists every client with the capability, most recent first, never a
// session; CallOn calls the one named, not the one Call would pick, and
// fails when it is gone.
func TestAbleAndCallOn(t *testing.T) {
	f := newFixture(t)
	x := f.client("X", koewire.DeviceCapabilityClipboard)
	f.client("N", koewire.DeviceCapabilityOpenURL)
	f.clientAs(koewire.RoleSession, "S", koewire.DeviceCapabilityClipboard)
	y := f.client("Y", koewire.DeviceCapabilityClipboard)
	f.cl.prompt("Y")

	able := f.svc.Able(koewire.MethodClipboardCopy)
	if len(able) != 2 || able[0].Identity != "Y" || able[1].Identity != "X" {
		t.Fatalf("able %+v, want Y then X", able)
	}
	if got := f.svc.Able("session.list"); got != nil {
		t.Errorf("able of a method that is no device rpc: %+v", got)
	}

	_, tg, err := f.svc.CallOn(context.Background(), session, koewire.MethodClipboardCopy, able[1].ClientID, copyParams())
	if err != nil || tg.Identity != "X" || tg.LastPrompt {
		t.Fatalf("CallOn X: target %+v, err %v", tg, err)
	}
	if len(x.calls()) != 1 || len(y.calls()) != 0 {
		t.Errorf("calls: X %d, Y %d", len(x.calls()), len(y.calls()))
	}
	if r := x.calls()[0]; r.Params["session_id"] != session || r.Params["text"] != "hola" {
		t.Errorf("params %v", r.Params)
	}

	_, _, err = f.svc.CallOn(context.Background(), session, koewire.MethodClipboardCopy, "gone", copyParams())
	wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	_, _, err = f.svc.CallOn(context.Background(), session, koewire.MethodBrowserOpenURL, able[1].ClientID, &koewire.BrowserOpenURLParams{SessionID: session, URL: "https://example.com"})
	wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	_, _, err = f.svc.CallOn(context.Background(), session, "session.list", able[1].ClientID, nil)
	wantCode(t, err, koewire.RPCErrorCodeUnknownMethod)
}

// A target carries the client's hello.capabilities, so a caller can check
// what the client it picked announced (localhost_tunnel) before calling it.
func TestTargetCarriesHelloCapabilities(t *testing.T) {
	f := newFixture(t)
	f.cl.add(devices.Client{Identity: "T", ClientID: "T-conn", DeviceID: "T", Role: koewire.RoleDevice, Kind: koewire.ClientKindIos,
		Caps: []koewire.DeviceCapability{koewire.DeviceCapabilityWebview}, Conn: newConn(t, f.reg),
		Capabilities: []koewire.Capability{koewire.CapabilityDeviceRPC, koewire.CapabilityLocalhostTunnel}})
	f.client("O", koewire.DeviceCapabilityClipboard)
	f.cl.prompt("T")

	tg, err := f.svc.Resolve(session, koewire.MethodWebviewOpen, devices.Where{})
	if err != nil || tg.ClientID != "T-conn" || !tg.Announced(koewire.CapabilityLocalhostTunnel) {
		t.Fatalf("Resolve = %+v, %v; want T with localhost_tunnel", tg, err)
	}
	able := f.svc.Able(koewire.MethodClipboardCopy)
	if len(able) != 1 || able[0].Announced(koewire.CapabilityLocalhostTunnel) {
		t.Fatalf("Able = %+v; want O without localhost_tunnel", able)
	}
}

// A Where sends the call to the client asked for, by this computer, a
// device's name, a part of it or its kind, or fails without trying another
// client: none named, two named, or the one named without the capability
// or not fitting.
func TestResolveWhere(t *testing.T) {
	f := newFixture(t)
	mac := f.computer(koewire.DeviceCapabilityWebview)
	f.named(koewire.RoleDevice, koewire.ClientKindIpad, "pad", "iPad de Ana", koewire.DeviceCapabilityWebview)
	f.named(koewire.RoleDevice, koewire.ClientKindIos, "phone", "iPhone de Ana", koewire.DeviceCapabilityClipboard)
	f.named(koewire.RoleDevice, koewire.ClientKindAndroid, "pixel", "Pixel", koewire.DeviceCapabilityWebview)
	f.cl.prompt("pixel")

	for _, c := range []struct {
		w    devices.Where
		want string
	}{
		{devices.Where{}, "pixel"},
		{devices.Where{Computer: true}, "app:mac_app"},
		{devices.Where{Name: "iPad de Ana"}, "pad"},
		{devices.Where{Name: " IPAD "}, "pad"},
		{devices.Where{Name: "pad de"}, "pad"},
		{devices.Where{Name: "mac_app"}, "app:mac_app"},
		{devices.Where{Name: "pad"}, "pad"}, // its device id, before any part of a name
	} {
		tg, err := f.svc.Resolve(session, koewire.MethodWebviewOpen, c.w)
		if err != nil || tg.Identity != c.want {
			t.Errorf("Resolve(%+v) = %+v, %v; want %s", c.w, tg, err, c.want)
		}
	}
	for _, c := range []struct {
		w    devices.Where
		want string
	}{
		{devices.Where{Name: "de Ana"}, "more than one"},
		{devices.Where{Name: "Watch"}, "no connected client is named"},
		{devices.Where{Name: "iPhone"}, "does not have the device capability webview"},
		{devices.Where{Computer: true, Fits: func(devices.Target) bool { return false }}, "cannot take this call"},
	} {
		_, err := f.svc.Resolve(session, koewire.MethodWebviewOpen, c.w)
		wantCode(t, err, koewire.RPCErrorCodeUnavailable)
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("Resolve(%+v): %q, want %q", c.w, err, c.want)
		}
	}
	// A client that does not fit is passed over: this computer's app.
	tg, err := f.svc.Resolve(session, koewire.MethodWebviewOpen, devices.Where{Fits: func(tg devices.Target) bool { return tg.Role != koewire.RoleDevice }})
	if err != nil || !tg.Computer() {
		t.Fatalf("Resolve with Fits = %+v, %v; want this computer's app", tg, err)
	}
	if len(mac.calls()) != 0 {
		t.Fatal("Resolve called a client")
	}

	f2 := newFixture(t)
	f2.computer(koewire.DeviceCapabilityClipboard)
	_, err = f2.svc.Resolve(session, koewire.MethodWebviewOpen, devices.Where{Computer: true})
	wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	f3 := newFixture(t)
	f3.client("X", koewire.DeviceCapabilityWebview)
	_, err = f3.svc.Resolve(session, koewire.MethodWebviewOpen, devices.Where{Computer: true})
	if err == nil || !strings.Contains(err.Error(), "this computer's KoeCode app is not connected") {
		t.Fatalf("Resolve(this computer) without its app: %v", err)
	}
}

// The calls on the page go where the session's last webview.open went,
// also when the user has since written from another device; while that
// client is gone they follow the rule again.
func TestCallsOnThePageFollowIt(t *testing.T) {
	f := newFixture(t)
	mac := f.computer(koewire.DeviceCapabilityWebview, koewire.DeviceCapabilityScreenshot)
	pad := f.client("pad", koewire.DeviceCapabilityWebview, koewire.DeviceCapabilityScreenshot)
	f.cl.prompt("pad")
	if _, tg, err := f.svc.CallOn(context.Background(), session, koewire.MethodWebviewOpen, f.idOf(mac), &koewire.WebviewOpenParams{URL: "https://example.com"}); err != nil || !tg.Computer() {
		t.Fatalf("open on this computer: %+v, %v", tg, err)
	}
	if _, tg, err := f.svc.Call(context.Background(), session, koewire.MethodWebviewScreenshot, nil); err != nil || !tg.Computer() {
		t.Fatalf("screenshot went to %+v (%v), want the page's client", tg, err)
	}
	if n := len(pad.calls()); n != 0 {
		t.Fatalf("the iPad got %d calls", n)
	}
	// The next page opens where the user is, and the calls follow it.
	if _, tg, err := f.svc.Call(context.Background(), session, koewire.MethodWebviewOpen, &koewire.WebviewOpenParams{URL: "https://example.com"}); err != nil || tg.Identity != "pad" || !tg.LastPrompt {
		t.Fatalf("open by default went to %+v (%v)", tg, err)
	}
	if _, tg, err := f.svc.Call(context.Background(), session, koewire.MethodWebviewScreenshot, nil); err != nil || tg.Identity != "pad" {
		t.Fatalf("screenshot went to %+v (%v), want the iPad", tg, err)
	}
}

// This computer is any local client, the apps first: a cli that serves the
// call takes it only when no Mac app or desktop app does.
func TestTheComputerIsTheAppFirst(t *testing.T) {
	f := newFixture(t)
	f.cl.prompt("gone")
	cli := f.named(koewire.RoleCLI, koewire.ClientKindCLI, "cli-1", "", koewire.DeviceCapabilityClipboard)
	if tg, err := f.svc.Resolve(session, koewire.MethodClipboardCopy, devices.Where{}); err != nil || tg.Identity != "cli-1" || !tg.Computer() {
		t.Fatalf("Resolve = %+v, %v; want the cli", tg, err)
	}
	f.named(koewire.RoleDesktopApp, koewire.ClientKindDesktopApp, "app:desktop_app", "linux-box", koewire.DeviceCapabilityClipboard)
	f.client("phone", koewire.DeviceCapabilityClipboard)
	for _, w := range []devices.Where{{}, {Computer: true}} {
		if tg, err := f.svc.Resolve(session, koewire.MethodClipboardCopy, w); err != nil || tg.Identity != "app:desktop_app" {
			t.Fatalf("Resolve(%+v) = %+v, %v; want the desktop app", w, tg, err)
		}
	}
	if len(cli.calls()) != 0 {
		t.Fatal("Resolve called a client")
	}
}

// Forget drops where a session's page is: a session that is gone.
func TestForgetDropsThePage(t *testing.T) {
	f := newFixture(t)
	mac := f.computer(koewire.DeviceCapabilityWebview, koewire.DeviceCapabilityScreenshot)
	f.client("pad", koewire.DeviceCapabilityWebview, koewire.DeviceCapabilityScreenshot)
	f.cl.prompt("pad")
	if _, _, err := f.svc.CallOn(context.Background(), session, koewire.MethodWebviewOpen, f.idOf(mac), &koewire.WebviewOpenParams{URL: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	f.svc.Forget(strings.ToUpper(session))
	if tg, err := f.svc.Resolve(session, koewire.MethodWebviewScreenshot, devices.Where{}); err != nil || tg.Identity != "pad" {
		t.Fatalf("screenshot goes to %+v (%v), want the iPad", tg, err)
	}
}

// A page opened in a browser is no page of the session's web view: the
// calls on the page follow the rule again, not the client of the web view
// it replaced.
func TestABrowserPageEndsThePage(t *testing.T) {
	f := newFixture(t)
	mac := f.computer(koewire.DeviceCapabilityWebview, koewire.DeviceCapabilityScreenshot, koewire.DeviceCapabilityOpenURL)
	f.client("pad", koewire.DeviceCapabilityWebview, koewire.DeviceCapabilityScreenshot)
	f.cl.prompt("pad")
	if _, _, err := f.svc.CallOn(context.Background(), session, koewire.MethodWebviewOpen, f.idOf(mac), &koewire.WebviewOpenParams{URL: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CallOn(context.Background(), session, koewire.MethodBrowserOpenURL, f.idOf(mac), &koewire.BrowserOpenURLParams{URL: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	if tg, err := f.svc.Resolve(session, koewire.MethodWebviewScreenshot, devices.Where{}); err != nil || tg.Identity != "pad" {
		t.Fatalf("screenshot goes to %+v (%v), want the iPad (the last prompt's)", tg, err)
	}
}
