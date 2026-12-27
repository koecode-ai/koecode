// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

// Package signed is the one implementation of the signatures KoeCode Pro
// relies on:
//
//   - Ed25519 signed account proofs and push permits. Each is an envelope whose
//     signature covers a domain prefix, the object type, the key id and the
//     exact payload bytes, so no object of one type ever verifies as another.
//   - P-256 signed requests: an engine proves it holds its identity key by
//     signing each request (method, path, body hash, timestamp, nonce, its
//     fingerprint) for one audience.
//
// The package uses only the standard library.
package signed

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Object types. Each one is part of the signed bytes (domain separation).
const (
	TypeEntitlement = "koecode.entitlement.v1"
	TypePushPermit  = "koecode.push-permit.v1" // issued by the push relay with its own key
)

// Version is the only payload version this package issues and accepts.
const Version = 1

// DefaultSkew is the allowance for clocks that disagree, used when a Verifier
// or RequestVerifier leaves Skew at zero.
const DefaultSkew = 5 * time.Minute

const (
	objectPrefix    = "KoeCode signed object v1\x00"
	publicKeyPrefix = "ed25519:"
)

var (
	ErrMalformed    = errors.New("signed: malformed object")
	ErrUnknownKey   = errors.New("signed: unknown signing key")
	ErrBadSignature = errors.New("signed: bad signature")
	ErrWrongType    = errors.New("signed: wrong object type")
	ErrNotYetValid  = errors.New("signed: issued in the future")
	ErrExpired      = errors.New("signed: expired")
)

// KeyID names a signing key: lower-case hex of the first 8 bytes of the
// SHA-256 of the raw 32-byte Ed25519 public key.
type KeyID string

// KeyIDOf is the KeyID of pub.
func KeyIDOf(pub ed25519.PublicKey) KeyID {
	sum := sha256.Sum256(pub)
	return KeyID(hex.EncodeToString(sum[:8]))
}

// TestOnlyKeyID is the kid of testdata/test-only-signing-key.seed. That seed
// is public (it signs the test vectors, and the configuration examples publish
// its key), so services refuse to sign with it or trust it outside tests.
const TestOnlyKeyID KeyID = "135547a67a1c85f0"

// IsTestOnlyKey reports whether pub is the public key of the test-only seed.
func IsTestOnlyKey(pub ed25519.PublicKey) bool { return KeyIDOf(pub) == TestOnlyKeyID }

// FormatPublicKey writes pub as "ed25519:" + standard base64 (padded).
func FormatPublicKey(pub ed25519.PublicKey) string {
	return publicKeyPrefix + base64.StdEncoding.EncodeToString(pub)
}

// ParsePublicKey reads a key written by FormatPublicKey.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(s), publicKeyPrefix)
	if !ok {
		return nil, errors.New("signed: public key without the ed25519: prefix")
	}
	raw, err := base64.StdEncoding.DecodeString(rest)
	if err != nil {
		return nil, errors.New("signed: public key is not base64")
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("signed: public key of %d bytes, want %d", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

// Envelope is the wire form of every signed object. Payload and Sig are
// standard base64 in JSON, as encoding/json writes []byte.
type Envelope struct {
	KeyID   KeyID  `json:"kid"`
	Payload []byte `json:"payload"` // the exact signed JSON payload
	Sig     []byte `json:"sig"`     // Ed25519 over SignedBytes(type, kid, payload)
}

// SignedBytes is what an Ed25519 signature of an object covers:
// "KoeCode signed object v1\x00" || typ || "\x00" || kid || "\x00" || payload.
func SignedBytes(typ string, kid KeyID, payload []byte) []byte {
	b := make([]byte, 0, len(objectPrefix)+len(typ)+len(kid)+len(payload)+2)
	b = append(b, objectPrefix...)
	b = append(b, typ...)
	b = append(b, 0)
	b = append(b, kid...)
	b = append(b, 0)
	return append(b, payload...)
}

// Header holds the fields every payload carries. Times are Unix seconds.
type Header struct {
	Version   int    `json:"v"`
	Type      string `json:"typ"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// Signer issues objects with one Ed25519 key.
type Signer struct {
	priv ed25519.PrivateKey
	kid  KeyID
}

// NewSigner returns a Signer for priv.
func NewSigner(priv ed25519.PrivateKey) *Signer {
	pub := priv.Public().(ed25519.PublicKey)
	return &Signer{priv: priv, kid: KeyIDOf(pub)}
}

// KeyID is the id of the Signer's key.
func (s *Signer) KeyID() KeyID { return s.kid }

// PublicKey is the Signer's public key.
func (s *Signer) PublicKey() ed25519.PublicKey { return s.priv.Public().(ed25519.PublicKey) }

// Sign marshals claims, which must already carry a Header with Version 1,
// Type typ and ExpiresAt after IssuedAt, signs it and returns the Envelope's
// JSON. It fills nothing in.
func (s *Signer) Sign(typ string, claims any) ([]byte, error) {
	payload, err := json.Marshal(claims)
	if err != nil {
		return nil, fmt.Errorf("signed: marshal claims: %w", err)
	}
	var h Header
	if err := json.Unmarshal(payload, &h); err != nil {
		return nil, fmt.Errorf("signed: claims are not a JSON object: %w", err)
	}
	if h.Version != Version || h.Type != typ || h.ExpiresAt <= h.IssuedAt {
		return nil, fmt.Errorf("signed: claims header must have v=%d, typ=%q and exp after iat", Version, typ)
	}
	env := Envelope{KeyID: s.kid, Payload: payload, Sig: ed25519.Sign(s.priv, SignedBytes(typ, s.kid, payload))}
	return json.Marshal(env)
}

// Verifier checks objects against every published service key. During a
// signing-key rotation it holds both the old and the new key.
type Verifier struct {
	Keys map[KeyID]ed25519.PublicKey
	Skew time.Duration    // allowance for iat in the future; DefaultSkew when zero
	Now  func() time.Time // nil = time.Now

	// SkewAfterExpiry extends the Skew allowance to exp: an object is
	// accepted until exp + Skew and is ErrExpired only after that, so a
	// verifier whose clock runs ahead of the issuer's does not refuse an
	// object the issuer still considers live. This is the one place that
	// rule lives: consumers set this field rather than re-checking an
	// ErrExpired header against their own clock.
	SkewAfterExpiry bool
}

// NewVerifier returns a Verifier that accepts objects signed by any of pubs.
func NewVerifier(pubs ...ed25519.PublicKey) *Verifier {
	v := &Verifier{Keys: make(map[KeyID]ed25519.PublicKey, len(pubs))}
	for _, p := range pubs {
		v.Keys[KeyIDOf(p)] = p
	}
	return v
}

func (v *Verifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

func (v *Verifier) skew() time.Duration {
	if v.Skew > 0 {
		return v.Skew
	}
	return DefaultSkew
}

// Verify checks envelope as an object of type typ and decodes its payload
// into claims. In order: the envelope is well formed, its kid is known, the
// signature covers SignedBytes(typ, kid, payload), the payload decodes into
// claims, its header has v 1 and type typ, iat is at most now + Skew, and now
// is before exp (before exp + Skew with SkewAfterExpiry).
//
// An object whose signature is good but whose time has passed returns
// ErrExpired together with its header, and claims are filled in. Every other error returns a zero
// Header, and claims must not be used.
func (v *Verifier) Verify(typ string, envelope []byte, claims any) (Header, error) {
	var env Envelope
	if err := json.Unmarshal(envelope, &env); err != nil {
		return Header{}, ErrMalformed
	}
	if env.KeyID == "" || len(env.Payload) == 0 || len(env.Sig) != ed25519.SignatureSize {
		return Header{}, ErrMalformed
	}
	pub, ok := v.Keys[env.KeyID]
	if !ok {
		return Header{}, ErrUnknownKey
	}
	if !ed25519.Verify(pub, SignedBytes(typ, env.KeyID, env.Payload), env.Sig) {
		return Header{}, ErrBadSignature
	}
	var h Header
	if err := json.Unmarshal(env.Payload, &h); err != nil {
		return Header{}, ErrMalformed
	}
	if h.Version != Version {
		return Header{}, ErrMalformed
	}
	if h.Type != typ {
		return Header{}, ErrWrongType
	}
	if h.ExpiresAt <= h.IssuedAt {
		return Header{}, ErrMalformed
	}
	now := v.now()
	if time.Unix(h.IssuedAt, 0).After(now.Add(v.skew())) {
		return Header{}, ErrNotYetValid
	}
	if err := json.Unmarshal(env.Payload, claims); err != nil {
		return Header{}, ErrMalformed
	}
	if !now.Before(v.expiry(h)) {
		return h, ErrExpired
	}
	return h, nil
}

// expiry is the instant from which an object with header h is ErrExpired.
func (v *Verifier) expiry(h Header) time.Time {
	exp := time.Unix(h.ExpiresAt, 0)
	if v.SkewAfterExpiry {
		return exp.Add(v.skew())
	}
	return exp
}
