// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/private"
)

// The engine's client key is made once, 0600, apart from the address's,
// kept across loads and rotations, and a broken file is an error that
// leaves it untouched.
func TestClientKey(t *testing.T) {
	dir := t.TempDir()
	k1, err := ClientKey(dir)
	if err != nil || k1.IsZero() {
		t.Fatalf("ClientKey: %v", err)
	}
	private.Check(t, filepath.Join(dir, ClientKeyFile))
	if err := Rotate(dir); err != nil {
		t.Fatal(err)
	}
	k2, err := ClientKey(dir)
	if err != nil || !k2.Equal(k1) {
		t.Fatalf("client key changed after a reload and a rotation: %v", err)
	}
	if srv, ok := ServerKey(dir); !ok || srv == k1.Public() {
		t.Fatalf("server key %v (%v) is the client key", srv, ok)
	}

	broken := []byte("{not json")
	path := filepath.Join(dir, ClientKeyFile)
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ClientKey(dir); !errors.Is(err, ErrBadKeys) {
		t.Fatalf("broken file: %v, want ErrBadKeys", err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, broken) {
		t.Fatal("a broken client key file was overwritten")
	}
}

// testAddress is a well-formed Tailcat address with a fresh server key and
// a relay region inside.
func testAddress() string {
	ci := tailcat.ConnInfo{
		ServerPublic: tailcat.NodePublic{NodePublic: key.NewNode().Public()},
		PresharedKey: tailcat.NewPresharedKey(),
		Region:       []*tailcfg.DERPRegion{derptest.Region(443)},
	}
	return string(ci.Addr())
}

// hybridAddress is the address of a server that uses Tailcat's hybrid
// post-quantum handshake, with the shorter pre-shared key it carries.
func hybridAddress() string {
	ci := tailcat.ConnInfo{
		ServerPublic: tailcat.NodePublic{NodePublic: key.NewNode().Public()},
		PresharedKey: tailcat.NewPresharedKey().ForHybrid(),
		Region:       []*tailcfg.DERPRegion{derptest.Region(443)},
		Hybrid:       true,
	}
	return string(ci.Addr())
}

// cborAddress is "tc" and the base64 of raw CBOR bytes: an address whose
// fields have the wrong types.
func cborAddress(b ...byte) string { return "tc" + base64.RawURLEncoding.EncodeToString(b) }

// badAddresses are the seed corpus of malformed addresses: empty,
// truncated, longer than MaxAddressLen, and CBOR with the wrong types.
func badAddresses(valid string) map[string]string {
	return map[string]string{
		"empty":            "",
		"hybrid":           hybridAddress(),
		"prefix only":      "tc",
		"no prefix":        "xx" + valid[2:],
		"truncated":        valid[:len(valid)/2],
		"truncated by one": valid[:len(valid)-1],
		"over 1 KiB":       valid + strings.Repeat("A", MaxAddressLen),
		"not base64":       "tc!!!!",
		"cbor array":       cborAddress(0x80),
		"cbor int":         cborAddress(0x05),
		"key is text":      cborAddress(0xa1, 0x61, 'p', 0x63, 'a', 'b', 'c'),
		"key too short":    cborAddress(0xa1, 0x61, 'p', 0x42, 0x01, 0x02),
		"regions are int":  cborAddress(0xa1, 0x61, 'r', 0x05),
		"null region":      cborAddress(0xa1, 0x61, 'r', 0x81, 0xf6),
		"nodes are text":   cborAddress(0xa1, 0x61, 'r', 0x81, 0xa1, 0x61, 'N', 0x61, 'x'),
		"null node":        cborAddress(0xa1, 0x61, 'r', 0x81, 0xa1, 0x61, 'N', 0x81, 0xf6),
		"region id text":   cborAddress(0xa1, 0x61, 'i', 0x61, 'x'),
		"empty map":        cborAddress(0xa0),
		"huge length":      cborAddress(0xbb, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff),
	}
}

// ParseAddress takes a well-formed address and refuses every malformed
// one with ErrBadAddress, never a panic.
func TestParseAddress(t *testing.T) {
	valid := testAddress()
	ci, err := ParseAddress(valid)
	if err != nil || ci.ServerPublic.IsZero() || len(ci.Region) != 1 {
		t.Fatalf("valid address: %+v %v", ci, err)
	}
	for name, a := range badAddresses(valid) {
		if _, err := ParseAddress(a); !errors.Is(err, ErrBadAddress) {
			t.Errorf("%s: %v, want ErrBadAddress", name, err)
		}
	}
}

// FuzzParseAddress: ParseAddress never panics, refuses with ErrBadAddress,
// and what it takes is at most MaxAddressLen bytes with a server key. The
// seed corpus runs in the normal tests.
func FuzzParseAddress(f *testing.F) {
	valid := testAddress()
	f.Add(valid)
	for _, a := range badAddresses(valid) {
		f.Add(a)
	}
	for _, a := range sharedAddresses(f) {
		f.Add(a.TC)
	}
	f.Fuzz(func(t *testing.T, a string) {
		ci, err := ParseAddress(a)
		if err != nil {
			if !errors.Is(err, ErrBadAddress) {
				t.Fatalf("%q: %v, want ErrBadAddress", a, err)
			}
			return
		}
		if len(a) > MaxAddressLen || ci.ServerPublic.IsZero() {
			t.Fatalf("%q taken: %d bytes, %+v", a, len(a), ci)
		}
	})
}

// sharedAddress is one address of the clients' common corpus,
// ../protocol/schema/koewire/vectors/tailcat-address.json.
type sharedAddress struct {
	Name        string                     `json:"name"`
	TC          string                     `json:"tc"`
	Valid       bool                       `json:"valid"`
	Differences map[string]json.RawMessage `json:"differences"`
}

func sharedAddresses(tb testing.TB) []sharedAddress {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "protocol", "schema", "koewire", "vectors", "tailcat-address.json"))
	if err != nil {
		tb.Fatal(err)
	}
	var file struct {
		MaxLength int             `json:"max_length"`
		Addresses []sharedAddress `json:"addresses"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		tb.Fatal(err)
	}
	if file.MaxLength != MaxAddressLen || len(file.Addresses) == 0 {
		tb.Fatalf("max_length %d, %d addresses", file.MaxLength, len(file.Addresses))
	}
	return file.Addresses
}

// The engine is the reference of the common corpus: it takes exactly the
// addresses marked valid, and refuses the rest with ErrBadAddress.
func TestSharedAddressCorpus(t *testing.T) {
	for _, a := range sharedAddresses(t) {
		if _, ok := a.Differences["go"]; ok {
			t.Errorf("%s: the engine is the reference and has no differences", a.Name)
		}
		_, err := ParseAddress(a.TC)
		if a.Valid != (err == nil) || (err != nil && !errors.Is(err, ErrBadAddress)) {
			t.Errorf("%s: %v, want valid %v", a.Name, err, a.Valid)
		}
	}
}

// identityN is the n-th test identity: 64 lower-case hex characters.
func identityN(n int) string { return fmt.Sprintf("%064x", n+1) }

// One key per local client identity: the first adopts the legacy key, the
// next get their own, each is kept across a «restart» (a new read of the
// file) and the legacy key stays; used_at is written again only once it is
// a day old; a bad identity and the 65th are refused, and a bad client in
// the file is an error, never overwritten.
func TestClientKeyFor(t *testing.T) {
	dir := t.TempDir()
	now := time.UnixMilli(1_800_000_000_000)
	legacy, err := ClientKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	first, err := ClientKeyFor(dir, identityN(0), now, nil)
	if err != nil || !first.Equal(legacy) {
		t.Fatalf("first identity: %v, adopted the legacy key %v", err, first.Equal(legacy))
	}
	second, err := ClientKeyFor(dir, identityN(1), now, nil)
	if err != nil || second.Equal(legacy) || second.IsZero() {
		t.Fatalf("second identity: %v (legacy %v)", err, second.Equal(legacy))
	}
	if again, err := ClientKeyFor(dir, identityN(1), now.Add(time.Hour), nil); err != nil || !again.Equal(second) {
		t.Fatalf("second identity again: %v", err)
	}
	if k, err := ClientKey(dir); err != nil || !k.Equal(legacy) {
		t.Fatalf("legacy key after the identities: %v", err)
	}
	read := func() clientKeys {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, ClientKeyFile))
		if err != nil {
			t.Fatal(err)
		}
		var k clientKeys
		if err := json.Unmarshal(b, &k); err != nil {
			t.Fatal(err)
		}
		return k
	}
	if c := read().Clients[identityN(1)]; c.AddedAt != now.UnixMilli() || c.UsedAt != now.UnixMilli() {
		t.Fatalf("an hour later used_at was written: %+v", c)
	}
	if _, err := ClientKeyFor(dir, identityN(1), now.Add(25*time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	if c := read().Clients[identityN(1)]; c.UsedAt != now.Add(25*time.Hour).UnixMilli() || c.AddedAt != now.UnixMilli() {
		t.Fatalf("a day later used_at was not written: %+v", c)
	}

	for _, bad := range []string{"", strings.Repeat("A", 64), strings.Repeat("a", 63), strings.Repeat("g", 64)} {
		if _, err := ClientKeyFor(dir, bad, now, nil); !errors.Is(err, ErrBadIdentity) {
			t.Errorf("identity %q: %v", bad, err)
		}
	}
	for i := 2; i < MaxClientIdentities; i++ {
		if _, err := ClientKeyFor(dir, identityN(i), now, nil); err != nil {
			t.Fatalf("identity %d: %v", i+1, err)
		}
	}
	if _, err := ClientKeyFor(dir, identityN(MaxClientIdentities), now, nil); !errors.Is(err, ErrTooManyClients) {
		t.Fatalf("identity %d: %v", MaxClientIdentities+1, err)
	}
	if k, err := ClientKeyFor(dir, identityN(1), now, nil); err != nil || !k.Equal(second) {
		t.Fatalf("a known identity at the cap: %v", err)
	}
	private.Check(t, filepath.Join(dir, ClientKeyFile))

	k := read()
	k.Clients["nothex"] = &clientEntry{Node: key.NewNode()}
	b, _ := json.Marshal(k)
	if err := os.WriteFile(filepath.Join(dir, ClientKeyFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ClientKeyFor(dir, identityN(0), now, nil); !errors.Is(err, ErrBadKeys) {
		t.Fatalf("a bad client in the file: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, ClientKeyFile)); string(after) != string(b) {
		t.Fatal("a bad keys file was overwritten")
	}
	// The legacy key does not depend on the clients' entries.
	if k, err := ClientKey(dir); err != nil || !k.Equal(legacy) {
		t.Fatalf("legacy key with a bad client in the file: %v", err)
	}
}

// A known identity's key is had even when its used_at cannot be saved:
// a full or read-only disk does not cut its forwards. A new identity's
// key, which must be kept, is an error then.
func TestClientKeyForUnsaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to a read-only folder")
	}
	dir := t.TempDir()
	now := time.UnixMilli(1_800_000_000_000)
	k, err := ClientKeyFor(dir, identityN(0), now, nil)
	if err != nil {
		t.Fatal(err)
	}
	denied.Writes(t, dir)
	if again, err := ClientKeyFor(dir, identityN(0), now.Add(48*time.Hour), nil); err != nil || !again.Equal(k) {
		t.Fatalf("a known identity with its used_at unsaved: %v", err)
	}
	if _, err := ClientKeyFor(dir, identityN(1), now, nil); err == nil {
		t.Fatal("a new identity's key was given without being saved")
	}
}

// A new identity in a full table takes the place of the one unused for
// longest, only once that one is unused for EvictUnusedAfter, and never of
// the one that adopted the legacy key; each eviction is logged.
func TestClientKeyForEvicts(t *testing.T) {
	day := 24 * time.Hour
	t0 := time.UnixMilli(1_800_000_000_000)
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }

	dir := t.TempDir()
	legacy, err := ClientKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range MaxClientIdentities {
		if _, err := ClientKeyFor(dir, identityN(i), t0, logf); err != nil {
			t.Fatalf("identity %d: %v", i+1, err)
		}
	}
	// Identity 2 is used again a month later: it is no longer the stalest.
	if _, err := ClientKeyFor(dir, identityN(1), t0.Add(30*day), logf); err != nil {
		t.Fatal(err)
	}
	if _, err := ClientKeyFor(dir, identityN(MaxClientIdentities), t0.Add(89*day), logf); !errors.Is(err, ErrTooManyClients) {
		t.Fatalf("with nothing unused for 90 days: %v", err)
	}
	k, err := ClientKeyFor(dir, identityN(MaxClientIdentities), t0.Add(91*day), logf)
	if err != nil || k.Equal(legacy) {
		t.Fatalf("with identities unused for 90 days: %v", err)
	}
	keys, _, err := loadClientKeys(filepath.Join(dir, ClientKeyFile), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys.Clients) != MaxClientIdentities || keys.Clients[identityN(2)] != nil {
		t.Fatalf("%d identities, identity 3 kept: %v", len(keys.Clients), keys.Clients[identityN(2)] != nil)
	}
	if keys.Clients[identityN(0)] == nil || keys.Clients[identityN(1)] == nil {
		t.Fatal("the legacy key's identity or the one used since was evicted")
	}
	if len(logged) != 1 || !strings.Contains(logged[0], identityN(2)[:12]) {
		t.Fatalf("logged %q", logged)
	}

	// Only the legacy key's identity is stale: nothing may go.
	dir = t.TempDir()
	if _, err := ClientKeyFor(dir, identityN(0), t0, nil); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < MaxClientIdentities; i++ {
		if _, err := ClientKeyFor(dir, identityN(i), t0.Add(100*day), nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ClientKeyFor(dir, identityN(MaxClientIdentities), t0.Add(101*day), nil); !errors.Is(err, ErrTooManyClients) {
		t.Fatalf("with only the legacy key's identity stale: %v", err)
	}
}
