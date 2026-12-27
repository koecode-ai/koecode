// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/private"
)

func TestMain(m *testing.M) {
	// No captive-portal probes to the Internet from netcheck.
	derptest.NoCaptivePortal()
	os.Exit(m.Run())
}

// The keys are made once, in a 0600 file, and a restart keeps the address:
// devices paired before still reach the engine.
func TestAddressSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	region := derptest.Start(t, nil)
	start := func() *Node {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		n, err := Start(ctx, Config{StateDir: dir, Port: 8765, Region: region})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	first := start()
	addr := first.Address()
	first.Close()
	if addr == "" {
		t.Fatal("no address")
	}

	path := filepath.Join(dir, KeyFile)
	private.Check(t, path)
	var k keys
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &k); err != nil || k.Node.IsZero() || k.PSK.IsZero() {
		t.Fatalf("keys %s: %v", b, err)
	}

	second := start()
	defer second.Close()
	if second.Address() != addr {
		t.Error("the address changed across a restart")
	}
}

// A key file that cannot be read stops the start instead of making new
// keys over it (they would cut every paired device off).
func TestUnreadableKeysAreNotReplaced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, KeyFile)
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(context.Background(), Config{StateDir: dir, Port: 8765, Region: derptest.Start(t, nil)}); err == nil {
		t.Fatal("started with a broken key file")
	}
	if b, _ := os.ReadFile(path); string(b) != "{" {
		t.Errorf("key file rewritten: %s", b)
	}
}

// No test reaches a public map (docs/security.md): what a start may reach
// is what its caller gives it, a relay (Config.Region) or a relay map
// (Config.Map). Given neither, it fails at once with ErrNoRelayMap, for a
// new engine and for one whose region came from tailcat.dev's map, and
// keeps the keys file's region as it was (no region was picked, so no map was
// read).
func TestStartWithoutRelayOrMap(t *testing.T) {
	start := func(dir string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if _, err := Start(ctx, Config{StateDir: dir, Port: 8765}); !errors.Is(err, ErrNoRelayMap) {
			t.Fatalf("Start with no relay and no map: %v, want ErrNoRelayMap", err)
		}
	}
	start(t.TempDir())

	dir := t.TempDir()
	path := filepath.Join(dir, KeyFile)
	k, err := loadKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	k.RegionID, k.RegionCode, k.MapURL = 3, "fra", tailcat.DefaultDERPMapURL
	if err := saveKeys(path, k); err != nil {
		t.Fatal(err)
	}
	start(dir)
	if after, err := readKeys(path); err != nil || !after.Node.Equal(k.Node) || after.PSK != k.PSK ||
		after.RegionID != k.RegionID || after.RegionCode != k.RegionCode || after.MapURL != k.MapURL {
		t.Fatalf("the keys file changed: %+v, %v", after, err)
	}
}

// logRecords is a slog.Handler that keeps the records at info and above.
type logRecords struct {
	mu      sync.Mutex
	records []slog.Record
}

func (l *logRecords) Enabled(_ context.Context, lv slog.Level) bool { return lv >= slog.LevelInfo }
func (l *logRecords) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	l.records = append(l.records, r.Clone())
	l.mu.Unlock()
	return nil
}
func (l *logRecords) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logRecords) WithGroup(string) slog.Handler      { return l }

// lines is each record's message and attributes, one string per record.
func (l *logRecords) lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, r := range l.records {
		line := r.Message
		r.Attrs(func(a slog.Attr) bool {
			line += " " + a.String()
			return true
		})
		out = append(out, line)
	}
	return out
}

// An engine whose region came from tailcat.dev's map (recorded as its map,
// or with no map: keys saved before the map was recorded) moves to the
// relay map it is given at its next start, once, as a rotation moves it:
// a region of that map, saved with the map's URL, the same node key and
// pre-shared key, and a new address, which a second start keeps. One info
// line names the old and new region codes, never the address. After a
// rotation (new keys, region kept) the next start moves it the same way.
func TestTailcatDevRegionMovesOnce(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mapURL string
		rotate bool
	}{
		{"with derp_map_url", tailcat.DefaultDERPMapURL, false},
		{"without derp_map_url", "", false},
		{"after a rotation", tailcat.DefaultDERPMapURL, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The old region is a test relay with tailcat.dev's region 3
			// and its code, so its address is the one the engine had.
			old := relayAs(t, 3, "fra")
			oldSrv := newMapServer(t, mapOf(t, old))
			dir := t.TempDir()
			n, err := startIn(t, dir, RelayMap{URL: oldSrv.URL + "/default", BuiltIn: mapOf(t, old)})
			if err != nil {
				t.Fatal(err)
			}
			oldAddr := n.Address()
			n.Close()
			path := filepath.Join(dir, KeyFile)
			k := savedKeys(t, dir)
			k.MapURL = tc.mapURL
			if err := saveKeys(path, k); err != nil {
				t.Fatal(err)
			}
			if tc.rotate {
				if err := Rotate(dir); err != nil {
					t.Fatal(err)
				}
				if r := savedKeys(t, dir); r.RegionID != 3 || r.RegionCode != "fra" || r.MapURL != tc.mapURL {
					t.Fatalf("the rotation changed the region: %+v", r)
				}
			}
			before := savedKeys(t, dir)

			koe := relayAs(t, 950, "koecode")
			koeSrv := newMapServer(t, mapOf(t, koe))
			koeMap := RelayMap{URL: koeSrv.URL + "/relays/derpmap-v1.json", BuiltIn: mapOf(t, koe)}
			logs := &logRecords{}
			n, err = startWith(t, Config{StateDir: dir, Port: 8765, Map: koeMap, Logger: slog.New(logs)})
			if err != nil {
				t.Fatalf("start: %v", err)
			}
			moved := n.Address()
			n.Close()
			if n.RegionCode() != "koecode" {
				t.Fatalf("region %q after the start, want koecode", n.RegionCode())
			}
			after := savedKeys(t, dir)
			if after.RegionID != 950 || after.RegionCode != "koecode" || after.MapURL != koeMap.URL {
				t.Fatalf("saved region %d %q from %q", after.RegionID, after.RegionCode, after.MapURL)
			}
			if !after.Node.Equal(before.Node) || after.PSK != before.PSK {
				t.Fatal("the start changed the keys")
			}
			if moved == "" || moved == oldAddr {
				t.Fatal("the address did not change with the region")
			}
			lines := logs.lines()
			if len(lines) != 1 || !strings.Contains(lines[0], "old_region=fra") || !strings.Contains(lines[0], "new_region=koecode") {
				t.Fatalf("log %q, want one line with the old and new regions", lines)
			}
			if strings.Contains(lines[0], moved) || strings.Contains(lines[0], oldAddr) {
				t.Fatalf("the log names the address: %q", lines[0])
			}

			again, err := startWith(t, Config{StateDir: dir, Port: 8765, Map: koeMap, Logger: slog.New(logs)})
			if err != nil {
				t.Fatal(err)
			}
			if again.RegionCode() != "koecode" || again.Address() != moved {
				t.Fatalf("second start: region %q, same address %v", again.RegionCode(), again.Address() == moved)
			}
			if got := logs.lines(); len(got) != 1 {
				t.Fatalf("the second start logged %q", got[1:])
			}
		})
	}
}

// Rotate makes new keys, 0600, keeping the region; a broken file is
// replaced, and with no file it makes one.
func TestRotate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, KeyFile)
	if err := Rotate(dir); err != nil {
		t.Fatal(err)
	}
	read := func() keys {
		t.Helper()
		if err := private.Err(path); err != nil {
			t.Fatal(err)
		}
		k, err := loadKeys(path)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	first := read()
	first.RegionID, first.RegionCode, first.MapURL = 7, "ams", "https://example.invalid/map.json"
	if err := saveKeys(path, first); err != nil {
		t.Fatal(err)
	}
	if err := Rotate(dir); err != nil {
		t.Fatal(err)
	}
	second := read()
	if second.Node.Equal(first.Node) || second.PSK == first.PSK {
		t.Fatal("rotate kept a key")
	}
	if second.RegionID != 7 || second.RegionCode != "ams" || second.MapURL != first.MapURL {
		t.Fatalf("rotate lost the region: %+v", second)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Rotate(dir); err != nil {
		t.Fatal(err)
	}
	if third := read(); third.Node.IsZero() || third.RegionID != 0 {
		t.Fatalf("after a broken file: %+v", third)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary file left: %v", err)
	}
}

// A start saves the relay region it picked only over the keys it read: a
// rotation that came meanwhile wins (saving would bring the old, maybe
// leaked, address back), and a cancelled start saves nothing.
func TestSaveRegionAfterRotate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, KeyFile)
	read := func() keys {
		t.Helper()
		k, err := readKeys(path)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	started, err := loadKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Rotate(dir); err != nil {
		t.Fatal(err)
	}
	rotated := read()
	picked := started
	picked.RegionID, picked.RegionCode, picked.MapURL = 7, "ams", "https://relays.example/derpmap"
	if err := saveRegion(context.Background(), path, picked); !errors.Is(err, errKeysChanged) {
		t.Fatalf("saving over a rotation: %v", err)
	}
	if now := read(); !now.Node.Equal(rotated.Node) || now.RegionID != 0 {
		t.Fatalf("the rotation was undone: %+v", now)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	picked = rotated
	picked.RegionID = 7
	if err := saveRegion(ctx, path, picked); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled start: %v", err)
	}
	if read().RegionID != 0 {
		t.Fatal("a cancelled start saved its region")
	}
	if err := saveRegion(context.Background(), path, picked); err != nil || read().RegionID != 7 {
		t.Fatalf("the region of the current keys is not saved: %v", err)
	}
}

// What the engine's admission (internal/remote) takes from Tailcat: the
// AllowClient hook is asked about each key as it connects, so a key it
// refuses gets no tunnel; PeerKey names the key behind a connection the
// tunnel carried; and once the hook stops admitting a key, Disconnect
// drops its tunnel, a new connection is asked about again, and the key
// gets nothing more, also with the client it had.
func TestAllowClientAndDisconnect(t *testing.T) {
	region := derptest.Start(t, nil)
	device, stranger := key.NewNode(), key.NewNode()
	var mu sync.Mutex
	allowed := map[key.NodePublic]bool{device.Public(): true}
	asked := map[key.NodePublic]int{}
	allow := func(k key.NodePublic) bool {
		mu.Lock()
		defer mu.Unlock()
		asked[k]++
		return allowed[k]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	const port = 8765
	n, err := Start(ctx, Config{StateDir: t.TempDir(), Port: port, Region: region, AllowClient: allow})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	peers := make(chan key.NodePublic, 8)
	go func() {
		for {
			c, err := n.Listener().Accept()
			if err != nil {
				return
			}
			k, ok := n.PeerKey(c.RemoteAddr())
			if ok {
				peers <- k
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	echo := func(cl *tailcat.Client, timeout time.Duration) error {
		dctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		c, err := cl.DialTCPPort(dctx, port)
		if err != nil {
			return err
		}
		defer c.Close()
		if err := c.SetDeadline(time.Now().Add(timeout)); err != nil {
			return err
		}
		if _, err := c.Write([]byte("x")); err != nil {
			return err
		}
		_, err = io.ReadFull(c, make([]byte, 1))
		return err
	}

	// refused checks that a client with key k gets no tunnel: the hook is
	// asked about k, says no, and nothing is carried for a while after.
	refused := func(k key.NodePrivate, what string) {
		t.Helper()
		mu.Lock()
		before := asked[k.Public()]
		mu.Unlock()
		cl := NewClient(n.Address(), k, "", nil)
		defer cl.Close()
		done := make(chan error, 1)
		go func() { done <- echo(cl, 25*time.Second) }()
		deadline := time.Now().Add(20 * time.Second)
		for {
			mu.Lock()
			now := asked[k.Public()]
			mu.Unlock()
			if now > before {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: the hook was not asked about the key", what)
			}
			time.Sleep(50 * time.Millisecond)
		}
		select {
		case err := <-done:
			if err == nil {
				t.Fatalf("%s: got a tunnel", what)
			}
		case <-time.After(3 * time.Second):
		}
	}

	// A key the hook refuses: no tunnel.
	refused(stranger, "a key the hook refuses")

	// The device's key: a tunnel, and PeerKey names it.
	dc := NewClient(n.Address(), device, "", nil)
	defer dc.Close()
	if err := echo(dc, 20*time.Second); err != nil {
		t.Fatalf("the device's key: %v", err)
	}
	select {
	case k := <-peers:
		if k != device.Public() {
			t.Fatalf("PeerKey %v, want the device's key", k)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("PeerKey did not name the device's connection")
	}

	// Revoked mid-session: the hook refuses it and Disconnect drops it;
	// the client it had gets no new connection, and a new client with the
	// key is asked about again and refused.
	mu.Lock()
	delete(allowed, device.Public())
	mu.Unlock()
	if !n.Disconnect(device.Public()) {
		t.Fatal("Disconnect found no tunnel of the device")
	}
	if err := echo(dc, 4*time.Second); err == nil {
		t.Fatal("the revoked key's client still gets connections")
	}
	// The old client goes first: its own tries would count as the hook
	// being asked about the new one.
	dc.Close()
	refused(device, "the revoked key, a new client")
	if n.Disconnect(stranger.Public()) {
		t.Fatal("Disconnect found a tunnel of a key never admitted")
	}
}
