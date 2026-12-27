// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/engine/internal/wire/koewire"
)

// harness is an engine's relay over a fake relay.
type harness struct {
	t     *testing.T
	fake  *pushrelaytest.Server
	relay *Relay
	id    *identity.Identity
	mu    sync.Mutex
	logs  bytes.Buffer
	dir   string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	id, err := identity.New("test")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, fake: pushrelaytest.New(t), id: id, dir: t.TempDir()}
	h.open()
	return h
}

func (h *harness) open() {
	h.t.Helper()
	r, err := Open(Options{
		Config:     Config{BaseURL: h.fake.URL(), Audience: pushrelaytest.Audience},
		Dir:        h.dir,
		Identity:   h.id,
		EngineID:   h.id.EngineID,
		HTTP:       h.fake.Client(),
		Logger:     slog.New(slog.NewTextHandler(syncWriter{h}, nil)),
		RetryDelay: 10 * time.Millisecond,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	h.relay = r
	h.t.Cleanup(r.Close)
}

type syncWriter struct{ h *harness }

func (w syncWriter) Write(p []byte) (int, error) {
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	return w.h.logs.Write(p)
}

// regOf is p's registration as an Android app sends it (fcm), without a
// relay permit: an older app, or one the relay gave none (with adds one).
func regOf(p *pushrelaytest.Phone) Registration {
	return Registration{Provider: koewire.PushProviderFcm, Token: p.Token, P256dh: p.P256dh(), Auth: p.Auth()}
}

// apnsRegOf is p's registration as an iPhone app sends it, in env,
// without a relay permit.
func apnsRegOf(p *pushrelaytest.Phone, env koewire.ApnsEnvironment) Registration {
	return Registration{Provider: koewire.PushProviderApns, Environment: env, Token: p.Token, P256dh: p.P256dh(), Auth: p.Auth()}
}

// with is reg with the permit the relay gave the phone for this engine and
// reg's destination, as the app hands it over.
func (h *harness) with(reg Registration) Registration {
	h.t.Helper()
	d, err := destinationOf(reg)
	if err != nil {
		h.t.Fatal(err)
	}
	_, cert := h.id.Current()
	reg.Permit = h.fake.Permit(pushrelaytest.EngineOf(cert), d.Platform, d.Environment, d.Token)
	return reg
}

// phone registers a new phone of token as device, with its permit.
func (h *harness) phone(device, token string) *pushrelaytest.Phone {
	h.t.Helper()
	p := pushrelaytest.NewPhone(h.t, token)
	h.fake.AddPhone(p)
	if err := h.relay.Register(device, h.with(regOf(p))); err != nil {
		h.t.Fatal(err)
	}
	return p
}

// settle waits for what Resolve started (nothing else adds to the group
// while a test waits).
func (h *harness) settle() { h.relay.wg.Wait() }

// post sends a with its own id, and waits for its fate.
func (h *harness) post(a koewire.Alert) Result {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := h.relay.Post(a.ID, a).Wait(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	return res
}

func (h *harness) logText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.logs.String()
}

func results(r Result) map[string]string {
	out := map[string]string{}
	for _, d := range r.Deliveries {
		out[d.DeviceID] = d.Result
	}
	return out
}

func res(results ...string) []pushrelaytest.Result {
	out := make([]pushrelaytest.Result, len(results))
	for i, r := range results {
		out[i] = pushrelaytest.Result{Result: r, Retryable: r == ResultFailed}
	}
	return out
}

func decode[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("plaintext %s: %v", b, err)
	}
	return v
}

// escalationAlert is an escalation's alert of id; a new id when empty.
func escalationAlert(id string) koewire.Alert {
	if id == "" {
		id = newAlertID()
	}
	decision := "d1"
	return koewire.Alert{
		ID: id, Family: koewire.AlertFamilyEscalation, Reason: koewire.AlertReasonEscalation,
		Title: koewire.Text{Code: "push_title", Text: "Koe", Args: map[string]any{"title": "Koe"}},
		Body:  koewire.Text{Code: "alert_escalation", Text: "Decision"}, Since: 1, DecisionID: &decision,
	}
}
