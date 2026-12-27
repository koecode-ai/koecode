// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/testutil/appfixture"
)

// The app's trusted_devices.json becomes the engine's devices: the same
// id, name and certificate, the instant of addedAt, no kind and no
// last_seen_at, marked as the app's.
// The fixture is the app's file byte for byte (appfixture.TrustedDevicesFile
// says how the app writes it).
func TestParseAppTrustedDevicesReadsTheAppsFile(t *testing.T) {
	devs, err := appimport.ParseAppTrustedDevices(appfixture.TrustedDevices(t))
	if err != nil {
		t.Fatal(err)
	}
	want := appfixture.Devices(t)
	if len(devs) != len(want) {
		t.Fatalf("%d devices, want %d: %+v", len(devs), len(want), devs)
	}
	for i, w := range want {
		d := devs[i]
		if d.ID != w.ID || d.Name != w.Name || d.AddedAt.UnixMilli() != w.AddedAtMs || d.Source != identity.SourceApp || d.Kind != "" || d.LastSeenAt != nil {
			t.Errorf("device %d = %+v (added %d ms), want %s %q %d", i, d, d.AddedAt.UnixMilli(), w.ID, w.Name, w.AddedAtMs)
		}
		if !bytes.Equal(d.CertificateDER, w.TLS.Certificate[0]) {
			t.Errorf("device %d: the certificate is not the fixture's", i)
		}
	}
	// An empty list.
	if devs, err := appimport.ParseAppTrustedDevices([]byte("[]")); err != nil || len(devs) != 0 {
		t.Errorf("[] = %+v, %v", devs, err)
	}
}

// Edge cases: a fractional or very old addedAt keeps its instant; a
// lower-case id is the same UUID in upper case.
func TestParseAppTrustedDevicesKeepsTheInstant(t *testing.T) {
	der := testCertDER(t, "x")
	for _, c := range []struct {
		secs string
		want time.Time
	}{
		{"0", refDate},
		{"1.001", refDate.Add(1001 * time.Millisecond)},
		{"-978307200", time.Unix(0, 0).UTC()},
		{"-3000000000.25", refDate.Add(-3_000_000_000*time.Second - 250*time.Millisecond)},
		{"784000000", time.Unix(978307200+784000000, 0).UTC()},
	} {
		in := fmt.Sprintf(`[{"id":"6f1c2a4e-9b7d-4c3e-8a21-5d0e9f8b7c6a","name":"n","certificateDER":"%s","addedAt":%s}]`, base64.StdEncoding.EncodeToString(der), c.secs)
		devs, err := appimport.ParseAppTrustedDevices([]byte(in))
		if err != nil {
			t.Fatalf("addedAt %s: %v", c.secs, err)
		}
		if !devs[0].AddedAt.Equal(c.want) || devs[0].ID != "6F1C2A4E-9B7D-4C3E-8A21-5D0E9F8B7C6A" {
			t.Errorf("addedAt %s: %v, id %s; want %v", c.secs, devs[0].AddedAt, devs[0].ID, c.want)
		}
	}
}

// Two devices with the same certificate or the same id leave one, the
// later in the file, as the app's addTrustedDevice does.
func TestParseAppTrustedDevicesKeepsTheLaterOfTwins(t *testing.T) {
	a, b, c := testCertDER(t, "a"), testCertDER(t, "b"), testCertDER(t, "c")
	dev := func(id, name string, der []byte) string {
		return fmt.Sprintf(`{"id":"%s","name":"%s","certificateDER":"%s","addedAt":1}`, id, name, base64.StdEncoding.EncodeToString(der))
	}
	const id1, id2, id3 = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333"
	in := "[" + strings.Join([]string{
		dev(id1, "first", a),
		dev(id2, "same certificate", a),
		dev(id3, "other", b),
		dev(id3, "same id", c),
	}, ",") + "]"
	devs, err := appimport.ParseAppTrustedDevices([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 || devs[0].Name != "same certificate" || devs[0].ID != id2 || devs[1].Name != "same id" || !bytes.Equal(devs[1].CertificateDER, c) {
		t.Errorf("devices = %+v", devs)
	}
}

// What is not the app's format is an error that names the device or the
// field.
func TestParseAppTrustedDevicesRefusesWhatDoesNotRead(t *testing.T) {
	der := base64.StdEncoding.EncodeToString(testCertDER(t, "x"))
	const id = "6F1C2A4E-9B7D-4C3E-8A21-5D0E9F8B7C6A"
	for in, want := range map[string]string{
		`{"devices":[]}`: "not a JSON array",
		`not json`:       "not a JSON array",
		`[1]`:            "device 0: not a JSON object",
		`[{"id":"` + id + `","name":"n","addedAt":1}]`:                                       "device 0 (" + id + "): certificateDER is missing",
		`[{"id":"` + id + `","name":"n","certificateDER":"","addedAt":1}]`:                   "certificateDER is empty",
		`[{"id":"` + id + `","name":"n","certificateDER":"!!","addedAt":1}]`:                 "certificateDER is not base64",
		`[{"id":"` + id + `","name":"n","certificateDER":"MAMBAQA=","addedAt":1}]`:           "certificateDER: x509",
		`[{"id":"nope","name":"n","certificateDER":"` + der + `","addedAt":1}]`:              `id "nope" is not a UUID`,
		`[{"name":"El iPad","certificateDER":"` + der + `","addedAt":1}]`:                    `device 0 ("El iPad"): id is missing`,
		`[{"id":7,"name":"n","certificateDER":"` + der + `","addedAt":1}]`:                   "id is not a string",
		`[{"id":"` + id + `","certificateDER":"` + der + `","addedAt":1}]`:                   "name is missing",
		`[{"id":"` + id + `","name":"n","certificateDER":"` + der + `"}]`:                    "addedAt is missing",
		`[{"id":"` + id + `","name":"n","certificateDER":"` + der + `","addedAt":"ayer"}]`:   "addedAt is not a number",
		`[{"id":"` + id + `","name":"n","certificateDER":"` + der + `","addedAt":1e300}]`:    "addedAt 1e+300 is out of range",
		`[{"id":"` + id + `","name":"n","certificateDER":"` + der + `","addedAt":1}, false]`: "device 1: not a JSON object",
	} {
		_, err := appimport.ParseAppTrustedDevices([]byte(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want one with %q", in, err, want)
		}
	}
}

// The fixture's identities are made as the app and its devices make
// theirs: P-256, self-signed, version 3, without extensions; each key is
// its certificate's.
func TestAppFixtureIdentitiesAreTheApps(t *testing.T) {
	key, cert := appfixture.MacIdentity(t)
	certs := []*x509.Certificate{cert}
	if _, _, err := appimport.ParseAppIdentity(appfixture.X963(t, key), cert.Raw); err != nil {
		t.Errorf("the Mac's identity: %v", err)
	}
	for _, d := range appfixture.Devices(t) {
		certs = append(certs, d.TLS.Leaf)
		if !identity.SamePublicKey(d.TLS.Leaf, d.TLS.PrivateKey.(*ecdsa.PrivateKey)) {
			t.Errorf("device %s: the key is not the certificate's", d.ID)
		}
	}
	for _, c := range certs {
		if c.Version != 3 || len(c.Extensions) != 0 || c.SignatureAlgorithm != x509.ECDSAWithSHA256 || c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) != nil {
			t.Errorf("%s: version %d, %d extensions, %v", c.Subject.CommonName, c.Version, len(c.Extensions), c.SignatureAlgorithm)
		}
	}
}

// testCertDER is a P-256 self-signed certificate in DER.
func testCertDER(t *testing.T, name string) []byte {
	t.Helper()
	id, err := identity.New(name)
	if err != nil {
		t.Fatal(err)
	}
	return id.CertificateDER()
}

// refDate is the app's reference date, 2001-01-01 UTC.
var refDate = time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
