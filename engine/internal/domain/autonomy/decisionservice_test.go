// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// The decision inbox in the engine:
// the service on the wake harness, so the answers go to Koe through the
// wake's TellKoe, driven with the injected clock.

const idPlan = "0c000000-0000-4000-8000-0000000000b1"

type decisionHarness struct {
	*harness
	dec    *DecisionService
	log    *AutonomyLog
	plans  map[string]PlanFate
	paused []bool
}

func newDecisionHarness(t *testing.T) *decisionHarness {
	t.Helper()
	h := &decisionHarness{harness: newHarness(t), plans: map[string]PlanFate{}}
	// Each delivery opens Koe's turn, and the queue reports the answers it
	// delivered.
	h.turnOnDelivery = true
	h.told = func(k KoeTell) {
		if k.Topic == TopicAnswers {
			h.dec.AnswersReported(k.Refs, true)
		}
	}
	h.log = OpenLog(LogConfig{Dir: filepath.Join(t.TempDir(), DirName), Now: h.clock})
	h.dec = NewDecisionService(DecisionDeps{
		Store: h.store, Log: h.log, Sessions: h.sessions, Publisher: h.pub, Now: h.clock,
		PlanFate: func(id string) (PlanFate, bool) {
			f, ok := h.plans[strings.ToLower(id)]
			return f, ok
		},
		TellKoe:      h.svc.TellKoe,
		PauseChanged: func(p bool) { h.paused = append(h.paused, p) },
	})
	return h
}

// signal runs what the engine's signals run, with no clock: a change of
// the sessions or plans closes the items whose cause went, and a kick
// hands Koe what waits for it.
func (h *decisionHarness) signal() {
	h.dec.CloseLostCauses()
	h.dec.deliver()
}

// koeWorks makes Koe busy, as when it takes a typed prompt; its turn's end
// lets its queue deliver the next entry.
func (h *decisionHarness) koeWorks(busy bool) {
	a := koewire.SessionActivityIdle
	if busy {
		a = koewire.SessionActivityWorking
	}
	h.sessions.update(idKoe, func(s *koewire.Session) { s.Activity = a })
	h.deliverQueued()
}

func openChoice(title string) Decision {
	return Decision{Kind: DecisionChoice, Title: title, Context: "ctx", Options: []DecisionOption{{Label: "HTTPS"}, {Label: "MQTT"}}}
}

func (h *decisionHarness) events() []koewire.MessageType {
	h.pub.mu.Lock()
	defer h.pub.mu.Unlock()
	var out []koewire.MessageType
	for _, e := range h.pub.events {
		switch e.Frame.(type) {
		case *koewire.DecisionUpsert, *koewire.DecisionRemoved, *koewire.DecisionPaused:
			out = append(out, e.Frame.MessageType())
		}
	}
	h.pub.events = nil
	return out
}

func (h *decisionHarness) logDetails(t *testing.T) []string {
	t.Helper()
	entries, err := h.log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, string(e.Kind)+":"+e.Detail)
	}
	return out
}

// A post opens an item (alerted, logged, upserted); the same title
// and origin again updates it without a second alert.
func TestDecisionServicePost(t *testing.T) {
	h := newDecisionHarness(t)
	d, isNew, err := h.dec.Post(openChoice("¿Telemetría?"))
	if err != nil || !isNew || d.ID == "" || d.ID != strings.ToUpper(d.ID) || d.Status != StatusOpen || !d.CreatedAt.Equal(h.now) {
		t.Fatalf("post %+v %v %v", d, isNew, err)
	}
	again, isNew, err := h.dec.Post(openChoice("¿telemetría?"))
	if err != nil || isNew || again.ID != d.ID {
		t.Fatalf("repost %+v %v %v", again, isNew, err)
	}
	if _, _, err := h.dec.Post(Decision{Kind: DecisionChoice, Title: "x", Options: []DecisionOption{{Label: "a"}}}); err == nil {
		t.Error("one option accepted")
	}
	if got := h.events(); !slices.Equal(got, []koewire.MessageType{koewire.TypeDecisionUpsert, koewire.TypeDecisionUpsert}) {
		t.Errorf("events %v", got)
	}
	if got := h.logDetails(t); !slices.Equal(got, []string{"decision:posted"}) {
		t.Errorf("log %q", got)
	}
	if open := h.dec.Open(); len(open) != 1 {
		t.Errorf("open %+v", open)
	}
}

func TestDecisionServiceDeliversAnswers(t *testing.T) {
	h := newDecisionHarness(t)
	a, _, _ := h.dec.Post(openChoice("¿Telemetría?"))
	b, _, _ := h.dec.Post(Decision{Kind: DecisionAction, Title: "Firma el contrato", Context: "ctx"})
	h.koeWorks(true)
	zero := 0
	if _, err := h.dec.Answer(a.ID, &zero, "", "Sam's iPhone"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.dec.Answer(strings.ToLower(b.ID), nil, "hecho", "Mac"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.dec.Answer(a.ID, &zero, "", "iPhone"); err == nil {
		t.Error("answered twice")
	}
	h.signal()
	if len(h.delivered) != 0 {
		t.Fatalf("typed into a busy Koe: %q", h.delivered)
	}
	h.koeWorks(false)
	h.signal()
	if len(h.delivered) != 1 {
		t.Fatalf("delivered %q", h.delivered)
	}
	msg := h.delivered[0]
	for _, want := range []string{"[KoeCode] The user answered 2 items", "«¿Telemetría?»", "answered: HTTPS", "(from Sam's iPhone)", "marked as done: hecho"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	book := h.dec.Book()
	if len(book.Undelivered()) != 0 {
		t.Errorf("still undelivered: %+v", book.Undelivered())
	}
	h.advance(time.Minute)
	h.signal()
	if len(h.delivered) != 1 {
		t.Errorf("delivered again: %q", h.delivered)
	}
	if got := h.logDetails(t); !slices.Equal(got, []string{"decision:posted", "decision:posted", "decision:answered", "decision:answered"}) {
		t.Errorf("log %q", got)
	}
}

// An answer reaches Koe on signals alone, with no clock: at once when it is
// given, and at the start of a later run when an earlier one did not hand it
// over. A change of Koe's availability tells the watchers, which kick the
// hand-over.
func TestDecisionServiceDeliversOnSignals(t *testing.T) {
	h := newDecisionHarness(t)
	h.turnOnDelivery = false
	// The delivery runs on its goroutine: the test reads the book, which
	// is locked, and the harness only after Close.
	waitDelivered := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for b := h.dec.Book(); len(b.Undelivered()) > 0; b = h.dec.Book() {
			if time.Now().After(deadline) {
				t.Fatalf("undelivered %+v", b.Undelivered())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	d, _, _ := h.dec.Post(openChoice("¿Telemetría?"))
	h.dec.Start()
	zero := 0
	if _, err := h.dec.Answer(d.ID, &zero, "", "iPad"); err != nil {
		t.Fatal(err)
	}
	waitDelivered()
	h.dec.Close()
	if len(h.delivered) != 1 {
		t.Fatalf("delivered %q", h.delivered)
	}

	// An answer given while no delivery runs (the engine stopped before
	// handing it over) goes at the next start.
	e, _, _ := h.dec.Post(openChoice("¿Broker?"))
	if _, err := h.dec.Answer(e.ID, &zero, "", "iPad"); err != nil {
		t.Fatal(err)
	}
	h.dec = NewDecisionService(DecisionDeps{Store: h.store, Log: h.log, Sessions: h.sessions, Publisher: h.pub, Now: h.clock, TellKoe: h.svc.TellKoe})
	h.dec.Start()
	waitDelivered()
	h.dec.Close()
	if len(h.delivered) != 2 || !strings.Contains(h.delivered[1], "¿Broker?") {
		t.Fatalf("delivered %q", h.delivered)
	}

	// Koe's availability changing tells the watchers.
	told := 0
	h.svc.WatchKoeAvailability(func() { told++ })
	h.svc.Handle(session.Event{Frame: &koewire.DecisionPaused{KoePaused: false}})
	if told != 1 {
		t.Errorf("watchers told %d times", told)
	}
}

// OpenOnPlan: an open escalation of Koe about the plan, not a plan's own
// item, nor a closed one.
func TestDecisionServiceOpenOnPlan(t *testing.T) {
	h := newDecisionHarness(t)
	h.plans[idPlan] = PlanGoing
	if h.dec.OpenOnPlan(idPlan) {
		t.Fatal("open with no item")
	}
	d, _, _ := h.dec.Post(Decision{Kind: DecisionAction, Title: "Revisa el plan", Cause: DecisionCause{PlanID: idPlan}})
	if !h.dec.OpenOnPlan(strings.ToLower(idPlan)) {
		t.Fatal("not open with Koe's item about the plan")
	}
	h.dec.Withdraw(d.ID, "")
	if h.dec.OpenOnPlan(idPlan) {
		t.Fatal("open after the item closed")
	}
}

// record_user_answer's service side: saved as told to Koe, never typed back.
func TestDecisionServiceRecordFromKoe(t *testing.T) {
	h := newDecisionHarness(t)
	d, _, _ := h.dec.Post(openChoice("¿Telemetría?"))
	one := 1
	got, err := h.dec.RecordFromKoe(d.ID, &one, "por consumo")
	if err != nil || got.Answer == nil || got.Answer.Device != "Koe" || got.DeliveredAt == nil || got.AnswerSummary() != "MQTT — por consumo" {
		t.Fatalf("record %+v %v", got, err)
	}
	h.signal()
	if len(h.delivered) != 0 {
		t.Errorf("typed back: %q", h.delivered)
	}
}

// Items close by themselves: a permission item when its request is
// answered, a question item posted with none open at the next tick (no
// grace), a plan's when it is merged, a deleted session's and a stopped
// one's at once.
func TestDecisionServiceAutoResolve(t *testing.T) {
	h := newDecisionHarness(t)
	h.sessions.setRequests(idWorker, session.OpenRequests{Permissions: []string{"tu_1"}})
	perm, _, _ := h.dec.Post(Decision{Kind: DecisionAction, Title: "Aprueba el permiso",
		Cause: DecisionCause{SessionID: idWorker, Request: RequestPermission}})
	unseen, _, _ := h.dec.Post(Decision{Kind: DecisionAction, Title: "Contesta la pregunta",
		Cause: DecisionCause{SessionID: idOther, Request: RequestQuestion}})
	h.plans[idPlan] = PlanGoing
	plan, _, _ := h.dec.Post(Decision{Kind: DecisionAction, Title: "Integra el plan", Cause: DecisionCause{PlanID: idPlan}})
	gone, _, _ := h.dec.Post(Decision{Kind: DecisionAction, Title: "Revisa la sesión borrada",
		Cause: DecisionCause{SessionID: "0c000000-0000-4000-8000-0000000000ff"}})
	h.events()

	h.signal()
	status := func(id string) DecisionStatus {
		b := h.dec.Book()
		d, _ := b.Item(id)
		return d.Status
	}
	if status(perm.ID) != StatusOpen || status(unseen.ID) != StatusResolved || status(plan.ID) != StatusOpen || status(gone.ID) != StatusResolved {
		t.Fatalf("first tick: %s %s %s %s", status(perm.ID), status(unseen.ID), status(plan.ID), status(gone.ID))
	}
	if got := h.events(); len(got) != 2 {
		t.Errorf("first tick's events %v", got)
	}
	h.sessions.setRequests(idWorker, session.OpenRequests{})
	h.plans[idPlan] = PlanMerged
	h.signal()
	if status(perm.ID) != StatusResolved || status(plan.ID) != StatusResolved {
		t.Fatalf("second tick: %s %s", status(perm.ID), status(plan.ID))
	}
	b := h.dec.Book()
	if d, _ := b.Item(perm.ID); d.ClosedReason != "the permission was answered" {
		t.Errorf("reason %q", d.ClosedReason)
	}
	if d, _ := b.Item(unseen.ID); d.ClosedReason != "the question was answered" {
		t.Errorf("reason %q", d.ClosedReason)
	}
	if got := h.events(); len(got) != 2 {
		t.Errorf("second tick's events %v", got)
	}
	// A stopped session closes its item too.
	h.sessions.update(idOther, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	stopped, _, _ := h.dec.Post(Decision{Kind: DecisionAction, Title: "Otra",
		Cause: DecisionCause{SessionID: idOther, Request: RequestQuestion}})
	h.signal()
	if status(stopped.ID) != StatusResolved {
		t.Errorf("stopped session: %s", status(stopped.ID))
	}
}

// Through the service's Sessions dependency: the item is bound to the request
// open when it is posted, the binding is saved (and shown in KoeWire's
// cause), a re-post re-binds it, and after a reload from the store it stays
// open while its request is and resolves once it is not.
func TestDecisionServiceBindingSurvivesARestart(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	open := func() *DecisionService {
		t.Helper()
		store, err := OpenStore(StoreConfig{Dir: dir, Now: h.clock})
		if err != nil {
			t.Fatal(err)
		}
		return NewDecisionService(DecisionDeps{Store: store, Sessions: h.sessions, Now: h.clock})
	}
	draft := Decision{Kind: DecisionAction, Title: "Aprueba el permiso",
		Cause: DecisionCause{SessionID: idWorker, Request: RequestPermission}}
	request := func(svc *DecisionService, id string) string {
		t.Helper()
		b := svc.Book()
		d, _ := b.Item(id)
		if d.Cause.RequestID == nil {
			t.Fatalf("not bound: %+v", d.Cause)
		}
		return *d.Cause.RequestID
	}

	// Nothing open: bound to nothing; then a re-post with tu_1 open
	// re-binds the open item.
	svc := open()
	d, _, err := svc.Post(draft)
	if err != nil {
		t.Fatal(err)
	}
	if got := request(svc, d.ID); got != "" {
		t.Fatalf("bound to %q with nothing open", got)
	}
	h.sessions.setRequests(idWorker, session.OpenRequests{Permissions: []string{"tu_1"}})
	if _, isNew, _ := svc.Post(draft); isNew {
		t.Fatal("the re-post opened a new item")
	}
	if got := request(svc, d.ID); got != "tu_1" {
		t.Fatalf("re-post bound to %q, want tu_1", got)
	}
	// KoeWire shows the request in the cause, so the apps tell which one.
	if c := DecisionToKoeWire(svc.Book().Items[0]).Cause; c == nil || c.RequestID == nil || *c.RequestID != "tu_1" || c.SessionID == nil {
		t.Errorf("KoeWire cause %+v", c)
	}
	svc.CloseLostCauses()

	// A restart: the binding comes back from the store.
	svc = open()
	svc.CloseLostCauses()
	if b := svc.Book(); b.Items[0].Status != StatusOpen {
		t.Fatalf("resolved after the restart while tu_1 is open: %s", b.Items[0].ClosedReason)
	}
	h.sessions.setRequests(idWorker, session.OpenRequests{Permissions: []string{"tu_2"}})
	svc.CloseLostCauses()
	if b := svc.Book(); b.Items[0].Status != StatusResolved || b.Items[0].ClosedReason != "the permission was answered" {
		t.Fatalf("tu_1 answered: %s %q", b.Items[0].Status, b.Items[0].ClosedReason)
	}
}

// Through the service: an item saved by an older engine without a binding is
// bound on its first tick, and the binding is saved.
func TestDecisionServiceBindsAnOlderItem(t *testing.T) {
	h := newDecisionHarness(t)
	old := Decision{ID: newDecisionID(), Kind: DecisionAction, Title: "Contesta", Status: StatusOpen,
		Urgency: UrgencyNormal, CreatedAt: h.now, Cause: DecisionCause{SessionID: idWorker, Request: RequestQuestion}}
	if _, err := h.dec.ReplaceOpen([]Decision{old}); err != nil {
		t.Fatal(err)
	}
	h.sessions.setRequests(idWorker, session.OpenRequests{Questions: []string{"q_1", "q_2"}})
	h.signal()
	b := h.dec.Book()
	d, _ := b.Item(old.ID)
	if !d.IsOpen() || d.Cause.RequestID == nil || *d.Cause.RequestID != "q_1" {
		t.Fatalf("first check: %s, bound %v", d.Status, d.Cause.RequestID)
	}
	h.sessions.setRequests(idWorker, session.OpenRequests{Questions: []string{"q_2"}})
	h.signal()
	if b := h.dec.Book(); !slices.ContainsFunc(b.Items, func(it Decision) bool { return it.ID == old.ID && it.Status == StatusResolved }) {
		t.Fatalf("q_1 answered: %+v", b.Items)
	}
}

// No reminder: an open item is never alerted again nor upserted with
// time, there is no clock to move. It is the user's: it never reaches Koe.
func TestDecisionServiceNoReminder(t *testing.T) {
	h := newDecisionHarness(t)
	h.koeWorks(true)
	blocking := openChoice("Bloqueante")
	blocking.Urgency = UrgencyBlocking
	h.dec.Post(blocking)
	h.dec.Post(openChoice("Normal"))
	h.events()
	h.advance(5 * time.Hour)
	h.signal()
	if got := h.events(); len(got) != 0 {
		t.Errorf("events after 5 h %v", got)
	}
	if raw, _ := json.Marshal(h.dec.Book()); strings.Contains(string(raw), "remind") {
		t.Errorf("the book keeps a reminder: %s", raw)
	}
	if len(h.handed) != 0 {
		t.Errorf("the items reached Koe: %+v", h.handed)
	}
}

// The log's «I didn't agree»: a [KoeCode] note, handed to Koe's queue one
// at a time and delivered when Koe can take it, one per turn.
func TestDecisionServiceNotes(t *testing.T) {
	h := newDecisionHarness(t)
	h.koeWorks(true)
	h.dec.Tell("[KoeCode] one")
	h.dec.Tell("[KoeCode] two")
	h.signal()
	h.signal() // one note waits in the queue: the next is not handed
	if len(h.delivered) != 0 || len(h.queued) != 1 {
		t.Fatalf("typed into a busy Koe, or two notes queued: %q, %d queued", h.delivered, len(h.queued))
	}
	h.koeWorks(false)
	h.signal()
	h.signal() // the delivered note's turn runs: the next waits for its end
	if !slices.Equal(h.delivered, []string{"[KoeCode] one"}) {
		t.Fatalf("delivered %q", h.delivered)
	}
	h.koeWorks(false)
	if !slices.Equal(h.delivered, []string{"[KoeCode] one", "[KoeCode] two"}) {
		t.Fatalf("delivered %q", h.delivered)
	}
}

// Closed items go after 30 days, and the clients are told.
func TestDecisionServicePrune(t *testing.T) {
	h := newDecisionHarness(t)
	d, _, _ := h.dec.Post(openChoice("Vieja"))
	h.dec.Withdraw(d.ID, "")
	b := h.dec.Book()
	if it, _ := b.Item(d.ID); it.ClosedReason != "withdrawn by Koe" {
		t.Errorf("reason %q", it.ClosedReason)
	}
	h.events()
	// Closing another item a month later prunes the old one.
	h.advance(31 * 24 * time.Hour)
	other, _, _ := h.dec.Post(openChoice("Otra"))
	h.dec.Withdraw(other.ID, "")
	if got := h.events(); !slices.Equal(got, []koewire.MessageType{koewire.TypeDecisionUpsert, koewire.TypeDecisionUpsert, koewire.TypeDecisionRemoved}) {
		t.Errorf("events %v", got)
	}
	if b := h.dec.Book(); len(b.Items) != 1 || b.Items[0].ID != other.ID {
		t.Errorf("kept %+v", b.Items)
	}
	// And so does a start, a month after that.
	h.advance(31 * 24 * time.Hour)
	h.dec.Start()
	h.dec.Close()
	if got := h.events(); !slices.Equal(got, []koewire.MessageType{koewire.TypeDecisionRemoved}) {
		t.Errorf("start's events %v", got)
	}
	if b := h.dec.Book(); len(b.Items) != 0 {
		t.Errorf("kept %+v after the start", b.Items)
	}
}

// «Pause Koe»: saved in the policy, logged and told.
func TestDecisionServicePause(t *testing.T) {
	h := newDecisionHarness(t)
	if changed, err := h.dec.SetPaused(true, ByClient); !changed || err != nil || !h.dec.Paused() {
		t.Fatalf("pause %v %v", changed, err)
	}
	if changed, _ := h.dec.SetPaused(true, ByClient); changed {
		t.Error("paused twice")
	}
	h.dec.SetPaused(false, ByClient)
	if !slices.Equal(h.paused, []bool{true, false}) || h.store.Paused() {
		t.Errorf("paused %v", h.paused)
	}
	if got := h.logDetails(t); !slices.Equal(got, []string{"pause:paused", "pause:resumed"}) {
		t.Errorf("log %q", got)
	}
	if got := h.events(); !slices.Equal(got, []koewire.MessageType{koewire.TypeDecisionPaused, koewire.TypeDecisionPaused}) {
		t.Errorf("events %v", got)
	}
}

// The six KoeWire methods through the registry.
func TestDecisionMethods(t *testing.T) {
	h := newDecisionHarness(t)
	reg := rpc.NewRegistry(nil)
	RegisterDecisions(reg, DecisionRPCDeps{Service: h.dec, Log: h.log,
		Origin: func(rpc.Call) provenance.Origin {
			return provenance.Origin{Kind: provenance.KindDevice, DeviceID: "dev-ipad"}
		}})
	client := rpctest.Principal(rpc.RoleDevice)
	client.Client.DeviceName = "iPad"
	call := func(r *koewire.RPC) *koewire.RPCResult { return rpctest.Dispatch(t, reg, client, r) }

	d, _, _ := h.dec.Post(openChoice("¿Telemetría?"))
	list := rpctest.Decode[koewire.DecisionListResult](t, call(koewire.RPCDecisionList.NewCall("1", &koewire.DecisionListParams{})))
	if len(list.Decisions) != 1 || list.Decisions[0].ID != strings.ToLower(d.ID) || list.KoePaused {
		t.Fatalf("decision.list %+v", list)
	}
	one := int64(1)
	ans := rpctest.Decode[koewire.DecisionAnswerResult](t, call(koewire.RPCDecisionAnswer.NewCall("2", &koewire.DecisionAnswerParams{DecisionID: strings.ToLower(d.ID), OptionIndex: &one})))
	if ans.Decision.Status != koewire.DecisionStatusAnswered || ans.Decision.Answer.Device != "iPad" || *ans.Decision.Answer.OptionIndex != 1 {
		t.Fatalf("decision.answer %+v", ans)
	}
	// The answer is saved with the device's id and name and the
	// time, and KoeWire shows them.
	if a := ans.Decision.Answer; a.DeviceID == nil || *a.DeviceID != "dev-ipad" || a.At != h.now.UnixMilli() {
		t.Errorf("answer's device and time %+v", a)
	}
	book := h.dec.Book()
	if it, _ := book.Item(d.ID); it.Answer == nil || it.Answer.DeviceID != "dev-ipad" || it.Answer.Device != "iPad" || !it.Answer.At.Equal(h.now) {
		t.Errorf("saved answer %+v", it.Answer)
	}
	if res := call(koewire.RPCDecisionAnswer.NewCall("3", &koewire.DecisionAnswerParams{DecisionID: d.ID, OptionIndex: &one})); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeConflict {
		t.Errorf("answered twice: %+v", res.Error)
	}
	if res := call(koewire.RPCDecisionAnswer.NewCall("4", &koewire.DecisionAnswerParams{DecisionID: idPlan})); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Errorf("unknown item: %+v", res.Error)
	}
	closed := rpctest.Decode[koewire.DecisionListResult](t, call(koewire.RPCDecisionList.NewCall("5", &koewire.DecisionListParams{IncludeClosed: new(true)})))
	if len(closed.Decisions) != 1 {
		t.Errorf("include_closed %+v", closed)
	}
	pause := rpctest.Decode[koewire.DecisionPauseResult](t, call(koewire.RPCDecisionPause.NewCall("6", &koewire.DecisionPauseParams{Paused: true})))
	if !pause.KoePaused || !pause.Changed {
		t.Errorf("decision.pause %+v", pause)
	}

	// The log: a delegation of the worker's (project Web).
	h.log.Append(LogEntry{At: h.now, Kind: LogDelegation, Delegation: &LogDelegationStep{
		ID: "9F000000-0000-4000-8000-000000000001", SessionID: idWorker, Message: "Sigue", Outcome: OutcomeSent,
	}})
	page := rpctest.Decode[koewire.AutonomyLogListResult](t, call(koewire.RPCAutonomyLogList.NewCall("7", &koewire.AutonomyLogListParams{})))
	if len(page.Items) != 4 || page.HasMore {
		t.Fatalf("autonomy_log.list %d items %+v", len(page.Items), page)
	}
	top := page.Items[0]
	if top.Kind != koewire.AutonomyLogKindDelegation || *top.SessionName != "worker" || *top.ProjectName != "Web" || !top.NeedsLook {
		t.Fatalf("delegation item %+v", top)
	}
	before := top.At
	older := rpctest.Decode[koewire.AutonomyLogListResult](t, call(koewire.RPCAutonomyLogList.NewCall("8", &koewire.AutonomyLogListParams{Before: &before})))
	if len(older.Items) != 0 {
		t.Errorf("before: %+v", older)
	}
	rpctest.Decode[koewire.AutonomyLogDisagreeResult](t, call(koewire.RPCAutonomyLogDisagree.NewCall("11", &koewire.AutonomyLogDisagreeParams{ItemID: top.ID, Comment: "no sigas sin mí"})))
	h.delivered = nil
	h.signal()
	h.koeWorks(false) // the turn of what went before ends
	h.signal()
	h.koeWorks(false)
	var note string
	for _, m := range h.delivered {
		if strings.Contains(m, "disagreed") {
			note = m
		}
	}
	if !strings.HasPrefix(note, provenance.AppMessagePrefix) || !strings.Contains(note, "no sigas sin mí") || !strings.Contains(note, "you sent to 'worker'") {
		t.Errorf("disagree note %q (delivered %q)", note, h.delivered)
	}
	if res := call(koewire.RPCAutonomyLogDisagree.NewCall("12", &koewire.AutonomyLogDisagreeParams{ItemID: "entry-999", Comment: "x"})); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Errorf("unknown item: %+v", res.Error)
	}
}

// The options the engine words for a series are stored by
// id, in the inbox and in the log's entry, with their English labels as
// the fallback; the answer still points at the option.
func TestDecisionServiceSeriesOptionsStored(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(StoreConfig{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewDecisionService(DecisionDeps{Store: store, Log: OpenLog(LogConfig{Dir: dir})})
	d := Decision{Kind: DecisionChoice, Title: "Launch plans 4 and 5?", Context: "ctx", Options: SeriesOptions(), Series: []string{"p4", "p5"}}
	posted, _, err := svc.Post(d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Answer(posted.ID, intp(0), "", "iPhone"); err != nil {
		t.Fatal(err)
	}

	again, err := OpenStore(StoreConfig{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	book := again.Decisions()
	got, ok := book.Item(posted.ID)
	want := []DecisionOption{{ID: OptionApproveSeries, Label: "Approve the series"}, {ID: OptionNotYet, Label: "Not yet"}}
	if !ok || !slices.Equal(got.Options, want) || got.Answer == nil || got.Answer.OptionIndex == nil || *got.Answer.OptionIndex != 0 {
		t.Fatalf("stored %+v", got)
	}
	if s := book.ApprovedSeries(); len(s) != 1 || !slices.Equal(s[0], []string{"p4", "p5"}) {
		t.Errorf("approved series %v", s)
	}
	entries, err := OpenLog(LogConfig{Dir: dir}).Entries()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 {
		t.Fatalf("log %+v", entries)
	}
	for _, e := range entries {
		if e.Decision == nil || !slices.Equal(e.Decision.Options, want) {
			t.Errorf("log entry %+v", e)
		}
	}
	if last := entries[len(entries)-1]; last.Decision.Answer == nil || *last.Decision.Answer.OptionIndex != 0 {
		t.Errorf("last entry %+v", last)
	}
}

// A project's context changed by its main session comes out of
// autonomy_log.list with the text before and after; «I didn't agree» on it tells Koe
// about the session's change, not about something Koe did.
func TestProjectContextInTheLog(t *testing.T) {
	h := newDecisionHarness(t)
	reg := rpc.NewRegistry(nil)
	RegisterDecisions(reg, DecisionRPCDeps{Service: h.dec, Log: h.log,
		Origin: func(rpc.Call) provenance.Origin {
			return provenance.Origin{Kind: provenance.KindDevice, DeviceID: "dev-ipad"}
		}})
	h.log.Append(LogEntry{At: h.now, Kind: LogPause, Detail: PauseDetailPaused})
	h.log.Append(LogEntry{At: h.now.Add(time.Second), Kind: LogProjectContext, ProjectContext: &LogProjectContextChange{
		ProjectID: idProj, ProjectName: "Antes", SessionID: idWorker, SessionName: "w", Before: "", After: "Go engine.\nKoeWire.",
	}})
	list := func() []koewire.AutonomyLogItem {
		client := rpctest.Principal(rpc.RoleDevice)
		page := rpctest.Decode[koewire.AutonomyLogListResult](t, rpctest.Dispatch(t, reg, client, koewire.RPCAutonomyLogList.NewCall("1", &koewire.AutonomyLogListParams{})))
		return page.Items
	}
	items := list()
	if len(items) != 2 {
		t.Fatalf("items %+v", items)
	}
	it := items[0]
	if it.Kind != koewire.AutonomyLogKindProjectContext || it.ContextBefore == nil || *it.ContextBefore != "" || it.ContextAfter == nil || *it.ContextAfter != "Go engine.\nKoeWire." ||
		*it.SessionName != "worker" || *it.ProjectName != "Web" || it.NeedsLook {
		t.Fatalf("project_context item %+v", it)
	}

	client := rpctest.Principal(rpc.RoleDevice)
	rpctest.Decode[koewire.AutonomyLogDisagreeResult](t, rpctest.Dispatch(t, reg, client, koewire.RPCAutonomyLogDisagree.NewCall("2", &koewire.AutonomyLogDisagreeParams{ItemID: it.ID, Comment: "más corto"})))
	h.delivered = nil
	h.signal()
	h.koeWorks(false) // the turn of what went before ends
	h.signal()
	h.koeWorks(false)
	var note string
	for _, m := range h.delivered {
		if strings.Contains(m, "disagreed") {
			note = m
		}
	}
	if !strings.Contains(note, "the session 'worker' made to the context of project 'Web'") || !strings.Contains(note, "más corto") || strings.Contains(note, "you did on your own") {
		t.Errorf("disagree note %q", note)
	}
}

// An escalation about a blocked session, posted with no request, is bound
// to the session's block and closes when the session is no longer blocked
// (fixed in the app, say), not when the plan or the session ends. One
// posted while the session is not blocked is bound to nothing and stays.
func TestDecisionServiceClosesWhenTheBlockGoes(t *testing.T) {
	h := newDecisionHarness(t)
	const block = "blocked:credentials:1700000000000"
	h.sessions.setRequests(idWorker, session.OpenRequests{Block: block})
	blocked, _, err := h.dec.Post(Decision{Kind: DecisionAction, Title: "Renueva las credenciales",
		Cause: DecisionCause{SessionID: idWorker}})
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Cause.Block != block {
		t.Fatalf("bound to block %q, want %q", blocked.Cause.Block, block)
	}
	plain, _, _ := h.dec.Post(Decision{Kind: DecisionAction, Title: "Revisa la otra sesión",
		Cause: DecisionCause{SessionID: idOther}})
	if plain.Cause.Block != "" {
		t.Fatalf("a session not blocked bound to %q", plain.Cause.Block)
	}
	status := func(id string) (DecisionStatus, string) {
		b := h.dec.Book()
		d, _ := b.Item(id)
		return d.Status, d.ClosedReason
	}
	h.signal()
	if st, _ := status(blocked.ID); st != StatusOpen {
		t.Fatalf("closed while still blocked: %s", st)
	}
	h.sessions.setRequests(idWorker, session.OpenRequests{})
	h.signal()
	if st, why := status(blocked.ID); st != StatusResolved || why != "the session is no longer blocked" {
		t.Fatalf("block gone: %s %q", st, why)
	}
	if st, _ := status(plain.ID); st != StatusOpen {
		t.Fatalf("the unbound item closed: %s", st)
	}
}
