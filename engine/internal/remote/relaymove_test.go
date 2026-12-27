// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/wire/koewire"
)

// relayMapOf serves a relay map with one test relay, under region id and
// code, and returns it as a RelayMap at path.
func relayMapOf(t *testing.T, id int, code, path string) tailcatnet.RelayMap {
	t.Helper()
	r := derptest.Start(t, nil)
	r.RegionID, r.RegionCode = tailcfg.DERPRegionID(id), code
	for _, n := range r.Nodes {
		n.RegionID, n.Name = r.RegionID, code+"1"
	}
	b, err := json.Marshal(&tailcfg.DERPMap{Regions: map[tailcfg.DERPRegionID]*tailcfg.DERPRegion{r.RegionID: r}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(b) }))
	t.Cleanup(srv.Close)
	return tailcatnet.RelayMap{URL: srv.URL + path, BuiltIn: b}
}

// infoLines keeps the messages and attributes of the records at info and
// above.
type infoLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *infoLines) Enabled(_ context.Context, lv slog.Level) bool { return lv >= slog.LevelInfo }
func (l *infoLines) Handle(_ context.Context, r slog.Record) error {
	line := r.Message
	r.Attrs(func(a slog.Attr) bool {
		line += " " + a.String()
		return true
	})
	l.mu.Lock()
	l.lines = append(l.lines, line)
	l.mu.Unlock()
	return nil
}
func (l *infoLines) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *infoLines) WithGroup(string) slog.Handler      { return l }

func (l *infoLines) matching(s string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, line := range l.lines {
		if strings.Contains(line, s) {
			out = append(out, line)
		}
	}
	return out
}

// An engine whose address is on a tailcat.dev region reaches running on a
// region of the relay map it is given, at its first start of remote
// access, with no user action: remote.changed says running, the status
// has the new address and region, the paired devices are still admitted
// (no re-pairing), and one info line names the old and new region codes,
// never the address.
func TestTailcatDevRegionMovesWhenRemoteStarts(t *testing.T) {
	state := t.TempDir()
	service := func(relays tailcatnet.RelayMap, cfg Config) (*Service, *published) {
		t.Helper()
		pub := &published{}
		cfg.ConfigDir, cfg.StateDir, cfg.Port = t.TempDir(), state, 4100
		cfg.Relays, cfg.Serve, cfg.Publish = relays, acceptUntilClosed, pub.publish
		if err := SaveEnabled(cfg.ConfigDir, true); err != nil {
			t.Fatal(err)
		}
		s := New(cfg)
		t.Cleanup(s.Close)
		s.Start()
		waitState(t, s, koewire.RemoteStateRunning)
		return s, pub
	}

	// The address the engine had: tailcat.dev's region 3 (fra), played by
	// a test relay.
	old, _ := service(relayMapOf(t, 3, "fra", "/derpmap/default"), Config{})
	oldAddr := old.Address()
	old.Close()
	path := filepath.Join(state, tailcatnet.KeyFile)
	var keys map[string]any
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &keys) != nil {
		t.Fatalf("%s: %v", tailcatnet.KeyFile, err)
	}
	keys["derp_map_url"] = tailcat.DefaultDERPMapURL
	if b, err = json.Marshal(keys); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}

	// A paired device, with its node key.
	devDir := t.TempDir()
	device := key.NewNode().Public()
	devices, err := json.Marshal(map[string]any{"devices": []map[string]any{{
		"id": "DEVICE-1", "name": "phone", "certificate_der": []byte("certificate"),
		"added_at": "2026-11-01T00:00:00Z", "node_key": device.String(),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, identity.DevicesFile), devices, 0o600); err != nil {
		t.Fatal(err)
	}
	store, _, err := identity.OpenDevices(devDir, nil)
	if err != nil {
		t.Fatal(err)
	}

	logs := &infoLines{}
	s, pub := service(relayMapOf(t, 950, "koecode", "/relays/derpmap-v1.json"), Config{
		Devices: store, WindowOpen: func() bool { return false }, Logger: slog.New(logs),
	})
	if !pub.has(koewire.RemoteStateRunning) {
		t.Error("no remote.changed running")
	}
	st := s.Status()
	if st.Address == nil || *st.Address == oldAddr || *st.Address != s.Address() {
		t.Fatal("remote.status has not the new address")
	}
	if st.RelayRegion == nil || *st.RelayRegion != "koecode" {
		t.Fatalf("relay region %v, want koecode", st.RelayRegion)
	}
	if !s.cfg.AllowClient(device) {
		t.Error("the paired device is not admitted after the move")
	}
	lines := logs.matching("old_region=fra")
	if len(lines) != 1 || !strings.Contains(lines[0], "new_region=koecode") {
		t.Fatalf("log lines %q, want one with the old and new regions", lines)
	}
	if strings.Contains(lines[0], *st.Address) || strings.Contains(lines[0], oldAddr) {
		t.Fatalf("the log names the address: %q", lines[0])
	}
}
