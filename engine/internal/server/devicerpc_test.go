// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// Device rpcs end to end: internal/devices picks the client where the
// user is and calls it through the registry; the client gets the rpc and
// answers rpc_result.

import (
	"context"
	"crypto/tls"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// deviceFixture is a dispatch fixture with one session, made by a local
// client.
type deviceFixture struct {
	*dispatchFixture
	local *testclient.KoeWire
	// id is the session's id.
	id  string
	svc *devices.Service
	// certs are the paired devices' certificates, by device id.
	certs map[string]tls.Certificate
}

func newDeviceFixture(t *testing.T, turns int) *deviceFixture {
	t.Helper()
	turn := []script.Step{script.Say("ok"), script.Stop()}
	sc := script.Script{}
	for range turns {
		sc.Turns = append(sc.Turns, turn)
	}
	f := newDispatchFixture(t, sc)
	local := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, local, koewireCreateProject(t, local, f.cwd))
	return &deviceFixture{dispatchFixture: f, local: local, id: id,
		svc: devices.New(f.srv, f.srv.Registry()), certs: map[string]tls.Certificate{}}
}

// koewireDevice connects a paired KoeWire device with caps; it returns it and its
// device id (its certificate stays in certs, to connect it again).
func (f *deviceFixture) koewireDevice(t *testing.T, name string, caps ...koewire.DeviceCapability) (*testclient.KoeWire, string) {
	t.Helper()
	cert, id := pairedCert(t, f.fixture, name)
	c := helloKoeWireDevice(t, f.dialTLS(t, &cert), caps...)
	f.listed(t, c.Welcome.ClientID)
	f.certs[id] = cert
	return c, id
}

// iPhoneCaps are the device capabilities of the iPhone app.
var iPhoneCaps = []koewire.DeviceCapability{koewire.DeviceCapabilityWebview, koewire.DeviceCapabilityScreenshot, koewire.DeviceCapabilityConsoleLogs,
	koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilitySelectSession}

// koewirePhone connects a paired iPhone (client kind ios) with the iPhone app's
// device capabilities; it returns it and its device id.
func (f *deviceFixture) koewirePhone(t *testing.T, name string) (*testclient.KoeWire, string) {
	t.Helper()
	cert, id := pairedCert(t, f.fixture, name)
	c := helloKoeWirePhone(t, f.dialTLS(t, &cert), iPhoneCaps...)
	f.listed(t, c.Welcome.ClientID)
	f.certs[id] = cert
	return c, id
}

// listed waits until the connection is a client of the device rpcs.
func (f *deviceFixture) listed(t *testing.T, clientID string) {
	t.Helper()
	eventually(t, "client "+clientID+" listed", func() bool { _, ok := clientByID(f.srv.DeviceClients(), clientID); return ok })
}

// gone waits until the connection is no longer a client.
func (f *deviceFixture) gone(t *testing.T, clientID string) {
	t.Helper()
	eventually(t, "client "+clientID+" gone", func() bool { _, ok := clientByID(f.srv.DeviceClients(), clientID); return !ok })
}

// promptKoeWire makes c the client of the session's last prompt (session.send).
func (f *deviceFixture) promptKoeWire(t *testing.T, c *testclient.KoeWire, identity string) {
	t.Helper()
	if res := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: f.id, MessageID: "M-" + identity, Text: "hola"}); res.Error != nil {
		t.Fatalf("session.send: %+v", res.Error)
	}
	if v, _ := f.srv.LastPrompt(f.id); v.Identity != identity {
		t.Fatalf("last prompt %q, want %q", v, identity)
	}
}

// deviceCall is what a Service.Call returned.
type deviceCall struct {
	v   any
	tg  devices.Target
	err error
	// took is how long it took.
	took time.Duration
}

// goDevice runs a device rpc for the session on its own goroutine.
func (f *deviceFixture) goDevice(method string, params any) <-chan deviceCall {
	done := make(chan deviceCall, 1)
	go func() {
		start := time.Now()
		v, tg, err := f.svc.Call(context.Background(), f.id, method, params)
		done <- deviceCall{v, tg, err, time.Since(start)}
	}()
	return done
}

func awaitDevice(t *testing.T, ch <-chan deviceCall) deviceCall {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("the device rpc did not return")
		return deviceCall{}
	}
}

// deviceRPC is the next device rpc of method the KoeWire client gets; it never
// has a seq.
func deviceRPC(t *testing.T, c *testclient.KoeWire, method string) *koewire.RPC {
	t.Helper()
	m, fr := testclient.ExpectKoeWire(t, c, func(m *koewire.RPC) bool { return method == "" || m.Method == method })
	if fr.Seq != nil {
		t.Errorf("device rpc %s with seq %d", m.Method, *fr.Seq)
	}
	return m
}

// answer sends the rpc_result of r.
func answer(c *testclient.KoeWire, r *koewire.RPC, result map[string]any) {
	c.SendKoeWire(&koewire.RPCResult{ID: r.ID, Result: result})
}

// noRPC fails if the KoeWire client gets an rpc within d.
func noRPC(t *testing.T, c *testclient.KoeWire, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for {
		fr, _, err := c.Frame(ctx)
		if err != nil {
			return
		}
		if m, ok := fr.Msg.(*koewire.RPC); ok {
			t.Fatalf("unexpected rpc %s %v", m.Method, m.Params)
		}
	}
}

func wantDeviceError(t *testing.T, got deviceCall, code koewire.RPCErrorCode, text string) {
	t.Helper()
	if got.err == nil {
		t.Fatalf("result %+v, want error %s", got.v, code)
	}
	if c := rpc.Code(got.err); c != code {
		t.Fatalf("error %v (code %s), want %s", got.err, c, code)
	}
	if text != "" && !strings.Contains(got.err.Error(), text) {
		t.Errorf("error %q does not say %q", got.err, text)
	}
}

// The last prompt's client, and the reconnection case: X and Y have the
// clipboard, X sent the last prompt: only X gets clipboard.copy, with the
// text and the session_id, and is the target. X connects again on another
// connection (and another client connects after it): X is still the one.
func TestDeviceRPCGoesToTheLastPromptClient(t *testing.T) {
	f := newDeviceFixture(t, 2)
	x, xID := f.koewireDevice(t, "Pixel X", koewire.DeviceCapabilityClipboard)
	y, _ := f.koewireDevice(t, "Pixel Y", koewire.DeviceCapabilityClipboard)
	f.promptKoeWire(t, x, xID)

	call := f.goDevice(koewire.MethodClipboardCopy, &koewire.ClipboardCopyParams{Text: "go test -race ./..."})
	r := deviceRPC(t, x, koewire.MethodClipboardCopy)
	if r.Params["text"] != "go test -race ./..." || r.Params["session_id"] != f.id {
		t.Errorf("clipboard.copy params %v", r.Params)
	}
	answer(x, r, map[string]any{"copied": true})
	got := awaitDevice(t, call)
	if got.err != nil {
		t.Fatal(got.err)
	}
	if res, ok := got.v.(*koewire.ClipboardCopyResult); !ok || !res.Copied {
		t.Errorf("result %#v", got.v)
	}
	if got.tg.Identity != xID || got.tg.DeviceID != xID || got.tg.ClientID != x.Welcome.ClientID || !got.tg.LastPrompt {
		t.Errorf("target %+v, want X by its last prompt", got.tg)
	}
	noRPC(t, y, 200*time.Millisecond)

	// X again, on a new connection, and a more recent client with the
	// clipboard: X is known by its device.
	x.Close()
	f.gone(t, x.Welcome.ClientID)
	cert := f.certs[xID]
	x2 := helloKoeWireDevice(t, f.dialTLS(t, &cert), koewire.DeviceCapabilityClipboard)
	f.listed(t, x2.Welcome.ClientID)
	z := helloKoeWireDevice(t, f.dialLocal(t), koewire.DeviceCapabilityClipboard)
	f.listed(t, z.Welcome.ClientID)

	call = f.goDevice(koewire.MethodClipboardCopy, map[string]any{"text": "otra vez"})
	r = deviceRPC(t, x2, koewire.MethodClipboardCopy)
	answer(x2, r, map[string]any{"copied": true})
	got = awaitDevice(t, call)
	if got.err != nil || got.tg.Identity != xID || got.tg.ClientID != x2.Welcome.ClientID || !got.tg.LastPrompt {
		t.Errorf("after reconnecting: target %+v err %v, want X's new connection", got.tg, got.err)
	}
	noRPC(t, y, 100*time.Millisecond)
	noRPC(t, z, 100*time.Millisecond)
}

// What the engine itself writes into the session is not the user's word:
// its [KoeCode] notices (a digest of other sessions, a plan's), and
// another session's message, reach the agent without session.send, so the
// device calls still go where the user last wrote or spoke from (X), not
// to this computer's app that serves the same calls. Once X is gone, the
// call goes to this computer and the target names X as missed.
func TestDeviceRPCIgnoresTheEnginesOwnMessages(t *testing.T) {
	f := newDeviceFixture(t, 4)
	x, xID := f.koewireDevice(t, "Pixel X", koewire.DeviceCapabilityClipboard)
	mac := helloKoeWireDevice(t, f.dialLocal(t), koewire.DeviceCapabilityClipboard)
	f.listed(t, mac.Welcome.ClientID)
	f.promptKoeWire(t, x, xID)

	for _, origin := range []provenance.Origin{provenance.Digest(), provenance.Plan("plan"), provenance.Session("other", "otra")} {
		if err := f.m.Deliver(context.Background(), f.id, session.Prompt{Text: "[KoeCode] Changes: otra sesión terminó", Origin: origin}); err != nil {
			t.Fatalf("deliver %s: %v", origin.Kind, err)
		}
		if v, _ := f.srv.LastPrompt(f.id); v.Identity != xID {
			t.Fatalf("after a message of origin %s the last prompt is %q, want X", origin.Kind, v.Identity)
		}
	}

	call := f.goDevice(koewire.MethodClipboardCopy, &koewire.ClipboardCopyParams{Text: "hola"})
	r := deviceRPC(t, x, koewire.MethodClipboardCopy)
	answer(x, r, map[string]any{"copied": true})
	if got := awaitDevice(t, call); got.err != nil || got.tg.Identity != xID || !got.tg.LastPrompt || got.tg.Missed != nil {
		t.Fatalf("target %+v err %v, want X", got.tg, got.err)
	}
	noRPC(t, mac, 100*time.Millisecond)

	x.Close()
	f.gone(t, x.Welcome.ClientID)
	call = f.goDevice(koewire.MethodClipboardCopy, &koewire.ClipboardCopyParams{Text: "otra vez"})
	r = deviceRPC(t, mac, koewire.MethodClipboardCopy)
	answer(mac, r, map[string]any{"copied": true})
	got := awaitDevice(t, call)
	if got.err != nil || !got.tg.Computer() {
		t.Fatalf("target %+v err %v, want this computer", got.tg, got.err)
	}
	if want := (devices.Missed{Label: "Pixel (android)"}); got.tg.Missed == nil || *got.tg.Missed != want {
		t.Fatalf("missed %+v, want %+v", got.tg.Missed, want)
	}
}

// The last prompt's client lacks open_url: this computer's client gets the
// call, not another device. X is gone and this computer's client lacks the
// clipboard: no one gets it, not the device that has it, and the error
// names that one.
func TestDeviceRPCFallsBackToThisComputer(t *testing.T) {
	f := newDeviceFixture(t, 1)
	x, xID := f.koewireDevice(t, "Pixel X", koewire.DeviceCapabilityClipboard)
	y, _ := f.koewireDevice(t, "Pixel Y", koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilityOpenURL)
	w := helloKoeWireDevice(t, f.dialLocal(t), koewire.DeviceCapabilityOpenURL)
	f.listed(t, w.Welcome.ClientID)
	f.promptKoeWire(t, x, xID)

	call := f.goDevice(koewire.MethodBrowserOpenURL, &koewire.BrowserOpenURLParams{URL: "https://koecode.ai"})
	r := deviceRPC(t, w, koewire.MethodBrowserOpenURL)
	if r.Params["url"] != "https://koecode.ai" || r.Params["session_id"] != f.id {
		t.Errorf("browser.open_url params %v", r.Params)
	}
	answer(w, r, map[string]any{})
	got := awaitDevice(t, call)
	if got.err != nil || got.tg.ClientID != w.Welcome.ClientID || !got.tg.Computer() || got.tg.LastPrompt {
		t.Errorf("target %+v err %v, want this computer's client", got.tg, got.err)
	}
	noRPC(t, y, 100*time.Millisecond)

	// X is gone: its clipboard.copy goes to no one.
	x.Close()
	f.gone(t, x.Welcome.ClientID)
	got = awaitDevice(t, f.goDevice(koewire.MethodClipboardCopy, &koewire.ClipboardCopyParams{Text: "hola"}))
	wantDeviceError(t, got, koewire.RPCErrorCodeUnavailable, "connected clients that have it: Pixel (android)")
	noRPC(t, y, 100*time.Millisecond)
	noRPC(t, w, 100*time.Millisecond)
}

// No connected client has the capability: unavailable, naming it; nobody
// gets anything.
func TestDeviceRPCWithoutTheCapability(t *testing.T) {
	f := newDeviceFixture(t, 0)
	x, _ := f.koewireDevice(t, "Pixel X", koewire.DeviceCapabilityClipboard)

	got := awaitDevice(t, f.goDevice(koewire.MethodEditorOpenFile, &koewire.EditorOpenFileParams{Path: "main.go"}))
	wantDeviceError(t, got, koewire.RPCErrorCodeUnavailable, "editor")
	got = awaitDevice(t, f.goDevice(koewire.MethodBrowserOpenURL, map[string]any{"url": "http://localhost:5173/"}))
	wantDeviceError(t, got, koewire.RPCErrorCodeUnavailable, "open_url")
	noRPC(t, x, 100*time.Millisecond)
}

// Two device rpcs at once to the same client: each gets its own answer,
// answered in reverse order.
func TestDeviceRPCConcurrentCalls(t *testing.T) {
	f := newDeviceFixture(t, 2)
	x, xID := f.koewireDevice(t, "Pixel X", koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilityOpenURL)
	f.promptKoeWire(t, x, xID)

	copyCall := f.goDevice(koewire.MethodClipboardCopy, map[string]any{"text": "uno"})
	showCall := f.goDevice(koewire.MethodBrowserOpenURL, &koewire.BrowserOpenURLParams{URL: "https://koecode.ai"})
	a, b := deviceRPC(t, x, ""), deviceRPC(t, x, "")
	if a.ID == b.ID {
		t.Fatalf("two calls with the id %s", a.ID)
	}
	for _, r := range []*koewire.RPC{b, a} {
		switch r.Method {
		case koewire.MethodClipboardCopy:
			answer(x, r, map[string]any{"copied": true})
		case koewire.MethodBrowserOpenURL:
			answer(x, r, map[string]any{})
		}
	}
	if got := awaitDevice(t, copyCall); got.err != nil {
		t.Error(got.err)
	} else if _, ok := got.v.(*koewire.ClipboardCopyResult); !ok {
		t.Errorf("clipboard.copy got %#v", got.v)
	}
	if got := awaitDevice(t, showCall); got.err != nil {
		t.Error(got.err)
	} else if _, ok := got.v.(*koewire.BrowserOpenURLResult); !ok {
		t.Errorf("browser.open_url got %#v", got.v)
	}

	noRPC(t, x, 100*time.Millisecond)
}

// A KoeWire client that answers unknown_method: the caller gets it and no other
// client is tried.
func TestDeviceRPCUnknownMethodIsNotRetried(t *testing.T) {
	f := newDeviceFixture(t, 1)
	x, xID := f.koewireDevice(t, "Pixel X", koewire.DeviceCapabilityClipboard)
	y, _ := f.koewireDevice(t, "Pixel Y", koewire.DeviceCapabilityClipboard)
	f.promptKoeWire(t, x, xID)

	call := f.goDevice(koewire.MethodClipboardCopy, map[string]any{"text": "hola"})
	r := deviceRPC(t, x, koewire.MethodClipboardCopy)
	x.SendKoeWire(koewire.NewRPCError(r.ID, koewire.RPCErrorCodeUnknownMethod, "clipboard.copy is not served"))
	got := awaitDevice(t, call)
	wantDeviceError(t, got, koewire.RPCErrorCodeUnknownMethod, "")
	if got.tg.Identity != xID {
		t.Errorf("target %+v, want X", got.tg)
	}
	noRPC(t, y, 200*time.Millisecond)
}

// Timeouts and late answers: a client that does not answer fails the call
// when the time runs out; its answer after that is dropped without an
// error, and the connection goes on. One that closes fails it at once,
// without waiting for the time (30 s by default).
func TestDeviceRPCTimeoutCloseAndLateAnswer(t *testing.T) {
	f := newDeviceFixture(t, 1)
	if f.svc.Timeout != 30*time.Second || devices.DefaultTimeout != 30*time.Second {
		t.Fatalf("timeout %v (default %v), want 30 s", f.svc.Timeout, devices.DefaultTimeout)
	}
	x, xID := f.koewireDevice(t, "Pixel X", koewire.DeviceCapabilityClipboard)
	f.promptKoeWire(t, x, xID)

	f.svc.Timeout = 300 * time.Millisecond
	call := f.goDevice(koewire.MethodClipboardCopy, map[string]any{"text": "hola"})
	r := deviceRPC(t, x, koewire.MethodClipboardCopy)
	got := awaitDevice(t, call)
	wantDeviceError(t, got, koewire.RPCErrorCodeUnavailable, "")
	if !errors.Is(got.err, context.DeadlineExceeded) || got.took < 300*time.Millisecond {
		t.Errorf("error %v after %v, want the deadline after 300 ms", got.err, got.took)
	}
	answer(x, r, map[string]any{"copied": true}) // late
	if res := x.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping after a late answer: %+v", res.Error)
	}

	// The connection closes before the answer: at once, with the default
	// timeout.
	f.svc.Timeout = devices.DefaultTimeout
	call = f.goDevice(koewire.MethodClipboardCopy, map[string]any{"text": "hola"})
	deviceRPC(t, x, koewire.MethodClipboardCopy)
	x.Close()
	got = awaitDevice(t, call)
	wantDeviceError(t, got, koewire.RPCErrorCodeUnavailable, "")
	if errors.Is(got.err, context.DeadlineExceeded) || got.took > 10*time.Second {
		t.Errorf("error %v after %v, want the close before the timeout", got.err, got.took)
	}
}

// Device rpcs never enter the ring: a resync replays events, never an rpc.
func TestDeviceRPCIsNotInTheRings(t *testing.T) {
	f := newDeviceFixture(t, 1)
	x, xID := f.koewireDevice(t, "Pixel X", koewire.DeviceCapabilityClipboard)
	f.promptKoeWire(t, x, xID)

	call := f.goDevice(koewire.MethodClipboardCopy, map[string]any{"text": "hola"})
	answer(x, deviceRPC(t, x, koewire.MethodClipboardCopy), map[string]any{"copied": true})
	if got := awaitDevice(t, call); got.err != nil {
		t.Fatal(got.err)
	}

	boot := f.srv.BootID()
	x.SendKoeWire(&koewire.Resync{LastSeq: 0, BootID: &boot})
	replayed := 0
	for {
		fr, _, err := x.Frame(ctxT(t))
		if err != nil {
			t.Fatal(err)
		}
		if done, ok := fr.Msg.(*koewire.ResyncComplete); ok {
			if done.Gap || replayed == 0 {
				t.Errorf("resync_complete %+v after %d events, want the session's events replayed", done, replayed)
			}
			break
		}
		if _, ok := fr.Msg.(*koewire.RPC); ok {
			t.Errorf("resync replayed an rpc %s", fr.Type)
		}
		if fr.Seq != nil {
			replayed++
		}
	}
}

// A connection of role session is never a target, even when it says it
// has the capability.
func TestDeviceRPCNeverGoesToASession(t *testing.T) {
	f := newFixture(t, func(c *server.Config) {
		c.SessionOf = func(pid int) (string, bool) { return "s-1", pid == os.Getpid() }
	})
	sess := helloKoeWireDevice(t, f.dialLocal(t), koewire.DeviceCapabilityClipboard)
	svc := devices.New(f.srv, f.srv.Registry())
	_, _, err := svc.Call(ctxT(t), "s-1", koewire.MethodClipboardCopy, map[string]any{"text": "hola"})
	if rpc.Code(err) != koewire.RPCErrorCodeUnavailable || !strings.Contains(err.Error(), "clipboard") {
		t.Fatalf("error %v, want unavailable naming clipboard", err)
	}
	noRPC(t, sess, 200*time.Millisecond)

	_, _, err = svc.Call(ctxT(t), "s-1", koewire.MethodWebviewScreenshot, nil)
	if rpc.Code(err) != koewire.RPCErrorCodeUnavailable || !strings.Contains(err.Error(), "screenshot") {
		t.Fatalf("error %v, want unavailable naming screenshot", err)
	}
}
