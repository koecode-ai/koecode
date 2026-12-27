// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tailscale.com/tailcfg"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

func changeRelay(t *testing.T, s *Service, r *koewire.Relay) koewire.RemoteStatus {
	t.Helper()
	st, after, err := s.Set(t.Context(), &koewire.RemoteSetParams{Relay: r})
	if err != nil {
		t.Fatal(err)
	}
	if after != nil {
		after()
	}
	return st
}

func TestRelaySettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, SettingsFile)
	write := func(data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{ConfigDir: dir, StateDir: t.TempDir()}
	for _, bad := range []string{
		"null", `{"relay":null}`, `{"relay":{"kind":"unknown"}}`,
		`{"relay":{"kind":"own"}}`, `{"relay":{"kind":"none","url":"https://example.com"}}`,
		`{"derp_map_url":"http://example.org"}`,
		`{"relay":{"kind":"own","url":"https://example.com/list"},"relay_form":"origin"}`,
	} {
		write(bad)
		if New(cfg).Status().Enabled {
			t.Fatalf("enabled with %s", bad)
		}
	}
	write(`{"derp_map_url":"https://old.example"}`)
	s := New(cfg)
	if st := s.Status(); !st.Enabled || st.Relay.Kind != koewire.RelayKindOwn || *st.Relay.URL != "https://old.example" {
		t.Fatal(st)
	}
	if _, _, err := s.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	set, err := ReadSettings(dir)
	if err != nil || set.On() || s.nodeConfig(set).Own.Form != tailcatnet.RelayMapURL {
		t.Fatal(set, err)
	}
	for _, region := range []*tailcfg.DERPRegion{nil, derptest.Region(443)} {
		cfg.Region = region
		cfg.DERPMapURL = "https://fixed.example/map"
		s = New(cfg)
		want := cfg.DERPMapURL
		if region != nil {
			want = "https://127.0.0.1:443"
		}
		if st := s.Status(); !*st.RelayFixed || *st.Relay.URL != want {
			t.Fatal(st)
		}
		_, _, err = s.Set(t.Context(), &koewire.RemoteSetParams{Enabled: new(true), Relay: &koewire.Relay{Kind: koewire.RelayKindNone}})
		if rpc.Code(err) != koewire.RPCErrorCodeConflict || s.Status().Enabled {
			t.Fatal(err)
		}
		if _, _, err = s.SetEnabled(true); err != nil {
			t.Fatal(err)
		}
		set, err = ReadSettings(dir)
		if err != nil || *set.relay().URL != "https://old.example" {
			t.Fatal(set, err)
		}
		if _, _, err = s.SetEnabled(false); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRelayDefaultAndNone(t *testing.T) {
	var contacts atomic.Int32
	count := func(w http.ResponseWriter, _ *http.Request) { contacts.Add(1); w.WriteHeader(404) }
	m := httptest.NewTLSServer(http.HandlerFunc(count))
	defer m.Close()
	events := make(chan koewire.Message, 16)
	cfg := Config{
		ConfigDir: t.TempDir(), StateDir: t.TempDir(),
		Relays:  tailcatnet.RelayMap{URL: m.URL},
		Publish: func(v koewire.Message) { events <- v }, Pairing: func() bool { return true },
	}
	s := New(cfg)
	s.Start()
	assertWaiting(t, s)
	if st := s.Status(); st.Relay.Kind != koewire.RelayKindKoecode || *st.RelayFixed {
		t.Fatal(st)
	}
	<-events
	st := changeRelay(t, s, &koewire.Relay{Kind: koewire.RelayKindNone})
	if !st.Enabled || st.State != koewire.RemoteStateOff || st.Reason.Code != NoRelayReason().Code {
		t.Fatal(st)
	}
	if c := (<-events).(*koewire.RemoteChanged); c.Relay.Kind != koewire.RelayKindNone || *c.RelayFixed {
		t.Fatal(c)
	}
	s.PairingChanged()
	s.Close()
	s = New(cfg)
	s.Start()
	s.PairingChanged()
	if st = s.Status(); st.State != koewire.RemoteStateOff || st.Reason.Code != NoRelayReason().Code || s.AwaitAddress(t.Context()) != "" {
		t.Fatal(st)
	}
	s.Close()
	if contacts.Load() != 0 {
		t.Fatal("map contacted")
	}
	s = New(cfg)
	s.Start()
	changeRelay(t, s, &koewire.Relay{Kind: koewire.RelayKindKoecode})
	assertWaiting(t, s)
	for len(events) > 0 {
		<-events
	}
	changeRelay(t, s, &koewire.Relay{Kind: koewire.RelayKindNone})
	<-events
	if _, _, err := s.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-events:
		c := e.(*koewire.RemoteChanged)
		if c.Enabled || c.Relay.Kind != koewire.RelayKindNone || c.Reason.Code != NoRelayReason().Code {
			t.Fatal(c)
		}
	default:
		t.Fatal("missing enabled-only event")
	}
	s.Close()
}

// Only the child trusts the certificate shared by derptest and httptest.
func TestRemoteVerifiedRelay(t *testing.T) {
	const child = "KOECODE_REMOTE_RELAY_ROOTS"
	if os.Getenv(child) == "" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRemoteVerifiedRelay$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1", "GODEBUG=x509usefallbackroots=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	srv.Close()
	x509.SetFallbackRoots(roots)
	t.Run("handover", testRelaySwitch)
	t.Run("loss", testRelayLoss)
	t.Run("cancel", testRelayCancel)
	t.Run("reject", testRelayReject)
	t.Run("rotateAndOff", testRelayRotateAndOff)
}

func relayOrigin(r *tailcfg.DERPRegion) string {
	return fmt.Sprintf("https://127.0.0.1:%d", r.Nodes[0].DERPPort)
}

func testRelaySwitch(t *testing.T) {
	ended := &endedCallers{}
	r := derptest.Start(t, nil)
	cfg := Config{
		ConfigDir: t.TempDir(), StateDir: t.TempDir(), Port: 4100, Serve: acceptUntilClosed, EndCaller: ended.end,
		Relays: relayMapOf(t, 951, "local", "/default"),
	}
	s := New(cfg)
	t.Cleanup(s.Close)
	events := make(chan koewire.Message, 4)
	s.cfg.Publish = func(v koewire.Message) { events <- v }
	s.Start()
	changeRelay(t, s, ownRelay(relayOrigin(r)))
	assertWaiting(t, s)
	if len(events) != 2 {
		t.Fatal("expected one initial and one relay event")
	}
	<-events
	if c := (<-events).(*koewire.RemoteChanged); c.Relay.Kind != koewire.RelayKindOwn || *c.Relay.URL != relayOrigin(r) || c.Reason.Code != WaitingForDeviceReason().Code {
		t.Fatal(c)
	}
	s.Close()
	s = New(cfg)
	t.Cleanup(s.Close)
	s.Start()
	assertWaiting(t, s)
	if _, _, err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, koewire.RemoteStateRunning)
	old := s.Address()
	key := s.Node().PublicKey()
	reg := rpc.NewRegistry(nil)
	Register(reg, s)
	closed := make(chan struct{}, 2)
	s.mu.Lock()
	s.closeNode = func(n *tailcatnet.Node) { n.Close(); closed <- struct{}{} }
	s.mu.Unlock()
	for i, relay := range []*koewire.Relay{{Kind: koewire.RelayKindKoecode}, ownRelay(relayOrigin(r))} {
		c := rpctest.NewHeldConn(t)
		p := rpctest.Principal(rpc.RoleDevice)
		p.NodeKey = "nodekey:0123"
		reg.Dispatch(c, p, koewire.RPCRemoteSet.NewCall("set", &koewire.RemoteSetParams{Relay: relay}))
		res := c.Next(t)
		ans, err := koewire.RPCRemoteSet.ParseResult(res)
		if err != nil || res.Error != nil {
			t.Fatal(err, res.Error)
		}
		if ans.Status.State != koewire.RemoteStateStarting || ans.Status.Address == nil ||
			s.Status().Address != nil || s.Address() != "" || ended.count() != i || len(closed) != 0 {
			t.Fatal("premature handover", ans.Status)
		}
		c.Held(t) <- i == 0
		reg.Wait()
		waitState(t, s, koewire.RemoteStateRunning)
		if ended.count() != i+1 || len(closed) != 1 || *ans.Status.Address != s.Address() || s.Node().PublicKey() != key {
			t.Fatal("handover mismatch")
		}
		<-closed
	}
	if old != s.Address() {
		t.Fatal("address changed after round trip")
	}
	changeRelay(t, s, &koewire.Relay{Kind: koewire.RelayKindNone})
	<-closed
	s.Close()
	s = New(cfg)
	t.Cleanup(s.Close)
	s.Start()
	if s.Status().State != koewire.RemoteStateOff {
		t.Fatal("none lost")
	}
	changeRelay(t, s, ownRelay(relayOrigin(r)))
	waitState(t, s, koewire.RemoteStateRunning)
	if s.Address() != old {
		t.Fatal("keys changed")
	}
}

func writeMap(w http.ResponseWriter, r *tailcfg.DERPRegion) {
	json.NewEncoder(w).Encode(&tailcfg.DERPMap{Regions: map[tailcfg.DERPRegionID]*tailcfg.DERPRegion{r.RegionID: r}})
}

func testRelayLoss(t *testing.T) {
	var down atomic.Bool
	var attempts, contacts, fallback atomic.Int32
	r := derptest.Start(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			contacts.Add(1)
			if down.Load() {
				w.WriteHeader(503)
				return
			}
			h.ServeHTTP(w, req)
		})
	})
	r.Nodes[0].InsecureForTests = false
	m := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		writeMap(w, r)
	}))
	defer m.Close()
	k := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fallback.Add(1); writeMap(w, r) }))
	defer k.Close()
	cfg := Config{
		ConfigDir: t.TempDir(), StateDir: t.TempDir(), Port: 4100, Serve: acceptUntilClosed,
		Relays:   tailcatnet.RelayMap{URL: k.URL},
		RetryMin: 30 * time.Millisecond, Pairing: func() bool { return true },
	}
	s := New(cfg)
	t.Cleanup(s.Close)
	s.probeInterval = 30 * time.Millisecond
	s.Start()
	changeRelay(t, s, ownRelay(m.URL+"/map"))
	assertWaiting(t, s)
	s.PairingChanged()
	waitState(t, s, koewire.RemoteStateRunning)
	a := s.Address()
	down.Store(true)
	waitState(t, s, koewire.RemoteStateFailed)
	if st := s.Status(); st.Reason.Code != FailureReason(tailcatnet.ErrNoRelay).Code || st.Address != nil {
		t.Fatal(st)
	}
	down.Store(false)
	waitState(t, s, koewire.RemoteStateRunning)
	if s.Address() != a || attempts.Load() < 3 {
		t.Fatal("did not retry own source")
	}
	changeRelay(t, s, &koewire.Relay{Kind: koewire.RelayKindNone})
	s.Close()
	before, n := contacts.Load(), attempts.Load()
	s = New(cfg)
	s.Start()
	s.PairingChanged()
	s.Close()
	if fallback.Load() != 0 || contacts.Load() != before || attempts.Load() != n {
		t.Fatal("unexpected contacts")
	}
}

func testRelayCancel(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		began := make(chan struct{})
		m := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(began)
			<-r.Context().Done()
		}))
		s := New(Config{ConfigDir: t.TempDir(), StateDir: t.TempDir()})
		s.Start()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, _, err := s.Set(ctx, &koewire.RemoteSetParams{Relay: ownRelay(m.URL + "/map")})
			done <- err
		}()
		select {
		case <-began:
		case <-time.After(stateWait):
			cancel()
			t.Fatal("no verification")
		}
		assertWaiting(t, s)
		if s.edit.TryLock() {
			s.edit.Unlock()
			cancel()
			t.Fatal("rotation not excluded")
		}
		if shutdown {
			s.Close()
		} else {
			cancel()
		}
		select {
		case err := <-done:
			if err == nil || s.Status().Relay.Kind != koewire.RelayKindKoecode {
				t.Fatal("cancelled change committed")
			}
		case <-time.After(stateWait):
			cancel()
			t.Fatal("verification not cancelled")
		}
		cancel()
		m.Close()
		s.Close()
	}
}

func testRelayReject(t *testing.T) {
	var log bytes.Buffer
	r := derptest.Start(t, nil)
	m := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/huge" {
			fmt.Fprint(w, strings.Repeat("x", 1<<20+1))
			return
		}
		writeMap(w, r)
	}))
	defer m.Close()
	closed := httptest.NewTLSServer(http.NotFoundHandler())
	closed.Close()
	cfg := Config{
		ConfigDir: t.TempDir(), StateDir: t.TempDir(), Port: 4100, Serve: acceptUntilClosed, Logger: slog.New(slog.NewTextHandler(&log, nil)),
	}
	s := New(cfg)
	t.Cleanup(s.Close)
	s.Start()
	_, _, err := s.Set(t.Context(), &koewire.RemoteSetParams{Enabled: new(true), Relay: ownRelay(relayOrigin(r))})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, s, koewire.RemoteStateRunning)
	node := s.Node()
	read := func(dir, name string) string {
		b, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	settings, keys := read(cfg.ConfigDir, SettingsFile), read(cfg.StateDir, tailcatnet.KeyFile)
	for _, url := range []string{
		"http://example.org", "file:///tmp", "https://user:credential@example.org",
		"https://example.org:bad", strings.Repeat("a", 2049),
		m.URL + "/insecure", m.URL + "/huge", closed.URL + "/map?value=credential",
	} {
		_, after, err := s.Set(t.Context(), &koewire.RemoteSetParams{Enabled: new(false), Relay: ownRelay(url)})
		e, ok := err.(*rpc.Error)
		if !ok || (e.Code != koewire.RPCErrorCodeInvalidParams && e.Code != koewire.RPCErrorCodeUnavailable) ||
			strings.Contains(fmt.Sprint(e, e.Detail), "credential") || after != nil {
			t.Fatal("invalid rejection", err)
		}
		if url == closed.URL+"/map?value=credential" && (e.Code != koewire.RPCErrorCodeUnavailable || e.Detail == nil) {
			t.Fatal("missing failure reason")
		}
		if s.Node() != node || s.Status().State != koewire.RemoteStateRunning || !s.Status().Enabled ||
			settings != read(cfg.ConfigDir, SettingsFile) || keys != read(cfg.StateDir, tailcatnet.KeyFile) {
			t.Fatal("rejection changed service")
		}
	}
	// Make the config directory a regular file, even when running as root.
	if err := os.Rename(cfg.ConfigDir, filepath.Join(t.TempDir(), "saved")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.ConfigDir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	_, after, err := s.Set(t.Context(), &koewire.RemoteSetParams{Relay: &koewire.Relay{Kind: koewire.RelayKindNone}})
	if rpc.Code(err) != koewire.RPCErrorCodeInternal || after != nil || s.Node() != node || s.Status().Relay.Kind != koewire.RelayKindOwn {
		t.Fatal("failed write changed service", err)
	}
	s.Close()
	if strings.Contains(log.String(), "credential") {
		t.Fatal("credentials logged")
	}
}

// While verification is held, status still serves the old node. Off and
// rotation must apply after the patch, without reviving its pending start.
func testRelayRotateAndOff(t *testing.T) {
	r := derptest.Start(t, nil)
	r.Nodes[0].InsecureForTests = false
	began, release := make(chan struct{}), make(chan struct{})
	m := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(began)
		<-release
		writeMap(w, r)
	}))
	defer m.Close()
	s := New(Config{ConfigDir: t.TempDir(), StateDir: t.TempDir(), Port: 4100, Serve: acceptUntilClosed})
	t.Cleanup(s.Close)
	s.Start()
	if _, _, err := s.Set(t.Context(), &koewire.RemoteSetParams{Enabled: new(true), Relay: ownRelay(relayOrigin(r))}); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, koewire.RemoteStateRunning)
	old := s.Address()
	answer := make(chan func(), 1)
	go func() {
		_, after, err := s.Set(t.Context(), &koewire.RemoteSetParams{Relay: ownRelay(m.URL + "/map")})
		if err != nil {
			t.Error(err)
		}
		answer <- after
	}()
	select {
	case <-began:
	case <-time.After(stateWait):
		close(release)
		t.Fatal("no map request")
	}
	if s.Address() != old {
		t.Error("old node detached before verification")
	}
	done := make(chan error, 1)
	go func() {
		_, after, err := s.SetEnabled(false)
		if after != nil {
			after()
		}
		if err == nil {
			_, _, err = s.Rotate(0)
		}
		done <- err
	}()
	close(release)
	after := <-answer
	if after == nil {
		t.Fatal("missing handover")
	}
	err := <-done
	after()
	s.Close()
	set, readErr := ReadSettings(s.cfg.ConfigDir)
	if err != nil || readErr != nil || set.On() || set.form() != tailcatnet.RelayMapURL || *set.relay().URL != m.URL+"/map" {
		t.Fatal(set, err, readErr)
	}
}
