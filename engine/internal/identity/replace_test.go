// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/testutil/private"
)

// Replace writes the new identity to its files (0600) and swaps it in
// memory; it survives a reload. The identity it already is changes
// nothing.
func TestReplace(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	id, err := LoadOrCreate(dir, "engine")
	if err != nil {
		t.Fatal(err)
	}
	oldServing := id.ServingCertificate()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cert, _ := SelfSigned(key, "Mac")
	if err := id.Replace(key, cert); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(id.CertificateDER(), cert.Raw) || id.EngineID() != EngineIDFor(cert) || id.ServingCertificate() == oldServing {
		t.Fatal("Replace did not swap the identity")
	}
	serving := id.ServingCertificate()
	if err := id.Replace(key, cert); err != nil || id.ServingCertificate() != serving {
		t.Errorf("the same identity again: %v, serving changed %v", err, id.ServingCertificate() != serving)
	}
	again, err := LoadOrCreate(dir, "engine")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again.CertificateDER(), cert.Raw) {
		t.Error("the replaced identity did not survive a reload")
	}
	private.Check(t, filepath.Join(dir, KeyFile), filepath.Join(dir, CertFile))
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err := id.Replace(other, cert); err == nil {
		t.Error("Replace took a key that is not the certificate's")
	}
}
