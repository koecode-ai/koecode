// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package pushrelaytest is a fake KoeCode push relay
// (docs/push.md) for the tests of the engine's push:
// internal/pushrelay, the server and cmd/koecode share it.
//
// It serves POST /v1/register and POST /v1/send as a relay that gives
// permits only to phones answers an engine: it verifies each request's signature for its
// audience (with replay detection) and decodes strictly. A register signed
// by an engine is refused (403 not_entitled, missing), and counted: the
// permits are the phone's, which Permit issues as the relay issues them to
// a phone, signed with the fake's own Ed25519 key over the engine's
// identity, an installation and the destination. On a send it admits the
// caller (or refuses every engine, SetAdmitted), verifies each item's
// permit, that it names the caller and an installation, and pushes to the
// device the permit names. Its devices are the
// phones of the test (Phone): it decrypts each payload with the keys of the
// phone whose token the permit carries, as the app does, so a payload
// encrypted to another phone's keys fails the test.
//
// It defines the contract's wire on its own, not with the engine's types,
// so the tests check the engine against the contract. NewHandler serves the
// same relay without a test, for tools/pushrelaysim.
package pushrelaytest

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"koecode.ai/signed"
)

// Audience is the fake relay's audience.
const Audience = "push.test"

// The contract's limits the fake checks.
const (
	maxItems      = 20
	maxCiphertext = 2048
	maxToken      = 4096
	headerSize    = 86
)

// Result is a per-item result of a send.
type Result struct {
	Result     string `json:"result"`
	Retryable  bool   `json:"retryable,omitempty"`
	RetryAfter int64  `json:"retry_after,omitempty"`
}

// Push is a payload the relay pushed, decrypted by its phone.
type Push struct {
	// Platform and Environment are the permit's destination (apns: sandbox
	// or production; fcm: none).
	Platform    string
	Environment string
	Token       string
	// Kind is the send's kind: alert or resolved.
	Kind string
	// Plain is the payload opened with the phone's keys; nil for a token
	// of no phone of the test, which only AcceptAnyToken delivers.
	Plain []byte
	// Payload is the ciphertext as the engine sent it (unpadded base64url),
	// what the relay hands the device in `p`.
	Payload string
}

// Phone is a device of the test: its keys, as the app keeps them.
type Phone struct {
	Token string
	key   *ecdh.PrivateKey
	auth  []byte
}

// NewPhone is a phone with fresh keys and token.
func NewPhone(t testing.TB, token string) *Phone {
	t.Helper()
	p, err := MakePhone(token)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// MakePhone is NewPhone without a test.
func MakePhone(token string) (*Phone, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return &Phone{Token: token, key: key, auth: auth}, nil
}

// P256dh and Auth are the phone's keys as KoeWire's PushKeys carries them.
func (p *Phone) P256dh() string {
	return base64.RawURLEncoding.EncodeToString(p.key.PublicKey().Bytes())
}
func (p *Phone) Auth() string { return base64.RawURLEncoding.EncodeToString(p.auth) }

// Open is the phone's decryption of a payload (RFC 8291, aes128gcm),
// written apart from the engine's encrypter.
func (p *Phone) Open(msg []byte) ([]byte, error) {
	if len(msg) < headerSize+17 || msg[20] != 65 {
		return nil, errors.New("pushrelaytest: malformed payload")
	}
	salt, keyID := msg[:16], msg[21:headerSize]
	as, err := ecdh.P256().NewPublicKey(keyID)
	if err != nil {
		return nil, err
	}
	shared, err := p.key.ECDH(as)
	if err != nil {
		return nil, err
	}
	info := append(append([]byte("WebPush: info\x00"), p.key.PublicKey().Bytes()...), keyID...)
	ikm, _ := hkdf.Key(sha256.New, shared, p.auth, string(info), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	rec, err := gcm.Open(nil, nonce, msg[headerSize:], nil)
	if err != nil {
		return nil, err
	}
	end := bytes.LastIndexByte(rec, 0x02)
	if end < 0 || len(bytes.Trim(rec[end+1:], "\x00")) != 0 {
		return nil, errors.New("pushrelaytest: bad padding")
	}
	return rec[:end], nil
}

type requestError struct {
	status     int
	code       string
	retryAfter int64
}

// Server is the fake relay.
type Server struct {
	// errorf reports what fails the test (t.Errorf, or the tool's log).
	errorf func(format string, args ...any)
	srv    *httptest.Server
	signer *signed.Signer
	verify *signed.Verifier
	req    *signed.RequestVerifier

	mu         sync.Mutex
	refuse     bool
	acceptAny  bool
	phones     map[string]*Phone
	script     map[string][]Result
	failNext   []requestError
	holdSend   func()
	permitLife time.Duration
	engine     string
	registers  map[string]int
	pushes     []Push
	sends      int
}

// PermitClaims binds a simulated permit to an engine, installation and destination.
type PermitClaims struct {
	signed.Header
	Identity     string `json:"identity"`
	Installation string `json:"installation,omitempty"`
	Platform     string `json:"platform"`
	Environment  string `json:"environment,omitempty"`
	Token        string `json:"token"`
}

type registerRequest struct {
	Platform    string   `json:"platform"`
	Environment string   `json:"environment,omitempty"`
	Token       string   `json:"token"`
	Engines     []string `json:"engines,omitempty"`
}

type sendItem struct {
	Permit  json.RawMessage `json:"permit"`
	Payload string          `json:"payload"`
}

type sendRequest struct {
	Kind  string     `json:"kind"`
	Items []sendItem `json:"items"`
}

// New starts a fake relay that admits every engine whose request is
// signed.
func New(t testing.TB) *Server {
	t.Helper()
	s, err := NewHandler(t.Errorf)
	if err != nil {
		t.Fatal(err)
	}
	s.srv = httptest.NewServer(s.Handler())
	t.Cleanup(s.srv.Close)
	return s
}

// NewHandler is the fake relay without a server of its own (Handler
// serves it): errorf gets what a test would fail on.
func NewHandler(errorf func(format string, args ...any)) (*Server, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	s := &Server{
		errorf: errorf, signer: signed.NewSigner(priv),
		req:        &signed.RequestVerifier{Audience: Audience, Nonces: signed.NewMemoryNonces(10000)},
		phones:     map[string]*Phone{},
		script:     map[string][]Result{},
		registers:  map[string]int{},
		permitLife: 30 * 24 * time.Hour,
	}
	s.verify = signed.NewVerifier(s.signer.PublicKey())
	return s, nil
}

// Handler serves the relay's routes.
func (s *Server) Handler() http.Handler { return http.HandlerFunc(s.serve) }

// URL is the relay's base URL; Client the HTTP client that reaches it.
func (s *Server) URL() string          { return s.srv.URL }
func (s *Server) Client() *http.Client { return s.srv.Client() }

// AddPhone makes p reachable by its token.
func (s *Server) AddPhone(p *Phone) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phones[p.Token] = p
}

// AcceptAnyToken makes the relay deliver to any token, as the real one
// does, keeping the ciphertext of a token of no phone of the test without
// opening it: for a device whose keys live elsewhere (an app's tests).
func (s *Server) AcceptAnyToken() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acceptAny = true
}

// SetAdmitted makes the relay admit every engine (true, the default) or
// refuse every one with 403 not_entitled, as a relay that does not admit
// the engine answers.
func (s *Server) SetAdmitted(admitted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse = !admitted
}

// SetPermitLife changes the lifetime of the permits issued from now.
func (s *Server) SetPermitLife(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.permitLife = d
}

// Script makes the next items to token answer results, in order; then
// they are pushed.
func (s *Server) Script(token string, results ...Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.script[token] = append(s.script[token], results...)
}

// FailNext answers the next request with an error body (after its
// signature verifies).
func (s *Server) FailNext(status int, code string, retryAfter int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failNext = append(s.failNext, requestError{status, code, retryAfter})
}

// HoldSend calls fn before the next send is answered: a test changes the
// engine's state while an alert is in flight.
func (s *Server) HoldSend(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holdSend = fn
}

// EngineOf is the fingerprint the relay knows an engine by: the SHA-256 of
// its certificate's public key, in hex.
func EngineOf(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// Permit is the permit the relay gives a phone for the
// engine whose fingerprint is engine (EngineOf) and the destination
// (platform apns or fcm, environment sandbox or production for apns, the
// token): its JSON text, as the phone hands it to the engine.
func (s *Server) Permit(engine, platform, environment, token string) string {
	s.mu.Lock()
	life := s.permitLife
	s.mu.Unlock()
	now := time.Now()
	inst := sha256.Sum256([]byte("installation of " + token))
	permit, err := s.signer.Sign(signed.TypePushPermit, PermitClaims{
		Header:   signed.Header{Version: signed.Version, Type: signed.TypePushPermit, IssuedAt: now.Unix() - 1, ExpiresAt: now.Add(life).Unix()},
		Identity: engine, Installation: hex.EncodeToString(inst[:]), Platform: platform, Environment: environment, Token: token,
	})
	if err != nil {
		s.errorf("pushrelaytest: cannot sign a permit: %v", err)
	}
	return string(permit)
}

// SetEngine names the engine whose fingerprint (EngineOf) PhonePermit
// binds permits to, for tests that reach the engine only over KoeWire.
func (s *Server) SetEngine(engine string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.engine = engine
}

// PhonePermit is Permit for the engine named by SetEngine.
func (s *Server) PhonePermit(platform, environment, token string) string {
	s.mu.Lock()
	engine := s.engine
	s.mu.Unlock()
	return s.Permit(engine, platform, environment, token)
}

// Registered is the number of registers an engine signed for token, all
// refused.
func (s *Server) Registered(token string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.registers[token]
}

// Registrations are the registers engines signed, all tokens, all refused.
func (s *Server) Registrations() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.registers {
		n += c
	}
	return n
}

// Pushes are what reached the phones, in order.
func (s *Server) Pushes() []Push {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Push(nil), s.pushes...)
}

// Sends is the number of sends the relay admitted.
func (s *Server) Sends() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sends
}

func (s *Server) answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) fail(w http.ResponseWriter, e requestError) {
	body := map[string]any{"code": e.code, "message": "fake"}
	if e.retryAfter > 0 {
		body["retry_after"] = e.retryAfter
	}
	s.answer(w, e.status, map[string]any{"error": body})
}

// validDestination is the contract's rule for a registration: apns with
// an environment and a hex token, fcm without one and a token of
// [A-Za-z0-9_:-]; 1 to 4096 bytes either way.
func validDestination(platform, environment, tok string) bool {
	if tok == "" || len(tok) > maxToken {
		return false
	}
	switch platform {
	case "apns":
		if environment != "sandbox" && environment != "production" {
			return false
		}
		for _, c := range []byte(tok) {
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
				return false
			}
		}
	case "fcm":
		if environment != "" {
			return false
		}
		for _, c := range []byte(tok) {
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' && c != ':' && c != '-' {
				return false
			}
		}
	default:
		return false
	}
	return true
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path == "/v1/send" {
		s.mu.Lock()
		hold := s.holdSend
		s.holdSend = nil
		s.mu.Unlock()
		if hold != nil {
			hold()
		}
	}
	caller, err := s.req.Verify(r.Context(), r, body)
	if errors.Is(err, signed.ErrReplayed) {
		s.fail(w, requestError{status: 401, code: "replayed"})
		return
	}
	if err != nil {
		s.fail(w, requestError{status: 401, code: "bad_signature"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.failNext) > 0 {
		e := s.failNext[0]
		s.failNext = s.failNext[1:]
		s.fail(w, e)
		return
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	switch r.URL.Path {
	case "/v1/register":
		// Only a phone gets permits: a register an engine signs is
		// refused, not retryable.
		var req registerRequest
		if dec.Decode(&req) != nil || !validDestination(req.Platform, req.Environment, req.Token) {
			s.fail(w, requestError{status: 400, code: "bad_request"})
			return
		}
		s.registers[req.Token]++
		s.answer(w, 403, map[string]any{"error": map[string]any{"code": "not_entitled", "message": "fake", "reason": "missing"}})
	case "/v1/send":
		var req sendRequest
		if dec.Decode(&req) != nil || (req.Kind != "alert" && req.Kind != "resolved") || len(req.Items) == 0 || len(req.Items) > maxItems {
			s.fail(w, requestError{status: 400, code: "bad_request"})
			return
		}
		if s.refuse {
			s.fail(w, requestError{status: 403, code: "not_entitled"})
			return
		}
		s.sends++
		results := make([]Result, len(req.Items))
		for i, it := range req.Items {
			results[i] = s.item(caller, req.Kind, it)
		}
		s.answer(w, 200, map[string]any{"results": results})
	default:
		s.fail(w, requestError{status: 404, code: "not_found"})
	}
}

// item is one item of a send: the permit must verify, name the caller and
// an installation;
// then the scripted result, and a push to the permit's token when sent.
func (s *Server) item(caller signed.Caller, kind string, it sendItem) Result {
	var claims PermitClaims
	if _, err := s.verify.Verify(signed.TypePushPermit, it.Permit, &claims); err != nil || claims.Identity != caller.FingerprintHex() || claims.Installation == "" {
		return Result{Result: "invalid_permit"}
	}
	ct, err := base64.RawURLEncoding.DecodeString(it.Payload)
	if err != nil || len(ct) > maxCiphertext || len(ct) < headerSize+17 {
		return Result{Result: "rejected"}
	}
	if q := s.script[claims.Token]; len(q) > 0 {
		s.script[claims.Token] = q[1:]
		if q[0].Result != "sent" {
			return q[0]
		}
	}
	push := Push{Platform: claims.Platform, Environment: claims.Environment, Token: claims.Token, Kind: kind, Payload: it.Payload}
	ph := s.phones[claims.Token]
	switch {
	case ph != nil:
		plain, err := ph.Open(ct)
		if err != nil {
			s.errorf("pushrelaytest: the push for %s does not open with its own keys: %v", claims.Token, err)
		}
		push.Plain = plain
	case !s.acceptAny:
		return Result{Result: "unregistered"}
	}
	s.pushes = append(s.pushes, push)
	return Result{Result: "sent"}
}
