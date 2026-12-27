// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package signed

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Headers of a signed request.
const (
	HeaderIdentity    = "KoeCode-Identity"    // standard base64 of the identity public key, SPKI DER
	HeaderTimestamp   = "KoeCode-Timestamp"   // Unix seconds, decimal
	HeaderNonce       = "KoeCode-Nonce"       // 22–64 chars of [A-Za-z0-9_-], at least 128 random bits
	HeaderSignature   = "KoeCode-Signature"   // standard base64 of the ASN.1 DER ECDSA P-256 SHA-256 signature
	HeaderEntitlement = "KoeCode-Entitlement" // base64url (no padding) of an entitlement Envelope's JSON
)

const requestPrefix = "KoeCode signed request v1\n"

var (
	ErrNoSignature         = errors.New("signed: request is not signed")
	ErrBadRequestSignature = errors.New("signed: bad request signature")
	ErrReplayed            = errors.New("signed: request replayed")
)

// SkewError is returned when a signed request's timestamp is further than the
// allowed skew from the server's clock. ServerTime lets the client correct.
type SkewError struct{ ServerTime time.Time }

func (e *SkewError) Error() string {
	return fmt.Sprintf("signed: request timestamp too far from server time %d", e.ServerTime.Unix())
}

// RequestString is what the identity key signs (its SHA-256 is the ECDSA
// digest):
//
//	"KoeCode signed request v1\n" + audience + "\n" + METHOD + "\n" + pathQuery + "\n" +
//	hex(SHA-256(body)) + "\n" + timestamp + "\n" + nonce + "\n" + hex(fingerprint)
//
// pathQuery is the escaped path, followed by "?" and the raw query when the
// query is not empty. The audience is the canonical host name of the service
// the request is for, so a request for one service never passes at another.
func RequestString(audience, method, pathQuery string, body []byte, ts int64, nonce string, fp [32]byte) []byte {
	bodySum := sha256.Sum256(body)
	var b bytes.Buffer
	b.WriteString(requestPrefix)
	b.WriteString(audience)
	b.WriteByte('\n')
	b.WriteString(strings.ToUpper(method))
	b.WriteByte('\n')
	b.WriteString(pathQuery)
	b.WriteByte('\n')
	b.WriteString(hex.EncodeToString(bodySum[:]))
	b.WriteByte('\n')
	b.WriteString(strconv.FormatInt(ts, 10))
	b.WriteByte('\n')
	b.WriteString(nonce)
	b.WriteByte('\n')
	b.WriteString(hex.EncodeToString(fp[:]))
	return b.Bytes()
}

// PathQuery is the pathQuery of r as RequestString takes it.
func PathQuery(r *http.Request) string {
	p := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		p += "?" + r.URL.RawQuery
	}
	return p
}

// SignRequest signs r for audience with key at time now and sets the four
// signature headers. body must be the exact bytes r will send; SignRequest
// does not touch r.Body.
func SignRequest(r *http.Request, body []byte, key *ecdsa.PrivateKey, audience string, now time.Time) error {
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return fmt.Errorf("signed: marshal identity key: %w", err)
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return err
	}
	nonce := base64.RawURLEncoding.EncodeToString(raw[:])
	ts := now.Unix()
	msg := RequestString(audience, r.Method, PathQuery(r), body, ts, nonce, FingerprintOf(spki))
	digest := sha256.Sum256(msg)
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		return fmt.Errorf("signed: sign request: %w", err)
	}
	r.Header.Set(HeaderIdentity, base64.StdEncoding.EncodeToString(spki))
	r.Header.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
	r.Header.Set(HeaderNonce, nonce)
	r.Header.Set(HeaderSignature, base64.StdEncoding.EncodeToString(sig))
	return nil
}

// Caller is the identity that signed a request.
type Caller struct {
	Key         *ecdsa.PublicKey
	Fingerprint [32]byte // SHA-256 of the SPKI DER
	EngineID    string   // EngineIDOf(Fingerprint)
}

// FingerprintHex is the caller's fingerprint in lower-case hex.
func (c Caller) FingerprintHex() string { return hex.EncodeToString(c.Fingerprint[:]) }

// RequestVerifier checks signed requests addressed to one audience.
//
// Nonces may be nil: the verifier is then stateless and checks the
// signature, the timestamp and the audience, but not replay inside the skew
// window.
type RequestVerifier struct {
	Audience string
	Skew     time.Duration // DefaultSkew when zero
	Now      func() time.Time
	Nonces   NonceStore
}

// Verify checks a signed request: the four headers are present and well
// formed, the identity is a P-256 public key in canonical SPKI DER,
// |now - timestamp| <= Skew (otherwise *SkewError), the signature covers
// RequestString for this audience, and the nonce was not seen before (it is
// remembered until timestamp + Skew). body is the exact request body, already
// read by the caller.
func (v *RequestVerifier) Verify(ctx context.Context, r *http.Request, body []byte) (Caller, error) {
	idH, tsH, nonceH, sigH := r.Header.Get(HeaderIdentity), r.Header.Get(HeaderTimestamp),
		r.Header.Get(HeaderNonce), r.Header.Get(HeaderSignature)
	if idH == "" && tsH == "" && nonceH == "" && sigH == "" {
		return Caller{}, ErrNoSignature
	}
	if idH == "" || tsH == "" || nonceH == "" || sigH == "" {
		return Caller{}, ErrBadRequestSignature
	}
	spki, err := base64.StdEncoding.DecodeString(idH)
	if err != nil {
		return Caller{}, ErrBadRequestSignature
	}
	pub, err := parseP256(spki)
	if err != nil {
		return Caller{}, ErrBadRequestSignature
	}
	ts, err := parseTimestamp(tsH)
	if err != nil {
		return Caller{}, ErrBadRequestSignature
	}
	if !validNonce(nonceH) {
		return Caller{}, ErrBadRequestSignature
	}
	sig, err := base64.StdEncoding.DecodeString(sigH)
	if err != nil {
		return Caller{}, ErrBadRequestSignature
	}

	now := time.Now()
	if v.Now != nil {
		now = v.Now()
	}
	skew := v.Skew
	if skew <= 0 {
		skew = DefaultSkew
	}
	if d := now.Sub(time.Unix(ts, 0)); d > skew || d < -skew {
		return Caller{}, &SkewError{ServerTime: now}
	}

	fp := FingerprintOf(spki)
	digest := sha256.Sum256(RequestString(v.Audience, r.Method, PathQuery(r), body, ts, nonceH, fp))
	if !ecdsa.VerifyASN1(pub, digest[:], sig) {
		return Caller{}, ErrBadRequestSignature
	}
	if v.Nonces != nil {
		fresh, err := v.Nonces.Remember(ctx, fp, nonceH, time.Unix(ts, 0).Add(skew))
		if err != nil {
			return Caller{}, fmt.Errorf("signed: nonce store: %w", err)
		}
		if !fresh {
			return Caller{}, ErrReplayed
		}
	}
	return Caller{Key: pub, Fingerprint: fp, EngineID: EngineIDOf(fp)}, nil
}

// parseP256 reads a P-256 public key and requires the canonical encoding, so
// one key has exactly one fingerprint.
func parseP256(spki []byte) (*ecdsa.PublicKey, error) {
	k, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return nil, err
	}
	pub, ok := k.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return nil, errors.New("not a P-256 key")
	}
	again, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil || !bytes.Equal(again, spki) {
		return nil, errors.New("non-canonical SPKI")
	}
	return pub, nil
}

func parseTimestamp(s string) (int64, error) {
	if len(s) == 0 || len(s) > 12 {
		return 0, errors.New("bad timestamp")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New("bad timestamp")
		}
	}
	return strconv.ParseInt(s, 10, 64)
}

func validNonce(s string) bool {
	if len(s) < 22 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// EncodeEntitlementHeader writes an entitlement Envelope's JSON for the
// KoeCode-Entitlement header (base64url, no padding).
func EncodeEntitlementHeader(envelope []byte) string {
	return base64.RawURLEncoding.EncodeToString(envelope)
}

// DecodeEntitlementHeader reads the KoeCode-Entitlement header back into the
// Envelope's JSON.
func DecodeEntitlementHeader(h string) ([]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(h)
	if err != nil {
		return nil, ErrMalformed
	}
	return b, nil
}
