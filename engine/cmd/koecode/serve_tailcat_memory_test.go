// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	tskey "tailscale.com/types/key"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// maxFloodHeapGrowth bounds how much the heap of the test's process grows
// while the window is open under the floods of
// TestRemoteWindowFloodMemory. Each new key the engine admits costs it
// a few MiB while its tunnel lasts, so the window's cap on new keys is
// what bounds the engine; the flood's own clients, in the same process,
// are counted too. Measured with -race (heapInUse), for the
// DefaultMaxWindowKeys tunnels of a full window: 61 to 69 MiB with their
// clients closed and 86 to 101 MiB under the flood on an 88-core Linux
// (20 runs; 51 to 55 and 73 to 80 MiB with GOMAXPROCS=8), 17 to 22 and
// 29 to 32 MiB on a Mac. Without the cap every one of the 1 000 keys
// would hold a tunnel.
const maxFloodHeapGrowth = 192 << 20

// heapInUse is the heap in use once what is unreachable is freed: after
// two collections. One is not enough: a sync.Pool keeps what it held
// through the next collection (its victim cache), also when the pool
// itself is no longer reachable, and every Tailcat client's WireGuard
// device pools its packet buffers, some per P (GOMAXPROCS). After the
// flood's 1 000 clients closed, one collection still counted from 100 to
// 200 MiB of their buffers on an 88-core Linux with -race, which the next
// one freed with no goroutine ending.
func heapInUse() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapInuse
}

// With the window open, 1 000 new keys try the tunnel and the admission
// lets in 1 to DefaultMaxWindowKeys of them; a new code frees the places,
// and DefaultMaxWindowKeys new keys then open 64 unauthenticated streams.
// Under that flood a paired device reaches an authenticated welcome
// through Tailcat and another over TCP in under 10 s, and the heap stays
// under maxFloodHeapGrowth all along.
//
// The assertions count the keys the admission let in, not the connections
// that reached the engine's listener: on a busy machine a dial can time
// out after its key was admitted. With -short only 200 keys try (some 6 s
// instead of some 30 s); the cap is reached either way.
func TestRemoteWindowFloodMemory(t *testing.T) {
	keys := 1000
	if testing.Short() {
		keys = 200
	}
	region := derptest.Start(t, nil)
	devKey := newTunnelKey()
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
	})
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	cert, err := testclient.NewCertificate("Phone tunnel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.AddWithNodeKey("Phone tunnel", cert.Certificate[0], "ios", devKey.public()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.pairing.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	base := heapInUse()

	const atOnce = 100
	var got atomic.Int64
	var wg sync.WaitGroup
	sem := make(chan struct{}, atOnce)
	for range keys {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			cl := tailcat.NewClient(tailcat.Addr(tc))
			cl.Key = tskey.NewNode()
			cl.Logf = func(string, ...any) {}
			defer cl.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if c, err := cl.DialTCPPort(ctx, pairlink.DefaultPort); err == nil {
				got.Add(1)
				c.Close()
			}
		})
	}
	wg.Wait()
	afterKeys := int64(heapInUse()) - int64(base)
	in := r.engine.remote.WindowKeys()
	if afterKeys > maxFloodHeapGrowth {
		t.Fatalf("the heap grew %d MiB after %d new keys, want at most %d MiB", afterKeys>>20, keys, maxFloodHeapGrowth>>20)
	}
	t.Logf("of %d new keys, %d were let in and %d got a stream; with their clients closed the heap is %d KiB over the start", keys, in, got.Load(), afterKeys>>10)
	if in == 0 || in > remote.DefaultMaxWindowKeys {
		t.Fatalf("the window let in %d new keys, want 1 to %d", in, remote.DefaultMaxWindowKeys)
	}

	// A new code frees the places: a flood of new keys gets in again.
	if _, err := r.engine.pairing.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := r.engine.remote.WindowKeys(); n != 0 {
		t.Fatalf("after a new code the window still holds %d new keys", n)
	}
	const floodKeys, per = remote.DefaultMaxWindowKeys, 4
	ctx, cancel := context.WithCancel(context.Background())
	var dialed atomic.Int64
	fwg, attackers := floodClients(ctx, t, tc, floodKeys, per, &dialed)
	defer func() {
		cancel()
		fwg.Wait()
	}()
	// The flood's clients dial again until they get through, so on a busy
	// machine these only take longer.
	for deadline := time.Now().Add(120 * time.Second); r.engine.remote.WindowKeys() < floodKeys; {
		if time.Now().After(deadline) {
			t.Fatalf("after a new code the window let in only %d of %d new keys", r.engine.remote.WindowKeys(), floodKeys)
		}
		time.Sleep(100 * time.Millisecond)
	}
	for deadline := time.Now().Add(120 * time.Second); dialed.Load() < floodKeys*per; {
		if time.Now().After(deadline) {
			t.Fatalf("after a new code the flood opened only %d streams", dialed.Load())
		}
		time.Sleep(100 * time.Millisecond)
	}

	start := time.Now()
	r.deviceOverTunnel(t, devKey, tc, &cert)
	tunnelIn := time.Since(start)
	start = time.Now()
	tcpDev, _ := r.pairTCP(t, "Phone TCP")
	tcpIn := time.Since(start)
	if !tcpDev.Welcome.Authenticated {
		t.Fatalf("TCP welcome %+v", tcpDev.Welcome)
	}
	if tunnelIn >= 10*time.Second || tcpIn >= 10*time.Second {
		t.Fatalf("welcome through Tailcat in %v, over TCP in %v: want under 10 s", tunnelIn, tcpIn)
	}

	grown := int64(heapInUse()) - int64(base)
	t.Logf("under the flood (%d streams): welcome through Tailcat in %v, over TCP in %v; heap grew %d KiB", dialed.Load(), tunnelIn, tcpIn, grown>>10)
	if grown > maxFloodHeapGrowth {
		t.Fatalf("the heap grew %d MiB under the flood, want at most %d MiB", grown>>20, maxFloodHeapGrowth>>20)
	}
	cancel()
	fwg.Wait()
	for _, cl := range attackers {
		cl.Close()
	}
	after := int64(heapInUse()) - int64(base)
	t.Logf("with the attackers' clients closed the heap is %d KiB over the start", after>>10)
}
