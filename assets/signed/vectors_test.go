// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package signed

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Run `go test -run TestVectors -update` to rewrite testdata/vectors.json
// (and create the test-only keys when they are missing).
var update = flag.Bool("update", false, "rewrite testdata/vectors.json")

const (
	seedFile     = "testdata/test-only-signing-key.seed"
	identityFile = "testdata/test-only-identity-key.pem"
	vectorsFile  = "testdata/vectors.json"
)

// vectors is the layout of testdata/vectors.json. Other services read the
// same file; its layout is documented in the contract.
type vectors struct {
	Comment          string `json:"comment"`
	SigningPublicKey string `json:"signing_public_key"`
	SigningKeyID     KeyID  `json:"signing_key_id"`
	Identity         struct {
		SPKI        string `json:"spki"`        // standard base64 of the SPKI DER
		Fingerprint string `json:"fingerprint"` // lower-case hex
		EngineID    string `json:"engine_id"`   // as engine/internal/identity.EngineIDFor derives it
	} `json:"identity"`
	Entitlement   objectVector  `json:"entitlement"`
	SignedRequest requestVector `json:"signed_request"`
}

type objectVector struct {
	Now             int64  `json:"now"`              // a time at which Envelope is valid
	Envelope        string `json:"envelope"`         // the Envelope's JSON, exact bytes
	EnvelopeFlipped string `json:"envelope_flipped"` // Envelope with one payload byte changed: must fail
}

type requestVector struct {
	Now            int64             `json:"now"`
	Audience       string            `json:"audience"`
	Method         string            `json:"method"`
	PathQuery      string            `json:"path_query"`
	Body           string            `json:"body"`
	StringToSign   string            `json:"string_to_sign"`
	Headers        map[string]string `json:"headers"`
	FlippedHeaders map[string]string `json:"flipped_headers"` // the signature with one byte changed: must fail
}

func readSigningKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	b, err := os.ReadFile(seedFile)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		t.Fatalf("bad seed in %s", seedFile)
	}
	return ed25519.NewKeyFromSeed(seed)
}

func readIdentityKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	b, err := os.ReadFile(identityFile)
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		t.Fatalf("no PEM in %s", identityFile)
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return k.(*ecdsa.PrivateKey)
}

func ensureTestKeys(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(seedFile); errors.Is(err, os.ErrNotExist) {
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(seedFile, []byte(hex.EncodeToString(seed)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(identityFile); errors.Is(err, os.ErrNotExist) {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		der, err := x509.MarshalPKCS8PrivateKey(k)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(identityFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// flipPayloadByte returns env with the last byte of its payload changed.
func flipPayloadByte(t *testing.T, env []byte) []byte {
	t.Helper()
	var e Envelope
	if err := json.Unmarshal(env, &e); err != nil {
		t.Fatal(err)
	}
	e.Payload = bytes.Clone(e.Payload)
	e.Payload[len(e.Payload)-2] ^= 0x01
	out, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func writeVectors(t *testing.T) {
	ensureTestKeys(t)
	signer := NewSigner(readSigningKey(t))
	idKey := readIdentityKey(t)
	spki, err := x509.MarshalPKIXPublicKey(&idKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	fp := FingerprintOf(spki)

	var v vectors
	v.Comment = "Test vectors of KoeCode signed objects and signed requests. TEST KEYS ONLY: never trust them in production."
	v.SigningPublicKey = FormatPublicKey(signer.PublicKey())
	v.SigningKeyID = signer.KeyID()
	v.Identity.SPKI = base64.StdEncoding.EncodeToString(spki)
	v.Identity.Fingerprint = hex.EncodeToString(fp[:])
	v.Identity.EngineID = EngineIDOf(fp)

	iat := int64(1795000000) // 2026-11-18T07:06:40Z
	ent := Entitlement{
		Header:   Header{Version: 1, Type: TypeEntitlement, IssuedAt: iat, ExpiresAt: iat + 3*86400},
		Identity: v.Identity.Fingerprint, EngineID: v.Identity.EngineID, Kind: KindPaid,
		Features: []string{FeatureMultiEngine, FeaturePush},
	}
	env, err := signer.Sign(TypeEntitlement, ent)
	if err != nil {
		t.Fatal(err)
	}
	v.Entitlement = objectVector{Now: iat + 3600, Envelope: string(env), EnvelopeFlipped: string(flipPayloadByte(t, env))}

	body := "{}"
	req, err := http.NewRequest(http.MethodPost, "https://billing.example.invalid/v1/app/account", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(iat, 0)
	const audience = "billing.example.invalid"
	if err := SignRequest(req, []byte(body), idKey, audience, now); err != nil {
		t.Fatal(err)
	}
	rv := requestVector{
		Now: iat + 30, Audience: audience, Method: req.Method, PathQuery: PathQuery(req), Body: body,
		Headers: map[string]string{}, FlippedHeaders: map[string]string{},
	}
	for _, h := range []string{HeaderIdentity, HeaderTimestamp, HeaderNonce, HeaderSignature} {
		rv.Headers[h] = req.Header.Get(h)
		rv.FlippedHeaders[h] = req.Header.Get(h)
	}
	rv.StringToSign = string(RequestString(audience, req.Method, rv.PathQuery, []byte(body), iat, rv.Headers[HeaderNonce], fp))
	sig, _ := base64.StdEncoding.DecodeString(rv.Headers[HeaderSignature])
	sig[len(sig)-1] ^= 0x01
	rv.FlippedHeaders[HeaderSignature] = base64.StdEncoding.EncodeToString(sig)
	v.SignedRequest = rv

	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vectorsFile, append(out, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readVectors(t *testing.T) vectors {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(vectorsFile))
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestVectors(t *testing.T) {
	if *update {
		writeVectors(t)
	}
	v := readVectors(t)
	pub, err := ParsePublicKey(v.SigningPublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if !pub.Equal(readSigningKey(t).Public()) || KeyIDOf(pub) != v.SigningKeyID {
		t.Fatal("published test public key does not match the test seed")
	}
	at := func(sec int64) *Verifier {
		ver := NewVerifier(pub)
		ver.Now = func() time.Time { return time.Unix(sec, 0) }
		return ver
	}

	t.Run("identity", func(t *testing.T) {
		spki, _ := base64.StdEncoding.DecodeString(v.Identity.SPKI)
		fp := FingerprintOf(spki)
		if hex.EncodeToString(fp[:]) != v.Identity.Fingerprint || EngineIDOf(fp) != v.Identity.EngineID {
			t.Fatal("fingerprint or engine_id does not match the vector")
		}
	})

	t.Run("entitlement", func(t *testing.T) {
		e, err := at(v.Entitlement.Now).VerifyEntitlement([]byte(v.Entitlement.Envelope))
		if err != nil {
			t.Fatal(err)
		}
		if e.Identity != v.Identity.Fingerprint || e.EngineID != v.Identity.EngineID || e.Kind != KindPaid {
			t.Fatalf("unexpected entitlement %+v", e)
		}
		if _, err := at(v.Entitlement.Now).VerifyEntitlement([]byte(v.Entitlement.EnvelopeFlipped)); !errors.Is(err, ErrBadSignature) {
			t.Fatalf("flipped entitlement: err = %v, want ErrBadSignature", err)
		}
		assertEveryFlipFails(t, at(v.Entitlement.Now), TypeEntitlement, []byte(v.Entitlement.Envelope))
	})

	t.Run("signed request", func(t *testing.T) {
		rv := v.SignedRequest
		build := func(h map[string]string) *http.Request {
			r, err := http.NewRequest(rv.Method, "https://"+rv.Audience+rv.PathQuery, strings.NewReader(rv.Body))
			if err != nil {
				t.Fatal(err)
			}
			for k, val := range h {
				r.Header.Set(k, val)
			}
			return r
		}
		ver := &RequestVerifier{Audience: rv.Audience, Now: func() time.Time { return time.Unix(rv.Now, 0) }}
		c, err := ver.Verify(t.Context(), build(rv.Headers), []byte(rv.Body))
		if err != nil {
			t.Fatal(err)
		}
		if c.FingerprintHex() != v.Identity.Fingerprint || c.EngineID != v.Identity.EngineID {
			t.Fatal("caller does not match the vector identity")
		}
		spki, _ := base64.StdEncoding.DecodeString(v.Identity.SPKI)
		ts, _ := parseTimestamp(rv.Headers[HeaderTimestamp])
		got := RequestString(rv.Audience, rv.Method, rv.PathQuery, []byte(rv.Body), ts, rv.Headers[HeaderNonce], FingerprintOf(spki))
		if string(got) != rv.StringToSign {
			t.Fatal("RequestString does not match string_to_sign")
		}
		if _, err := ver.Verify(t.Context(), build(rv.FlippedHeaders), []byte(rv.Body)); !errors.Is(err, ErrBadRequestSignature) {
			t.Fatalf("flipped signature: err = %v", err)
		}
		// Every byte of the signed string matters: body, path, method, audience.
		changed := []func(){
			func() { rv.Body += " " },
			func() { rv.PathQuery += "?x=1" },
			func() { rv.Method = http.MethodGet },
		}
		for i, change := range changed {
			saved := rv
			change()
			if _, err := ver.Verify(t.Context(), build(rv.Headers), []byte(rv.Body)); !errors.Is(err, ErrBadRequestSignature) {
				t.Errorf("change %d: err = %v, want ErrBadRequestSignature", i, err)
			}
			rv = saved
		}
		other := &RequestVerifier{Audience: "push.example.invalid", Now: ver.Now}
		if _, err := other.Verify(t.Context(), build(rv.Headers), []byte(rv.Body)); !errors.Is(err, ErrBadRequestSignature) {
			t.Errorf("other audience: err = %v, want ErrBadRequestSignature", err)
		}
	})
}

// assertEveryFlipFails changes each byte of the signed payload, the key id
// and the signature in turn and checks that none verifies.
func assertEveryFlipFails(t *testing.T, ver *Verifier, typ string, env []byte) {
	t.Helper()
	var e Envelope
	if err := json.Unmarshal(env, &e); err != nil {
		t.Fatal(err)
	}
	try := func(what string, i int, mod Envelope) {
		b, _ := json.Marshal(mod)
		var claims map[string]any
		if _, err := ver.Verify(typ, b, &claims); err == nil {
			t.Fatalf("%s byte %d flipped still verifies", what, i)
		}
	}
	for i := range e.Payload {
		mod := e
		mod.Payload = bytes.Clone(e.Payload)
		mod.Payload[i] ^= 0x01
		try("payload", i, mod)
	}
	for i := range e.Sig {
		mod := e
		mod.Sig = bytes.Clone(e.Sig)
		mod.Sig[i] ^= 0x01
		try("sig", i, mod)
	}
	for i := range e.KeyID {
		mod := e
		kid := []byte(e.KeyID)
		kid[i] ^= 0x01
		mod.KeyID = KeyID(kid)
		try("kid", i, mod)
	}
}

// TestTestOnlyKeyID: the constant services refuse is the kid of the seed in
// testdata, the one the configuration examples publish.
func TestTestOnlyKeyID(t *testing.T) {
	pub := readSigningKey(t).Public().(ed25519.PublicKey)
	if !IsTestOnlyKey(pub) || KeyIDOf(pub) != TestOnlyKeyID {
		t.Fatalf("test-only seed has kid %s, TestOnlyKeyID is %s", KeyIDOf(pub), TestOnlyKeyID)
	}
	other := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)).Public().(ed25519.PublicKey)
	if IsTestOnlyKey(other) {
		t.Fatal("another key taken for the test-only key")
	}
}
