// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// In-process tests of `koecode serve` with the administration commands:
// the engine runs fakeclaude, `koecode pair` opens the window, a test
// client pairs with the link's token over TLS, creates a session and
// completes a turn; a process started from the session's shell is refused
// on the local socket; the log never holds the PIN, the token or the
// private key.

import (
	"context"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/localnet"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
)

// Environment of TestHelperDialEngine, run from a session's shell.
const (
	envHelperSocket = "KOECODE_TEST_DIAL_SOCKET"
	envHelperOut    = "KOECODE_TEST_DIAL_OUT"
)

// TestHelperDialEngine is not a test: started by a session's shell with
// envHelperSocket set, it connects to the engine and writes what the engine
// answered to envHelperOut.
func TestHelperDialEngine(t *testing.T) {
	sock := os.Getenv(envHelperSocket)
	if sock == "" {
		t.Skip("helper process only")
	}
	out := os.Getenv(envHelperOut)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result := "error"
	if c, err := testclient.Dial(ctx, testclient.Options{Socket: sock}); err != nil {
		result = "dial: " + err.Error()
	} else {
		if r, err := c.Next(ctx); err != nil {
			result = "read: " + err.Error()
		} else if f, err := koewire.Decode(r.Data); err != nil {
			result = "decode: " + err.Error()
		} else if st, ok := f.Msg.(*koewire.AuthStatus); ok {
			result = fmt.Sprintf("authenticated=%v", st.Authenticated)
			if st.Reason != nil {
				result += " reason=" + string(*st.Reason)
			}
		}
		c.Close()
	}
	_ = os.WriteFile(out+".tmp", []byte(result), 0o600)
	_ = os.Rename(out+".tmp", out)
}

type serveRun struct {
	data, sock, cwd string
	// fake is the fakeclaude the engine's sessions run.
	fake   *fakeprovider.Fake
	stderr lockedBuffer
	engine *engine
	hooks  cliHooks
	stop   chan struct{}
	done   chan int
	// exiting gets the code the engine exits with once an update, a
	// restart or engine.shutdown asked it to (serveHooks.exiting), before
	// it stops.
	exiting chan int
}

func startServe(t *testing.T, sc script.Script) *serveRun {
	t.Helper()
	return startServeWith(t, sc)
}

// startServeWith is startServe with more providers after fakeclaude's.
func startServeWith(t *testing.T, sc script.Script, more ...provider.Provider) *serveRun {
	t.Helper()
	return startServeRole(t, sc, nil, more...)
}

// startServeRole is startServeWith with the sessions' catalogue roles given
// by role (serveHooks.sessionRole; nil: each session's own, orchestrator
// for Koe).
func startServeRole(t *testing.T, sc script.Script, role func(sessionID string) catalog.Role, more ...provider.Provider) *serveRun {
	t.Helper()
	return startServeHooks(t, sc, func(h *serveHooks) { h.sessionRole = role }, more...)
}

// startServeHooks is startServeWith with the test's hooks changed by edit.
func startServeHooks(t *testing.T, sc script.Script, edit func(*serveHooks), more ...provider.Provider) *serveRun {
	t.Helper()
	return startServeAt(t, t.TempDir(), t.TempDir(), sc, edit, more...)
}

// startServeAt is startServeHooks on the data folder data, with cwd as the
// run's folder: a test restarts the engine by stopping it (stopServe) and
// starting another on the same data.
func startServeAt(t *testing.T, data, cwd string, sc script.Script, edit func(*serveHooks), more ...provider.Provider) *serveRun {
	t.Helper()
	return startServeFlags(t, data, cwd, sc, edit, nil, more...)
}

// Among startServeFlags's flags, serveTCP opens the engine's TCP port on
// 127.0.0.1:0, for the tests of the port, mTLS, devices and pairing by
// address; serveDefaultListen gives serve no TCP flag at all, so the
// engine takes its own default. Connections from the local network are
// off by default (localnet.DefaultOn): a test engine starts with them on,
// as the user turns them on, unless its data folder already holds the
// setting or flags hold serveLocalNetworkUnset, which leaves the default.
// Remote access, on by default, runs only with a device paired or pairing:
// a test engine starts with it turned on by the user, so that its tunnel
// runs at once, unless its data folder already holds the setting or flags
// hold serveRemoteUnset, which leaves the default.
const (
	serveTCP               = "\x00tcp"
	serveDefaultListen     = "\x00default-listen"
	serveLocalNetworkUnset = "\x00local-network-unset"
	serveRemoteUnset       = "\x00remote-unset"
)

// turnOnLocalNetwork keeps the user's setting of connections from the
// local network on in the engine's data folder data (its config folder
// with --data-dir), unless a setting is already there.
func turnOnLocalNetwork(t *testing.T, data string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(data, localnet.SettingsFile)); err == nil {
		return
	}
	if err := localnet.Save(data, true); err != nil {
		t.Fatal(err)
	}
}

// turnOnRemoteAccess keeps the user's setting of remote access on in the
// engine's data folder data (its config folder with --data-dir), unless a
// setting is already there.
func turnOnRemoteAccess(t *testing.T, data string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(data, remote.SettingsFile)); err == nil {
		return
	}
	if err := remote.SaveEnabled(data, true); err != nil {
		t.Fatal(err)
	}
}

// startServeTCP is startServeHooks with the engine's TCP port open on
// 127.0.0.1:0.
func startServeTCP(t *testing.T, sc script.Script, edit func(*serveHooks), more ...provider.Provider) *serveRun {
	t.Helper()
	return startServeFlags(t, t.TempDir(), t.TempDir(), sc, edit, []string{serveTCP}, more...)
}

// startServeFlags is startServeAt with more flags of serve (--embedded).
// A test that talks to the engine only over its socket gets no TCP port
// (--listen none) unless flags name a TCP address of their own (--listen,
// --handover-listen) or hold serveTCP or serveDefaultListen.
func startServeFlags(t *testing.T, data, cwd string, sc script.Script, edit func(*serveHooks), flags []string, more ...provider.Provider) *serveRun {
	t.Helper()
	return startServeWithMap(t, data, cwd, sc, edit, flags, tailcatnet.RelayMap{}, more...)
}

// startServeWithMap supplies the default map without fixing the relay selection.
func startServeWithMap(t *testing.T, data, cwd string, sc script.Script, edit func(*serveHooks), flags []string, relays tailcatnet.RelayMap, more ...provider.Provider) *serveRun {
	t.Helper()
	fake := fakeprovider.New(t, sc)
	r := &serveRun{
		fake:    fake,
		data:    data,
		sock:    filepath.Join(testutil.SocketDir(t), "run", SocketName),
		cwd:     cwd,
		stop:    make(chan struct{}),
		done:    make(chan int, 1),
		exiting: make(chan int, 1),
	}
	ready := make(chan *engine, 1)
	r.hooks = testHooks
	r.hooks.serve = &serveHooks{
		providers: func() []provider.Provider { return append(fake.Providers(), more...) },
		grace:     2 * time.Second,
		hosts:     func(context.Context) pairlink.LinkHosts { return pairlink.LinkHosts{IPs: []string{"192.0.2.1"}} },
		ready:     func(e *engine) { ready <- e },
		stop:      r.stop,
		readLoad:  idleMachine,
		// A machine always online, never this one's network: a test that
		// cuts it sets a fake of its own.
		network: platform.NewFakeNetwork(platform.NetOnline),
		exiting: func(code int) { r.exiting <- code },
		// Never the relay compiled into the binary: a test engine stays
		// offline, and one that needs a relay hooks in its fake.
		pushRelay: func(o *pushrelay.Options) { o.Config = pushrelay.Config{} },
	}
	if edit != nil {
		edit(r.hooks.serve)
	}
	if r.hooks.serve.printExecutable == "" {
		// Never the installed Claude Code: the engine asks it for its
		// models on the first agents.list. A CLI that is not
		// there fails at once, and the fallback list stays.
		r.hooks.serve.printExecutable, r.hooks.serve.printShell = filepath.Join(t.TempDir(), "claude-not-installed"), "/bin/sh"
	}
	if !slices.Contains(flags, serveLocalNetworkUnset) {
		turnOnLocalNetwork(t, data)
	}
	if !slices.Contains(flags, serveRemoteUnset) {
		turnOnRemoteAccess(t, data)
	}
	go func() {
		env := &cliEnv{relays: relays, hooks: r.hooks, stdin: strings.NewReader(""), stdout: &r.stderr, stderr: &r.stderr}
		args := []string{"serve", "--data-dir", r.data, "--socket", r.sock, "--name", "motor-de-prueba", "--debug"}
		listen := []string{"--listen", "none"}
		for _, f := range flags {
			switch {
			case f == serveTCP:
				listen = []string{"--listen", "127.0.0.1:0"}
				continue
			case f == serveDefaultListen:
				listen = nil
				continue
			case f == serveLocalNetworkUnset || f == serveRemoteUnset:
				continue
			case strings.HasPrefix(f, "--listen") || strings.HasPrefix(f, "--handover-listen"):
				listen = nil
			}
			args = append(args, f)
		}
		args = append(args, listen...)
		r.done <- dispatch(env, args)
	}()
	select {
	case r.engine = <-ready:
	case code := <-r.done:
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	case <-time.After(20 * time.Second):
		t.Fatalf("serve did not start:\n%s", r.stderr.String())
	}
	t.Cleanup(func() {
		select {
		case <-r.stop:
		default:
			close(r.stop)
			<-r.done
		}
	})
	return r
}

// tcpAddr is the engine's TCP address; a test that needs it starts the
// engine with serveTCP (startServeTCP).
func (r *serveRun) tcpAddr(t *testing.T) string {
	t.Helper()
	if r.engine.tcpAddr == "" {
		t.Fatal("the engine has no TCP port: start it with serveTCP")
	}
	return r.engine.tcpAddr
}

// stopServe stops the engine as a signal would and waits for serve to end.
func (r *serveRun) stopServe(t *testing.T) {
	t.Helper()
	select {
	case <-r.stop:
		return
	default:
	}
	close(r.stop)
	select {
	case <-r.done:
	case <-time.After(60 * time.Second):
		t.Fatalf("serve did not stop:\n%s", r.stderr.String())
	}
}

// cli runs an administration command against the engine.
func (r *serveRun) cli(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb lockedBuffer
	env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(""), stdout: &out, stderr: &errb}
	code := dispatch(env, append(args, "--data-dir", r.data, "--socket", r.sock))
	return code, out.String(), errb.String()
}

func TestServePairByTokenSessionAndTurn(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{script.Say("Hecho: {{prompt}}"), script.Stop()}}}
	r := startServeTCP(t, sc, nil)
	// On Windows the socket is a named pipe, whose DACL the platform's
	// tests check: there is no file, nor a folder for it.
	if runtime.GOOS != "windows" {
		private.Check(t, r.sock)
		private.Check(t, filepath.Dir(r.sock))
	}

	// koecode pair: PIN, link and QR, then it waits.
	var pairOut lockedBuffer
	pairDone := make(chan int, 1)
	go func() {
		var errb lockedBuffer
		env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(""), stdout: &pairOut, stderr: &errb}
		code := dispatch(env, []string{"pair", "--data-dir", r.data, "--socket", r.sock})
		if code != 0 {
			t.Logf("pair stderr: %s", errb.String())
		}
		pairDone <- code
	}()
	linkRE := regexp.MustCompile(`Link: (koecode://pair\S+)`)
	pinRE := regexp.MustCompile(`PIN: (\d{6})`)
	testutil.Eventually(t, "the pairing link", 10*time.Second, func() bool { return pinRE.MatchString(pairOut.String()) })
	out := pairOut.String()
	m := linkRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no link in:\n%s", out)
	}
	pin := pinRE.FindStringSubmatch(out)[1]
	if !strings.Contains(out, "▄") && !strings.Contains(out, "█") && !strings.Contains(out, "▀") {
		t.Errorf("no QR in:\n%s", out)
	}
	link, err := pairlink.ParseLink(m[1])
	if err != nil {
		t.Fatal(err)
	}
	if link.FP != r.engine.id.FingerprintHex() || link.Name != "motor-de-prueba" || link.Token == "" {
		t.Fatalf("link %+v", link)
	}
	addr := r.engine.tcpAddr
	if want := fmt.Sprintf("127.0.0.1:%d", link.Port); addr != want {
		t.Fatalf("link port %d, engine on %s", link.Port, addr)
	}

	// A wrong PIN from another device first: it fails, and is logged.
	other, _ := testclient.NewCertificate("otro")
	wrong := "000000"
	if pin == wrong {
		wrong = "111111"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if out, e := testclient.Claim(t, testclient.Options{Addr: addr, Certificate: &other, FP: link.FP}, testclient.ClaimRequest{PIN: wrong, DeviceName: "otro"}); e == nil {
		t.Fatalf("wrong PIN accepted: %+v", out)
	}

	// The device pairs with the link's token, pinning fp.
	cert, err := testclient.NewCertificate("iPhone de prueba")
	if err != nil {
		t.Fatal(err)
	}
	opts := testclient.Options{Addr: addr, Certificate: &cert, FP: link.FP}
	ok, e := testclient.Claim(t, opts, testclient.ClaimRequest{Token: link.Token, DeviceName: "iPhone de prueba"})
	if e != nil {
		t.Fatalf("pairing.claim %+v", e)
	}
	select {
	case code := <-pairDone:
		if code != 0 || !strings.Contains(pairOut.String(), "Device «iPhone de prueba» paired ("+ok.DeviceID+")") {
			t.Fatalf("pair: code %d\n%s", code, pairOut.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("koecode pair did not see the device")
	}

	// It reconnects by mTLS, creates a session and completes a turn.
	raw, err := testclient.Dial(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	c, st := testclient.HelloKoeWire(t, raw, true)
	if !st.Authenticated || st.Engine.EngineID != r.engine.id.EngineID() {
		t.Fatalf("auth_status %+v", st)
	}
	if c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil); !c.Welcome.Authenticated {
		t.Fatalf("welcome %+v", c.Welcome)
	}
	proj, err := koewire.RPCProjectCreate.ParseResult(c.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: r.cwd}))
	if err != nil {
		t.Fatal(err)
	}
	name := "sesión"
	created, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj.Project.ID, Name: &name}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Session.ID
	waitState(t, r, id, "ready")
	if res := c.Call(koewire.MethodChatWatch, &koewire.ChatWatchParams{SessionIDs: []string{id}}); res.Error != nil {
		t.Fatalf("chat.watch %+v", res.Error)
	}
	if res := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "hola motor"}); res.Error != nil {
		t.Fatalf("session.send %+v", res.Error)
	}
	testclient.ExpectKoeWire(t, c, func(m *koewire.ChatUpsert) bool {
		return m.Item.SessionID == id && m.Item.Kind == koewire.ChatItemKindAssistant && m.Item.Assistant != nil && m.Item.Assistant.Text == "Hecho: hola motor"
	})
	testclient.ExpectKoeWire(t, c, func(m *koewire.SessionPatch) bool {
		return m.SessionID == id && m.Changes.Activity != nil && *m.Changes.Activity == koewire.SessionActivityIdle
	})

	// A process started from the session's shell is refused.
	result := r.sessionHelper(t, c, id, "TestHelperDialEngine")
	if b, _ := os.ReadFile(result); string(b) != "authenticated=false reason=session_process" {
		t.Fatalf("session process got %q", b)
	}

	// koecode status and devices.
	code, out, errOut := r.cli(t, "status")
	if code != 0 || !strings.Contains(out, "Engine: motor-de-prueba ("+"engine_id "+r.engine.id.EngineID()+")") ||
		!strings.Contains(strings.ToLower(out), strings.ToLower(id)) || !strings.Contains(out, "Connected devices: 1") || !strings.Contains(out, "iPhone de prueba") {
		t.Fatalf("status: %d\n%s%s", code, out, errOut)
	}
	code, out, _ = r.cli(t, "devices", "list")
	if code != 0 || !strings.Contains(out, ok.DeviceID) || !strings.Contains(out, "connected") {
		t.Fatalf("devices list: %d\n%s", code, out)
	}

	// Revoke (by a prefix of the id) cuts the live connection.
	start := time.Now()
	code, out, errOut = r.cli(t, "devices", "revoke", ok.DeviceID[:8])
	if code != 0 || !strings.Contains(out, "revoked") {
		t.Fatalf("devices revoke: %d\n%s%s", code, out, errOut)
	}
	if cl, _ := testclient.ExpectKoeWire[koewire.Close](t, c, nil); cl.Code != koewire.CloseCodeRevoked {
		t.Errorf("close %+v, want revoked", cl)
	}
	wctx, wcancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer wcancel()
	if _, err := c.WaitClosed(wctx); err != nil {
		t.Fatalf("revoked connection still open: %v", err)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("revoke took %v", took)
	}
	if code, _, _ := r.cli(t, "devices", "revoke", ok.DeviceID); code == 0 {
		t.Error("revoking a missing device succeeded")
	}

	// Clean stop: the clients are told (going away), under 10 s.
	local, err := testclient.Dial(ctx, testclient.Options{Socket: r.sock})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := local.Next(ctx); err != nil {
		t.Fatalf("no auth_status on the local socket: %v", err)
	}
	start = time.Now()
	close(r.stop)
	select {
	case code := <-r.done:
		if code != 0 {
			t.Fatalf("serve exit code %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not stop within 10 s")
	}
	if took := time.Since(start); took >= 10*time.Second {
		t.Fatalf("stop took %v", took)
	}
	status, _ := local.WaitClosed(testutil.Context(t, 2*time.Second))
	if status != websocket.StatusGoingAway {
		t.Errorf("local client closed with %v, want going away", status)
	}
	if !strings.Contains(r.stderr.String(), "Engine stopped") {
		t.Errorf("stderr:\n%s", r.stderr.String())
	}
	if _, err := os.Stat(r.sock); !os.IsNotExist(err) {
		t.Errorf("socket left behind: %v", err)
	}

	// The log has the pairing, and never the PIN, the token
	// or the private key.
	logPath := filepath.Join(r.data, LogsDir, EngineLogName)
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	private.Check(t, logPath)
	logText := string(logData)
	for _, want := range []string{"device paired", "pairing failed", "pairing window opened", "engine stopped"} {
		if !strings.Contains(logText, want) {
			t.Errorf("log lacks %q", want)
		}
	}
	assertNoSecrets(t, logText, pin, link.Token, filepath.Join(r.data, "identity.key"))
}

// assertNoSecrets fails if text holds the PIN (as a number of its own), the
// token, or any piece of the private key file.
func assertNoSecrets(t *testing.T, text, pin, token, keyPath string) {
	t.Helper()
	// The timestamps carry microseconds, six digits that could be the PIN
	// by chance: they are left out of the PIN check.
	untimed := regexp.MustCompile(`"time":"[^"]*"`).ReplaceAllString(text, "")
	if regexp.MustCompile(`(^|[^0-9])` + pin + `([^0-9]|$)`).MatchString(untimed) {
		t.Errorf("the PIN %s is in the log", pin)
	}
	if strings.Contains(text, token) {
		t.Error("the pairing token is in the log")
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		t.Fatal("identity.key is not PEM")
	}
	if strings.Contains(text, "PRIVATE KEY") {
		t.Error("a PEM private key header is in the log")
	}
	for _, line := range strings.Split(string(keyPEM), "\n") {
		if len(line) >= 16 && !strings.HasPrefix(line, "-----") && strings.Contains(text, line) {
			t.Errorf("a line of the private key is in the log: %s", line)
		}
	}
	if strings.Contains(text, fmt.Sprintf("%x", block.Bytes)) {
		t.Error("the private key in hex is in the log")
	}
}

func TestServeFlags(t *testing.T) {
	var errb lockedBuffer
	env := &cliEnv{hooks: testHooks, stderr: &errb}
	o, err := parseServeFlags(env, nil)
	if err != nil || o.listen != DefaultListen || o.socket != "" || o.name != "" {
		t.Fatalf("defaults %+v, %v", o, err)
	}
	o, err = parseServeFlags(env, []string{"--data-dir", "/tmp/d", "--socket", "/tmp/s.sock", "--listen", "none", "--name", "caja"})
	if err != nil || o.dataDir != "/tmp/d" || o.socket != "/tmp/s.sock" || o.listen != listenNone || o.name != "caja" {
		t.Fatalf("got %+v, %v", o, err)
	}
	if _, err := parseServeFlags(env, []string{"extra"}); err == nil {
		t.Fatal("extra argument accepted")
	}
	if o, err = parseServeFlags(env, []string{"--remote-host", "devbox:8765"}); err != nil || o.remoteHost != "devbox:8765" {
		t.Fatalf("--remote-host: %+v, %v", o, err)
	}
}

func TestServeRefusesASecondEngine(t *testing.T) {
	r := startServe(t, script.Script{})
	var errb lockedBuffer
	env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(""), stdout: &errb, stderr: &errb}
	code := dispatch(env, []string{"serve", "--data-dir", t.TempDir(), "--socket", r.sock, "--listen", "none"})
	addr, err := platform.LocalAddress(r.sock, "")
	if err != nil {
		t.Fatal(err)
	}
	if code == 0 || !strings.Contains(errb.String(), "another engine is already running on "+addr) {
		t.Fatalf("second engine: code %d\n%s", code, errb.String())
	}
}

func TestAdminWithoutEngine(t *testing.T) {
	code, _, errOut := runCLI("status", "--socket", filepath.Join(testutil.SocketDir(t), "engine.sock"))
	if code != 1 || !strings.Contains(errOut, "no engine is running") {
		t.Fatalf("status without engine: %d %q", code, errOut)
	}
	if code, _, errOut := runCLI("devices"); code != 2 || !strings.Contains(errOut, "usage: koecode devices") {
		t.Fatalf("devices without subcommand: %d %q", code, errOut)
	}
}

func TestFindDevice(t *testing.T) {
	list := []koewire.PairedDevice{{DeviceID: "AB12-1", Name: "uno"}, {DeviceID: "AB34-2", Name: "dos"}}
	if d, err := client.ResolveDevice(list, "ab3"); err != nil || d.Name != "dos" {
		t.Fatalf("prefix: %+v, %v", d, err)
	}
	if _, err := client.ResolveDevice(list, "AB"); err == nil {
		t.Fatal("ambiguous prefix accepted")
	}
	if _, err := client.ResolveDevice(list, "zz"); err == nil {
		t.Fatal("unknown id accepted")
	}
}

// idleMachine is the load the serve tests' plans read: an idle machine,
// whatever the tests running beside them load it with.
func idleMachine() platform.MachineLoad {
	return platform.MachineLoad{LoadOK: true, CPUOK: true, PortsOK: true, PortsTotal: 16384}
}

// sessionHelper runs a test helper inside the session's shell and returns
// the path to its reply.
func (r *serveRun) sessionHelper(t *testing.T, c *testclient.KoeWire, id, helper string) string {
	t.Helper()
	result := filepath.Join(t.TempDir(), "dial.txt")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cols, rows := int64(100), int64(30)
	if res := c.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "shell", Cols: &cols, Rows: &rows}); res.Error != nil {
		t.Fatalf("terminal.subscribe %+v", res.Error)
	}
	line := testshell.Line(
		fmt.Sprintf("%s='%s' %s='%s' '%s' '-test.run=^%s$'\n", envHelperSocket, r.sock, envHelperOut, result, exe, helper),
		fmt.Sprintf("$env:%s='%s'; $env:%s='%s'; & '%s' '-test.run=^%s$'\r", envHelperSocket, r.sock, envHelperOut, result, exe, helper))
	c.SendKoeWire(&koewire.TerminalIn{SessionID: id, Slot: "shell", Data: []byte(line)})
	testutil.Eventually(t, "the helper's answer", 20*time.Second, func() bool { _, err := os.Stat(result); return err == nil })
	return result
}
