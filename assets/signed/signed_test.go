// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package signed

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

var t0 = time.Unix(1795000000, 0)

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return priv
}

func verifierAt(now time.Time, pubs ...ed25519.PublicKey) *Verifier {
	v := NewVerifier(pubs...)
	v.Now = func() time.Time { return now }
	return v
}

func sampleEntitlement(fp [32]byte, iat, exp time.Time) Entitlement {
	return Entitlement{
		Header:   Header{Version: 1, Type: TypeEntitlement, IssuedAt: iat.Unix(), ExpiresAt: exp.Unix()},
		Identity: hex.EncodeToString(fp[:]), EngineID: EngineIDOf(fp), Kind: KindTrial,
		Features: []string{FeaturePush},
	}
}

func TestEngineIDMatchesDaemon(t *testing.T) {
	// Pair taken from engine/internal/identity.EngineIDFor for the test-only identity key.
	fp, err := ParseFingerprint("8e33438d5d406e3abe4cadee6a9f195fa160bcf960ef822873ecab9ab9ac4918")
	if err != nil {
		t.Fatal(err)
	}
	if got := EngineIDOf(fp); got != "8E33438D-5D40-8E3A-BE4C-ADEE6A9F195F" {
		t.Fatalf("EngineIDOf = %s", got)
	}
}

func TestPublicKeyText(t *testing.T) {
	pub := newKey(t).Public().(ed25519.PublicKey)
	got, err := ParsePublicKey(FormatPublicKey(pub))
	if err != nil || !got.Equal(pub) {
		t.Fatalf("round trip failed: %v", err)
	}
	for _, bad := range []string{"", "ed25519:", "ed25519:AAAA", base64.StdEncoding.EncodeToString(pub), "ed25519:!!"} {
		if _, err := ParsePublicKey(bad); err == nil {
			t.Errorf("ParsePublicKey(%q) accepted", bad)
		}
	}
}

func TestSignRefusesBadHeader(t *testing.T) {
	s := NewSigner(newKey(t))
	var fp [32]byte
	e := sampleEntitlement(fp, t0, t0.Add(time.Hour))
	if _, err := s.Sign(TypePushPermit, e); err == nil {
		t.Error("signed an entitlement as a push permit")
	}
	e.Version = 2
	if _, err := s.Sign(TypeEntitlement, e); err == nil {
		t.Error("signed version 2")
	}
	e = sampleEntitlement(fp, t0, t0)
	if _, err := s.Sign(TypeEntitlement, e); err == nil {
		t.Error("signed exp == iat")
	}
}

func TestDomainSeparation(t *testing.T) {
	s := NewSigner(newKey(t))
	var fp [32]byte
	env, err := s.Sign(TypeEntitlement, sampleEntitlement(fp, t0, t0.Add(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	// A raw Ed25519 signature over the payload alone (no prefix) never verifies.
	var e Envelope
	_ = json.Unmarshal(env, &e)
	e.Sig = ed25519.Sign(s.priv, e.Payload)
	raw, _ := json.Marshal(e)
	if _, err := verifierAt(t0, s.PublicKey()).VerifyEntitlement(raw); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("unprefixed signature: err = %v", err)
	}
}

func TestPushPermitTypeIsSeparate(t *testing.T) {
	s := NewSigner(newKey(t))
	v := verifierAt(t0, s.PublicKey())
	var fp [32]byte
	ent, err := s.Sign(TypeEntitlement, sampleEntitlement(fp, t0, t0.Add(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if _, err := v.Verify(TypePushPermit, ent, &claims); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("entitlement as push permit: err = %v, want ErrBadSignature", err)
	}
	permit, err := s.Sign(TypePushPermit, Header{Version: 1, Type: TypePushPermit, IssuedAt: t0.Unix(), ExpiresAt: t0.Add(time.Hour).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.VerifyEntitlement(permit); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("push permit as entitlement: err = %v, want ErrBadSignature", err)
	}
}

func TestSigningKeyRotation(t *testing.T) {
	oldS, newS := NewSigner(newKey(t)), NewSigner(newKey(t))
	var fp [32]byte
	ent := sampleEntitlement(fp, t0, t0.Add(time.Hour))
	oldEnv, _ := oldS.Sign(TypeEntitlement, ent)
	newEnv, _ := newS.Sign(TypeEntitlement, ent)

	both := verifierAt(t0, oldS.PublicKey(), newS.PublicKey())
	for _, env := range [][]byte{oldEnv, newEnv} {
		if _, err := both.VerifyEntitlement(env); err != nil {
			t.Fatalf("overlap verifier refused: %v", err)
		}
	}
	onlyNew := verifierAt(t0, newS.PublicKey())
	if _, err := onlyNew.VerifyEntitlement(oldEnv); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("retired key: err = %v, want ErrUnknownKey", err)
	}
}

func TestTimes(t *testing.T) {
	s := NewSigner(newKey(t))
	var fp [32]byte
	env, _ := s.Sign(TypeEntitlement, sampleEntitlement(fp, t0, t0.Add(time.Hour)))

	// Issued in the future within the skew: accepted; beyond it: refused.
	if _, err := verifierAt(t0.Add(-4*time.Minute), s.PublicKey()).VerifyEntitlement(env); err != nil {
		t.Errorf("iat 4 min ahead: %v", err)
	}
	if _, err := verifierAt(t0.Add(-6*time.Minute), s.PublicKey()).VerifyEntitlement(env); !errors.Is(err, ErrNotYetValid) {
		t.Errorf("iat 6 min ahead: err = %v, want ErrNotYetValid", err)
	}
	v := verifierAt(t0.Add(-6*time.Minute), s.PublicKey())
	v.Skew = 10 * time.Minute
	if _, err := v.VerifyEntitlement(env); err != nil {
		t.Errorf("iat 6 min ahead with 10 min skew: %v", err)
	}

	// Without SkewAfterExpiry expiry has no grace: at exp it is expired, and
	// the claims come back.
	e, err := verifierAt(t0.Add(time.Hour), s.PublicKey()).VerifyEntitlement(env)
	if !errors.Is(err, ErrExpired) || e == nil || e.Kind != KindTrial {
		t.Fatalf("at exp: e = %v, err = %v; want claims with ErrExpired", e, err)
	}
	h, err := verifierAt(t0.Add(time.Hour-time.Second), s.PublicKey()).Verify(TypeEntitlement, env, &Entitlement{})
	if err != nil || h.ExpiresAt != t0.Add(time.Hour).Unix() {
		t.Fatalf("one second before exp: %v", err)
	}
}

func TestSkewAfterExpiry(t *testing.T) {
	s := NewSigner(newKey(t))
	var fp [32]byte
	exp := t0.Add(time.Hour)
	env, _ := s.Sign(TypeEntitlement, sampleEntitlement(fp, t0, exp))
	at := func(now time.Time, skew time.Duration) *Verifier {
		v := verifierAt(now, s.PublicKey())
		v.Skew, v.SkewAfterExpiry = skew, true
		return v
	}

	// Within the default skew after exp: accepted, with no error.
	for _, now := range []time.Time{exp, exp.Add(DefaultSkew - time.Second)} {
		if e, err := at(now, 0).VerifyEntitlement(env); err != nil || e == nil {
			t.Errorf("%s after exp: e = %v, err = %v; want accepted", now.Sub(exp), e, err)
		}
	}
	// At exp + skew and after it: expired, with its claims, as without the option.
	for _, now := range []time.Time{exp.Add(DefaultSkew), exp.Add(time.Hour)} {
		e, err := at(now, 0).VerifyEntitlement(env)
		if !errors.Is(err, ErrExpired) || e == nil || e.Kind != KindTrial {
			t.Errorf("%s after exp: e = %v, err = %v; want claims with ErrExpired", now.Sub(exp), e, err)
		}
	}
	// The allowance is the Verifier's Skew.
	if _, err := at(exp.Add(8*time.Minute), 10*time.Minute).VerifyEntitlement(env); err != nil {
		t.Errorf("8 min after exp with 10 min skew: %v", err)
	}
	if _, err := at(exp.Add(time.Minute), time.Minute).VerifyEntitlement(env); !errors.Is(err, ErrExpired) {
		t.Errorf("1 min after exp with 1 min skew: err = %v, want ErrExpired", err)
	}
	// The option changes nothing but the expiry: a bad signature is still refused.
	other := NewSigner(newKey(t))
	forged, _ := other.Sign(TypeEntitlement, sampleEntitlement(fp, t0, exp))
	var fe Envelope
	_ = json.Unmarshal(forged, &fe)
	fe.KeyID = s.KeyID()
	forged, _ = json.Marshal(fe)
	if e, err := at(exp, 0).VerifyEntitlement(forged); e != nil || !errors.Is(err, ErrBadSignature) {
		t.Errorf("forged within the skew: e = %v, err = %v; want ErrBadSignature", e, err)
	}
}

func TestEntitlementFieldsChecked(t *testing.T) {
	s := NewSigner(newKey(t))
	var fp [32]byte
	fp[0] = 0xab
	cases := map[string]func(*Entitlement){
		"engine_id of another fp": func(e *Entitlement) { e.EngineID = EngineIDOf([32]byte{2}) },
		"upper-case identity":     func(e *Entitlement) { e.Identity = strings.ToUpper(e.Identity) },
		"short identity":          func(e *Entitlement) { e.Identity = e.Identity[:10] },
		"unknown kind":            func(e *Entitlement) { e.Kind = "lifetime" },
	}
	for name, mod := range cases {
		e := sampleEntitlement(fp, t0, t0.Add(time.Hour))
		mod(&e)
		env, _ := s.Sign(TypeEntitlement, e)
		if _, err := verifierAt(t0, s.PublicKey()).VerifyEntitlement(env); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: err = %v, want ErrMalformed", name, err)
		}
	}
	e := sampleEntitlement(fp, t0, t0.Add(time.Hour))
	e.EngineID = strings.ToLower(e.EngineID)
	env, _ := s.Sign(TypeEntitlement, e)
	if _, err := verifierAt(t0, s.PublicKey()).VerifyEntitlement(env); err != nil {
		t.Errorf("lower-case engine_id: %v", err)
	}
}

// TestUnknownFieldsIgnored locks the compatibility rule of the contract: a v1
// payload may gain fields (the account kind of a team subscription, for
// example) and today's verifiers accept it unchanged; only the closed values
// (kind) are checked. Unknown feature names are ignored too.
func TestUnknownFieldsIgnored(t *testing.T) {
	s := NewSigner(newKey(t))
	var fp [32]byte
	fp[0] = 0xcd
	e := struct {
		Entitlement
		Account string         `json:"account"`
		Team    map[string]any `json:"team"`
	}{sampleEntitlement(fp, t0, t0.Add(time.Hour)), "team", map[string]any{"member": "m_1"}}
	e.Kind = KindPaid
	e.Features = append(e.Features, "future-feature")
	env, err := s.Sign(TypeEntitlement, e)
	if err != nil {
		t.Fatal(err)
	}
	got, err := verifierAt(t0, s.PublicKey()).VerifyEntitlement(env)
	if err != nil || got.Kind != KindPaid {
		t.Fatalf("entitlement with extra fields: %v", err)
	}
	if err := got.Allows(Caller{Fingerprint: fp}, FeaturePush); err != nil {
		t.Errorf("Allows: %v", err)
	}
	// Allows still answers per name: the unknown one is listed, a known one
	// the entitlement leaves out is not.
	if err := got.Allows(Caller{Fingerprint: fp}, "future-feature"); err != nil {
		t.Errorf("Allows(future-feature): %v", err)
	}
	if err := got.Allows(Caller{Fingerprint: fp}, FeatureMultiEngine); !errors.Is(err, ErrNoFeature) {
		t.Errorf("Allows(multi_engine) = %v, want ErrNoFeature", err)
	}

}

// The apps and push relay rely on these wire values.
func TestFeatureNames(t *testing.T) {
	for got, want := range map[string]string{
		FeatureMultiEngine: "multi_engine",
		FeaturePush:        "push",
	} {
		if got != want {
			t.Errorf("feature %q, want %q", got, want)
		}
	}
}

func TestMalformedEnvelopes(t *testing.T) {
	v := verifierAt(t0, newKey(t).Public().(ed25519.PublicKey))
	for _, env := range []string{"", "null", "[]", `{"kid":"x"}`, `{"kid":"x","payload":"e30=","sig":"AAAA"}`} {
		if _, err := v.VerifyEntitlement([]byte(env)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%q: err = %v, want ErrMalformed", env, err)
		}
	}
}

func newIdentity(t *testing.T) (*ecdsa.PrivateKey, Caller) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	fp := FingerprintOf(spki)
	return k, Caller{Key: &k.PublicKey, Fingerprint: fp, EngineID: EngineIDOf(fp)}
}

func TestAllowsIsBoundToTheCaller(t *testing.T) {
	_, a := newIdentity(t)
	_, b := newIdentity(t)
	e := sampleEntitlement(a.Fingerprint, t0, t0.Add(time.Hour))
	if err := e.Allows(a, FeaturePush); err != nil {
		t.Errorf("owner refused: %v", err)
	}
	if err := e.Allows(b, FeaturePush); !errors.Is(err, ErrNotBound) {
		t.Errorf("other identity: err = %v, want ErrNotBound", err)
	}
	if err := e.Allows(a, FeatureMultiEngine); !errors.Is(err, ErrNoFeature) {
		t.Errorf("missing feature: err = %v, want ErrNoFeature", err)
	}
}

func TestEntitlementHeaderRoundTrip(t *testing.T) {
	env := []byte(`{"kid":"ab","payload":"e30=","sig":"+/=="}`)
	h := EncodeEntitlementHeader(env)
	if strings.ContainsAny(h, "+/=") {
		t.Fatalf("header is not base64url without padding: %s", h)
	}
	back, err := DecodeEntitlementHeader(h)
	if err != nil || string(back) != string(env) {
		t.Fatalf("round trip: %v", err)
	}
}

type signedReq struct {
	r    *http.Request
	body []byte
}

func sign(t *testing.T, key *ecdsa.PrivateKey, audience, method, url, body string, at time.Time) signedReq {
	t.Helper()
	r, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if err := SignRequest(r, []byte(body), key, audience, at); err != nil {
		t.Fatal(err)
	}
	return signedReq{r, []byte(body)}
}

func TestRequestVerify(t *testing.T) {
	key, caller := newIdentity(t)
	const aud = "billing.example.invalid"
	ver := &RequestVerifier{Audience: aud, Now: func() time.Time { return t0 }, Nonces: NewMemoryNonces(0)}
	ctx := context.Background()

	s := sign(t, key, aud, http.MethodPost, "https://"+aud+"/v1/app/account?x=a%20b", `{}`, t0)
	got, err := ver.Verify(ctx, s.r, s.body)
	if err != nil {
		t.Fatal(err)
	}
	if got.Fingerprint != caller.Fingerprint || got.EngineID != caller.EngineID || !got.Key.Equal(caller.Key) {
		t.Fatal("caller mismatch")
	}

	t.Run("replayed", func(t *testing.T) {
		if _, err := ver.Verify(ctx, s.r, s.body); !errors.Is(err, ErrReplayed) {
			t.Fatalf("err = %v, want ErrReplayed", err)
		}
	})

	t.Run("stateless without a nonce store", func(t *testing.T) {
		v := *ver
		v.Nonces = nil
		if _, err := v.Verify(ctx, s.r, s.body); err != nil {
			t.Fatalf("stateless verifier refused: %v", err)
		}
	})

	t.Run("skew", func(t *testing.T) {
		for _, d := range []time.Duration{-6 * time.Minute, 6 * time.Minute} {
			s := sign(t, key, aud, http.MethodPost, "https://"+aud+"/v1/app/account", `{}`, t0.Add(d))
			_, err := ver.Verify(ctx, s.r, s.body)
			var se *SkewError
			if !errors.As(err, &se) || !se.ServerTime.Equal(t0) {
				t.Fatalf("skew %v: err = %v, want SkewError with server time", d, err)
			}
		}
		s := sign(t, key, aud, http.MethodPost, "https://"+aud+"/v1/app/account", `{}`, t0.Add(4*time.Minute))
		if _, err := ver.Verify(ctx, s.r, s.body); err != nil {
			t.Fatalf("4 min skew refused: %v", err)
		}
	})

	t.Run("unsigned", func(t *testing.T) {
		r, _ := http.NewRequest(http.MethodPost, "https://"+aud+"/v1/app/account", nil)
		if _, err := ver.Verify(ctx, r, nil); !errors.Is(err, ErrNoSignature) {
			t.Fatalf("err = %v, want ErrNoSignature", err)
		}
	})

	t.Run("key that does not match the signature", func(t *testing.T) {
		other, _ := newIdentity(t)
		s := sign(t, key, aud, http.MethodPost, "https://"+aud+"/v1/app/account", `{}`, t0)
		spki, _ := x509.MarshalPKIXPublicKey(&other.PublicKey)
		s.r.Header.Set(HeaderIdentity, base64.StdEncoding.EncodeToString(spki))
		if _, err := ver.Verify(ctx, s.r, s.body); !errors.Is(err, ErrBadRequestSignature) {
			t.Fatalf("err = %v, want ErrBadRequestSignature", err)
		}
	})

	t.Run("signed over another request", func(t *testing.T) {
		s := sign(t, key, aud, http.MethodPost, "https://"+aud+"/v1/app/prices", `{}`, t0)
		r, _ := http.NewRequest(http.MethodPost, "https://"+aud+"/v1/app/account", nil)
		r.Header = s.r.Header.Clone()
		if _, err := ver.Verify(ctx, r, s.body); !errors.Is(err, ErrBadRequestSignature) {
			t.Fatalf("other path: err = %v", err)
		}
		if _, err := ver.Verify(ctx, s.r, []byte(`{"x":1}`)); !errors.Is(err, ErrBadRequestSignature) {
			t.Fatalf("other body: err = %v", err)
		}
	})

	t.Run("malformed headers", func(t *testing.T) {
		mods := map[string]func(h http.Header){
			"missing nonce":   func(h http.Header) { h.Del(HeaderNonce) },
			"short nonce":     func(h http.Header) { h.Set(HeaderNonce, "abc") },
			"nonce charset":   func(h http.Header) { h.Set(HeaderNonce, strings.Repeat("a", 21)+"!") },
			"signed ts":       func(h http.Header) { h.Set(HeaderTimestamp, "+"+h.Get(HeaderTimestamp)) },
			"identity base64": func(h http.Header) { h.Set(HeaderIdentity, "%%%") },
			"ed25519 key": func(h http.Header) {
				spki, _ := x509.MarshalPKIXPublicKey(newKey(t).Public())
				h.Set(HeaderIdentity, base64.StdEncoding.EncodeToString(spki))
			},
			"p384 key": func(h http.Header) {
				k, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
				spki, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
				h.Set(HeaderIdentity, base64.StdEncoding.EncodeToString(spki))
			},
			"trailing bytes after SPKI": func(h http.Header) {
				spki, _ := base64.StdEncoding.DecodeString(h.Get(HeaderIdentity))
				h.Set(HeaderIdentity, base64.StdEncoding.EncodeToString(append(spki, 0)))
			},
		}
		for name, mod := range mods {
			s := sign(t, key, aud, http.MethodPost, "https://"+aud+"/v1/app/account", `{}`, t0)
			mod(s.r.Header)
			if _, err := ver.Verify(ctx, s.r, s.body); !errors.Is(err, ErrBadRequestSignature) {
				t.Errorf("%s: err = %v, want ErrBadRequestSignature", name, err)
			}
		}
	})
}

func TestMemoryNoncesBounded(t *testing.T) {
	m := NewMemoryNonces(2)
	ctx := context.Background()
	var fp [32]byte
	for _, n := range []string{"a", "b"} {
		if ok, _ := m.Remember(ctx, fp, n, t0); !ok {
			t.Fatalf("%s not fresh", n)
		}
	}
	if ok, _ := m.Remember(ctx, fp, "a", t0); ok {
		t.Fatal("a fresh twice")
	}
	if ok, _ := m.Remember(ctx, [32]byte{1}, "a", t0); !ok {
		t.Fatal("same nonce of another identity is not fresh")
	}
	// Capacity 2: "a" (oldest) was forgotten when the third pair came in.
	if ok, _ := m.Remember(ctx, fp, "a", t0); !ok {
		t.Fatal("oldest pair still remembered beyond capacity")
	}
}
