// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package signed

import (
	"encoding/hex"
	"errors"
	"slices"
	"strings"
)

// Features an entitlement grants, and the kinds of entitlement. The list of
// features is open: a reader ignores a name it does not know.
const (
	FeatureMultiEngine = "multi_engine"
	FeaturePush        = "push"

	KindTrial = "trial"
	KindPaid  = "paid"
)

var (
	ErrNotBound  = errors.New("signed: entitlement bound to another identity")
	ErrNoFeature = errors.New("signed: entitlement without this feature")
	// ErrNotPro: a well-formed entitlement that is not a proof of Pro (an
	// engine's card-less trial).
	ErrNotPro = errors.New("signed: entitlement is not a proof of Pro")
)

// Entitlement states that the identity key whose SPKI SHA-256 is Identity has
// Features until Header.ExpiresAt.
type Entitlement struct {
	Header
	Identity string   `json:"identity"`  // lower-case hex SHA-256 of the identity key's SPKI (the pairing fp)
	EngineID string   `json:"engine_id"` // as the engine derives it (upper-case UUID); compare case-insensitively
	Kind     string   `json:"kind"`      // KindTrial | KindPaid (see Pro)
	Features []string `json:"features"`
}

// VerifyEntitlement verifies envelope as an entitlement and checks that its
// fields are well formed: Identity is 64 lower-case hex digits, EngineID is
// the one derived from it and Kind is known. Like Verify, an expired
// entitlement is returned with ErrExpired.
func (v *Verifier) VerifyEntitlement(envelope []byte) (*Entitlement, error) {
	var e Entitlement
	_, err := v.Verify(TypeEntitlement, envelope, &e)
	if err != nil && !errors.Is(err, ErrExpired) {
		return nil, err
	}
	if verr := e.validate(); verr != nil {
		return nil, verr
	}
	return &e, err
}

func (e *Entitlement) validate() error {
	fp, err := parseFingerprintHex(e.Identity)
	if err != nil {
		return ErrMalformed
	}
	if !strings.EqualFold(e.EngineID, EngineIDOf(fp)) {
		return ErrMalformed
	}
	if e.Kind != KindTrial && e.Kind != KindPaid {
		return ErrMalformed
	}
	return nil
}

// Allows reports whether the entitlement lets caller use feature: nil when the
// caller's fingerprint is the bound identity and the feature is listed. An
// entitlement is never a bearer token, so caller must come from a verified
// signed request (RequestVerifier.Verify), never from the entitlement itself.
func (e *Entitlement) Allows(caller Caller, feature string) error {
	if e.Identity != hex.EncodeToString(caller.Fingerprint[:]) {
		return ErrNotBound
	}
	if !slices.Contains(e.Features, feature) {
		return ErrNoFeature
	}
	return nil
}

// Pro is the one rule for «has Pro», for every reader of an app's proof
// (CheckProof in the apps, the push relay): nil when the entitlement is bound
// to caller, is of kind paid and lists feature. Kind paid is an account's
// subscription, also while it is in the Stripe Checkout trial (card up front),
// which is full Pro with push. A legacy trial fails this check with
// ErrNotPro. Like Allows, caller must come from a verified signed request or
// be the app's own installation, never the entitlement itself.
func (e *Entitlement) Pro(caller Caller, feature string) error {
	if e.Identity != hex.EncodeToString(caller.Fingerprint[:]) {
		return ErrNotBound
	}
	if e.Kind != KindPaid {
		return ErrNotPro
	}
	if !slices.Contains(e.Features, feature) {
		return ErrNoFeature
	}
	return nil
}

func parseFingerprintHex(s string) ([32]byte, error) {
	var fp [32]byte
	if len(s) != 64 || strings.ToLower(s) != s {
		return fp, errors.New("signed: fingerprint is not 64 lower-case hex digits")
	}
	if _, err := hex.Decode(fp[:], []byte(s)); err != nil {
		return fp, errors.New("signed: fingerprint is not hex")
	}
	return fp, nil
}

// ParseFingerprint reads a fingerprint written as 64 lower-case hex digits.
func ParseFingerprint(s string) ([32]byte, error) { return parseFingerprintHex(s) }
