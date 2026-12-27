// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"tailscale.com/tailcfg"

	"koecode.ai/engine/internal/testutil/derptest"
)

func TestEmbeddedMapIsUsable(t *testing.T) {
	dm := usableMap(embeddedMap)
	if dm == nil {
		t.Fatal("the built-in map has no region")
	}
	for id, r := range dm.Regions {
		if id < 900 || id > 999 || r.RegionID != id || len(r.Nodes) == 0 {
			t.Errorf("region %d: %+v", id, r)
		}
		for _, n := range r.Nodes {
			if n.HostName == "" || n.InsecureForTests {
				t.Errorf("region %d node %+v", id, n)
			}
		}
	}
}

// relayAs is a test relay's region under another id and code, so a map can
// hold two of them.
func relayAs(t *testing.T, id int, code string) *tailcfg.DERPRegion {
	r := derptest.Start(t, nil)
	r.RegionID, r.RegionCode = tailcfg.DERPRegionID(id), code
	for _, n := range r.Nodes {
		n.RegionID, n.Name = r.RegionID, code+"1"
	}
	return r
}

func mapOf(t *testing.T, regions ...*tailcfg.DERPRegion) []byte {
	dm := &tailcfg.DERPMap{Regions: map[tailcfg.DERPRegionID]*tailcfg.DERPRegion{}}
	for _, r := range regions {
		dm.Regions[r.RegionID] = r
	}
	b, err := json.Marshal(dm)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// mapServer serves the map that body holds, or the status in status when
// it is not 200.
type mapServer struct {
	body   atomic.Pointer[[]byte]
	status atomic.Int32
	hits   atomic.Int32
	*httptest.Server
}

func newMapServer(t *testing.T, body []byte) *mapServer {
	m := &mapServer{}
	m.body.Store(&body)
	m.status.Store(200)
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		m.hits.Add(1)
		if st := int(m.status.Load()); st != 200 {
			http.Error(w, "no", st)
			return
		}
		w.Write(*m.body.Load())
	}))
	t.Cleanup(m.Close)
	return m
}

// startIn starts a node in dir over the relay map m.
func startIn(t *testing.T, dir string, m RelayMap) (*Node, error) {
	t.Helper()
	return startWith(t, Config{StateDir: dir, Port: 8765, Map: m})
}

func startWith(t *testing.T, cfg Config) (*Node, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	n, err := Start(ctx, cfg)
	if n != nil {
		t.Cleanup(func() { n.Close() })
	}
	return n, err
}

func savedKeys(t *testing.T, dir string) keys {
	t.Helper()
	k, err := readKeys(filepath.Join(dir, KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// With no network at all, a new engine picks a region of the built-in map.
func TestDefaultMapWithoutNetwork(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + ln.Addr().String() + "/derpmap.json"
	ln.Close() // nothing listens there now
	builtIn := relayAs(t, 950, "builtin")
	m := RelayMap{URL: closed, BuiltIn: mapOf(t, builtIn)}

	dir := t.TempDir()
	n, err := startIn(t, dir, m)
	if err != nil {
		t.Fatalf("a new engine without network: %v", err)
	}
	if n.RegionCode() != "builtin" || n.Address() == "" {
		t.Fatalf("region %q", n.RegionCode())
	}
	if k := savedKeys(t, dir); k.RegionID != 950 || k.MapURL != closed {
		t.Fatalf("saved %d from %q", k.RegionID, k.MapURL)
	}
}

// A map URL that answers an error, or a map with no region, leaves the
// engine on the built-in map; it never fails.
func TestDefaultMapServerErrors(t *testing.T) {
	builtIn := relayAs(t, 950, "builtin")
	for _, tc := range []struct {
		name   string
		status int32
		body   []byte
	}{
		{"500", http.StatusInternalServerError, nil},
		{"not JSON", 200, []byte("<html>maintenance</html>")},
		{"no region", 200, []byte(`{"Regions":{}}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newMapServer(t, tc.body)
			srv.status.Store(tc.status)
			n, err := startIn(t, t.TempDir(), RelayMap{URL: srv.URL + "/derpmap.json", BuiltIn: mapOf(t, builtIn)})
			if err != nil {
				t.Fatalf("start: %v", err)
			}
			if n.RegionCode() != "builtin" {
				t.Fatalf("region %q", n.RegionCode())
			}
			if srv.hits.Load() == 0 {
				t.Error("the map URL was never asked")
			}
		})
	}
}

// A newer map at the URL wins over the built-in copy, and is kept: when the
// URL fails later, a restart uses the kept copy (same region, same
// address), not the older built-in one.
func TestDefaultMapNewerAtTheURL(t *testing.T) {
	builtIn, newer := relayAs(t, 950, "builtin"), relayAs(t, 951, "newer")
	srv := newMapServer(t, mapOf(t, newer))
	m := RelayMap{URL: srv.URL + "/derpmap.json", BuiltIn: mapOf(t, builtIn)}

	dir := t.TempDir()
	n, err := startIn(t, dir, m)
	if err != nil {
		t.Fatal(err)
	}
	if n.RegionCode() != "newer" {
		t.Fatalf("region %q, want the URL's", n.RegionCode())
	}
	addr := n.Address()
	n.Close()
	if _, err := os.Stat(filepath.Join(dir, MapCacheFile)); err != nil {
		t.Fatalf("the fetched map was not kept: %v", err)
	}

	srv.status.Store(http.StatusInternalServerError)
	// Older than an hour, so the next start asks the URL again.
	agePath := filepath.Join(dir, MapCacheFile)
	var e mapCacheEntry
	b, _ := os.ReadFile(agePath)
	json.Unmarshal(b, &e)
	e.StoredAt = time.Now().Add(-2 * time.Hour)
	b, _ = json.Marshal(e)
	os.WriteFile(agePath, b, 0o600)

	again, err := startIn(t, dir, m)
	if err != nil {
		t.Fatal(err)
	}
	if again.RegionCode() != "newer" || again.Address() != addr {
		t.Fatalf("after the URL failed: region %q, same address %v", again.RegionCode(), again.Address() == addr)
	}
}

// A region that leaves the map is picked again: its relay is gone.
func TestDefaultMapRegionLeft(t *testing.T) {
	first, second := relayAs(t, 950, "first"), relayAs(t, 951, "second")
	srv := newMapServer(t, mapOf(t, first))
	m := RelayMap{URL: srv.URL + "/derpmap.json", BuiltIn: mapOf(t, first)}
	dir := t.TempDir()
	n, err := startIn(t, dir, m)
	if err != nil || n.RegionCode() != "first" {
		t.Fatalf("first start: %v", err)
	}
	n.Close()
	os.Remove(filepath.Join(dir, MapCacheFile)) // as if an hour went by

	body := mapOf(t, second)
	srv.body.Store(&body)
	n, err = startIn(t, dir, m)
	if err != nil {
		t.Fatal(err)
	}
	if n.RegionCode() != "second" {
		t.Fatalf("region %q after its region left the map", n.RegionCode())
	}
}

// A configured map has no built-in copy: unreachable and never fetched
// before, it fails as it always did.
func TestConfiguredMapUnreachable(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := Start(ctx, Config{StateDir: t.TempDir(), Port: 8765, Map: RelayMap{URL: srv.URL + "/map.json"}})
	var me *MapError
	if !errors.As(err, &me) || me.URL != srv.URL+"/map.json" {
		t.Fatalf("Start with an unreachable configured map: %v", err)
	}
}
