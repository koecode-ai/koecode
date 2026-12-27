// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package alerts

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

const otherID = "66666666-6666-4666-8666-666666666666"

// fakeRelay is the relay as the service sees it: idempotent by id, its
// sent ids kept across a restart of the engine (the same fakeRelay).
type fakeRelay struct {
	mu       sync.Mutex
	sent     map[string]bool
	pushes   []string // ids actually sent, in order
	resolved []string
}

func newFakeRelay() *fakeRelay { return &fakeRelay{sent: map[string]bool{}} }

func (r *fakeRelay) Post(id string, _ koewire.Alert) *pushrelay.Pending {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.sent[id] {
		r.sent[id] = true
		r.pushes = append(r.pushes, id)
	}
	return nil
}

func (r *fakeRelay) Resolve(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sent[id] {
		delete(r.sent, id)
		r.resolved = append(r.resolved, id)
	}
}

func (r *fakeRelay) SentIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for id := range r.sent {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func (r *fakeRelay) take() (pushes, resolved []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	pushes, resolved = r.pushes, r.resolved
	r.pushes, r.resolved = nil, nil
	return
}

// bus records what the service publishes.
type bus struct {
	mu     sync.Mutex
	frames []koewire.Message
}

func (b *bus) Publish(ev session.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ev.Topic.Kind != session.TopicEngine {
		panic("alerts published off the engine's topic")
	}
	b.frames = append(b.frames, ev.Frame)
}

func (b *bus) take() []koewire.Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.frames
	b.frames = nil
	return out
}

// harness is a service over state the test sets.
type harness struct {
	t        *testing.T
	path     string
	sessions []koewire.Session
	plans    []PlanItem
	relay    *fakeRelay
	bus      *bus
	svc      *Service
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, path: filepath.Join(t.TempDir(), FileName), relay: newFakeRelay(), bus: &bus{}}
	h.start()
	return h
}

// start makes the service anew over the same alerts.json and relay: the
// engine restarting.
func (h *harness) start() {
	store := openStore(h.t, h.path)
	h.svc = NewService(Deps{
		Store:     store,
		Sessions:  func() []koewire.Session { return slices.Clone(h.sessions) },
		Plans:     func() []PlanItem { return slices.Clone(h.plans) },
		Publisher: h.bus,
		Relay:     h.relay,
		Now:       func() time.Time { return time.UnixMilli(9000) },
	})
}

func (h *harness) load() {
	for _, src := range Sources {
		h.svc.MarkLoaded(src)
	}
}

func idsOf(list []koewire.Alert) []string {
	out := []string{}
	for _, a := range list {
		out = append(out, a.ID)
	}
	return out
}

// summary names each frame: "upsert:<id>", "removed:<id>", "waiting:<n>",
// "settings".
func summary(frames []koewire.Message) []string {
	var out []string
	for _, f := range frames {
		switch f := f.(type) {
		case *koewire.AlertUpsert:
			out = append(out, "upsert:"+f.Alert.ID)
		case *koewire.AlertRemoved:
			out = append(out, "removed:"+f.AlertID)
		case *koewire.WaitingChanged:
			out = append(out, fmt.Sprintf("waiting:%d", len(f.Alerts)))
		case *koewire.AlertSettingsChanged:
			out = append(out, "settings")
		default:
			out = append(out, fmt.Sprintf("%T", f))
		}
	}
	return out
}

// An alert is published and sent once when it enters in force, the same
// id on both; a repeated reconciliation sends and publishes nothing; it is
// removed and withdrawn when its cause ends (in the same
// reconciliation, no timer).
func TestPublishAndWithdraw(t *testing.T) {
	h := newHarness(t)
	h.load()
	if got := summary(h.bus.take()); len(got) != 0 {
		t.Fatalf("empty start published %v", got)
	}

	h.sessions = []koewire.Session{waitSession(sessID, session.AttentionPermission)}
	h.svc.Reconcile()
	in := h.svc.InForce()
	if len(in) != 1 || in[0].Reason != koewire.AlertReasonPermission {
		t.Fatalf("in force %+v", in)
	}
	id := in[0].ID
	if got, want := summary(h.bus.take()), []string{"upsert:" + id, "waiting:1"}; !slices.Equal(got, want) {
		t.Fatalf("published %v, want %v", got, want)
	}
	if pushes, _ := h.relay.take(); !slices.Equal(pushes, []string{id}) {
		t.Fatalf("pushes %v, want %v", pushes, id)
	}
	if w := h.svc.Waiting(); !slices.Equal(idsOf(w), []string{id}) {
		t.Fatalf("waiting %v", idsOf(w))
	}

	// Again, nothing changed: nothing goes out.
	h.svc.Reconcile()
	h.svc.Reconcile()
	if got := summary(h.bus.take()); len(got) != 0 {
		t.Fatalf("repeated reconciliation published %v", got)
	}
	if pushes, resolved := h.relay.take(); len(pushes)+len(resolved) != 0 {
		t.Fatalf("repeated reconciliation: pushes %v, resolved %v", pushes, resolved)
	}

	// The same event, changed (the session renamed): published again with
	// its id, not pushed again.
	h.sessions[0].Name = "api"
	h.svc.Reconcile()
	if got, want := summary(h.bus.take()), []string{"upsert:" + id, "waiting:1"}; !slices.Equal(got, want) {
		t.Fatalf("renamed: published %v, want %v", got, want)
	}
	if pushes, _ := h.relay.take(); len(pushes) != 0 {
		t.Fatalf("renamed: pushed %v", pushes)
	}

	// Answered: removed and withdrawn at once.
	h.sessions = []koewire.Session{{ID: sessID, Name: "api", Status: koewire.SessionStatusRunning}}
	h.svc.Reconcile()
	if got, want := summary(h.bus.take()), []string{"removed:" + id, "waiting:0"}; !slices.Equal(got, want) {
		t.Fatalf("answered: published %v, want %v", got, want)
	}
	if _, resolved := h.relay.take(); !slices.Equal(resolved, []string{id}) {
		t.Fatalf("withdrawn %v, want %v", resolved, id)
	}
	if len(h.svc.InForce()) != 0 || len(h.svc.Waiting()) != 0 {
		t.Fatal("views not empty after the answer")
	}
}

// The plans' source is read on each reconciliation.
func TestPlansSource(t *testing.T) {
	h := newHarness(t)
	h.load()
	h.plans = []PlanItem{{PlanID: planID, ProjectID: projID, Title: "Plan", Reason: koewire.AlertReasonPlanNeedsYou, Key: "blocked:1", Since: time.UnixMilli(100), Body: PlanStepStoppedBody(1, "Motor", koewire.Text{Text: "¿MQTT o HTTP?"})}}
	h.svc.Reconcile()
	in := h.svc.InForce()
	if len(in) != 1 || in[0].Reason != koewire.AlertReasonPlanNeedsYou || *in[0].PlanID != planID {
		t.Fatalf("in force %+v", in)
	}
	h.plans = nil
	h.svc.Reconcile()
	if got, want := summary(h.bus.take()), []string{"upsert:" + in[0].ID, "waiting:1", "removed:" + in[0].ID, "waiting:0"}; !slices.Equal(got, want) {
		t.Fatalf("published %v, want %v", got, want)
	}
}

// Switching waiting alerts off withdraws its alerts (they still wait), and on
// again publishes them with their same id.
func TestSwitchesKeepTheID(t *testing.T) {
	h := newHarness(t)
	h.sessions = []koewire.Session{waitSession(sessID, session.AttentionQuestion)}
	h.load()
	id := h.svc.InForce()[0].ID
	h.bus.take()
	h.relay.take()

	off, on := false, true
	got, err := h.svc.UpdateSettings(koewire.AlertUpdateSettingsParams{NeedsYou: &off})
	if err != nil || got.NeedsYou {
		t.Fatalf("settings %+v, %v", got, err)
	}
	if got, want := summary(h.bus.take()), []string{"settings", "removed:" + id}; !slices.Equal(got, want) {
		t.Fatalf("off: published %v, want %v", got, want)
	}
	if _, resolved := h.relay.take(); !slices.Equal(resolved, []string{id}) {
		t.Fatalf("off: withdrawn %v", resolved)
	}
	if w := h.svc.Waiting(); !slices.Equal(idsOf(w), []string{id}) {
		t.Fatalf("waiting with the switch off %v, want %v", idsOf(w), id)
	}

	if _, err := h.svc.UpdateSettings(koewire.AlertUpdateSettingsParams{NeedsYou: &on}); err != nil {
		t.Fatal(err)
	}
	if got, want := summary(h.bus.take()), []string{"settings", "upsert:" + id}; !slices.Equal(got, want) {
		t.Fatalf("on: published %v, want %v", got, want)
	}
	if pushes, _ := h.relay.take(); !slices.Equal(pushes, []string{id}) {
		t.Fatalf("on: pushed %v", pushes)
	}

	// The same value again: nothing.
	at := int64(1)
	if _, err := h.svc.UpdateSettings(koewire.AlertUpdateSettingsParams{NeedsYou: &off, At: &at}); err != nil {
		t.Fatal(err)
	}
	if got := summary(h.bus.take()); len(got) != 0 {
		t.Fatalf("an older change published %v", got)
	}
}

// Nothing goes out until every source is loaded, whatever their order;
// a restart with the event still open sends no new push, and one that
// ended while the engine was stopped is withdrawn on start.
func TestRestart(t *testing.T) {
	for _, order := range [][]Source{
		{SourceSessions, SourceDecisions, SourcePlans},
		{SourcePlans, SourceSessions, SourceDecisions},
		{SourceDecisions, SourcePlans, SourceSessions},
	} {
		h := newHarness(t)
		h.sessions = []koewire.Session{waitSession(sessID, session.AttentionPermission), waitSession(otherID, session.AttentionBlocked)}
		h.load()
		open := h.svc.InForce()
		if len(open) != 2 {
			t.Fatalf("in force %+v", open)
		}
		h.bus.take()
		h.relay.take()

		// Stopped; meanwhile the block ended. Restarting, sources load in
		// some order.
		h.sessions = h.sessions[:1]
		h.start()
		for i, src := range order {
			h.svc.Reconcile()
			if got := summary(h.bus.take()); len(got) != 0 {
				t.Fatalf("%v: published %v before %s loaded", order, got, src)
			}
			if pushes, resolved := h.relay.take(); len(pushes)+len(resolved) != 0 {
				t.Fatalf("%v: relay before %s loaded: %v %v", order, src, pushes, resolved)
			}
			h.svc.MarkLoaded(src)
			if started := h.svc.Started(); started != (i == len(order)-1) {
				t.Fatalf("%v: started %v after %s", order, started, src)
			}
		}
		h.svc.MarkLoaded(order[0]) // twice: nothing more
		in := h.svc.InForce()
		if len(in) != 1 || in[0].ID != open[0].ID && in[0].ID != open[1].ID {
			t.Fatalf("%v: in force after restart %+v", order, in)
		}
		pushes, resolved := h.relay.take()
		if len(pushes) != 0 {
			t.Fatalf("%v: restart pushed %v again", order, pushes)
		}
		gone := open[0].ID
		if gone == in[0].ID {
			gone = open[1].ID
		}
		if !slices.Equal(resolved, []string{gone}) {
			t.Fatalf("%v: restart withdrew %v, want %v", order, resolved, gone)
		}
		// A connected client still learns the set in force.
		if got, want := summary(h.bus.take()), []string{"upsert:" + in[0].ID, "waiting:1"}; !slices.Equal(got, want) {
			t.Fatalf("%v: published %v, want %v", order, got, want)
		}
	}
}

// Messages arrive by default even though session replies are off.
func TestKoeMessageAlerts(t *testing.T) {
	h := newHarness(t)
	h.load()
	h.bus.take()
	m, err := h.svc.AddKoeMessage("The deploy is done")
	if err != nil {
		t.Fatal(err)
	}
	in := h.svc.InForce()
	if len(in) != 1 || in[0].Reason != koewire.AlertReasonKoeMessage || in[0].Body.Code != "alert_koe_message" || in[0].Body.Args["text"] != m.Text {
		t.Fatalf("in force %+v", in)
	}
	if err := h.svc.ClearKoeMessages(); err != nil {
		t.Fatal(err)
	}
	if got, want := summary(h.bus.take()), []string{"upsert:" + in[0].ID, "removed:" + in[0].ID}; !slices.Equal(got, want) {
		t.Fatalf("published %v, want %v", got, want)
	}
}

// The four methods through the registry, with their roles.
func TestMethods(t *testing.T) {
	h := newHarness(t)
	h.sessions = []koewire.Session{waitSession(sessID, session.AttentionPermission), waitSession(otherID, session.AttentionTurnEnded)}
	h.load()
	reg := rpc.NewRegistry(nil)
	Register(reg, h.svc)
	phone := rpctest.Principal(rpc.RoleDevice)
	cli := rpctest.Principal(rpc.RoleCLI)

	list := rpctest.Decode[koewire.AlertListResult](t, rpctest.Dispatch(t, reg, phone, koewire.RPCAlertList.NewCall("1", &koewire.AlertListParams{})))
	if !slices.Equal(idsOf(list.Alerts), idsOf(h.svc.InForce())) || len(list.Alerts) != 1 {
		t.Fatalf("alert.list %+v", list)
	}
	waiting := rpctest.Decode[koewire.WaitingListResult](t, rpctest.Dispatch(t, reg, phone, koewire.RPCWaitingList.NewCall("2", &koewire.WaitingListParams{})))
	if len(waiting.Alerts) != 1 || waiting.Alerts[0].Reason != koewire.AlertReasonPermission {
		t.Fatalf("waiting.list %+v", waiting)
	}
	settings := rpctest.Decode[koewire.AlertSettingsResult](t, rpctest.Dispatch(t, reg, cli, koewire.RPCAlertSettings.NewCall("3", &koewire.AlertSettingsParams{})))
	if !settings.Settings.NeedsYou || *settings.Settings.TurnEnded {
		t.Fatalf("alert.settings %+v", settings)
	}

	on := true
	update := koewire.RPCAlertUpdateSettings.NewCall("4", &koewire.AlertUpdateSettingsParams{TurnEnded: &on})
	if res := rpctest.Dispatch(t, reg, cli, update); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("alert.update_settings from cli: %+v", res)
	}
	if res := rpctest.Dispatch(t, reg, phone, koewire.RPCAlertUpdateSettings.NewCall("5", &koewire.AlertUpdateSettingsParams{})); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("alert.update_settings with nothing: %+v", res)
	}
	got := rpctest.Decode[koewire.AlertUpdateSettingsResult](t, rpctest.Dispatch(t, reg, phone, koewire.RPCAlertUpdateSettings.NewCall("6", &koewire.AlertUpdateSettingsParams{TurnEnded: &on})))
	if !*got.Settings.TurnEnded || got.Settings.TurnEndedAt == nil || *got.Settings.TurnEndedAt != 9000 {
		t.Fatalf("alert.update_settings %+v", got)
	}
	if list := rpctest.Decode[koewire.AlertListResult](t, rpctest.Dispatch(t, reg, phone, koewire.RPCAlertList.NewCall("7", &koewire.AlertListParams{}))); len(list.Alerts) != 2 {
		t.Fatalf("alert.list with session replies on %+v", list)
	}
	off := false
	split := koewire.RPCAlertUpdateSettings.NewCall("8", &koewire.AlertUpdateSettingsParams{TurnEnded: &off})
	updated := rpctest.Decode[koewire.AlertUpdateSettingsResult](t, rpctest.Dispatch(t, reg, phone, split))
	if *updated.Settings.TurnEnded || !*updated.Settings.PlanFinished || !*updated.Settings.KoeMessage || len(h.svc.InForce()) != 1 {
		t.Fatalf("independent update: %+v", updated)
	}

}

// A binary without the relay passes a nil *pushrelay.Relay: alerts then go
// only through the connection.
func TestNoRelay(t *testing.T) {
	var none *pushrelay.Relay
	b := &bus{}
	svc := NewService(Deps{
		Store:     openStore(t, filepath.Join(t.TempDir(), FileName)),
		Sessions:  func() []koewire.Session { return []koewire.Session{waitSession(sessID, session.AttentionPermission)} },
		Publisher: b,
		Relay:     none,
	})
	for _, src := range Sources {
		svc.MarkLoaded(src)
	}
	if got := summary(b.take()); len(got) != 2 {
		t.Fatalf("published %v", got)
	}
}
