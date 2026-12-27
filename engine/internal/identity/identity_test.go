// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/testutil/private"
)

var uuidRE = regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-([0-9A-F])[0-9A-F]{3}-([0-9A-F])[0-9A-F]{3}-[0-9A-F]{12}$`)

func TestLoadOrCreateGeneratesAndPersists(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	id, err := LoadOrCreate(dir, "linux-box")
	if err != nil {
		t.Fatal(err)
	}
	cert := id.Certificate()
	if cert.Subject.CommonName != "linux-box" {
		t.Errorf("CN = %q", cert.Subject.CommonName)
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		t.Fatalf("public key is not P-256: %T", cert.PublicKey)
	}
	if years := cert.NotAfter.Sub(cert.NotBefore).Hours() / 24 / 365; years < 19.9 {
		t.Errorf("validity %.1f years", years)
	}
	if cert.SerialNumber.Sign() <= 0 {
		t.Errorf("serial %v", cert.SerialNumber)
	}
	private.Check(t, filepath.Join(dir, KeyFile), filepath.Join(dir, CertFile), dir)

	again, err := LoadOrCreate(dir, "other-name")
	if err != nil {
		t.Fatal(err)
	}
	if again.EngineID() != id.EngineID() {
		t.Errorf("engine_id changed across loads: %s vs %s", again.EngineID(), id.EngineID())
	}
	if string(again.CertificateDER()) != string(id.CertificateDER()) {
		t.Error("certificate changed across loads")
	}
}

func TestEngineIDDerivedFromSPKI(t *testing.T) {
	id, err := LoadOrCreate(t.TempDir(), "e")
	if err != nil {
		t.Fatal(err)
	}
	eid := id.EngineID()
	m := uuidRE.FindStringSubmatch(eid)
	if m == nil {
		t.Fatalf("engine_id %q is not a UUID", eid)
	}
	if m[1] != "8" {
		t.Errorf("version nibble %s, want 8", m[1])
	}
	if v := m[2][0]; v != '8' && v != '9' && v != 'A' && v != 'B' {
		t.Errorf("variant nibble %c", v)
	}
	sum := sha256.Sum256(id.Certificate().RawSubjectPublicKeyInfo)
	if id.Fingerprint() != sum {
		t.Error("fingerprint is not the SPKI SHA-256")
	}
	if len(id.FingerprintHex()) != 64 {
		t.Errorf("fp hex %q", id.FingerprintHex())
	}
	// Bytes outside the version/variant nibbles come from the hash.
	want := ids.UpperUUIDOf([16]byte(sum[:16]))
	if eid[:14] != want[:14] || eid[15:19] != want[15:19] || eid[20:] != want[20:] {
		t.Errorf("engine_id %s does not follow the hash %s", eid, want)
	}
}

func TestLoadOrCreateKeepsKeyWhenCertMissing(t *testing.T) {
	dir := t.TempDir()
	id, err := LoadOrCreate(dir, "e")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, CertFile)); err != nil {
		t.Fatal(err)
	}
	again, err := LoadOrCreate(dir, "e")
	if err != nil {
		t.Fatal(err)
	}
	if again.EngineID() != id.EngineID() {
		t.Error("a new certificate for the same key must keep engine_id")
	}
}

func TestLoadOrCreateRefusesCorruptKey(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, KeyFile), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreate(dir, "e"); err == nil {
		t.Fatal("a corrupt key must not be replaced silently")
	}
}

func TestLoadOrCreateTightensModes(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadOrCreate(dir, "e"); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, KeyFile)
	if err := os.Chmod(keyPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreate(dir, "e"); err != nil {
		t.Fatal(err)
	}
	private.Check(t, keyPath)
}

func TestTLSCertificateHandshakes(t *testing.T) {
	id, err := LoadOrCreate(t.TempDir(), "e")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{id.TLSCertificate()},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			_ = c.(*tls.Conn).Handshake()
			c.Close()
		}
	}()
	want := id.Fingerprint()
	conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{
		InsecureSkipVerify: true,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			c, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			if SPKIFingerprint(c) != want {
				t.Error("pinned fingerprint mismatch")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := conn.ConnectionState().Version; v != tls.VersionTLS13 {
		t.Errorf("TLS version %x", v)
	}
	conn.Close()
}

func TestNewUUID(t *testing.T) {
	a, b := ids.UpperUUID(), ids.UpperUUID()
	if a == b {
		t.Fatal("UUIDs repeat")
	}
	m := uuidRE.FindStringSubmatch(a)
	if m == nil || m[1] != "4" {
		t.Errorf("not a v4 UUID: %s", a)
	}
}

func TestDevicesStore(t *testing.T) {
	dir := t.TempDir()
	clock := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	d, recovered, err := OpenDevices(dir, now)
	if err != nil || recovered != "" {
		t.Fatal(err, recovered)
	}
	if len(d.List()) != 0 {
		t.Fatal("new store not empty")
	}
	derA, derB := []byte{1, 2, 3}, []byte{4, 5, 6}
	a, err := d.Add("Sam's iPhone", derA, "ios")
	if err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Minute)
	b, err := d.Add("Pixel", derB, "")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || !uuidRE.MatchString(a.ID) {
		t.Fatalf("ids %s %s", a.ID, b.ID)
	}
	if got, ok := d.Lookup(derA); !ok || got.ID != a.ID {
		t.Fatalf("lookup A: %+v %v", got, ok)
	}
	if _, ok := d.Lookup([]byte{9}); ok {
		t.Fatal("unknown certificate found")
	}
	clock = clock.Add(time.Minute)
	if err := d.Touch(b.ID); err != nil {
		t.Fatal(err)
	}

	private.Check(t, d.Path())

	// Reload from disk.
	d2, _, err := OpenDevices(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	list := d2.List()
	if len(list) != 2 || list[0].ID != a.ID || list[1].ID != b.ID {
		t.Fatalf("reloaded %+v", list)
	}
	if list[0].Kind != "ios" || list[0].Name != "Sam's iPhone" || list[0].LastSeenAt != nil {
		t.Errorf("device A %+v", list[0])
	}
	if list[1].LastSeenAt == nil || !list[1].LastSeenAt.Equal(clock) {
		t.Errorf("device B last_seen %v", list[1].LastSeenAt)
	}
	if string(list[1].CertificateDER) != string(derB) {
		t.Error("certificate not round-tripped")
	}
	raw, _ := os.ReadFile(d.Path())
	for _, key := range []string{`"certificate_der": "BAUG"`, `"added_at"`, `"last_seen_at"`, `"kind": "ios"`} {
		if !regexp.MustCompile(regexp.QuoteMeta(key)).Match(raw) {
			t.Errorf("file lacks %s:\n%s", key, raw)
		}
	}

	// Pairing the same certificate again replaces the old entry.
	a2, err := d2.Add("iPhone nuevo", derA, "ios")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := d2.Lookup(derA); got.ID != a2.ID || len(d2.List()) != 2 {
		t.Errorf("re-pair did not replace: %+v", d2.List())
	}

	removed, ok, err := d2.Remove(b.ID)
	if err != nil || !ok || removed.ID != b.ID {
		t.Fatalf("remove: %+v %v %v", removed, ok, err)
	}
	if _, ok, _ := d2.Remove(b.ID); ok {
		t.Error("removed twice")
	}
	if _, ok := d2.Lookup(derB); ok {
		t.Error("revoked certificate still trusted")
	}
}

func TestDevicesCorruptFileQuarantined(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DevicesFile)
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, recovered, err := OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if recovered == "" || filepath.Dir(recovered) != dir {
		t.Fatalf("recovered %q", recovered)
	}
	if len(d.List()) != 0 {
		t.Error("corrupt store must trust nothing")
	}
	if _, err := os.Stat(recovered); err != nil {
		t.Error(err)
	}
}
