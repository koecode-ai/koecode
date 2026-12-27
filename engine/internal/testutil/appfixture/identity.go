// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appfixture

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"maps"
	"sync"
	"testing"
	"time"
)

// TrustedDevicesFile, in support/, is the app's trusted devices byte for
// byte as its CertificateService writes them: the JSONEncoder() of
// [CertificateService.TrustedDevice] (apple/Shared/Services/
// CertificateService.swift), so a JSON array of {id, name, certificateDER,
// addedAt}, the UUID in upper case, certificateDER in base64 with its
// slashes escaped (\/), addedAt a Double of seconds since 2001-01-01 UTC.
// Its devices are Devices.
const TrustedDevicesFile = "trusted_devices.json"

// The ids of the devices of TrustedDevicesFile.
const (
	// DeviceA is «iPhone del salón», added at 784000000.123456 (seconds
	// since 2001): 1762307200123 in Unix ms.
	DeviceA = "6F1C2A4E-9B7D-4C3E-8A21-5D0E9F8B7C6A"
	// DeviceB is «iPad de prueba», added at 760000000.5: 1738307200500 ms.
	DeviceB = "0B9E3F1A-2C4D-4E5F-8A6B-7C8D9E0F1A2B"
)

// Device is a device of TrustedDevicesFile with its key, which the app
// does not have (the device keeps it): a test connects as the device with
// TLS.
type Device struct {
	ID   string
	Name string
	// AddedAtMs is its addedAt in Unix milliseconds, as device.list gives
	// it (paired_at).
	AddedAtMs int64
	// TLS is its certificate (the DER of the file) and its key.
	TLS tls.Certificate
}

// Devices are the devices of TrustedDevicesFile, in its order. Their
// certificates are made as the iPhone and iPad make theirs: P-256,
// self-signed, without extensions.
func Devices(t testing.TB) []Device {
	t.Helper()
	out := []Device{
		{ID: DeviceA, Name: "iPhone del salón", AddedAtMs: 1_762_307_200_123},
		{ID: DeviceB, Name: "iPad de prueba", AddedAtMs: 1_738_307_200_500},
	}
	for i := range out {
		key, cert := pair(t, phones[i])
		out[i].TLS = tls.Certificate{Certificate: [][]byte{cert.Raw}, PrivateKey: key, Leaf: cert}
	}
	return out
}

// TrustedDevices keeps the wire example's metadata and substitutes the
// certificates whose keys this test process holds. Match JSONEncoder's
// slash escaping in the base64 strings.
func TrustedDevices(t testing.TB) []byte {
	t.Helper()
	var entries []map[string]any
	if err := json.Unmarshal(File(t, "support/"+TrustedDevicesFile), &entries); err != nil {
		t.Fatal(err)
	}
	devices := Devices(t)
	if len(entries) != len(devices) {
		t.Fatal("wrong number of trusted devices")
	}
	for i, d := range devices {
		if entries[i]["id"] != d.ID {
			t.Fatalf("unexpected device at index %d", i)
		}
		entries[i]["certificateDER"] = d.TLS.Certificate[0]
	}
	return bytes.ReplaceAll(TrustedDevicesOf(t, entries...), []byte("/"), []byte(`\/`))
}

// TrustedDevice is an element of TrustedDevicesFile as the app writes it:
// der in base64 as certificateDER and addedAt as is (seconds since
// 2001-01-01 UTC, a float64 as the app writes it; a test may put anything
// there).
func TrustedDevice(id, name string, der []byte, addedAt any) map[string]any {
	return map[string]any{"id": id, "name": name, "certificateDER": base64.StdEncoding.EncodeToString(der), "addedAt": addedAt}
}

// TrustedDeviceEntries are the elements of TrustedDevicesFile, in its
// order.
func TrustedDeviceEntries(t testing.TB) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := json.Unmarshal(TrustedDevices(t), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TrustedDeviceWith is entry with field set to v, or without it when v is
// nil: a device of TrustedDevicesFile that does not read.
func TrustedDeviceWith(entry map[string]any, field string, v any) map[string]any {
	d := maps.Clone(entry)
	if v == nil {
		delete(d, field)
	} else {
		d[field] = v
	}
	return d
}

// TrustedDevicesOf writes devices as the app writes TrustedDevicesFile (no
// devices is an empty array).
func TrustedDevicesOf(t testing.TB, devices ...map[string]any) []byte {
	t.Helper()
	if devices == nil {
		devices = []map[string]any{}
	}
	b, err := json.Marshal(devices)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// ImportParams is identity.import's params as the Mac app sends them:
// MacIdentity (the key in X9.63) and trustedDevices, its
// TrustedDevicesFile, as app_trusted_devices.
func ImportParams(t testing.TB, trustedDevices []byte) map[string]any {
	t.Helper()
	key, cert := MacIdentity(t)
	return map[string]any{
		"private_key":         X963(t, key),
		"certificate":         cert.Raw,
		"app_trusted_devices": trustedDevices,
	}
}

// MacIdentity is the Mac app's identity: its P-256 key and the
// self-signed certificate made as CertificateService makes it
// (swift-certificates: version 3, a random serial, CN «Mac de prueba», 10
// years, ecdsa-with-SHA256, no extensions).
func MacIdentity(t testing.TB) (*ecdsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	return pair(t, mac)
}

// X963 is key in ANSI X9.63 form (04 || X || Y || D), as the app exports
// it for identity.import (SecKeyCopyExternalRepresentation).
func X963(t testing.TB, key *ecdsa.PrivateKey) []byte {
	t.Helper()
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d, err := key.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return append(pub, d...)
}

// Each process needs a stable identity across import, restart and TLS.
var (
	mac    = newPair("Mac de prueba")
	phones = [...]func() (tls.Certificate, error){newPair("iPhone del salón"), newPair("iPad de prueba")}
)

func newPair(name string) func() (tls.Certificate, error) {
	return sync.OnceValues(func() (tls.Certificate, error) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return tls.Certificate{}, err
		}
		now := time.Now()
		template := &x509.Certificate{Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(10, 0, 0)}
		der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			return tls.Certificate{}, err
		}
		leaf, err := x509.ParseCertificate(der)
		return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, err
	})
}

func pair(t testing.TB, get func() (tls.Certificate, error)) (*ecdsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	c, err := get()
	if err != nil {
		t.Fatal(err)
	}
	return c.PrivateKey.(*ecdsa.PrivateKey), c.Leaf
}
