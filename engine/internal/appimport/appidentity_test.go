// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"testing"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/identity"
)

// x963Of is key in ANSI X9.63 form (04 || X || Y || D), as the Mac app's
// SecKeyCopyExternalRepresentation gives it.
func x963Of(t *testing.T, key *ecdsa.PrivateKey) []byte {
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

// ParseAppIdentity reads the app's X9.63 key and DER certificate, and
// refuses a key that is not the certificate's.
func TestParseAppIdentity(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cert, err := identity.SelfSigned(key, "Mac")
	if err != nil {
		t.Fatal(err)
	}
	x := x963Of(t, key)
	got, gotCert, err := appimport.ParseAppIdentity(x, cert.Raw)
	if err != nil || !got.Equal(key) || !bytes.Equal(gotCert.Raw, cert.Raw) {
		t.Fatalf("ParseAppIdentity = %v, %v", got, err)
	}
	// A point that is not the scalar's.
	mixed := append(bytes.Clone(x[:65]), x963Of(t, other)[65:]...)
	for what, in := range map[string][2][]byte{
		"another key":            {x963Of(t, other), cert.Raw},
		"a point not the scalar": {mixed, cert.Raw},
		"a short key":            {x[:65], cert.Raw},
		"a compressed prefix":    {append([]byte{2}, x[1:]...), cert.Raw},
		"no certificate":         {x, nil},
		"a broken certificate":   {x, cert.Raw[:20]},
	} {
		if _, _, err := appimport.ParseAppIdentity(in[0], in[1]); err == nil {
			t.Errorf("%s: no error", what)
		}
	}
}
