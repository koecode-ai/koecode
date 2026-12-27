// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's footprint through Koe's step: what puts it, what never does, the
// rule of the turn's origin on a session the user took, and Koe's queued
// messages when the user takes a session.

// footprintRig is the Koe rig with the session layer's footprint
// (session.Manager.SetKoeFootprint) over its sessions, and the lifecycle
// for create_session and open_session.
func footprintRig(t *testing.T) *koeRig {
	t.Helper()
	var del *autonomy.KoeSendService
	k := newKoeRig(t, func(c *messages.Config) {
		c.Taken = func(target koewire.Session, dropped []messages.Discarded) {
			texts := make([]string, len(dropped))
			for i, d := range dropped {
				texts[i] = d.Text
			}
			del.TakenDiscarded(target.ID, target.Name, texts)
		}
	})
	del = autonomy.NewKoeSendService(autonomy.KoeSendDeps{Store: k.store, Log: k.log, Sessions: k.live, Now: k.clock,
		HandQuestion: k.handQuestion, PutFootprint: k.putFootprint, Release: k.release,
		CanTakeInput:   func(string) session.InputHolds { return session.HoldAwaiting },
		AnswerQuestion: func(context.Context, string, string, int, int) error { return nil }})
	t.Cleanup(del.Close)
	k.tools.Close()
	k.tools = New(Deps{Sessions: k.live, Lifecycle: k.live, Messages: k.svc, KoeSends: del, TurnOpening: k.turn})
	t.Cleanup(k.tools.Close)
	return k
}

// setFootprint is the session layer's rule on the rig's sessions: never
// Koe, a stopped session nor an unknown id.
func (k *koeRig) setFootprint(id string, f *koewire.SessionKoeFootprint, _ session.FootprintCause) (bool, error) {
	s, ok := k.live.Session(id)
	switch {
	case !ok:
		return false, session.ErrNotFound
	case f != nil && s.IsOrchestrator:
		return false, session.ErrFootprintKoe
	case f != nil && s.Status == koewire.SessionStatusStopped:
		return false, session.ErrFootprintStopped
	}
	k.live.update(id, func(s *koewire.Session) { s.KoeFootprint = f })
	return true, nil
}

// putFootprint is Koe's step on the rig's sessions
// (session.Manager.PutKoeFootprint): setFootprint's rule, and a session
// the user took keeps its mark outside a turn the user opened.
func (k *koeRig) putFootprint(id string, cause session.FootprintCause, userTurn bool) (bool, error) {
	if s, ok := k.live.Session(id); ok && s.KoeFootprint != nil && *s.KoeFootprint == koewire.SessionKoeFootprintTakenByUser && !userTurn {
		return false, session.ErrFootprintTaken
	}
	koe := koewire.SessionKoeFootprintKoe
	return k.setFootprint(id, &koe, cause)
}

// release is Koe letting a session go on the rig's sessions
// (session.Manager.ReleaseFromKoe): Koe's footprint leaves it; any other
// mark stays.
func (k *koeRig) release(id string) (bool, error) {
	s, ok := k.live.Session(id)
	if !ok {
		return false, session.ErrNotFound
	}
	if s.KoeFootprint == nil || *s.KoeFootprint != koewire.SessionKoeFootprintKoe {
		return false, nil
	}
	return k.setFootprint(id, nil, session.FootprintKoeReleased)
}

func (k *koeRig) footprint(id string) string {
	s, _ := k.live.Session(id)
	if s.KoeFootprint == nil {
		return ""
	}
	return string(*s.KoeFootprint)
}

func (k *koeRig) setTaken(id string) {
	taken := koewire.SessionKoeFootprintTakenByUser
	k.live.update(id, func(s *koewire.Session) { s.KoeFootprint = &taken })
}

// compact is a tool's JSON answer without its blanks.
func compact(s string) string { return strings.Join(strings.Fields(s), "") }

func (k *koeRig) koeCall(name string, args Args) *koewire.McpCallResult {
	return k.tools.Run(Call{Ctx: context.Background(), Session: msgKoe, Role: catalog.RoleOrchestrator}, name, args)
}

func (k *koeRig) setOpening(o session.TurnOpening) {
	k.clockMu.Lock()
	k.opening = &o
	k.clockMu.Unlock()
}

func (k *koeRig) openFootprintQuestion(id string) {
	q := &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which?", Options: []koewire.QuestionOption{{Label: "A"}, {Label: "B"}}}}, Answers: []int64{}}
	k.live.update(id, func(s *koewire.Session) {
		s.PendingPermission = &koewire.PendingPermission{Tool: "AskUserQuestion", Question: q, RequestID: "q-1"}
	})
}

// Each of Koe's tools that acts on a session puts the footprint; looking
// at sessions never does.
func TestKoeFootprintPutByEachTool(t *testing.T) {
	k := footprintRig(t)
	for _, look := range []struct {
		name string
		args Args
	}{{"get_sessions_overview", Args{}}, {"list_recipients", Args{}}} {
		if res := k.koeCall(look.name, look.args); isError(res) {
			t.Fatalf("%s: %s", look.name, text(res))
		}
	}
	for _, id := range []string{msgCodex, msgOpen, msgACP, msgCaller} {
		if f := k.footprint(id); f != "" {
			t.Fatalf("looking put %q on %s", f, id)
		}
	}
	// send_message, delivered.
	if res := k.koeSend("Web/worker", "go on", "routine"); isError(res) {
		t.Fatal(text(res))
	}
	if k.footprint(msgCodex) != "koe" {
		t.Fatalf("send_message: %q", k.footprint(msgCodex))
	}
	// send_message, queued.
	k.setNotNow(msgOpen, session.NotNowBusy)
	if res := k.koeSend("Shop/Worker", "later", "routine"); isError(res) || !strings.Contains(text(res), "queued") {
		t.Fatal(text(res))
	}
	if k.footprint(msgOpen) != "koe" {
		t.Fatalf("queued send_message: %q", k.footprint(msgOpen))
	}
	k.setNotNow(msgOpen, "")
	// answer_question (in a turn the user opened, which any rule lets
	// answer).
	k.setOpening(session.TurnOpening{Origin: provenance.Device("iphone", "iPhone")})
	k.openFootprintQuestion(msgACP)
	if res := k.koeCall("answer_question", Args{"session": "gem", "question_id": "q-1", "answers": []any{"A"}, "reason": "it asked"}); isError(res) {
		t.Fatal(text(res))
	}
	if k.footprint(msgACP) != "koe" {
		t.Fatalf("answer_question: %q", k.footprint(msgACP))
	}
	// supervise_session.
	res := k.koeCall("supervise_session", Args{"session": "Web/caller"})
	if isError(res) || !strings.Contains(compact(text(res)), `"koe_footprint":"koe"`) {
		t.Fatal(text(res))
	}
	if k.footprint(msgCaller) != "koe" {
		t.Fatalf("supervise_session: %q", k.footprint(msgCaller))
	}
	// open_session of a stopped session: started, with the footprint.
	if res := k.koeCall("open_session", Args{"session": "sleepy", "open": true}); isError(res) {
		t.Fatal(text(res))
	}
	if k.footprint(msgStopped) != "koe" {
		t.Fatalf("open_session: %q", k.footprint(msgStopped))
	}
	// create_session, without and with a prompt.
	if res := k.koeCall("create_session", Args{"path": t.TempDir(), "open": false}); isError(res) {
		t.Fatal(text(res))
	}
	if k.footprint("0b000000-0000-4000-8000-0000000000ff") != "koe" {
		t.Fatalf("create_session: %q", k.footprint("0b000000-0000-4000-8000-0000000000ff"))
	}
	// The overview and the recipients say it.
	ov := compact(text(k.koeCall("get_sessions_overview", Args{})))
	if !strings.Contains(ov, `"koe_footprint":"koe"`) {
		t.Fatalf("overview: %s", ov)
	}
	k.setTaken(msgOpen)
	if rc := compact(text(k.koeCall("list_recipients", Args{}))); !strings.Contains(rc, `"koe_footprint":"taken_by_user"`) {
		t.Fatalf("recipients: %s", rc)
	}
	// A standard session sees no footprint in its recipients and puts none.
	if rc := text(k.send(catalog.RoleStandard, "Shop/Worker", "hi")); isError(k.send(catalog.RoleStandard, "gem", "hi")) {
		t.Fatal(rc)
	}
	if k.footprint(msgOpen) != "taken_by_user" {
		t.Fatalf("a session's message changed the footprint: %q", k.footprint(msgOpen))
	}
}

func TestKoeCreateSessionWithPromptPutsTheFootprint(t *testing.T) {
	k := footprintRig(t)
	k.live.onStart = func(id string) {
		k.live.update(id, func(s *koewire.Session) {
			s.Status = koewire.SessionStatusRunning
			s.ProviderCapabilities = []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging}
		})
	}
	if res := k.koeCall("create_session", Args{"path": t.TempDir(), "open": false, "prompt": "build it"}); isError(res) {
		t.Fatal(text(res))
	}
	if f := k.footprint("0b000000-0000-4000-8000-0000000000ff"); f != "koe" {
		t.Fatalf("create_session with prompt: %q", f)
	}
}

// A session the user took takes nothing of Koe's outside a turn the user
// opened: an engine notice, another session's message, a mixed turn. The
// refusal says why, goes to Koe's log and leaves the footprint as it was.
// A device's or a local prompt opens a turn that may.
func TestKoeFootprintTakenSessionRefusesOutsideTheUsersTurn(t *testing.T) {
	k := footprintRig(t)
	k.setTaken(msgCodex)
	k.openFootprintQuestion(msgCodex)
	notUsers := []session.TurnOpening{
		{Origin: provenance.Digest()},
		{Origin: provenance.Session(msgCaller, "caller")},
		{Origin: provenance.Device("iphone", "iPhone"), Mixed: true},
		{Origin: provenance.Local("c1", "desktop"), Mixed: true},
	}
	for _, o := range notUsers {
		k.setOpening(o)
		for _, call := range []struct {
			name string
			args Args
		}{
			{"send_message", Args{"to": "Web/worker", "message": "go", "reason": "routine"}},
			{"answer_question", Args{"session": "Web/worker", "question_id": "q-1", "answers": []any{"A"}, "reason": "routine"}},
			{"supervise_session", Args{"session": "Web/worker"}},
			{"open_session", Args{"session": msgCodex, "open": false}},
		} {
			res := k.koeCall(call.name, call.args)
			if !isError(res) || !strings.Contains(text(res), "the user took session 'worker' over from you") {
				t.Fatalf("%+v %s: %s", o, call.name, text(res))
			}
		}
		if k.footprint(msgCodex) != "taken_by_user" {
			t.Fatalf("%+v: footprint %q", o, k.footprint(msgCodex))
		}
	}
	refused := 0
	for _, s := range k.steps(t) {
		if s.Outcome == autonomy.OutcomeRefused && strings.Contains(s.Refusal, "took session 'worker' over") {
			refused++
		}
	}
	if refused != 4*len(notUsers) {
		t.Fatalf("%d refusals in Koe's log, want %d", refused, 4*len(notUsers))
	}
	k.mu.Lock()
	n := len(k.delivered)
	k.mu.Unlock()
	if n != 0 {
		t.Fatalf("delivered %v", k.delivered)
	}
	// The user's turn: a device's, then a local one.
	k.setOpening(session.TurnOpening{Origin: provenance.Local("c1", "desktop")})
	if res := k.koeCall("supervise_session", Args{"session": "Web/worker"}); isError(res) {
		t.Fatal(text(res))
	}
	if k.footprint(msgCodex) != "koe" {
		t.Fatalf("local turn: %q", k.footprint(msgCodex))
	}
	k.setTaken(msgCodex)
	k.setOpening(session.TurnOpening{Origin: provenance.Device("iphone", "iPhone")})
	if res := k.koeSend("Web/worker", "go", ""); isError(res) {
		t.Fatal(text(res))
	}
	if k.footprint(msgCodex) != "koe" {
		t.Fatalf("device turn: %q", k.footprint(msgCodex))
	}
}

// What Koe and the sessions deliver never carries the origin local, even
// in a turn a local client opened.
func TestKoeAndSessionMessagesAreNeverLocal(t *testing.T) {
	k := footprintRig(t)
	k.setOpening(session.TurnOpening{Origin: provenance.Local("c1", "desktop")})
	if res := k.koeSend("Web/worker", "from Koe", "routine"); isError(res) {
		t.Fatal(text(res))
	}
	if res := k.send(catalog.RoleStandard, "Shop/Worker", "from a session"); isError(res) {
		t.Fatal(text(res))
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.origins) != 2 || k.origins[0].Kind != provenance.KindKoe || k.origins[1].Kind != provenance.KindSession {
		t.Fatalf("origins %+v", k.origins)
	}
	for _, o := range k.origins {
		if o.Kind == provenance.KindLocal || session.FootprintUserOrigin(o) {
			t.Fatalf("a delivery counts as the user's: %+v", o)
		}
	}
}

// Koe itself, a stopped session, a plan's agent or another engine's
// session (no session of this engine) never take the footprint.
func TestKoeFootprintRefusedWithoutASession(t *testing.T) {
	k := footprintRig(t)
	for _, c := range []struct{ to, want string }{
		{"Koe", "your own session"},
		{"sleepy", "stopped"},
		{"plan-38-builder", "no session of this engine"},
		{"other-engine/worker", "no session of this engine"},
	} {
		if res := k.koeCall("supervise_session", Args{"session": c.to}); !isError(res) || !strings.Contains(text(res), c.want) {
			t.Fatalf("supervise %s: %s", c.to, text(res))
		}
		if res := k.koeSend(c.to, "hi", "routine"); !isError(res) {
			t.Fatalf("send to %s: %s", c.to, text(res))
		}
	}
	if k.footprint(msgKoe) != "" || k.footprint(msgStopped) != "" {
		t.Fatalf("footprints: Koe %q, stopped %q", k.footprint(msgKoe), k.footprint(msgStopped))
	}
}

// release_session takes the footprint off; a session the user took stays
// theirs; `stop` also stops it.
func TestKoeReleaseSession(t *testing.T) {
	k := footprintRig(t)
	if res := k.koeCall("supervise_session", Args{"session": "Web/worker"}); isError(res) {
		t.Fatal(text(res))
	}
	if res := k.koeCall("release_session", Args{"session": "Web/worker"}); isError(res) || k.footprint(msgCodex) != "" {
		t.Fatalf("%s: %q", text(res), k.footprint(msgCodex))
	}
	k.setTaken(msgOpen)
	if res := k.koeCall("release_session", Args{"session": "Shop/Worker"}); isError(res) || !strings.Contains(text(res), "stays theirs") || k.footprint(msgOpen) != "taken_by_user" {
		t.Fatalf("%s: %q", text(res), k.footprint(msgOpen))
	}
	if res := k.koeCall("supervise_session", Args{"session": "gem"}); isError(res) {
		t.Fatal(text(res))
	}
	k.live.update(msgACP, func(s *koewire.Session) { s.Activity = koewire.SessionActivityIdle })
	res := k.koeCall("release_session", Args{"session": "gem", "stop": true})
	var out map[string]any
	if isError(res) || json.Unmarshal([]byte(text(res)), &out) != nil || out["stopped"] != true {
		t.Fatal(text(res))
	}
	if s, _ := k.live.Session(msgACP); s.Status != koewire.SessionStatusStopped || k.footprint(msgACP) != "" {
		t.Fatalf("stopped %s, footprint %q", s.Status, k.footprint(msgACP))
	}
	if res := k.koeCall("release_session", Args{"session": "Koe"}); !isError(res) {
		t.Fatal(text(res))
	}
	actions := map[autonomy.PlanAction]int{}
	for _, s := range k.steps(t) {
		actions[s.Action]++
	}
	if actions[autonomy.ActionReleaseSession] != 4 || actions[autonomy.ActionSuperviseSession] != 2 {
		t.Fatalf("log actions %v", actions)
	}
}

// When the user takes a session, Koe's messages queued for it that Koe
// sent outside a turn the user opened leave the queue, Koe gets the drop
// notice and its log says so; the ones of a turn the user opened stay.
func TestKoeQueuedMessagesDroppedWhenTheUserTakes(t *testing.T) {
	k := footprintRig(t)
	k.setNotNow(msgCodex, session.NotNowBusy)
	k.setOpening(session.TurnOpening{Origin: provenance.Digest()})
	if res := k.koeSend("Web/worker", "on my own", "routine"); isError(res) {
		t.Fatal(text(res))
	}
	k.setOpening(session.TurnOpening{Origin: provenance.Device("iphone", "iPhone")})
	if res := k.koeSend("Web/worker", "the user asked", ""); isError(res) {
		t.Fatal(text(res))
	}
	if n := k.svc.Pending(msgCodex); n != 2 {
		t.Fatalf("pending %d", n)
	}
	k.setTaken(msgCodex)
	dropped := k.svc.DropTaken(msgCodex)
	if len(dropped) != 1 || dropped[0].Text != "on my own" {
		t.Fatalf("dropped %+v", dropped)
	}
	if n := k.svc.Pending(msgCodex); n != 1 {
		t.Fatalf("pending after the take %d", n)
	}
	// Koe's notice of the drop waits in Koe's own queue.
	if n := k.svc.Pending(msgKoe); n != 1 {
		t.Fatalf("Koe's notices %d", n)
	}
	k.setNotNow(msgCodex, "")
	k.svc.Settle()
	k.mu.Lock()
	defer k.mu.Unlock()
	var toWorker []string
	for _, d := range k.delivered {
		if strings.HasPrefix(d, msgCodex) {
			toWorker = append(toWorker, d)
		}
		if strings.HasPrefix(d, msgKoe) && !strings.Contains(d, "took the session over") {
			t.Fatalf("Koe's notice: %s", d)
		}
	}
	if len(toWorker) != 1 || toWorker[0] != msgCodex+": the user asked" {
		t.Fatalf("delivered %v", toWorker)
	}
	k.mu.Unlock()
	discarded := 0
	for _, s := range k.steps(t) {
		if s.Outcome == autonomy.OutcomeDiscarded && s.Refusal == autonomy.TakenDiscardRefusal && s.Message == "on my own" && s.SessionID == msgCodex {
			discarded++
		}
	}
	k.mu.Lock()
	if discarded != 1 {
		t.Fatalf("Koe's log: %d discards", discarded)
	}
}
