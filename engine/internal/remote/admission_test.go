// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"tailscale.com/types/key"

	"koecode.ai/engine/internal/identity"
)

// manyDevices is how many paired devices the admission is measured with.
const manyDevices = 1000

// admissionWithDevices writes a devices store of n devices, each with a
// node key, in a folder of its own and returns the admission over it with
// the pairing window closed, the devices' keys and the folder.
func admissionWithDevices(tb testing.TB, n int) (*admission, []key.NodePublic, string) {
	tb.Helper()
	dir := tb.TempDir()
	type device struct {
		ID             string    `json:"id"`
		Name           string    `json:"name"`
		CertificateDER []byte    `json:"certificate_der"`
		AddedAt        time.Time `json:"added_at"`
		NodeKey        string    `json:"node_key"`
	}
	keys := make([]key.NodePublic, n)
	devices := make([]device, n)
	for i := range n {
		keys[i] = key.NewNode().Public()
		devices[i] = device{
			ID:             fmt.Sprintf("DEVICE-%04d", i),
			Name:           fmt.Sprintf("device %d", i),
			CertificateDER: fmt.Appendf(nil, "certificate %d", i),
			AddedAt:        time.Now().UTC(),
			NodeKey:        keys[i].String(),
		}
	}
	b, err := json.Marshal(map[string]any{"devices": devices})
	if err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, identity.DevicesFile), b, 0o600); err != nil {
		tb.Fatal(err)
	}
	store, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		tb.Fatal(err)
	}
	a := newAdmission(store, func() bool { return false }, nil, nil, 0, nil, slog.New(slog.DiscardHandler))
	if got := len(a.keys); got != n {
		tb.Fatalf("the admission holds %d keys, want %d", got, n)
	}
	return a, keys, dir
}

// The decision for a new key, with the window closed and 1 000 paired
// devices, reads nothing from disk: with the store's folder gone it still
// lets the devices in and keeps new keys out, and it takes well under
// 10 µs on average.
func TestAdmissionIsInMemory(t *testing.T) {
	a, keys, dir := admissionWithDevices(t, manyDevices)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	for _, k := range []key.NodePublic{keys[0], keys[manyDevices/2], keys[manyDevices-1]} {
		if !a.allow(k) {
			t.Fatalf("a paired device's key %s is refused once the store's folder is gone", k.ShortString())
		}
	}
	strangers := make([]key.NodePublic, 64)
	for i := range strangers {
		strangers[i] = key.NewNode().Public()
		if a.allow(strangers[i]) {
			t.Fatal("a new key is let in with the window closed")
		}
	}
	if raceEnabled {
		// The race detector makes every lock tens of times slower: the
		// figure means nothing then.
		return
	}
	res := testing.Benchmark(func(b *testing.B) {
		for i := 0; b.Loop(); i++ {
			a.allow(strangers[i%len(strangers)])
		}
	})
	if per := time.Duration(res.NsPerOp()); per >= 10*time.Microsecond {
		t.Fatalf("the decision for a new key takes %v on average with %d devices, want under 10 µs", per, manyDevices)
	}
}

// BenchmarkAdmissionNewKey is the decision for a key no device has, with
// the window closed and 1 000 paired devices: what a flood of new keys
// costs the engine.
func BenchmarkAdmissionNewKey(b *testing.B) {
	a, _, _ := admissionWithDevices(b, manyDevices)
	strangers := make([]key.NodePublic, 1024)
	for i := range strangers {
		strangers[i] = key.NewNode().Public()
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if a.allow(strangers[i%len(strangers)]) {
			b.Fatal("a new key is let in with the window closed")
		}
	}
}

// BenchmarkAdmissionPairedKey is the decision for a paired device's key.
func BenchmarkAdmissionPairedKey(b *testing.B) {
	a, keys, _ := admissionWithDevices(b, manyDevices)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if !a.allow(keys[i%len(keys)]) {
			b.Fatal("a paired device's key is refused")
		}
	}
}

// With the window open, 1 000 new keys get at most DefaultMaxWindowKeys
// places: the rest are refused, a key let in stays let in, the paired
// devices still come in, a key that pairs a device frees its place, and
// the window's close (or a new window) frees them all.
func TestAdmissionCapsWindowKeys(t *testing.T) {
	base, keys, _ := admissionWithDevices(t, 1)
	var open atomic.Bool
	open.Store(true)
	a := newAdmission(base.devices, open.Load, nil, nil, 0, nil, slog.New(slog.DiscardHandler))

	flood := func() (in []key.NodePublic) {
		for range manyDevices {
			if k := key.NewNode().Public(); a.allow(k) {
				in = append(in, k)
			}
		}
		return in
	}
	in := flood()
	if len(in) != DefaultMaxWindowKeys {
		t.Fatalf("%d of %d new keys let in with the window open, want %d", len(in), manyDevices, DefaultMaxWindowKeys)
	}
	if n := a.windowKeys(); n != DefaultMaxWindowKeys {
		t.Fatalf("the admission holds %d keys of the window, want %d", n, DefaultMaxWindowKeys)
	}
	if !a.allow(in[0]) {
		t.Fatal("a key let in is refused when it asks again")
	}
	if !a.allow(keys[0]) {
		t.Fatal("a paired device's key is refused while the window is full")
	}

	// One of them pairs a device: its place is free for one more.
	cert := []byte("certificate of the window's device")
	if _, err := a.devices.AddWithNodeKey("window device", cert, "ios", in[1].String()); err != nil {
		t.Fatal(err)
	}
	if more := flood(); len(more) != 1 {
		t.Fatalf("%d new keys let in after one paired, want 1", len(more))
	}

	// A new code: every place is free again, and the old keys are out.
	a.windowClosed()
	if n := a.windowKeys(); n != 0 {
		t.Fatalf("the admission still holds %d keys of the old window", n)
	}
	if again := flood(); len(again) != DefaultMaxWindowKeys {
		t.Fatalf("%d new keys let in after a new code, want %d", len(again), DefaultMaxWindowKeys)
	}
	if a.allow(in[2]) {
		t.Fatal("a key of the old window that paired nothing is let in without a place")
	}

	// The window closes: no new key, not even with places.
	a.windowClosed()
	open.Store(false)
	if len(flood()) != 0 {
		t.Fatal("a new key is let in with the window closed")
	}
}

// The cap is the admission's setting (Config.MaxWindowKeys).
func TestAdmissionWindowKeysConfigurable(t *testing.T) {
	base, _, _ := admissionWithDevices(t, 0)
	a := newAdmission(base.devices, func() bool { return true }, nil, nil, 3, nil, slog.New(slog.DiscardHandler))
	in := 0
	for range manyDevices {
		if a.allow(key.NewNode().Public()) {
			in++
		}
	}
	if in != 3 {
		t.Fatalf("%d new keys let in with a cap of 3", in)
	}
}

// A window that closes between allow's read of it and its taking of a
// place lets the key in nowhere: the close cut the keys it saw, and a key
// added after it would hold one of the next window's places with no window
// open. With a new window open by then, the key goes to that one.
func TestAdmissionWindowClosesWhileAllowing(t *testing.T) {
	base, _, _ := admissionWithDevices(t, 0)
	var a *admission
	var reads atomic.Int32
	closing := func() bool {
		// The first read sees the window open, and it closes right after.
		if reads.Add(1) == 1 {
			a.windowClosed()
			return true
		}
		return false
	}
	a = newAdmission(base.devices, closing, nil, nil, 0, nil, slog.New(slog.DiscardHandler))
	if a.allow(key.NewNode().Public()) {
		t.Fatal("a key is let in by a window that closed meanwhile")
	}
	if n := a.windowKeys(); n != 0 {
		t.Fatalf("the next window holds %d keys, want 0", n)
	}

	reads.Store(0)
	replaced := func() bool {
		// A new code replaces the window while it is read; the new one is
		// open.
		if reads.Add(1) == 1 {
			a.windowClosed()
		}
		return true
	}
	a.windowOpen = replaced
	k := key.NewNode().Public()
	if !a.allow(k) || a.windowKeys() != 1 || reads.Load() != 2 {
		t.Fatalf("with a new window open: %d keys, %d reads", a.windowKeys(), reads.Load())
	}
}

// A device revoked while another change of the store is reading the keys
// stays out: that read, made before the revocation, is not what the
// admission keeps.
func TestAdmissionRevokedDuringAnotherChange(t *testing.T) {
	a, keys, _ := admissionWithDevices(t, 2)
	revoked := make(chan error, 1)
	var reads atomic.Int32
	a.nodeKeys = func() map[string]string {
		read := a.devices.NodeKeys()
		if reads.Add(1) > 1 {
			return read
		}
		go func() {
			_, _, err := a.devices.Remove("DEVICE-0000")
			revoked <- err
		}()
		// Were the reads not ordered, the revocation would end here.
		if a.refreshing.TryLock() {
			a.refreshing.Unlock()
			revoked <- <-revoked
		}
		return read
	}
	if _, err := a.devices.SetNodeKey("DEVICE-0001", key.NewNode().Public().String()); err != nil {
		t.Fatal(err)
	}
	if err := <-revoked; err != nil {
		t.Fatal(err)
	}
	if a.admits(keys[0]) || a.allow(keys[0]) {
		t.Fatal("the revoked device's key is admitted")
	}
}
