// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package signed

import (
	"crypto/ed25519"
	"errors"
	"time"
)

// The rule an app follows to decide whether it has Pro, from the proof the
// service sent it. This Go code is the reference: assets/pro/proof-cases.json
// is generated from it (pro_cases_test.go), and every app's verifier passes
// that table instead of copying this code.

// Verdicts on a proof of Pro.
const (
	ProofValid   = "valid"
	ProofExpired = "expired"
	ProofInvalid = "invalid"
	ProofNone    = "none" // no proof stored: only an input of ProState, never a verdict of CheckProof
)

// Reasons of an invalid proof.
const (
	ProofUnknownKey   = "unknown_key"
	ProofBadSignature = "bad_signature"
	ProofMalformed    = "malformed"
	ProofWrongType    = "wrong_type"
	ProofNotBound     = "not_bound"
	ProofNoFeature    = "no_feature"
	ProofNotYetValid  = "not_yet_valid"
	ProofNotPro       = "not_pro"
)

// The states of an app's Pro. Every Pro lock of an app reads only StatePro.
const (
	StateSignedOut   = "signed_out"
	StatePro         = "pro"
	StateNoPro       = "no_pro"
	StateUnreachable = "unreachable"
	StateClockWrong  = "clock_wrong"
)

// ProofCheck is the verdict on a proof, with the reason when it is invalid.
type ProofCheck struct {
	Verdict string
	Reason  string
}

// CheckProof is the rule for a proof of Pro held by the app installation
// whose key fingerprint is installation, for one Pro feature: multi_engine
// (several engines at once) or push (registering with the push relay). keys
// are the service's pinned public keys; the test-only key counts only when
// allowTestKey is true, which is false in every release build. In order: the
// envelope's kid names a pinned key; the Ed25519 signature over SignedBytes
// verifies; the payload has v 1, typ koecode.entitlement.v1, iat at most
// now + DefaultSkew, a well-formed identity, the engine_id derived from it
// and a known kind; then Entitlement.Pro: identity is installation, kind is
// paid (not_pro for an engine's card-less trial), features contains feature;
// and exp + DefaultSkew is after now (else expired).
func CheckProof(envelope []byte, installation [32]byte, keys []ed25519.PublicKey, allowTestKey bool, now time.Time, feature string) ProofCheck {
	pinned := make([]ed25519.PublicKey, 0, len(keys))
	for _, k := range keys {
		if allowTestKey || !IsTestOnlyKey(k) {
			pinned = append(pinned, k)
		}
	}
	v := NewVerifier(pinned...)
	v.Now = func() time.Time { return now }
	v.SkewAfterExpiry = true
	e, err := v.VerifyEntitlement(envelope)
	if err != nil && !errors.Is(err, ErrExpired) {
		return ProofCheck{Verdict: ProofInvalid, Reason: proofReason(err)}
	}
	if aerr := e.Pro(Caller{Fingerprint: installation}, feature); aerr != nil {
		return ProofCheck{Verdict: ProofInvalid, Reason: proofReason(aerr)}
	}
	if err != nil {
		return ProofCheck{Verdict: ProofExpired}
	}
	return ProofCheck{Verdict: ProofValid}
}

func proofReason(err error) string {
	switch {
	case errors.Is(err, ErrUnknownKey):
		return ProofUnknownKey
	case errors.Is(err, ErrBadSignature):
		return ProofBadSignature
	case errors.Is(err, ErrWrongType):
		return ProofWrongType
	case errors.Is(err, ErrNotYetValid):
		return ProofNotYetValid
	case errors.Is(err, ErrNotBound):
		return ProofNotBound
	case errors.Is(err, ErrNoFeature):
		return ProofNoFeature
	case errors.Is(err, ErrNotPro):
		return ProofNotPro
	default:
		return ProofMalformed
	}
}

// ProInputs are what an app knows when it decides its state.
type ProInputs struct {
	SignedIn bool   // the installation is signed in to an account
	Proof    string // CheckProof's verdict on the stored proof, or ProofNone when there is none
	Reached  bool   // the last call to the service got an answer from it
	// ServerTime is the server_time of that answer (Unix seconds), and Now the
	// device's clock. They matter only when the service was reached and sent a
	// proof that the device's clock already finds expired.
	ServerTime int64
	Now        int64
}

// ProState is an app's state: signed_out when not signed in; pro when the
// stored proof is valid; otherwise, when the service was reached, clock_wrong
// if the proof it just sent is expired by the device's clock while the
// device's clock is more than DefaultSkew ahead of server_time, and no_pro
// for anything else; and unreachable when it was not reached.
func ProState(in ProInputs) string {
	switch {
	case !in.SignedIn:
		return StateSignedOut
	case in.Proof == ProofValid:
		return StatePro
	case !in.Reached:
		return StateUnreachable
	case in.Proof == ProofExpired && in.Now > in.ServerTime+int64(DefaultSkew/time.Second):
		return StateClockWrong
	default:
		return StateNoPro
	}
}
