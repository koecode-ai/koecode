// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command appsim serves the app tests and screenshots on loopback.
// Run from daemon so the public test seed stays in one place.
package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/signed"
	"koecode.ai/signed/billingapi"
)

type object = map[string]any

type account struct {
	email, state string
	devices      []object
}

type simulator struct {
	sync.Mutex
	signer                  *signed.Signer
	verifier                signed.RequestVerifier
	accounts                map[string]*account
	codes                   map[string]string
	pending                 map[string]object
	sequence, registrations int
	busy                    bool
}

func main() {
	ready := flag.String("ready", "", "write connection details here")
	flag.Parse()
	raw, err := os.ReadFile("../assets/signed/testdata/test-only-signing-key.seed")
	if err != nil {
		log.Fatal(err)
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		log.Fatal(err)
	}
	signer := signed.NewSigner(ed25519.NewKeyFromSeed(seed))
	if signer.KeyID() != signed.TestOnlyKeyID {
		log.Fatal("expected public test key")
	}
	s := &simulator{
		signer:   signer,
		verifier: signed.RequestVerifier{Audience: "apps.test", Nonces: signed.NewMemoryNonces(0)},
		accounts: map[string]*account{},
		codes:    map[string]string{},
		pending:  map[string]object{},
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	data, err := json.Marshal(object{
		"base_url":      "http://" + l.Addr().String(),
		"audience":      s.verifier.Audience,
		"push_audience": pushrelaytest.Audience,
		"keys":          []billingapi.PublishedKey{{KeyID: string(signer.KeyID()), PublicKey: signed.FormatPublicKey(signer.PublicKey())}},
	})
	if err != nil {
		log.Fatal(err)
	}
	if err = os.WriteFile(*ready+".tmp", data, 0600); err != nil {
		log.Fatal(err)
	}
	if err = os.Rename(*ready+".tmp", *ready); err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.Serve(l, s))
}

func (s *simulator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	reply := func(v any) {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			log.Print(err)
		}
	}
	fail := func(status int, code string, fields object) {
		if fields == nil {
			fields = object{}
		}
		fields["code"], fields["message"] = code, code
		w.WriteHeader(status)
		reply(object{"error": fields})
	}
	var in struct {
		Email, Platform, Label, Code, Status, Token, Environment string
		ID                                                       string `json:"account_id"`
		Replace                                                  string `json:"replace_device_id"`
		Remove                                                   string `json:"device_id"`
		Entitlement                                              json.RawMessage
		Engines                                                  []string
	}
	body, err := io.ReadAll(r.Body)
	if r.Method != "POST" || err != nil || len(body) > 0 && json.Unmarshal(body, &in) != nil {
		fail(400, "bad_request", nil)
		return
	}
	s.Lock()
	defer s.Unlock()
	path := r.URL.Path
	if strings.HasPrefix(path, "/_local/") {
		switch path {
		case "/_local/checkout", "/_local/checkout/complete":
			a := s.account(in.Email)
			a.state = "active"
			if path == "/_local/checkout/complete" {
				a.state = "trialing"
			}
			reply(object{"account_id": a.email})
		case "/_local/subscription":
			a := s.accounts[in.ID]
			if a == nil {
				fail(404, "not_found", nil)
				return
			}
			a.state = in.Status
			reply(object{})
		case "/_local/email/last":
			reply(object{"code": s.codes[in.Email]})
		case "/_local/calls":
			reply(object{"register": s.registrations})
		case "/_local/busy":
			s.busy = true
			reply(object{})
		default:
			fail(404, "not_found", nil)
		}
		return
	}
	now := time.Now()
	verifier := s.verifier
	if path == "/v1/register" {
		verifier.Audience = pushrelaytest.Audience
	}
	caller, err := verifier.Verify(r.Context(), r, body)
	if err != nil {
		var skew *signed.SkewError
		if errors.As(err, &skew) {
			fail(401, "clock_skew", object{"server_time": now.Unix()})
		} else {
			fail(401, "bad_signature", nil)
		}
		return
	}
	id := caller.FingerprintHex()
	switch path {
	case "/v1/register":
		s.registrations++
		if s.busy {
			w.Header().Set("Retry-After", "30")
			fail(429, "rate_limited", object{"retry_after": 30})
			return
		}
		proof, err := signed.NewVerifier(s.signer.PublicKey()).VerifyEntitlement(in.Entitlement)
		if err != nil || proof.Pro(caller, signed.FeaturePush) != nil {
			reason := "not_bound"
			if len(in.Entitlement) == 0 {
				reason = "missing"
			} else if err != nil {
				reason = "invalid"
			}
			fail(403, "not_entitled", object{"reason": reason})
			return
		}
		var permits []object
		h := header(signed.TypePushPermit, now)
		h.ExpiresAt = proof.ExpiresAt
		for _, engine := range in.Engines {
			permit := s.sign(h, pushrelaytest.PermitClaims{
				Header: h, Identity: engine, Installation: id,
				Platform: in.Platform, Environment: in.Environment, Token: in.Token,
			})
			permits = append(permits, object{"engine": engine, "permit": permit, "expires_at": h.ExpiresAt})
		}
		reply(object{"permits": permits})
		return
	case "/v1/app/login/start":
		s.sequence++
		s.codes[in.Email] = fmt.Sprintf("%06d", s.sequence%1_000_000)
		s.pending[id] = object{"code": s.codes[in.Email], "id": id, "platform": in.Platform, "label": in.Label, "last_active": now.Unix(), "email": in.Email}
		reply(billingapi.LoginStart{ExpiresAt: now.Unix() + 600})
		return
	case "/v1/app/login/finish":
		d := s.pending[id]
		email, _ := d["email"].(string)
		if email == "" || in.Code == "" || in.Code != d["code"] || in.Email != "" && in.Email != email {
			fail(400, "code_wrong_or_expired", nil)
			return
		}
		a := s.account(email)
		a.remove(in.Replace)
		a.remove(id)
		if len(a.devices) == 5 {
			fail(409, "installation_limit", object{"limit": 5, "devices": a.devices})
			return
		}
		delete(s.pending, id)
		delete(d, "email")
		delete(d, "code")
		a.devices = append(a.devices, d)
		reply(object{"account": s.answer(a, caller, now)})
		return
	}
	a, device := s.installation(id)
	if a == nil {
		fail(401, "not_signed_in", nil)
		return
	}
	switch path {
	case "/v1/app/account":
		reply(s.answer(a, caller, now))
	case "/v1/app/devices/remove":
		a.remove(in.Remove)
		w.WriteHeader(204)
	case "/v1/app/logout":
		a.remove(id)
		w.WriteHeader(204)
	case "/v1/app/logout/all":
		a.devices = nil
		w.WriteHeader(204)
	case "/v1/app/prices":
		reply(json.RawMessage(`{"country":"ES","options":[{"currency":"eur","tax":"inclusive","plans":[{"key":"monthly","interval":"month","amount":399},{"key":"yearly","interval":"year","amount":3499}]}]}`))
	case "/v1/app/checkout":
		if a.pro() {
			fail(409, "already_entitled", nil)
			return
		}
		reply(object{"url": "https://checkout.stripe.com/c/pay/cs_test_fixture", "expires_at": now.Unix() + 1800})
	case "/v1/app/portal":
		if device["platform"] == "android" {
			fail(403, "not_offered", nil)
			return
		}
		reply(billingapi.Portal{URL: "https://billing.stripe.com/p/session/test_fixture"})
	default:
		fail(404, "not_found", nil)
	}
}

func (s *simulator) installation(id string) (*account, object) {
	for _, a := range s.accounts {
		for _, d := range a.devices {
			if d["id"] == id {
				return a, d
			}
		}
	}
	return nil, nil
}

func (s *simulator) account(email string) *account {
	if s.accounts[email] == nil {
		s.accounts[email] = &account{email: email, state: "never"}
	}
	return s.accounts[email]
}

func (a *account) remove(id string) {
	for i, d := range a.devices {
		if d["id"] == id {
			a.devices = append(a.devices[:i], a.devices[i+1:]...)
			return
		}
	}
}

func (a *account) pro() bool { return a.state == "active" || a.state == "trialing" }

func header(typ string, now time.Time) signed.Header {
	return signed.Header{Version: signed.Version, Type: typ, IssuedAt: now.Unix(), ExpiresAt: now.Add(72 * time.Hour).Unix()}
}

func (s *simulator) sign(h signed.Header, v any) json.RawMessage {
	b, err := s.signer.Sign(h.Type, v)
	if err != nil {
		panic(err)
	}
	return b
}

func (s *simulator) answer(a *account, c signed.Caller, now time.Time) object {
	id := c.FingerprintHex()
	for _, d := range a.devices {
		d["this"] = d["id"] == id
	}
	out := object{
		"email": a.email, "server_time": now.Unix(), "devices": a.devices,
		"pro": a.pro(), "subscription_state": a.state, "trial_available": a.state == "never",
		"renews_at": nil, "ends_at": nil,
	}
	if a.pro() {
		h := header(signed.TypeEntitlement, now)
		out["proof"] = s.sign(h, signed.Entitlement{
			Header: h, Identity: id, EngineID: signed.EngineIDOf(c.Fingerprint),
			Kind: signed.KindPaid, Features: []string{signed.FeatureMultiEngine, signed.FeaturePush},
		})
		out["renews_at"] = now.Unix() + 14*86400
		if a.state == "trialing" {
			out["trial_ends_at"] = out["renews_at"]
		}
	} else if a.state == "canceled" {
		out["subscription_state"] = "ended"
		out["ended_at"] = now.Unix() - 86400
	}
	return out
}
