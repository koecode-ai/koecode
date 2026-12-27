// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"tailscale.com/tailcfg"

	"koecode.ai/engine/internal/testutil/derptest"
)

func TestRelayURL(t *testing.T) {
	for _, raw := range []string{
		"", "http://host", "file:///file", "https://secret@host", "https://name:secret@host",
		"https://@host", "https:///map", "https://host:", "https://host:0", "https://host:65536",
		"https://host:-1", "https://host#", "https://host/#secret", "https://a..b", "https://[host]",
		"https://::1", "https://[::1", "https://bad host", "https://host/%zz", "https://host/?%zz",
		"https://host/" + strings.Repeat("x", 2048),
	} {
		_, err := Prepare(t.Context(), Config{StateDir: t.TempDir(), Own: &RelaySource{URL: raw}})
		if !errors.Is(err, ErrRelayURL) || strings.Contains(err.Error(), "secret") {
			t.Errorf("accepted or exposed %q: %v", raw, err)
		}
	}
	for _, raw := range []string{"https://relay.example", "https://localhost:443/", "https://[::1]:4000", "https://192.168.1.1/map?q=a%20b"} {
		if err := (RelaySource{URL: raw}).Validate(); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestRelayUntrustedTLS(t *testing.T) {
	r := derptest.Start(t, nil)
	_, err := Prepare(t.Context(), Config{StateDir: t.TempDir(), Own: &RelaySource{URL: relayURL(r), Form: RelayOrigin}})
	if !errors.Is(err, ErrNoRelay) {
		t.Fatalf("untrusted relay: %v", err)
	}
}

func relayURL(r *tailcfg.DERPRegion) string {
	return fmt.Sprintf("https://127.0.0.1:%d", r.Nodes[0].DERPPort)
}

// SetFallbackRoots is process-wide. Only this test's child trusts the
// httptest certificate shared by derptest and the local map servers.
func TestVerifiedRelay(t *testing.T) {
	const child = "KOECODE_TEST_RELAY_ROOTS"
	if os.Getenv(child) == "" {
		relay := derptest.Start(t, nil)
		port := relay.Nodes[0].DERPPort
		px := startConnectProxy(t, port)
		setProxyEnv(t, px.url, "")
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestVerifiedRelay$", "-test.v")
		cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%d", child, port), "GODEBUG=x509usefallbackroots=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if n, _ := px.counts(); n == 0 {
			t.Fatal("DERP probe did not use the proxy")
		}
		return
	}
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	srv.Close()
	x509.SetFallbackRoots(roots)
	t.Run("proxy", func(t *testing.T) {
		port, err := strconv.Atoi(os.Getenv(child))
		if err != nil {
			t.Fatal(err)
		}
		r := namedRegion(port)
		r.Nodes[0].InsecureForTests = false
		r.Nodes[0].CertName = "example.com"
		p := &Selection{region: r}
		if err := p.Probe(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("handover", testRelayHandover)
	t.Run("hostile", testHostileMaps)
	t.Run("availability", testRelayAvailability)
}

func testRelayHandover(t *testing.T) {
	dir := t.TempDir()
	r := derptest.Start(t, nil)
	r.Nodes[0].InsecureForTests = false
	cfg := Config{StateDir: dir, Port: 8765, Own: &RelaySource{URL: relayURL(r) + "/"}}
	p, err := Prepare(t.Context(), cfg)
	if err != nil || p.Source().Form != RelayOrigin {
		t.Fatalf("origin: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("preparation wrote state")
	}
	old, err := p.Start(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	before := savedKeys(t, dir)
	next := relayAs(t, 951, "next")
	next.Nodes[0].InsecureForTests = false
	body := mapOf(t, next)
	var maps, upgrades atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/derp" {
			upgrades.Add(1)
			http.NotFound(w, req)
			return
		}
		if req.URL.RawQuery != "token=secret" {
			t.Error("wrong map query")
		}
		maps.Add(1)
		w.Write(body)
	}))
	defer srv.Close()
	cfg.Own = &RelaySource{URL: srv.URL + "?token=secret"}
	p, err = Prepare(t.Context(), cfg)
	if err != nil || p.Source().Form != RelayMapURL || p.RegionCode() != "next" || upgrades.Load() == 0 {
		t.Fatalf("map: %v", err)
	}
	if got := savedKeys(t, dir); !got.Node.Equal(before.Node) || got.PSK != before.PSK || got.RegionID != before.RegionID {
		t.Fatal("keys changed during preparation")
	}
	predicted, err := p.Address(old.Address())
	if err != nil || predicted == old.Address() {
		t.Fatalf("predict: %v", err)
	}
	if _, err := p.Address("secret"); !errors.Is(err, ErrBadAddress) {
		t.Fatal("accepted invalid address")
	}
	old.Close()
	n, err := p.Start(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	if n.Address() != predicted || maps.Load() != 1 {
		t.Fatal("listener did not use the prepared address and map")
	}
	if k := savedKeys(t, dir); k.RegionID != 951 || k.MapURL != cfg.Own.URL {
		t.Fatal("wrong selection saved")
	}
	resolved := p.Source()
	cfg.Own = &resolved
	count := upgrades.Load()
	if _, err := Prepare(t.Context(), cfg); err != nil || maps.Load() != 2 || upgrades.Load() != count {
		t.Fatalf("remembered map: %v", err)
	}
}

func testHostileMaps(t *testing.T) {
	var contacts atomic.Int32
	r := derptest.Start(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { contacts.Add(1); h.ServeHTTP(w, req) })
	})
	r.Nodes[0].InsecureForTests = false
	good := mapOf(t, r)
	for name, change := range map[string]func(*tailcfg.DERPRegion){
		"oversized address": func(r *tailcfg.DERPRegion) {
			for i := range 60 {
				n := r.Nodes[0].Clone()
				n.Name = strconv.Itoa(i)
				r.Nodes = append(r.Nodes, n)
			}
		},
		"empty":    func(r *tailcfg.DERPRegion) { r.Nodes = nil },
		"nil":      func(r *tailcfg.DERPRegion) { r.Nodes = append(r.Nodes, nil) },
		"mismatch": func(r *tailcfg.DERPRegion) { r.Nodes[0].RegionID++ },
		"host":     func(r *tailcfg.DERPRegion) { r.Nodes[0].HostName = "bad/host" },
		"stun":     func(r *tailcfg.DERPRegion) { r.Nodes[0].STUNPort = 65536 },
		"port":     func(r *tailcfg.DERPRegion) { r.Nodes[0].DERPPort = -1 },
		"no relay": func(r *tailcfg.DERPRegion) { r.Nodes[0].STUNOnly = true },
		"insecure second": func(r *tailcfg.DERPRegion) {
			n := r.Nodes[0].Clone()
			n.Name = "other"
			n.InsecureForTests = true
			r.Nodes = append(r.Nodes, n)
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := r.Clone()
			change(bad)
			if validOwnMap(usableMap(mapOf(t, bad))) {
				t.Fatal("accepted malformed region")
			}
		})
	}
	fallback := newMapServer(t, good)
	dir := t.TempDir()
	cache := mapCache{path: filepath.Join(dir, MapCacheFile)}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/redirect":
			http.Redirect(w, req, fallback.URL, http.StatusFound)
		case "/large":
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			z.Write(good)
			z.Write(bytes.Repeat([]byte(" "), 1<<20))
			z.Close()
		case "/invalid":
			w.Write([]byte("body-secret"))
		case "/null":
			w.Write([]byte(`{"Regions":{"1":null}}`))
		default:
			bad := r.Clone()
			bad.RegionID++
			bad.Nodes[0].RegionID++
			bad.Nodes[0].Name = "second"
			bad.Nodes[0].InsecureForTests = true
			w.Write(mapOf(t, r, bad))
		}
	}))
	defer srv.Close()
	for _, path := range []string{"/redirect", "/large", "/invalid", "/null", "/unsafe"} {
		raw := srv.URL + path + "?token=query-secret"
		if err := cache.Put(raw, good, ""); err != nil {
			t.Fatal(err)
		}
		cfg := Config{StateDir: dir, Own: &RelaySource{URL: raw}, Map: RelayMap{URL: fallback.URL, BuiltIn: good}}
		_, err := Prepare(t.Context(), cfg)
		var me *MapError
		if !errors.As(err, &me) || strings.Contains(err.Error(), "secret") || strings.Contains(me.URL, "secret") {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if contacts.Load() != 0 || fallback.hits.Load() != 0 {
		t.Fatal("contacted a relay or fallback before validating the entire map")
	}
}

func testRelayAvailability(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("secret")) }))
	defer srv.Close()
	cfg := Config{StateDir: t.TempDir(), Own: &RelaySource{URL: srv.URL, Form: RelayOrigin}}
	if _, err := Prepare(t.Context(), cfg); !errors.Is(err, ErrNoRelay) {
		t.Fatalf("HTTPS without DERP: %v", err)
	}
	srv.Close()
	if _, err := Prepare(t.Context(), cfg); !errors.Is(err, ErrNoRelay) {
		t.Fatalf("closed port: %v", err)
	}
	var down atomic.Bool
	r := derptest.Start(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if down.Load() {
				http.Error(w, "secret", http.StatusServiceUnavailable)
				return
			}
			h.ServeHTTP(w, req)
		})
	})
	cfg.Own = &RelaySource{URL: relayURL(r)}
	p, err := Prepare(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.Nodes[0].InsecureForTests = false
	body := mapOf(t, r)
	maps := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(body) }))
	defer maps.Close()
	cfg.Own = &RelaySource{URL: maps.URL + "/map"}
	n, err := Start(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	n.Close()
	down.Store(true)
	if _, err := Prepare(t.Context(), cfg); !errors.Is(err, ErrNoRelay) {
		t.Fatalf("remembered region was not rechecked: %v", err)
	}
	if err := p.Probe(t.Context()); !errors.Is(err, ErrNoRelay) {
		t.Fatalf("lost relay: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stalled := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Connection", "Upgrade")
		w.Header().Set("Upgrade", "DERP")
		w.WriteHeader(http.StatusSwitchingProtocols)
		cancel()
	}))
	defer stalled.Close()
	cfg.Own = &RelaySource{URL: stalled.URL, Form: RelayOrigin}
	if _, err := Prepare(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled handshake: %v", err)
	}
}
