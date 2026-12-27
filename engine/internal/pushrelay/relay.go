// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package pushrelay sends the engine's alerts to the devices registered
// with apns (iPhone, iPad) or fcm (Android) through KoeCode's push relay
// (docs/push.md): it keeps each device's token, keys
// and the relay's permit the device got for this engine, encrypts each
// alert to each device's keys (webpush, RFC 8291) and sends it with that
// permit, acting on each item's result as the contract says.
//
// The engine never asks the relay for a permit: the device does, and hands
// it over with its registration (device.register_push's relay_permit). A
// device without one gets nothing through the relay. The relay never sees
// content and keeps no list of devices; the engine keeps the permits,
// opaque, as they came. Nothing here logs a token, a key, a permit nor an
// alert's text.
package pushrelay

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/signedcall"
	"koecode.ai/engine/internal/webpush"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/signed"
)

// Defaults of Options, from the contract's «Results».
const (
	// DefaultRetryDelay is the first wait after a failed item, doubled at
	// each try.
	DefaultRetryDelay = 5 * time.Second
	// DefaultTries bounds the tries of a failed item.
	DefaultTries = 3
	// MaxRetryAfter is the longest retry_after the engine waits for: an
	// alert later than that no longer matters, and the item fails.
	MaxRetryAfter = time.Minute
	// maxItems is the relay's cap on the items of one send, from the one
	// source the relay and the apps read too.
	maxItems = signed.PushRelayMaxItems
	// maxJobs bounds the alerts being delivered at once.
	maxJobs = 16
	// httpTimeout bounds one call to the relay.
	httpTimeout = 30 * time.Second
	// maxToken is the relay's cap on a token, in bytes.
	maxToken = 4096
	// MaxPermit is the cap on a device's relay permit, in bytes.
	MaxPermit = 8192
)

// Reasons of a Result without deliveries.
const (
	ReasonNoDevices = "no_devices"
	ReasonClosed    = "closed"
	ReasonQueueFull = "queue_full"
	// ReasonAlreadySent: Post of an id already sent or being sent.
	ReasonAlreadySent = "already_sent"
	// ReasonNoID: Post without an id.
	ReasonNoID = "no_id"
)

// Errors of Register.
var (
	// ErrBadToken: not a token of its provider as the relay checks it.
	ErrBadToken = errors.New("pushrelay: the token is not 1 to 4096 bytes of hex digits (apns) or of [A-Za-z0-9_:-] (fcm)")
	// ErrBadKeys: missing keys, or not a P-256 point and a 16-byte secret.
	ErrBadKeys = errors.New("pushrelay: the keys are not a P-256 public key and a 16-byte auth secret")
	// ErrNoEnvironment: an apns registration without its environment.
	ErrNoEnvironment = errors.New("pushrelay: an apns token needs its environment")
	// ErrBadEnvironment: an environment that is not development or
	// production.
	ErrBadEnvironment = errors.New("pushrelay: the environment is not development or production")
	// ErrBadProvider: a provider the relay does not push to.
	ErrBadProvider = errors.New("pushrelay: the relay pushes only to apns and fcm")
	// ErrBadPermit: a relay permit that is not JSON text of at most
	// MaxPermit bytes.
	ErrBadPermit = errors.New("pushrelay: the relay permit is not JSON text of at most 8192 bytes")
)

// Options configure Open.
type Options struct {
	// Config is the relay: Compiled() in the engine, a fake one in tests.
	Config Config
	// Dir is the folder of the state file (created 0700).
	Dir string
	// Identity signs the requests.
	Identity signedcall.Identity
	// EngineID is the engine's id now (PushPayload.engine_id).
	EngineID func() string
	// HTTP sends the requests; a client with a 30 s timeout when nil.
	HTTP *http.Client
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// Logger receives what is lost; never a token, a key nor content.
	// Discarded when nil.
	Logger *slog.Logger
	// RetryDelay is the first wait after a failed item (0 is
	// DefaultRetryDelay); Tries bounds its tries (0 is DefaultTries).
	RetryDelay time.Duration
	Tries      int
}

// Relay is the engine's side of the push relay. It is safe for concurrent
// use.
type Relay struct {
	client     *client
	st         *jsonfile.File[state]
	engineID   func() string
	now        func() time.Time
	log        *slog.Logger
	retryDelay time.Duration
	tries      int

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	jobs   chan struct{}
	mu     sync.Mutex // guards closed and wg.Add
	closed bool

	// flightMu guards flight and orders Post, the end of a send and
	// Resolve, so an alert is never left up nor sent twice.
	flightMu sync.Mutex
	flight   map[string]*inFlight
}

// Open loads the registrations in o.Dir. A corrupt file is moved aside
// (and logged): its devices register again on their next connection.
func Open(o Options) (*Relay, error) {
	if !o.Config.Configured() {
		return nil, errors.New("pushrelay: no relay configured")
	}
	if o.Identity == nil || o.EngineID == nil {
		return nil, errors.New("pushrelay: identity and engine id are required")
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	log := o.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	st, recovered, err := openState(o.Dir, now)
	if err != nil {
		return nil, err
	}
	if recovered != "" {
		log.Warn("push relay: unreadable file moved aside; its devices register again", "path", recovered)
	}
	hc := o.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: httpTimeout}
	}
	r := &Relay{
		client: &client{sc: &signedcall.Client{
			Name: "push relay", Base: o.Config.BaseURL, Audience: o.Config.Audience,
			HTTP: hc, Identity: o.Identity, Wall: now, Log: log,
		}},
		st:         st,
		engineID:   o.EngineID,
		now:        now,
		log:        log,
		retryDelay: o.RetryDelay,
		tries:      o.Tries,
		jobs:       make(chan struct{}, maxJobs),
		flight:     map[string]*inFlight{},
	}
	if r.retryDelay <= 0 {
		r.retryDelay = DefaultRetryDelay
	}
	if r.tries <= 0 {
		r.tries = DefaultTries
	}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	return r, nil
}

// Close stops what is being sent and waits for it.
func (r *Relay) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.mu.Unlock()
	r.cancel()
	r.wg.Wait()
}

// Path is the state file.
func (r *Relay) Path() string { return r.st.Path() }

// background runs fn on its own goroutine until Close; false when closed.
func (r *Relay) background(fn func(ctx context.Context)) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.wg.Go(func() { fn(r.ctx) })
	return true
}

// --- Registrations ---

// Registration is what a device registers (device.register_push).
type Registration struct {
	// Provider is apns or fcm.
	Provider koewire.PushProvider
	// Environment is the APNs environment of an apns token; empty for fcm.
	Environment koewire.ApnsEnvironment
	Token       string
	P256dh      string
	Auth        string
	// Permit is the relay's permit the device got for this engine, its
	// JSON text as the relay gave it; empty when the device has none.
	Permit string
}

// ValidToken reports whether tok is a token of provider as the relay
// checks it: 1 to 4096 bytes of hex digits for apns (as the app gets it,
// hex-encoded), of [A-Za-z0-9_:-] for fcm.
func ValidToken(provider koewire.PushProvider, tok string) bool {
	if tok == "" || len(tok) > maxToken {
		return false
	}
	for i := range len(tok) {
		c := tok[i]
		hex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		switch provider {
		case koewire.PushProviderApns:
			if !hex {
				return false
			}
		case koewire.PushProviderFcm:
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' && c != ':' && c != '-' {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// destinationOf is the relay's platform and environment of reg, checked.
func destinationOf(reg Registration) (destination, error) {
	switch reg.Provider {
	case koewire.PushProviderFcm:
		return destination{Platform: platformFCM, Token: reg.Token}, nil
	case koewire.PushProviderApns:
		if reg.Environment == "" {
			return destination{}, ErrNoEnvironment
		}
		env, ok := signed.PushRelayAPNsEnvironment(string(reg.Environment))
		if !ok {
			return destination{}, ErrBadEnvironment
		}
		return destination{Platform: platformAPNs, Environment: env, Token: reg.Token}, nil
	}
	return destination{}, ErrBadProvider
}

// Register keeps deviceID's registration, replacing what it had, permit
// included: the device gives its permit with each registration, and one
// without a permit gets nothing through the relay. The engine never asks
// the relay for one.
func (r *Relay) Register(deviceID string, reg Registration) error {
	d, err := destinationOf(reg)
	if err != nil {
		return err
	}
	if !ValidToken(reg.Provider, reg.Token) {
		return ErrBadToken
	}
	if _, err := webpush.ParseKeys(reg.P256dh, reg.Auth); err != nil {
		return ErrBadKeys
	}
	if len(reg.Permit) > MaxPermit || (reg.Permit != "" && !json.Valid([]byte(reg.Permit))) {
		return ErrBadPermit
	}
	now := r.now()
	return r.st.Update(func(s *state) error {
		if s.Devices == nil {
			s.Devices = map[string]*registration{}
		}
		s.Devices[deviceID] = &registration{
			Platform: d.Platform, Environment: d.Environment, Token: reg.Token,
			P256dh: reg.P256dh, Auth: reg.Auth, Permit: []byte(reg.Permit), At: now.UnixMilli(),
		}
		return nil
	})
}

// Unregister deletes deviceID's registration when it is of provider (any
// when nil); had reports whether there was one.
func (r *Relay) Unregister(deviceID string, provider *koewire.PushProvider) (had bool, err error) {
	err = r.st.Update(func(s *state) error {
		cur := s.Devices[deviceID]
		if cur == nil || (provider != nil && cur.provider() != *provider) {
			return nil
		}
		had = true
		delete(s.Devices, deviceID)
		for i := range s.Sent {
			s.Sent[i].Devices = slices.DeleteFunc(s.Sent[i].Devices, func(d string) bool { return d == deviceID })
		}
		return nil
	})
	return had, err
}

// Forget deletes everything kept of a revoked or unpaired device.
func (r *Relay) Forget(deviceID string) error {
	_, err := r.Unregister(deviceID, nil)
	return err
}

// Devices are the devices registered, sorted.
func (r *Relay) Devices() []string {
	var out []string
	r.st.View(func(s *state) {
		for id := range s.Devices {
			out = append(out, id)
		}
	})
	slices.Sort(out)
	return out
}

// DeviceStatus is what alert.status shows of a device's registration:
// never its token, keys nor permit.
type DeviceStatus struct {
	Provider koewire.PushProvider
	// Environment is the APNs environment (apns); empty for fcm.
	Environment koewire.ApnsEnvironment
	// At is when the device registered last (Unix ms).
	At int64
	// Permit reports whether the device gave a relay permit the relay has
	// not refused.
	Permit bool
}

// Status is every registration, by device.
func (r *Relay) Status() map[string]DeviceStatus {
	out := map[string]DeviceStatus{}
	r.st.View(func(s *state) {
		for id, reg := range s.Devices {
			out[id] = DeviceStatus{Provider: reg.provider(), Environment: reg.environment(), At: reg.At, Permit: len(reg.Permit) > 0}
		}
	})
	return out
}

// registrationOf is a copy of deviceID's registration, nil without one.
func (r *Relay) registrationOf(deviceID string) *registration {
	var out *registration
	r.st.View(func(s *state) {
		if cur := s.Devices[deviceID]; cur != nil {
			c := *cur
			out = &c
		}
	})
	return out
}

// dropPermit forgets deviceID's permit if it is still stale: the device
// gets nothing through the relay until it registers a new one.
func (r *Relay) dropPermit(deviceID string, stale []byte) {
	r.update(func(s *state) {
		if cur := s.Devices[deviceID]; cur != nil && bytes.Equal(cur.Permit, stale) {
			cur.Permit = nil
		}
	})
	r.log.Info("push relay: the relay refused a device's permit; it waits for a new one from the device", "device", deviceID)
}

// dropDevice forgets deviceID's registration if it still has token: the
// provider will never take that token again (unregistered).
func (r *Relay) dropDevice(deviceID, token string) {
	r.update(func(s *state) {
		if cur := s.Devices[deviceID]; cur != nil && cur.Token == token {
			delete(s.Devices, deviceID)
		}
	})
	r.log.Info("push relay: the provider no longer knows a device's token; registration dropped", "device", deviceID)
}

func (r *Relay) update(fn func(*state)) {
	if err := r.st.Update(func(s *state) error { fn(s); return nil }); err != nil {
		r.log.Error("push relay: cannot save the registrations", "err", err)
	}
}

// --- Alerts ---

// Delivery is what became of an alert on one device.
type Delivery struct {
	DeviceID string
	// Result is the relay's result (ResultSent…), or why nothing was sent
	// to the device (ResultNoPermit: it gave the engine no relay permit;
	// ResultNotEntitled, ResultUnreachable).
	Result string
}

// Result is what became of an alert: one Delivery per device, or the
// reason none was attempted.
type Result struct {
	Deliveries []Delivery
	Reason     string
}

// Sent is the number of devices the relay pushed the alert to.
func (r Result) Sent() int {
	n := 0
	for _, d := range r.Deliveries {
		if d.Result == ResultSent {
			n++
		}
	}
	return n
}

// Pending is an alert being sent.
type Pending struct {
	done chan struct{}
	res  Result
}

// Wait waits for the alert's fate or ctx.
func (p *Pending) Wait(ctx context.Context) (Result, error) {
	select {
	case <-p.done:
		return p.res, nil
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

func finished(r Result) *Pending {
	p := &Pending{done: make(chan struct{}), res: r}
	close(p.done)
	return p
}

// inFlight is an alert being sent: withdrawn is set by a Resolve that came
// while it was, so the alert is withdrawn as soon as its send ends, and
// cleared by a Post of it that came after that Resolve.
type inFlight struct {
	withdrawn bool
}

// Post sends a, whose id is id, to every device registered, and returns at
// once (the source never waits). It is idempotent by id: an alert already
// sent (kept in the state file, so across restarts too) or being sent is
// not sent again (ReasonAlreadySent), whatever its content now.
func (r *Relay) Post(id string, a koewire.Alert) *Pending {
	if id == "" {
		return finished(Result{Reason: ReasonNoID})
	}
	a.ID = id
	return r.post(a, true)
}

// post sends a to every device registered; keep remembers it in Sent, so
// that it is sent once and can be withdrawn.
func (r *Relay) post(a koewire.Alert, keep bool) *Pending {
	r.flightMu.Lock()
	defer r.flightMu.Unlock()
	var targets []string
	known := false
	r.st.View(func(s *state) {
		known = s.sent(a.ID) >= 0
		for id := range s.Devices {
			targets = append(targets, id)
		}
	})
	if f := r.flight[a.ID]; keep && f != nil {
		// Posted again after a Resolve while its send goes on: in force
		// again, so it is kept once sent, not withdrawn.
		f.withdrawn = false
		return finished(Result{Reason: ReasonAlreadySent})
	}
	if keep && known {
		return finished(Result{Reason: ReasonAlreadySent})
	}
	if len(targets) == 0 {
		return finished(Result{Reason: ReasonNoDevices})
	}
	slices.Sort(targets)
	select {
	case r.jobs <- struct{}{}:
	default:
		r.log.Warn("push relay: too many alerts at once, alert dropped", "reason", string(a.Reason))
		return finished(Result{Reason: ReasonQueueFull})
	}
	p := &Pending{done: make(chan struct{})}
	if keep {
		r.flight[a.ID] = &inFlight{}
	}
	if !r.background(func(ctx context.Context) {
		defer func() { <-r.jobs }()
		p.res = r.deliver(ctx, a, targets, keep)
		close(p.done)
	}) {
		delete(r.flight, a.ID)
		<-r.jobs
		return finished(Result{Reason: ReasonClosed})
	}
	return p
}

// Test is the test alert to every device registered, and what became of
// it on each. It is never kept nor withdrawn.
func (r *Relay) Test(ctx context.Context, text, title koewire.Text) (Result, error) {
	a := koewire.Alert{
		ID: newAlertID(), Family: koewire.AlertFamilyInformsYou, Reason: koewire.AlertReasonTest,
		Title: title, Body: text, Since: r.now().UnixMilli(),
	}
	return r.post(a, false).Wait(ctx)
}

func (r *Relay) deliver(ctx context.Context, a koewire.Alert, targets []string, keep bool) Result {
	plain, err := fit(koewire.PushPayload{V: PlaintextVersion, EngineID: r.engineID(), Alert: a})
	var out []Delivery
	if err != nil {
		r.log.Error("push relay: alert not sent", "reason", string(a.Reason), "err", err)
		out = each(targets, ResultRejected)
	} else {
		out = r.push(ctx, kindAlert, plain, targets)
	}
	var sent []string
	for _, d := range out {
		if d.Result == ResultSent {
			sent = append(sent, d.DeviceID)
		}
	}
	r.log.Info("push relay: alert", "reason", string(a.Reason), "devices", len(out), "sent", len(sent))
	if keep {
		r.settle(a.ID, sent)
	}
	return Result{Deliveries: out}
}

// settle ends the flight of the alert id, sent to the devices sent: it is
// kept in Sent, or withdrawn from them at once when a Resolve came while it
// was being sent.
func (r *Relay) settle(id string, sent []string) {
	r.flightMu.Lock()
	defer r.flightMu.Unlock()
	f := r.flight[id]
	delete(r.flight, id)
	if f != nil && f.withdrawn && r.withdraw(id, sent) {
		return
	}
	now := r.now()
	r.update(func(s *state) {
		s.Sent = append(s.Sent, sentAlert{ID: id, Devices: sent, At: now.UnixMilli()})
		s.cap()
	})
}

// Resolve withdraws, in the background, the alert id from the devices it
// reached and that are still registered, and forgets it. An alert being
// sent is withdrawn as soon as its send ends, from the devices it reached.
func (r *Relay) Resolve(id string) {
	if id == "" {
		return
	}
	r.flightMu.Lock()
	defer r.flightMu.Unlock()
	if f := r.flight[id]; f != nil {
		f.withdrawn = true
		return
	}
	var gone *sentAlert
	r.update(func(s *state) {
		if i := s.sent(id); i >= 0 {
			a := s.Sent[i]
			gone = &a
			s.Sent = slices.Delete(s.Sent, i, i+1)
		}
	})
	if gone != nil && !r.withdraw(id, gone.Devices) {
		// Closed: kept, so the next start withdraws it.
		r.update(func(s *state) { s.Sent = append(s.Sent, *gone) })
	}
}

// SentIDs are the ids of the alerts sent and not withdrawn, sorted: what
// the engine withdraws on start when they are no longer in force.
func (r *Relay) SentIDs() []string {
	var out []string
	r.st.View(func(s *state) {
		for _, a := range s.Sent {
			out = append(out, a.ID)
		}
	})
	slices.Sort(out)
	return slices.Compact(out)
}

// withdraw sends, in the background, the PushResolved of id to devices
// that are still registered; false when the relay is closed and nothing
// could be sent.
func (r *Relay) withdraw(id string, devices []string) bool {
	devices = slices.DeleteFunc(slices.Clone(devices), func(d string) bool { return r.registrationOf(d) == nil })
	if len(devices) == 0 {
		return true
	}
	plain, err := json.Marshal(koewire.PushResolved{V: PlaintextVersion, ID: id, EngineID: r.engineID()})
	if err != nil {
		return true
	}
	return r.background(func(ctx context.Context) {
		out := r.push(ctx, kindResolved, plain, devices)
		r.log.Info("push relay: alert withdrawn", "devices", len(out), "sent", Result{Deliveries: out}.Sent())
	})
}

func each(devices []string, result string) []Delivery {
	out := make([]Delivery, len(devices))
	for i, d := range devices {
		out[i] = Delivery{DeviceID: d, Result: result}
	}
	return out
}

// item is one device's share of a send.
type item struct {
	idx       int
	device    string
	token     string
	permit    []byte
	payload   string
	tries     int
	notBefore time.Time
}

// push encrypts plain to each device's keys and sends it with the device's
// own permit, in sends of at most maxItems, acting on each result: sent,
// unregistered (the registration is dropped), invalid_permit (the permit is
// dropped until the device gives a new one, not retried), rejected (kept,
// not retried), failed (retried after retry_after or a doubling backoff, at
// most Tries times). A device without a permit gets nothing (no_permit).
func (r *Relay) push(ctx context.Context, kind string, plain []byte, devices []string) []Delivery {
	out := each(devices, "")
	var queue []*item
	for i, dev := range devices {
		reg := r.registrationOf(dev)
		switch {
		case reg == nil:
			// Unregistered, revoked or unpaired since the alert was posted.
			out[i].Result = ResultUnregistered
			continue
		case len(reg.Permit) == 0:
			out[i].Result = ResultNoPermit
			continue
		}
		keys, err := webpush.ParseKeys(reg.P256dh, reg.Auth)
		if err != nil {
			out[i].Result = ResultRejected
			continue
		}
		ct, err := webpush.Encrypt(keys, plain)
		if err != nil {
			out[i].Result = ResultRejected
			continue
		}
		queue = append(queue, &item{idx: i, device: dev, token: reg.Token, permit: reg.Permit, payload: base64.RawURLEncoding.EncodeToString(ct)})
	}
	for len(queue) > 0 {
		now := r.now()
		var ready, later []*item
		for _, it := range queue {
			if it.notBefore.After(now) {
				later = append(later, it)
			} else {
				ready = append(ready, it)
			}
		}
		if len(ready) == 0 {
			wake := later[0].notBefore
			for _, it := range later {
				if it.notBefore.Before(wake) {
					wake = it.notBefore
				}
			}
			t := time.NewTimer(wake.Sub(now))
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				for _, it := range later {
					out[it.idx].Result = ResultFailed
				}
				return out
			}
			continue
		}
		queue = later
		for batch := range slices.Chunk(ready, maxItems) {
			queue = append(queue, r.sendBatch(ctx, kind, batch, out)...)
		}
	}
	return out
}

// sendBatch sends one batch and settles its items in out; the items to
// try again come back.
func (r *Relay) sendBatch(ctx context.Context, kind string, batch []*item, out []Delivery) []*item {
	items := make([]sendItem, len(batch))
	for i, it := range batch {
		items[i] = sendItem{Permit: json.RawMessage(it.permit), Payload: it.payload}
	}
	results, err := r.client.send(ctx, kind, items)
	if err != nil {
		return r.batchFailed(err, batch, out)
	}
	var again []*item
	for i, res := range results {
		it := batch[i]
		switch res.Result {
		case ResultSent, ResultRejected:
			out[it.idx].Result = res.Result
		case ResultUnregistered:
			r.dropDevice(it.device, it.token)
			out[it.idx].Result = res.Result
		case ResultInvalidPermit:
			// Only the device can get a new one: no retry.
			r.dropPermit(it.device, it.permit)
			out[it.idx].Result = res.Result
		case ResultFailed:
			wait := time.Duration(res.RetryAfter) * time.Second
			if res.Retryable && r.retry(it, wait) {
				again = append(again, it)
				continue
			}
			out[it.idx].Result = res.Result
		default:
			// A result this engine does not know: not retried.
			out[it.idx].Result = ResultRejected
		}
	}
	return again
}

// batchFailed settles a batch whose send got no results: the relay does
// not admit the engine, was busy or out of reach (retried), or refused
// the request itself (a bug: not retried).
func (r *Relay) batchFailed(err error, batch []*item, out []Delivery) []*item {
	result, retry, wait := ResultFailed, false, time.Duration(0)
	if se, ok := errors.AsType[*signedcall.ServiceError](err); ok {
		switch {
		case se.Code == codeNotEntitled:
			result = ResultNotEntitled
		case se.Code == codeRateLimited || se.Status >= 500:
			retry, wait, result = true, se.RetryAfter, ResultUnreachable
		default:
			r.log.Error("push relay: the relay refused the request", "status", se.Status, "error", se.Code)
		}
	} else {
		retry, result = true, ResultUnreachable
	}
	var again []*item
	for _, it := range batch {
		if retry && r.retry(it, wait) {
			again = append(again, it)
			continue
		}
		out[it.idx].Result = result
	}
	return again
}

// retry counts a try of it and dates the next one: after wait when the
// relay gave one, else the doubling backoff. False when it is out of tries
// or the wait is longer than the alert matters.
func (r *Relay) retry(it *item, wait time.Duration) bool {
	it.tries++
	if it.tries >= r.tries || wait > MaxRetryAfter {
		return false
	}
	if wait <= 0 {
		wait = r.retryDelay << (it.tries - 1)
	}
	it.notBefore = r.now().Add(wait)
	return true
}
