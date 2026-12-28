// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// recorder is a Handler that keeps the connections it is told are gone.
type recorder struct {
	mu     sync.Mutex
	closed []*server.Conn
}

func newRecorder() *recorder { return &recorder{} }

func (r *recorder) Message(*server.Conn, koewire.Frame) {}

func (r *recorder) DeviceRevoked(string) {}

func (r *recorder) Closed(c *server.Conn) {
	r.mu.Lock()
	r.closed = append(r.closed, c)
	r.mu.Unlock()
}

type fixture struct {
	srv     *server.Server
	id      *identity.Identity
	devices *identity.Devices
	socket  string
	handler *recorder

	mu   sync.Mutex
	addr string // the TLS listener's, once opened
}

func newFixture(t *testing.T, edit func(*server.Config)) *fixture {
	t.Helper()
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "test-engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := newRecorder()
	cfg := server.Config{
		Identity:      id,
		Devices:       devices,
		EngineName:    "test-engine",
		EngineVersion: "0.0.0-test",
		Hostname:      "test-host",
		Handler:       h,
	}
	if edit != nil {
		edit(&cfg)
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{srv: srv, id: id, devices: devices, handler: h}
	f.socket = filepath.Join(testutil.SocketDir(t), "run", "koecode.sock")
	ul, err := srv.ListenUnix(f.socket)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ul)
	t.Cleanup(func() { srv.Close() })
	return f
}

// tcpAddr is the address of the fixture's TLS listener on 127.0.0.1,
// opened at the first call: a test that talks to the server only over its
// socket opens no TCP port.
func (f *fixture) tcpAddr(t *testing.T) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.addr == "" {
		tl, err := f.srv.ListenTLS("127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		f.addr = tl.Addr().String()
		go f.srv.Serve(tl)
	}
	return f.addr
}

// ctxT is the tests' usual deadline for one exchange.
func ctxT(t *testing.T) context.Context { return testutil.Context(t, 10*time.Second) }

func (f *fixture) dialLocal(t *testing.T) *testclient.Client {
	t.Helper()
	c, err := testclient.Dial(ctxT(t), testclient.Options{Socket: f.socket})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func (f *fixture) dialTLS(t *testing.T, cert *tls.Certificate) *testclient.Client {
	t.Helper()
	c, err := testclient.Dial(ctxT(t), testclient.Options{Addr: f.tcpAddr(t), Certificate: cert, FP: f.id.FingerprintHex()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// authStatus reads the engine's first frame, auth_status, as KoeWire reads it.
func authStatus(t *testing.T, c *testclient.Client) (*koewire.AuthStatus, testclient.Received) {
	t.Helper()
	r, err := c.Next(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	f, err := koewire.Decode(r.Data)
	if err != nil {
		t.Fatalf("first frame does not decode as KoeWire: %v (%s)", err, r.Data)
	}
	st, ok := f.Msg.(*koewire.AuthStatus)
	if !ok {
		t.Fatalf("first frame is %s, want auth_status", f.Type)
	}
	if f.Seq != nil {
		t.Errorf("auth_status carries seq %d", *f.Seq)
	}
	return st, r
}

func TestLocalClientIsAuthenticated(t *testing.T) {
	build := int64(30005)
	f := newFixture(t, func(cfg *server.Config) { cfg.EngineBuild = &build })

	// On Windows the local address is a pipe, not a file: its DACL is
	// platform's to check (TestLocalPipeDACL).
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(f.socket)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 || fi.Mode()&os.ModeSocket == 0 {
			t.Errorf("socket mode %v, want socket 0600", fi.Mode())
		}
		di, err := os.Stat(filepath.Dir(f.socket))
		if err != nil {
			t.Fatal(err)
		}
		if di.Mode().Perm() != 0o700 {
			t.Errorf("socket directory mode %v, want 0700", di.Mode().Perm())
		}
	}

	c := f.dialLocal(t)
	st, r := authStatus(t, c)
	if !st.Authenticated || st.Reason != nil {
		t.Fatalf("auth_status %+v, want authenticated", st)
	}
	if !r.Binary {
		t.Error("auth_status was not a binary frame")
	}
	if st.Engine == nil || st.Engine.EngineBuild == nil || *st.Engine.EngineBuild != build {
		t.Fatalf("missing build in %+v", st.Engine)
	}
	if st.Engine.EngineID != f.id.EngineID() || st.Engine.EngineName != "test-engine" {
		t.Errorf("engine %+v, want id %s", st.Engine, f.id.EngineID())
	}
	if st.ProtocolVersion != koewire.ProtocolVersion || st.MinProtocolVersion != koewire.MinProtocolVersion || st.AppVersion != "0.0.0-test" {
		t.Errorf("versions %d/%d/%s", st.ProtocolVersion, st.MinProtocolVersion, st.AppVersion)
	}

	// The handler is told of the authenticated client once, and its calls
	// are answered by the server's registry.
	p := welcomeKoeWire(t, c, true)
	if !p.Welcome.Authenticated || p.Welcome.ClientID == "" {
		t.Fatalf("welcome %+v", p.Welcome)
	}
	if res := p.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping %+v", res.Error)
	}
	conns := f.srv.Conns()
	if len(conns) != 1 || conns[0].Transport() != server.TransportLocal {
		t.Fatalf("conns %v", conns)
	}
	cred, role := conns[0].Peer()
	if !cred.SameUser() || cred.PID != os.Getpid() || role == "" {
		t.Errorf("peer %+v role %q", cred, role)
	}

	c.Close()
	testutil.Eventually(t, "the handler to see the close", 5*time.Second, func() bool {
		f.handler.mu.Lock()
		defer f.handler.mu.Unlock()
		return len(f.handler.closed) == 1
	})
}

func TestStaleSocketIsRemovedAndLiveEngineRefused(t *testing.T) {
	skipPipes(t, "a pipe goes with the process that made it: none is ever left behind (platform's TestLocalPipe refuses a second engine)")
	dir := testutil.SocketDir(t)
	path := filepath.Join(dir, "koecode.sock")
	// A socket left behind by an engine that died.
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	if _, err := os.Lstat(path); err != nil {
		t.Fatal("stale socket not left behind:", err)
	}

	f := newFixture(t, nil)
	ln, err := f.srv.ListenUnix(path)
	if err != nil {
		t.Fatalf("stale socket not replaced: %v", err)
	}
	go f.srv.Serve(ln)

	// A second engine on the same socket is refused with a clear error.
	g := newFixture(t, nil)
	_, err = g.srv.ListenUnix(path)
	if !errors.Is(err, platform.ErrLocalInUse) {
		t.Fatalf("second engine: %v, want ErrLocalInUse", err)
	}
	if err.Error() == platform.ErrLocalInUse.Error() || len(err.Error()) < len(path) {
		t.Errorf("error does not name the socket: %v", err)
	}

	// A path that is not a socket is never removed.
	file := filepath.Join(dir, "file")
	os.WriteFile(file, []byte("x"), 0o600)
	if _, err := g.srv.ListenUnix(file); err == nil {
		t.Fatal("listened over a regular file")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("regular file removed")
	}
}

// The engine sets the mode of a socket directory it creates only: an
// existing one (the home directory, with --socket ~/koe.sock) keeps its
// mode, and one anyone may write to without the sticky bit is refused.
func TestSocketDirectoryModeOfAnExistingDirectoryIsKept(t *testing.T) {
	skipPipes(t, "a pipe is in no folder")
	f := newFixture(t, nil)
	for _, tc := range []struct {
		mode os.FileMode
		ok   bool
	}{
		{0o755, true},
		{0o750, true},
		{0o777 | os.ModeSticky, true},
		{0o777, false},
	} {
		dir := filepath.Join(testutil.SocketDir(t), "d")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, tc.mode); err != nil {
			t.Fatal(err)
		}
		l, err := f.srv.ListenUnix(filepath.Join(dir, "koe.sock"))
		if tc.ok != (err == nil) {
			t.Fatalf("mode %v: %v", tc.mode, err)
		}
		if err != nil {
			if !strings.Contains(err.Error(), dir) {
				t.Errorf("error does not name the directory: %v", err)
			}
			continue
		}
		l.Close()
		fi, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode() & (os.ModePerm | os.ModeSticky); got != tc.mode {
			t.Errorf("directory mode %v changed to %v", tc.mode, got)
		}
	}
}

// skipPipes skips a test of the local socket's file on Windows, where the
// local address is a named pipe, for why.
func skipPipes(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the local address is a named pipe:", why)
	}
}

func TestTLSWithoutCertificate(t *testing.T) {
	f := newFixture(t, nil)
	c := f.dialTLS(t, nil)
	st, _ := authStatus(t, c)
	if st.Authenticated || st.Reason == nil || *st.Reason != koewire.AuthStatusReasonNoCertificate {
		t.Fatalf("auth_status %+v, want no_certificate", st)
	}
	if st.Engine == nil || st.Engine.EngineID != f.id.EngineID() {
		t.Errorf("engine %+v", st.Engine)
	}
	if _, err := c.WaitClosed(ctxT(t)); err != nil {
		t.Fatal("connection not closed:", err)
	}
}

func TestTLSKnownAndUnknownCertificates(t *testing.T) {
	f := newFixture(t, nil)
	known, err := testclient.NewCertificate("phone")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := f.devices.Add("Sam's iPhone", known.Certificate[0], "ios")
	if err != nil {
		t.Fatal(err)
	}

	c := f.dialTLS(t, &known)
	st, _ := authStatus(t, c)
	if !st.Authenticated || st.Reason != nil {
		t.Fatalf("auth_status %+v, want authenticated", st)
	}
	p := welcomeKoeWire(t, c, true)
	if !p.Welcome.Authenticated || p.Welcome.DeviceID == nil || *p.Welcome.DeviceID != dev.ID {
		t.Fatalf("welcome %+v, want authenticated as %s", p.Welcome, dev.ID)
	}
	conns := f.srv.Conns()
	if len(conns) != 1 || conns[0].Transport() != server.TransportTCP {
		t.Fatalf("conns %v", conns)
	}
	if d, ok := conns[0].Device(); !ok || d.ID != dev.ID {
		t.Errorf("device %+v", d)
	}
	if d, _ := f.devices.Get(dev.ID); d.LastSeenAt == nil {
		t.Error("last_seen_at not recorded")
	}

	unknown, err := testclient.NewCertificate("stranger")
	if err != nil {
		t.Fatal(err)
	}
	u := f.dialTLS(t, &unknown)
	st, r := authStatus(t, u)
	if st.Authenticated || st.Reason == nil || *st.Reason != koewire.AuthStatusReasonPairingRequired {
		t.Fatalf("auth_status %+v, want pairing_required", st)
	}
	if !r.Binary {
		t.Error("pairing_required was not a binary frame")
	}
	if st.Hostname == nil || *st.Hostname != "test-host" {
		t.Errorf("hostname %v", st.Hostname)
	}
	// The stranger is welcomed unauthenticated; without a pairing handler
	// the window is closed.
	s := welcomeKoeWire(t, u, false)
	if s.Welcome.Authenticated || s.Welcome.DeviceID != nil {
		t.Fatalf("welcome %+v, want unauthenticated", s.Welcome)
	}
	res := s.Call(koewire.MethodPairingClaim, &koewire.PairingClaimParams{DeviceName: "x", Token: "AAAAAAAAAAAAAAAAAAAAAA"})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodePairingClosed || res.Error.Message == "" {
		t.Errorf("pairing.claim without pairing: %+v", res)
	}
	if len(f.srv.Conns()) != 1 {
		t.Error("pairing connection counted as authenticated")
	}
}

func TestTLSPinMismatchFails(t *testing.T) {
	f := newFixture(t, nil)
	fp := f.id.FingerprintHex()
	// Another first byte: one in 256 fingerprints begins with 00.
	wrong := "00" + fp[2:]
	if strings.HasPrefix(fp, "00") {
		wrong = "ff" + fp[2:]
	}
	_, err := testclient.Dial(ctxT(t), testclient.Options{Addr: f.tcpAddr(t), FP: wrong})
	if err == nil {
		t.Fatal("dialled an engine whose fp does not match")
	}
}

func TestTLS12OnlyWithFlag(t *testing.T) {
	f := newFixture(t, nil)
	if _, err := testclient.Dial(ctxT(t), testclient.Options{Addr: f.tcpAddr(t), FP: f.id.FingerprintHex(), MaxTLS: tls.VersionTLS12}); err == nil {
		t.Fatal("TLS 1.2 accepted without the flag")
	}
	g := newFixture(t, func(c *server.Config) { c.AllowTLS12 = true })
	c, err := testclient.Dial(ctxT(t), testclient.Options{Addr: g.tcpAddr(t), FP: g.id.FingerprintHex(), MaxTLS: tls.VersionTLS12})
	if err != nil {
		t.Fatal("TLS 1.2 refused with the flag:", err)
	}
	defer c.Close()
	authStatus(t, c)
}

// welcomeKoeWire says a KoeWire hello on raw, whose auth_status was already read,
// and returns the client with its welcome.
func welcomeKoeWire(t *testing.T, raw *testclient.Client, binary bool) *testclient.KoeWire {
	t.Helper()
	c := testclient.NewKoeWire(t, raw, binary)
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client: koewire.ClientInfo{Kind: koewire.ClientKindAndroid, DeviceName: "Pixel de prueba", AppVersion: "1.0"}})
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	return c
}
