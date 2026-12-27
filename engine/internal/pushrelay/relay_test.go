// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestRegisterThenSendToEachDevicesOwnKeys(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	h.phone("dev-b", "token-b")
	a := escalationAlert("alert-1")
	a.Reply = &koewire.AlertReply{Kind: koewire.AlertReplyKindAction}
	res := h.post(a)
	if got := results(res); got["dev-a"] != ResultSent || got["dev-b"] != ResultSent {
		t.Fatalf("results %v", got)
	}
	pushes := h.fake.Pushes()
	if len(pushes) != 2 {
		t.Fatalf("%d pushes", len(pushes))
	}
	want, _ := json.Marshal(a)
	for _, p := range pushes {
		if p.Kind != kindAlert {
			t.Fatalf("kind %q", p.Kind)
		}
		// Version 2: the engine and the alert as the connection carries it,
		// with the same id on every device.
		pl := decode[koewire.PushPayload](t, p.Plain)
		got, _ := json.Marshal(pl.Alert)
		if pl.V != 2 || pl.EngineID != h.id.EngineID() || string(got) != string(want) {
			t.Fatalf("plaintext %s", p.Plain)
		}
	}
	if again := h.post(escalationAlert("alert-2")); again.Sent() != 2 {
		t.Fatalf("second alert %v", results(again))
	}
	if p := h.fake.Pushes(); decode[koewire.PushPayload](t, p[2].Plain).Alert.ID != "alert-2" {
		t.Fatal("the second alert does not carry its own id")
	}
	// The permits are the devices': the engine never registers itself.
	if n := h.fake.Registrations(); n != 0 {
		t.Fatalf("the engine called /v1/register %d times", n)
	}
}

func TestEachRegistrationReplacesThePermit(t *testing.T) {
	h := newHarness(t)
	p := h.phone("dev-a", "token-a")
	// New keys (a restored install) with the permit: the alert opens with
	// the new keys (the fake fails the test otherwise).
	fresh := pushrelaytest.NewPhone(t, "token-a")
	h.fake.AddPhone(fresh)
	if err := h.relay.Register("dev-a", h.with(regOf(fresh))); err != nil {
		t.Fatal(err)
	}
	if res := h.post(escalationAlert("")); res.Sent() != 1 {
		t.Fatalf("results %v", results(res))
	}
	// A restart keeps the permit.
	h.relay.Close()
	h.open()
	if res := h.post(escalationAlert("")); res.Sent() != 1 {
		t.Fatalf("after a restart: %v", results(res))
	}
	// The device registers again without a permit: it has none now.
	if err := h.relay.Register("dev-a", regOf(p)); err != nil {
		t.Fatal(err)
	}
	if got := results(h.post(escalationAlert(""))); got["dev-a"] != ResultNoPermit {
		t.Fatalf("results %v", got)
	}
}

func TestADeviceWithAPermitGetsTheAlert(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	if got := results(h.post(escalationAlert(""))); got["dev-a"] != ResultSent {
		t.Fatalf("results %v", got)
	}
	if ps := h.fake.Pushes(); len(ps) != 1 || ps[0].Token != "token-a" {
		t.Fatalf("pushes %+v", ps)
	}
}

func TestADeviceWithoutAPermitGetsNothingAndNothingLoops(t *testing.T) {
	h := newHarness(t)
	// An older app: no relay_permit. The registration is kept, as the
	// device's alerts over its connection need nothing of it.
	old := pushrelaytest.NewPhone(t, "token-old")
	h.fake.AddPhone(old)
	if err := h.relay.Register("dev-old", regOf(old)); err != nil {
		t.Fatal(err)
	}
	h.phone("dev-new", "token-new")
	for range 3 {
		got := results(h.post(escalationAlert("")))
		if got["dev-old"] != ResultNoPermit || got["dev-new"] != ResultSent {
			t.Fatalf("results %v", got)
		}
	}
	h.settle()
	// No call for the device without a permit: one send per alert, and no
	// register ever.
	if n := h.fake.Registrations(); n != 0 {
		t.Fatalf("the engine called /v1/register %d times", n)
	}
	if n := h.fake.Sends(); n != 3 {
		t.Fatalf("%d sends for 3 alerts", n)
	}
	for _, p := range h.fake.Pushes() {
		if p.Token == "token-old" {
			t.Fatal("a device without a permit got a push")
		}
	}
	if !slices.Contains(h.relay.Devices(), "dev-old") {
		t.Fatal("the registration without a permit was not kept")
	}
	// Only devices without a permit: no send at all.
	if err := h.relay.Forget("dev-new"); err != nil {
		t.Fatal(err)
	}
	if got := results(h.post(escalationAlert(""))); got["dev-old"] != ResultNoPermit || h.fake.Sends() != 3 {
		t.Fatalf("results %v, %d sends", got, h.fake.Sends())
	}
}

func TestInvalidPermitIsDroppedAndNotRetried(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	h.fake.Script("token-a", res(ResultInvalidPermit)...)
	if got := results(h.post(escalationAlert(""))); got["dev-a"] != ResultInvalidPermit {
		t.Fatalf("results %v", got)
	}
	if reg := h.relay.registrationOf("dev-a"); reg == nil || len(reg.Permit) != 0 {
		t.Fatal("a refused permit was kept, or the device dropped")
	}
	if h.relay.Status()["dev-a"].Permit {
		t.Fatal("the status still shows the refused permit")
	}
	if n, r := h.fake.Sends(), h.fake.Registrations(); n != 1 || r != 0 {
		t.Fatalf("%d sends and %d registers after a refused permit", n, r)
	}
	if strings.Contains(h.logText(), "level=ERROR") {
		t.Fatalf("a refused permit logged as the engine's error:\n%s", h.logText())
	}
	// It waits for the device: nothing is sent to it meanwhile.
	if got := results(h.post(escalationAlert(""))); got["dev-a"] != ResultNoPermit || h.fake.Sends() != 1 {
		t.Fatalf("results %v, %d sends", got, h.fake.Sends())
	}
	// The device gives a new one: it is pushed again.
	p := pushrelaytest.NewPhone(t, "token-a")
	h.fake.AddPhone(p)
	if err := h.relay.Register("dev-a", h.with(regOf(p))); err != nil {
		t.Fatal(err)
	}
	if got := results(h.post(escalationAlert(""))); got["dev-a"] != ResultSent {
		t.Fatalf("results %v", got)
	}
}

func TestTheRelayRefusesTheEngine(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	// The relay stops admitting the engine (403 not_entitled): no retry,
	// the device and its permit stay.
	h.fake.SetAdmitted(false)
	res := h.post(escalationAlert(""))
	if got := results(res); got["dev-a"] != ResultNotEntitled {
		t.Fatalf("results %v", got)
	}
	if len(h.relay.Devices()) != 1 || !h.relay.Status()["dev-a"].Permit {
		t.Fatal("a refusal dropped the device or its permit")
	}
	if n := h.fake.Sends(); n != 0 {
		t.Fatalf("%d sends admitted", n)
	}
}

func TestEveryDeviceGetsEveryAlert(t *testing.T) {
	h := newHarness(t)
	// Nothing filters by device: the engine's switches decide what sounds,
	// for every device alike.
	h.phone("dev-q", "token-q")
	h.phone("dev-all", "token-all")
	h.settle()
	for _, c := range []struct {
		family koewire.AlertFamily
		reason koewire.AlertReason
	}{
		{koewire.AlertFamilyEscalation, koewire.AlertReasonEscalation},
		{koewire.AlertFamilyNeedsYou, koewire.AlertReasonPermission},
		{koewire.AlertFamilyNeedsYou, koewire.AlertReasonPlanNeedsYou},
		{koewire.AlertFamilyInformsYou, koewire.AlertReasonTurnEnded},
		{koewire.AlertFamilyInformsYou, koewire.AlertReasonPlanFinished},
		{koewire.AlertFamilyInformsYou, koewire.AlertReasonKoeMessage},
	} {
		a := escalationAlert("")
		a.Family, a.Reason = c.family, c.reason
		got := results(h.post(a))
		if got["dev-q"] != ResultSent || got["dev-all"] != ResultSent {
			t.Errorf("%s/%s: %v", c.family, c.reason, got)
		}
	}
}

func TestPostIsIdempotentByID(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	h.phone("dev-b", "token-b")
	h.settle()
	if res := h.post(escalationAlert("alert-1")); res.Sent() != 2 {
		t.Fatalf("results %v", results(res))
	}
	// A repeated reconciliation sends nothing, whatever the content now.
	again := escalationAlert("alert-1")
	again.Body.Text = "changed"
	if res := h.post(again); res.Reason != ReasonAlreadySent || len(res.Deliveries) != 0 {
		t.Fatalf("second post %+v", res)
	}
	// Nor does a restart: Sent is in the state file.
	h.relay.Close()
	h.open()
	if res := h.post(escalationAlert("alert-1")); res.Reason != ReasonAlreadySent {
		t.Fatalf("after a restart %+v", res)
	}
	if n := len(h.fake.Pushes()); n != 2 {
		t.Fatalf("%d pushes, want 2", n)
	}
	if res := h.post(koewire.Alert{}); res.Reason != ReasonNoID {
		t.Fatalf("no id: %+v", res)
	}
	// The ids sent are read for the start; the test alert is never kept.
	if _, err := h.relay.Test(t.Context(), koewire.Text{Code: "x", Text: "test"}, koewire.Text{Code: "push_title", Text: "KoeCode"}); err != nil {
		t.Fatal(err)
	}
	if got := h.relay.SentIDs(); !slices.Equal(got, []string{"alert-1"}) {
		t.Fatalf("sent ids %v", got)
	}
	// No pruning by age: an alert sent a month ago is still withdrawable.
	if err := h.relay.st.Update(func(s *state) error { s.Sent[0].At = 0; return nil }); err != nil {
		t.Fatal(err)
	}
	h.post(escalationAlert("alert-2"))
	if got := h.relay.SentIDs(); !slices.Equal(got, []string{"alert-1", "alert-2"}) {
		t.Fatalf("sent ids %v", got)
	}
	h.relay.Resolve("alert-1")
	h.settle()
	if got := h.relay.SentIDs(); !slices.Equal(got, []string{"alert-2"}) {
		t.Fatalf("sent ids after resolve %v", got)
	}
}

func TestResolveWhileTheAlertIsInFlight(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	h.phone("dev-b", "token-b")
	h.settle()
	h.fake.Script("token-b", res(ResultRejected)...)
	var dup Result
	// The relay answers slowly: meanwhile the event is resolved, and a
	// repeated reconciliation posts it again.
	h.fake.HoldSend(func() {
		dup = finishedResult(t, h.relay.Post("alert-1", escalationAlert("alert-1")))
		h.relay.Resolve("alert-1")
	})
	if res := h.post(escalationAlert("alert-1")); res.Sent() != 1 {
		t.Fatalf("results %v", results(res))
	}
	h.settle()
	if dup.Reason != ReasonAlreadySent {
		t.Fatalf("a post in flight sent again: %+v", dup)
	}
	// The withdrawal went as soon as the send ended, to the device reached.
	pushes := h.fake.Pushes()
	if len(pushes) != 2 || pushes[1].Kind != kindResolved || pushes[1].Token != "token-a" {
		t.Fatalf("pushes %+v", pushes)
	}
	if r := decode[koewire.PushResolved](t, pushes[1].Plain); r.V != 2 || r.ID != "alert-1" {
		t.Fatalf("resolved %s", pushes[1].Plain)
	}
	if got := h.relay.SentIDs(); len(got) != 0 {
		t.Fatalf("a withdrawn alert kept: %v", got)
	}
}

// An alert resolved and posted again while its send goes on (a switch
// turned off and on, a route user→Koe→user) is in force: it is kept once
// sent, and no withdrawal goes to the phones.
func TestPostAgainAfterAResolveInFlight(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	h.settle()
	var again Result
	h.fake.HoldSend(func() {
		h.relay.Resolve("alert-1")
		again = finishedResult(t, h.relay.Post("alert-1", escalationAlert("alert-1")))
	})
	if res := h.post(escalationAlert("alert-1")); res.Sent() != 1 {
		t.Fatalf("results %v", results(res))
	}
	h.settle()
	if again.Reason != ReasonAlreadySent {
		t.Fatalf("a post in flight sent again: %+v", again)
	}
	if pushes := h.fake.Pushes(); len(pushes) != 1 || pushes[0].Kind != kindAlert {
		t.Fatalf("pushes %+v", pushes)
	}
	if got := h.relay.SentIDs(); !slices.Equal(got, []string{"alert-1"}) {
		t.Fatalf("sent ids %v", got)
	}
	// Resolved later, it is withdrawn from the phone it reached.
	h.relay.Resolve("alert-1")
	h.settle()
	if pushes := h.fake.Pushes(); len(pushes) != 2 || pushes[1].Kind != kindResolved || pushes[1].Token != "token-a" {
		t.Fatalf("pushes %+v", pushes)
	}
}

func TestResolveOnAClosedRelayIsKeptForTheStart(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	h.settle()
	h.post(escalationAlert("alert-1"))
	h.relay.Close()
	h.relay.Resolve("alert-1")
	h.open()
	if got := h.relay.SentIDs(); !slices.Equal(got, []string{"alert-1"}) {
		t.Fatalf("sent ids %v", got)
	}
}

// finishedResult is the result of a Pending that is already settled.
func finishedResult(t *testing.T, p *Pending) Result {
	t.Helper()
	select {
	case <-p.done:
		return p.res
	default:
		t.Error("the post did not settle at once")
		return Result{}
	}
}

func TestItemResults(t *testing.T) {
	h := newHarness(t)
	for _, d := range []string{"gone", "bad", "busy", "down", "stale", "forged"} {
		h.phone("dev-"+d, "token-"+d)
	}
	h.settle()
	h.fake.Script("token-gone", res(ResultUnregistered)...)
	h.fake.Script("token-bad", res(ResultRejected)...)
	h.fake.Script("token-busy", res(ResultFailed, ResultFailed)...)
	h.fake.Script("token-down", res(ResultFailed, ResultFailed, ResultFailed)...)
	h.fake.Script("token-stale", res(ResultInvalidPermit)...)
	h.fake.Script("token-forged", res(ResultInvalidPermit)...)
	got := results(h.post(escalationAlert("")))
	want := map[string]string{
		"dev-gone":   ResultUnregistered,
		"dev-bad":    ResultRejected,
		"dev-busy":   ResultSent, // the third try
		"dev-down":   ResultFailed,
		"dev-stale":  ResultInvalidPermit, // dropped, not retried
		"dev-forged": ResultInvalidPermit,
	}
	for d, w := range want {
		if got[d] != w {
			t.Errorf("%s: %q, want %q", d, got[d], w)
		}
	}
	devices := h.relay.Devices()
	if slices.Contains(devices, "dev-gone") {
		t.Error("an unregistered token was kept")
	}
	if !slices.Contains(devices, "dev-bad") || !slices.Contains(devices, "dev-down") {
		t.Error("a provider error dropped a device")
	}
	if n := h.fake.Registrations(); n != 0 {
		t.Errorf("%d registers", n)
	}
	for _, d := range []string{"dev-stale", "dev-forged"} {
		if reg := h.relay.registrationOf(d); reg == nil || len(reg.Permit) != 0 {
			t.Errorf("%s: a refused permit was kept, or the device dropped", d)
		}
	}
}

func TestRequestErrorsAreRetried(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	h.settle()
	// Busy, then a replayed nonce (signed again at once), then it goes.
	h.fake.FailNext(503, "internal", 0)
	h.fake.FailNext(401, "replayed", 0)
	if res := h.post(escalationAlert("")); res.Sent() != 1 {
		t.Fatalf("results %v", results(res))
	}
	// A bug of the request (400) is not retried.
	h.fake.FailNext(400, "bad_request", 0)
	if got := results(h.post(escalationAlert(""))); got["dev-a"] != ResultFailed {
		t.Fatalf("results %v", got)
	}
	// A rate limit longer than the alert matters is not waited for.
	h.fake.FailNext(429, "rate_limited", 3600)
	if got := results(h.post(escalationAlert(""))); got["dev-a"] != ResultUnreachable {
		t.Fatalf("results %v", got)
	}
}

func TestResolvedGoesToTheDevicesTheAlertReached(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	h.phone("dev-b", "token-b")
	h.settle()
	h.fake.Script("token-b", res(ResultRejected)...)
	h.post(escalationAlert("alert-7"))
	h.relay.Resolve("alert-7")
	h.settle()
	pushes := h.fake.Pushes()
	if len(pushes) != 2 || pushes[1].Kind != kindResolved || pushes[1].Token != "token-a" {
		t.Fatalf("pushes %+v", pushes)
	}
	res := decode[koewire.PushResolved](t, pushes[1].Plain)
	if res.V != 2 || res.ID != "alert-7" || res.EngineID != h.id.EngineID() {
		t.Fatalf("resolved %s", pushes[1].Plain)
	}
	// Once withdrawn, a second Resolve sends nothing; nor one of an id never
	// sent.
	h.relay.Resolve("alert-7")
	h.relay.Resolve("alert-8")
	h.settle()
	if len(h.fake.Pushes()) != 2 {
		t.Fatal("resolved sent twice")
	}
}

func TestPayloadFitsTheRelaysCap(t *testing.T) {
	long := strings.Repeat("ñ", 3000)
	nested := koewire.Text{Code: "plan_step_agent_not_closed", Text: "its agent ended without closing the step"}
	body := koewire.Text{Code: "alert_plan_step_stopped", Text: "Step stopped",
		Args: map[string]any{"number": int64(3), "why": nested.Value(), "title": long}}
	title := koewire.Text{Code: "push_title", Text: "Plan", Args: map[string]any{"title": long}}
	question, approve := "q-1", "approve_series"
	a := koewire.Alert{
		ID: "alert-1", Family: koewire.AlertFamilyNeedsYou, Reason: koewire.AlertReasonQuestion, Title: title, Body: body, Since: 1,
		Reply: &koewire.AlertReply{Kind: koewire.AlertReplyKindQuestion, RequestID: &question, Options: []koewire.AlertReplyOption{
			{Label: long}, {Label: long, ID: &approve}, {Label: "short"}, {Label: long},
		}},
	}
	p := koewire.PushPayload{V: PlaintextVersion, EngineID: "engine", Alert: a}
	b, err := fit(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > MaxPlaintext {
		t.Fatalf("%d bytes over %d", len(b), MaxPlaintext)
	}
	got := decode[koewire.PushPayload](t, b).Alert
	if got.ID != a.ID || got.Family != a.Family || got.Reason != a.Reason || got.Body.Code != body.Code || got.Title.Code != "push_title" ||
		got.Body.Args["why"].(map[string]any)["code"] != nested.Code {
		t.Fatalf("an id, the family, the reason or a code was cut: %s", b)
	}
	r := got.Reply
	if r == nil || r.Kind != koewire.AlertReplyKindQuestion || r.RequestID == nil || *r.RequestID != question || len(r.Options) != 4 ||
		r.Options[1].ID == nil || *r.Options[1].ID != approve || r.Options[2].Label != "short" {
		t.Fatalf("the reply was cut: %s", b)
	}
	d, ti, label := got.Body.Args["title"].(string), got.Title.Args["title"].(string), r.Options[0].Label
	if !strings.HasSuffix(d, "…") || d != ti || label != d {
		t.Fatalf("the long arguments and labels were not clipped alike with «…»: %q, %q, %q", d, ti, label)
	}
	if len(b) < MaxPlaintext-64 {
		t.Fatalf("clipped to %d bytes, far below the cap", len(b))
	}
	if body.Args["title"] != long || a.Reply.Options[0].Label != long {
		t.Fatal("fit changed the caller's alert")
	}
	// English texts too long even with every argument and label at one
	// character are clipped next; the reply is kept whole.
	a.Title.Text, a.Body.Text = long, long
	b, err = fit(koewire.PushPayload{V: PlaintextVersion, EngineID: "engine", Alert: a})
	if err != nil || len(b) > MaxPlaintext {
		t.Fatalf("%d bytes: %v", len(b), err)
	}
	if got := decode[koewire.PushPayload](t, b).Alert; got.ID != a.ID || got.Reply == nil || len(got.Reply.Options) != 4 ||
		*got.Reply.RequestID != question || !strings.HasSuffix(got.Body.Text, "…") || got.Body.Code != body.Code {
		t.Fatalf("english stage: %s", b)
	}
	// What fits is not touched.
	small := koewire.PushPayload{V: PlaintextVersion, EngineID: "e", Alert: escalationAlert("i")}
	b, _ = fit(small)
	want, _ := json.Marshal(small)
	if string(b) != string(want) {
		t.Fatalf("%s, want %s", b, want)
	}
	// And the ciphertext of the largest plaintext is within the cap.
	if n := len(make([]byte, MaxPlaintext)) + 103; n != MaxCiphertext {
		t.Fatalf("overhead: %d", n)
	}
}

func TestRegisterChecksTokenAndKeys(t *testing.T) {
	h := newHarness(t)
	good := regOf(pushrelaytest.NewPhone(t, "t"))
	for _, c := range []struct {
		name string
		edit func(*Registration)
		want error
	}{
		{"empty token", func(r *Registration) { r.Token = "" }, ErrBadToken},
		{"token with a space", func(r *Registration) { r.Token = "a b" }, ErrBadToken},
		{"token with a slash", func(r *Registration) { r.Token = "a/b" }, ErrBadToken},
		{"token over 4096 bytes", func(r *Registration) { r.Token = strings.Repeat("a", 4097) }, ErrBadToken},
		{"no keys", func(r *Registration) { r.P256dh, r.Auth = "", "" }, ErrBadKeys},
		{"short auth", func(r *Registration) { r.Auth = "AAAA" }, ErrBadKeys},
		{"key not on the curve", func(r *Registration) {
			r.P256dh = base64.RawURLEncoding.EncodeToString(append([]byte{4}, make([]byte, 64)...))
		}, ErrBadKeys},
	} {
		r := good
		c.edit(&r)
		if err := h.relay.Register("dev", r); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if len(h.relay.Devices()) != 0 {
		t.Fatal("a refused registration was kept")
	}
	if !ValidToken(koewire.PushProviderFcm, "cZ3:APA91b_x-y") || !ValidToken(koewire.PushProviderFcm, strings.Repeat("a", 4096)) {
		t.Fatal("a good token refused")
	}
}

func TestRegisterChecksAnAPNsTokenAndItsEnvironment(t *testing.T) {
	h := newHarness(t)
	good := apnsRegOf(pushrelaytest.NewPhone(t, strings.Repeat("ab", 32)), koewire.ApnsEnvironmentProduction)
	for _, c := range []struct {
		name string
		edit func(*Registration)
		want error
	}{
		{"an FCM token", func(r *Registration) { r.Token = "cZ3:APA91b_x-y" }, ErrBadToken},
		{"not hex", func(r *Registration) { r.Token = "abcg" }, ErrBadToken},
		{"empty token", func(r *Registration) { r.Token = "" }, ErrBadToken},
		{"token over 4096 bytes", func(r *Registration) { r.Token = strings.Repeat("a", 4097) }, ErrBadToken},
		{"no environment", func(r *Registration) { r.Environment = "" }, ErrNoEnvironment},
		{"unknown environment", func(r *Registration) { r.Environment = "sandbox" }, ErrBadEnvironment},
		{"no keys", func(r *Registration) { r.P256dh, r.Auth = "", "" }, ErrBadKeys},
		{"a provider the relay does not serve", func(r *Registration) { r.Provider = "carrier_pigeon" }, ErrBadProvider},
	} {
		r := good
		c.edit(&r)
		if err := h.relay.Register("dev", r); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if len(h.relay.Devices()) != 0 {
		t.Fatal("a refused registration was kept")
	}
	if !ValidToken(koewire.PushProviderApns, "0123456789abcdefABCDEF") || ValidToken(koewire.PushProviderApns, "a:b") {
		t.Fatal("hex is what an APNs token is")
	}
}

// The attacker cases of the engine's side.

func TestAttackUnpairedDeviceGetsNothing(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-a")
	h.phone("dev-b", "token-b")
	h.settle()
	h.post(escalationAlert("alert-1"))
	// dev-b is unpaired: it gets no alert and no resolved, even for an
	// alert it had got.
	if err := h.relay.Forget("dev-b"); err != nil {
		t.Fatal(err)
	}
	h.relay.Resolve("alert-1")
	h.settle()
	h.post(escalationAlert(""))
	for _, p := range h.fake.Pushes()[2:] {
		if p.Token == "token-b" {
			t.Fatalf("an unpaired device got a %s", p.Kind)
		}
	}
	// A device unpaired while an alert is being sent keeps nothing.
	h.fake.HoldSend(func() {
		if err := h.relay.Forget("dev-a"); err != nil {
			t.Error(err)
		}
	})
	h.post(escalationAlert(""))
	if h.relay.registrationOf("dev-a") != nil || len(h.relay.Devices()) != 0 {
		t.Fatal("an unpaired device is kept")
	}
}

func TestAttackChangedToken(t *testing.T) {
	h := newHarness(t)
	h.phone("dev-a", "token-old")
	// The device reports another token, with its permit: the old permit is
	// never sent again, and the push goes to the new token only.
	h.phone("dev-a", "token-new")
	if reg := h.relay.registrationOf("dev-a"); reg.Token != "token-new" {
		t.Fatalf("registration %+v", reg)
	}
	h.post(escalationAlert(""))
	if p := h.fake.Pushes(); len(p) != 1 || p[0].Token != "token-new" {
		t.Fatalf("pushes %+v", p)
	}
}

func TestRegisterChecksThePermit(t *testing.T) {
	h := newHarness(t)
	reg := regOf(pushrelaytest.NewPhone(t, "t"))
	for name, permit := range map[string]string{
		"not json":  "{permit",
		"too large": `"` + strings.Repeat("a", MaxPermit) + `"`,
	} {
		reg.Permit = permit
		if err := h.relay.Register("dev", reg); !errors.Is(err, ErrBadPermit) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(h.relay.Devices()) != 0 {
		t.Fatal("a registration with a bad permit was kept")
	}
}

func TestLogsCarryNoSecrets(t *testing.T) {
	h := newHarness(t)
	p := h.phone("dev-a", "token-secret-123")
	h.settle()
	h.fake.Script("token-secret-123", res(ResultUnregistered)...)
	a := escalationAlert("")
	a.Body = koewire.Text{Code: "alert_koe_message", Text: "the agent's words", Args: map[string]any{"text": "the agent's words"}}
	h.post(a)
	logs := h.logText()
	reg := regOf(p)
	for _, secret := range []string{"token-secret-123", reg.Auth, reg.P256dh, "the agent's words"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("the logs carry %q:\n%s", secret, logs)
		}
	}
	if !strings.Contains(logs, "dev-a") {
		t.Fatal("the logs do not name the device")
	}
}
