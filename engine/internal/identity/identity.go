// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package identity holds who the engine is to its clients: its P-256 key and
// self-signed certificate, the engine_id derived
// from them, and the store of devices it trusts.
package identity

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
)

// Files of the identity, in the engine's config directory.
const (
	KeyFile  = "identity.key"
	CertFile = "identity.crt"
)

// certValidity is how long the self-signed certificate is valid. Clients pin
// it by its public key, so expiry only has to be far away.
const certValidity = 20 * 365 * 24 * time.Hour

// Identity is the engine's key pair and certificate. It is safe for
// concurrent use: Replace swaps both at once (identity.import), and every
// reader sees the old pair or the new one, never a mix.
type Identity struct {
	cur atomic.Pointer[keyPair]
	// keyPath and certPath are its files, "" for an identity in memory
	// (New).
	keyPath, certPath string
}

// keyPair is one key with its certificate, and the tls.Certificate made of
// them, which stays the same pointer until the pair is replaced.
type keyPair struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
	tls  *tls.Certificate
}

func newIdentity(key *ecdsa.PrivateKey, cert *x509.Certificate, keyPath, certPath string) *Identity {
	id := &Identity{keyPath: keyPath, certPath: certPath}
	id.cur.Store(newKeyPair(key, cert))
	return id
}

func newKeyPair(key *ecdsa.PrivateKey, cert *x509.Certificate) *keyPair {
	return &keyPair{key: key, cert: cert, tls: &tls.Certificate{Certificate: [][]byte{cert.Raw}, PrivateKey: key, Leaf: cert}}
}

func (i *Identity) pair() *keyPair { return i.cur.Load() }

// LoadOrCreate reads the engine's identity from dir (KeyFile and CertFile),
// creating it the first time with name as the certificate's common name.
func LoadOrCreate(dir, name string) (*Identity, error) {
	if err := platform.EnsureDir(dir); err != nil {
		return nil, err
	}
	return LoadOrCreateFiles(filepath.Join(dir, KeyFile), filepath.Join(dir, CertFile), name)
}

// ReadEngineID is the engine_id of the identity kept in dir, without
// creating one: an error wrapping os.ErrNotExist when there is none yet.
func ReadEngineID(dir string) (string, error) {
	cert, err := readCert(filepath.Join(dir, CertFile))
	if err != nil {
		return "", err
	}
	return EngineIDFor(cert), nil
}

// LoadOrCreateFiles reads an identity from its PEM key and certificate
// files (mode 0600, written atomically), creating it the first time with
// name as the certificate's common name. A key without its certificate gets
// a new certificate for the same key, so the fingerprint (and engine_id)
// does not change. A key file that cannot be read is an error: replacing it
// silently would break every pairing.
func LoadOrCreateFiles(keyPath, certPath, name string) (*Identity, error) {
	key, err := readKey(keyPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		if err := writeKey(keyPath, key); err != nil {
			return nil, err
		}
		// A certificate left from an earlier key is stale.
		_ = os.Remove(certPath)
	case err != nil:
		return nil, fmt.Errorf("identity key %s: %w", keyPath, err)
	}

	cert, err := readCert(certPath)
	if err == nil && !SamePublicKey(cert, key) {
		err = errors.New("certificate does not match the key")
	}
	if err != nil {
		cert, err = SelfSigned(key, name)
		if err != nil {
			return nil, err
		}
		if err := platform.WriteFileAtomic(certPath, certPEM(cert)); err != nil {
			return nil, err
		}
	}
	// Files written by hand or by an older build may be wider than 0600.
	for _, p := range []string{keyPath, certPath} {
		if err := platform.Secure(p); err != nil {
			return nil, err
		}
	}
	return newIdentity(key, cert, keyPath, certPath), nil
}

func readKey(path string) (*ecdsa.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseKeyPEM(data)
}

// parseKeyPEM reads a P-256 key in a PKCS#8 PEM block.
func parseKeyPEM(data []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("no PEM block")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := k.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("not a P-256 key")
	}
	return key, nil
}

func writeKey(path string, key *ecdsa.PrivateKey) error {
	data, err := keyPEM(key)
	if err != nil {
		return err
	}
	return platform.WriteFileAtomic(path, data)
}

// keyPEM is key in a PKCS#8 PEM block, as KeyFile holds it.
func keyPEM(key *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

// certPEM is cert in a PEM block, as CertFile holds it.
func certPEM(cert *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
}

func readCert(path string) (*x509.Certificate, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseCertPEM(data)
}

// parseCertPEM reads a certificate in a PEM block.
func parseCertPEM(data []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("no certificate PEM block")
	}
	return x509.ParseCertificate(block.Bytes)
}

// SamePublicKey reports whether cert is key's.
func SamePublicKey(cert *x509.Certificate, key *ecdsa.PrivateKey) bool {
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	return ok && pub.Equal(&key.PublicKey)
}

// New makes a new identity in memory: a P-256 key and its SelfSigned
// certificate, as the apps make theirs.
func New(name string) (*Identity, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	cert, err := SelfSigned(key, name)
	if err != nil {
		return nil, err
	}
	return newIdentity(key, cert, "", ""), nil
}

// SelfSigned makes an identity's certificate: CN = name, a random serial and
// 20 years of validity, usable for TLS server and client authentication.
func SelfSigned(key *ecdsa.PrivateKey, name string) (*x509.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = "KoeCode"
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(certValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return x509.ParseCertificate(der)
}

// Certificate is the engine's parsed certificate.
func (i *Identity) Certificate() *x509.Certificate { return i.pair().cert }

// CertificateDER is the certificate in DER (the `server_certificate` of
// `pairing_success`, base64-encoded there).
func (i *Identity) CertificateDER() []byte { return i.pair().cert.Raw }

// TLSCertificate is the identity for a tls.Config.
func (i *Identity) TLSCertificate() tls.Certificate { return *i.pair().tls }

// ServingCertificate is the identity for a TLS server: the same pointer
// until Replace, so a listener can tell which identity a connection was
// served with.
func (i *Identity) ServingCertificate() *tls.Certificate { return i.pair().tls }

// Fingerprint is the SHA-256 of the certificate's SPKI: the `fp` of the
// pairing link, which a client pins.
func (i *Identity) Fingerprint() [sha256.Size]byte { return SPKIFingerprint(i.pair().cert) }

// FingerprintHex is Fingerprint in lower-case hex, as it goes in the link.
func (i *Identity) FingerprintHex() string { return SPKIFingerprintHex(i.pair().cert) }

// EngineID is the engine's stable id: a UUID made from the first 16 bytes of
// the SPKI SHA-256, with version 8 and the RFC 9562 variant.
func (i *Identity) EngineID() string { return EngineIDFor(i.pair().cert) }

// Replace makes key and cert the identity: it writes
// them to the identity's files (0600, atomically; the certificate first, so
// that an interruption between the two leaves the old key, which then gets
// a certificate of its own again) and only then swaps them in memory, so
// every reader sees the new pair. An identity in memory (New) only swaps.
// The identity it already is changes nothing (ServingCertificate stays the
// same pointer).
func (i *Identity) Replace(key *ecdsa.PrivateKey, cert *x509.Certificate) error {
	if !SamePublicKey(cert, key) {
		return errors.New("identity: the certificate is not the key's")
	}
	if cur := i.pair(); bytes.Equal(cur.cert.Raw, cert.Raw) && cur.key.Equal(key) {
		return nil // the same identity: nothing to write, nothing to close
	}
	if i.certPath != "" {
		if err := platform.WriteFileAtomic(i.certPath, certPEM(cert)); err != nil {
			return err
		}
	}
	if i.keyPath != "" {
		if err := writeKey(i.keyPath, key); err != nil {
			return err
		}
	}
	i.cur.Store(newKeyPair(key, cert))
	return nil
}

// SPKIFingerprint is the SHA-256 of cert's SubjectPublicKeyInfo.
func SPKIFingerprint(cert *x509.Certificate) [sha256.Size]byte {
	return sha256.Sum256(cert.RawSubjectPublicKeyInfo)
}

// SPKIFingerprintHex is SPKIFingerprint in lower-case hex: the `fp` of a
// pairing link, by which a client pins the engine.
func SPKIFingerprintHex(cert *x509.Certificate) string {
	fp := SPKIFingerprint(cert)
	return hex.EncodeToString(fp[:])
}

// FingerprintOfDER is SPKIFingerprintHex of a certificate in DER.
func FingerprintOfDER(der []byte) (string, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return "", err
	}
	return SPKIFingerprintHex(cert), nil
}

// EngineIDFor derives the engine_id of the engine whose certificate is cert.
func EngineIDFor(cert *x509.Certificate) string {
	fp := SPKIFingerprint(cert)
	var u [16]byte
	copy(u[:], fp[:16])
	u[6] = u[6]&0x0f | 0x80 // version 8 (custom)
	u[8] = u[8]&0x3f | 0x80 // variant RFC 9562
	return ids.UpperUUIDOf(u)
}

// Current is the identity's key and certificate now.
func (i *Identity) Current() (*ecdsa.PrivateKey, *x509.Certificate) {
	p := i.pair()
	return p.key, p.cert
}

// EncodePEM is key and cert as KeyFile and CertFile hold them.
func EncodePEM(key *ecdsa.PrivateKey, cert *x509.Certificate) (keyPEMData, certPEMData []byte, err error) {
	k, err := keyPEM(key)
	if err != nil {
		return nil, nil, err
	}
	return k, certPEM(cert), nil
}

// DecodePEM reads a key and its certificate as KeyFile and CertFile hold
// them; the certificate must be the key's.
func DecodePEM(keyPEMData, certPEMData []byte) (*ecdsa.PrivateKey, *x509.Certificate, error) {
	key, err := parseKeyPEM(keyPEMData)
	if err != nil {
		return nil, nil, fmt.Errorf("key: %w", err)
	}
	cert, err := parseCertPEM(certPEMData)
	if err != nil {
		return nil, nil, fmt.Errorf("certificate: %w", err)
	}
	if !SamePublicKey(cert, key) {
		return nil, nil, errors.New("the certificate is not the key's")
	}
	return key, cert, nil
}
