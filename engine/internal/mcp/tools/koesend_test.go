// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// koeRig is the message rig with Koe's step (autonomy.KoeSendService)
// over its sessions, a clock the test moves, and Koe's turn opened by the
// user or not.
type koeRig struct {
	*messageRig
	log   *autonomy.AutonomyLog
	store *autonomy.Store

	clockMu sync.Mutex
	now     time.Time
	byUser  bool
	// local: Koe's turn was typed on a local client (provenance.Local).
	local   bool
	mayType bool
	// answered are the choices made in a dialog: "session: question index, option".
	answered []string
	// opening, when set, is what opened Koe's turn, over byUser and local.
	opening *session.TurnOpening
	// dec is the decision book, over the rig's store.
	dec  *autonomy.DecisionService
	dir  string
	turn TurnOpening
}

// newKoeSends is Koe's step over the rig's sessions, store and decisions.
func (k *koeRig) newKoeSends(t *testing.T) *autonomy.KoeSendService {
	t.Helper()
	del := autonomy.NewKoeSendService(autonomy.KoeSendDeps{Store: k.store, Log: k.log, Sessions: k.live, Now: k.clock,
		Pacing: time.Millisecond, HandQuestion: k.handQuestion,
		CanTakeInput: func(string) session.InputHolds {
			k.clockMu.Lock()
			defer k.clockMu.Unlock()
			if !k.mayType {
				return session.HoldInputBox
			}
			return session.HoldAwaiting
		},
		AnswerQuestion: func(_ context.Context, id, _ string, index, option int) error {
			k.clockMu.Lock()
			defer k.clockMu.Unlock()
			k.answered = append(k.answered, fmt.Sprintf("%s: %d, %d", id, index, option))
			return nil
		}})
	t.Cleanup(del.Close)
	return del
}

func (k *koeRig) clock() time.Time {
	k.clockMu.Lock()
	defer k.clockMu.Unlock()
	return k.now
}

func (k *koeRig) advance(d time.Duration) {
	k.clockMu.Lock()
	k.now = k.now.Add(d)
	k.clockMu.Unlock()
}

func newKoeRig(t *testing.T, opts ...func(*messages.Config)) *koeRig {
	t.Helper()
	k := &koeRig{now: time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC), mayType: true}
	k.messageRig = newMessageRig(t, append([]func(*messages.Config){func(c *messages.Config) { c.Now = k.clock }}, opts...)...)
	dir := t.TempDir()
	store, err := autonomy.OpenStore(autonomy.StoreConfig{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	k.store, k.dir = store, dir
	k.log = autonomy.OpenLog(autonomy.LogConfig{Dir: dir})
	k.dec = autonomy.NewDecisionService(autonomy.DecisionDeps{Store: store, Log: k.log, Now: k.clock})
	del := k.newKoeSends(t)
	turn := func(string) (session.TurnOpening, bool) {
		k.clockMu.Lock()
		defer k.clockMu.Unlock()
		if k.opening != nil {
			return *k.opening, true
		}
		if k.byUser {
			return session.TurnOpening{Origin: provenance.Device("iphone", "iPhone")}, true
		}
		if k.local {
			return session.TurnOpening{Origin: provenance.Local("c1", "desktop")}, true
		}
		return session.TurnOpening{Origin: provenance.Digest()}, true
	}
	k.turn = turn
	k.tools.Close()
	k.tools = New(Deps{Sessions: k.live, Messages: k.svc, KoeSends: del, TurnOpening: turn})
	t.Cleanup(k.tools.Close)
	return k
}

// koeSend is send_message called by Koe.
func (k *koeRig) koeSend(to, message, reason string) *koewire.McpCallResult {
	args := Args{"to": to, "message": message}
	if reason != "" {
		args["reason"] = reason
	}
	return k.tools.Run(Call{Ctx: context.Background(), Session: msgKoe, Role: catalog.RoleOrchestrator}, "send_message", args)
}

// steps are the log's entries of Koe's sends, oldest first.
func (k *koeRig) steps(t *testing.T) []autonomy.LogDelegationStep {
	t.Helper()
	entries, err := k.log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var out []autonomy.LogDelegationStep
	for _, e := range entries {
		if e.Delegation != nil {
			out = append(out, *e.Delegation)
		}
	}
	return out
}

// What Koe sends to a free session reaches it as exactly its
// text, with Koe's provenance (never a device's nor another session's),
// Koe follows it, and the log has the target, the text, the mode, whether
// the turn was the user's, the reason and the result.
func TestKoeSendIsTheUsersWord(t *testing.T) {
	k := newKoeRig(t)
	res := k.koeSend("Web/worker", "  sigue con los tests  ", "it finished its turn and the plan says go on")
	if isError(res) || !strings.Contains(text(res), "delivered to session 'worker' as the user's word") {
		t.Fatalf("delivered: %s", text(res))
	}
	k.mu.Lock()
	if !slices.Equal(k.delivered, []string{msgCodex + ": sigue con los tests"}) || len(k.origins) != 1 {
		t.Fatalf("deliveries %v", k.delivered)
	}
	origin := k.origins[0]
	k.mu.Unlock()
	if origin.Kind != provenance.KindKoe || origin.LogID == "" || origin.SenderID != "" || origin.DeviceID != "" {
		t.Fatalf("origin %+v", origin)
	}
	steps := k.steps(t)
	if len(steps) != 1 {
		t.Fatalf("log %+v", steps)
	}
	s := steps[0]
	if s.ID != origin.LogID || s.SessionID != msgCodex || s.SessionName != "worker" || s.Message != "sigue con los tests" ||
		s.ByUser || s.Reason != "it finished its turn and the plan says go on" ||
		s.Outcome != autonomy.OutcomeSent {
		t.Fatalf("log step %+v", s)
	}

	// Another session's send_message is still marked as that session's.
	if res := k.send(catalog.RoleStandard, "Shop/Worker", "hola"); isError(res) {
		t.Fatal(text(res))
	}
	k.mu.Lock()
	if o := k.origins[1]; o.Kind != provenance.KindSession || o.SenderID != msgCaller {
		t.Errorf("a session's origin %+v", o)
	}
	k.mu.Unlock()
}

// send_message has no `order` any more: one Koe still passes is not read,
// and what goes is Koe's plain message, with Koe's provenance and no
// header of an order.
func TestKoeSendWithOrderIsAPlainMessage(t *testing.T) {
	k := newKoeRig(t)
	args := Args{"to": "Web/worker", "message": "despliega", "reason": "the user asked for it",
		"order": map[string]any{"words": []any{"despliega"}}}
	res := k.tools.Run(Call{Ctx: context.Background(), Session: msgKoe, Role: catalog.RoleOrchestrator}, "send_message", args)
	if isError(res) || !strings.Contains(text(res), "delivered to session 'worker' as the user's word") {
		t.Fatalf("delivered: %s", text(res))
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if !slices.Equal(k.delivered, []string{msgCodex + ": despliega"}) || len(k.origins) != 1 || k.origins[0].Kind != provenance.KindKoe {
		t.Fatalf("deliveries %v, origins %+v", k.delivered, k.origins)
	}
}

// Outside a turn the user opened the reason is mandatory; in one
// it is not, and the log says the turn was the user's.
func TestKoeSendReasonRule(t *testing.T) {
	k := newKoeRig(t)
	res := k.koeSend("Web/worker", "sigue", "")
	if !isError(res) || !strings.Contains(text(res), "missing `reason`") || !strings.Contains(text(res), "recorded in the user's log") {
		t.Fatalf("no reason: %s", text(res))
	}
	k.mu.Lock()
	if len(k.delivered) != 0 {
		t.Fatalf("delivered %v", k.delivered)
	}
	k.mu.Unlock()
	if s := k.steps(t); len(s) != 1 || s[0].Outcome != autonomy.OutcomeRefused || s[0].SessionID != msgCodex || !strings.Contains(s[0].Refusal, "reason") {
		t.Fatalf("log %+v", s)
	}

	k.clockMu.Lock()
	k.byUser = true
	k.clockMu.Unlock()
	if res := k.koeSend("Web/worker", "dice el usuario que pares", ""); isError(res) {
		t.Fatalf("in the user's turn: %s", text(res))
	}
	if s := k.steps(t); len(s) != 2 || s[1].Outcome != autonomy.OutcomeSent || !s[1].ByUser || s[1].Reason != "" {
		t.Fatalf("log %+v", s)
	}
}

// A turn typed on a local client the engine does not take as the user's
// word (the desktop app on macOS, `koecode client`) still needs a reason,
// and the refusal says why instead of «outside a turn the user opened».
func TestKoeSendReasonInALocalTurn(t *testing.T) {
	k := newKoeRig(t)
	k.clockMu.Lock()
	k.local = true
	k.clockMu.Unlock()
	res := k.koeSend("Web/worker", "hola mundo", "")
	if !isError(res) || !strings.Contains(text(res), "missing `reason`: this turn was typed on a client the engine does not take as the user's word") ||
		strings.Contains(text(res), "outside a turn the user opened") {
		t.Fatalf("no reason in a local turn: %s", text(res))
	}
	if res := k.koeSend("Web/worker", "hola mundo", "the user asked for it in the desktop app"); isError(res) {
		t.Fatalf("with a reason: %s", text(res))
	}
	if s := k.steps(t); len(s) != 2 || s[0].Outcome != autonomy.OutcomeRefused || s[1].Outcome != autonomy.OutcomeSent || s[1].ByUser {
		t.Fatalf("log %+v", s)
	}
}

// A busy target gets Koe's messages queued, in order, one per turn,
// each checked again before it goes; one that waits 10 minutes is
// dropped and Koe gets the notice.
func TestKoeSendQueued(t *testing.T) {
	k := newKoeRig(t)
	k.setNotNow(msgCodex, session.NotNowBusy)
	for _, m := range []string{"first", "second"} {
		res := k.koeSend("Web/worker", m, "queued work")
		if isError(res) || !strings.Contains(text(res), "The message is queued") || !strings.Contains(text(res), "never expires") {
			t.Fatalf("%s: %s", m, text(res))
		}
	}
	if s := k.steps(t); len(s) != 2 || s[0].Outcome != autonomy.OutcomeQueued || s[1].Outcome != autonomy.OutcomeQueued {
		t.Fatalf("log %+v", s)
	}
	k.svc.Settle()
	k.mu.Lock()
	if len(k.delivered) != 0 {
		t.Fatalf("delivered while busy: %v", k.delivered)
	}
	k.mu.Unlock()
	// The gate opens: the first goes; the second waits for its turn's end.
	k.setNotNow(msgCodex, "")
	k.svc.Settle()
	k.mu.Lock()
	if len(k.delivered) != 1 {
		t.Fatalf("the second did not wait for the turn: %v", k.delivered)
	}
	k.mu.Unlock()
	k.endLastTurn(msgCodex)
	k.svc.Settle()
	k.mu.Lock()
	if !slices.Equal(k.delivered, []string{msgCodex + ": first", msgCodex + ": second"}) ||
		k.origins[0].Kind != provenance.KindKoe || k.origins[1].Kind != provenance.KindKoe || k.origins[0].LogID == k.origins[1].LogID {
		t.Fatalf("deliveries %v, origins %+v", k.delivered, k.origins)
	}
	k.mu.Unlock()
	// No expiry: a message to a target busy for a day still waits, and
	// Koe gets no notice.
	k.setNotNow(msgOpen, session.NotNowBusy)
	if res := k.koeSend("Shop/Worker", "not too late", "queued work"); isError(res) {
		t.Fatal(text(res))
	}
	k.advance(24 * time.Hour)
	k.svc.Settle()
	if k.svc.Pending(msgOpen) != 1 || k.svc.Pending(msgKoe) != 0 {
		t.Fatalf("pending: target %d, Koe %d", k.svc.Pending(msgOpen), k.svc.Pending(msgKoe))
	}
}

// A session with a question dialog open queues Koe's message, as any
// session's, until the wait ends: nothing refuses it. answer_question
// chooses the options («the first», a number, a label) through the dialog, only when
// nobody types in the session, and logs it with the reason rule.
func TestKoeAnswerQuestion(t *testing.T) {
	k := newKoeRig(t)
	q := &koewire.Question{Questions: []koewire.QuestionItem{
		{Question: "Which database?", Options: []koewire.QuestionOption{{Label: "Postgres"}, {Label: "SQLite"}}},
		{Question: "Migrate now?", Options: []koewire.QuestionOption{{Label: "Yes"}, {Label: "Later"}, {Label: "Never"}}},
		{Question: "Port?", Options: []koewire.QuestionOption{{Label: "5432"}, {Label: "6543"}}},
	}, Answers: []int64{}}
	k.live.mu.Lock()
	for i := range k.live.sessions {
		if k.live.sessions[i].ID == msgCodex {
			k.live.sessions[i].PendingPermission = &koewire.PendingPermission{Tool: "AskUserQuestion", Question: q, RequestID: "q-1"}
		}
	}
	k.live.mu.Unlock()
	k.setHold(msgCodex, session.HoldAwaiting)
	// The reason rule decides a turn the user did not open.

	res := k.koeSend("Web/worker", "Postgres", "it asked")
	if isError(res) || !strings.Contains(text(res), "The message is queued") || !strings.Contains(text(res), "waiting for the user") {
		t.Fatalf("a message to an open dialog: %s", text(res))
	}
	answer := func(args Args) *koewire.McpCallResult {
		if _, ok := args["question_id"]; !ok {
			args["question_id"] = "q-1"
		}
		return k.tools.Run(Call{Ctx: context.Background(), Session: msgKoe, Role: catalog.RoleOrchestrator}, "answer_question", args)
	}
	// No reason outside the user's turn.
	if res := answer(Args{"session": "Web/worker", "answers": []any{"the first", 2.0, "6543"}}); !isError(res) || !strings.Contains(text(res), "missing `reason`") {
		t.Fatalf("no reason: %s", text(res))
	}
	// Somebody types in the session.
	k.clockMu.Lock()
	k.mayType = false
	k.clockMu.Unlock()
	if res := answer(Args{"session": "Web/worker", "answers": []any{"the first", 2.0, "6543"}, "reason": "routine"}); !isError(res) || !strings.Contains(text(res), "typing") {
		t.Fatalf("typing: %s", text(res))
	}
	k.clockMu.Lock()
	k.mayType = true
	k.clockMu.Unlock()
	res = answer(Args{"session": "Web/worker", "answers": []any{"the first", 2.0, "6543"}, "reason": "routine"})
	if isError(res) || !strings.Contains(text(res), "Postgres") || !strings.Contains(text(res), "Later") || !strings.Contains(text(res), "6543") {
		t.Fatalf("answered: %s", text(res))
	}
	testutil.Eventually(t, "the three choices", 5*time.Second, func() bool {
		k.clockMu.Lock()
		defer k.clockMu.Unlock()
		return len(k.answered) == 3
	})
	k.clockMu.Lock()
	if !slices.Equal(k.answered, []string{msgCodex + ": 0, 0", msgCodex + ": 1, 1", msgCodex + ": 2, 1"}) {
		t.Fatalf("answered %v", k.answered)
	}
	k.clockMu.Unlock()
	k.mu.Lock()
	if len(k.delivered) != 0 {
		t.Fatalf("a message was delivered: %v", k.delivered)
	}
	k.mu.Unlock()
	steps := k.steps(t)
	if len(steps) != 4 {
		t.Fatalf("log %+v", steps)
	}
	if s := steps[3]; s.Outcome != autonomy.OutcomeSent || s.SessionID != msgCodex || s.Reason != "routine" ||
		s.QuestionID != "q-1" || s.Action != autonomy.ActionAnswerQuestion ||
		!strings.Contains(s.Message, "«the first»") {
		t.Fatalf("log step %+v", s)
	}
	if s := steps[0]; s.Outcome != autonomy.OutcomeQueued || s.Refusal != "" || s.SessionID != msgCodex {
		t.Errorf("Koe's message to the open dialog: %+v", s)
	}
	for i, why := range []string{"reason", "typing"} {
		if s := steps[i+1]; s.Outcome != autonomy.OutcomeRefused || !strings.Contains(s.Refusal, why) {
			t.Errorf("refusal %d: %+v", i, s)
		}
	}
	// A session with no dialog open: pointed to send_message.
	if res := answer(Args{"session": "Shop/Worker", "answers": []any{"1"}, "reason": "routine"}); !isError(res) || !strings.Contains(text(res), "send_message") {
		t.Fatalf("no dialog: %s", text(res))
	}
	// Only Koe sees it.
	if _, ok := catalog.LookupForRole(catalog.RoleStandard, "answer_question"); ok {
		t.Error("a standard session may call answer_question")
	}
}

// While Koe is paused nothing it sends goes out (a message, a dialog's
// answers) and no session's message reaches it; resumed, both go again.
func TestPausedKoeNeitherSendsNorGetsMessages(t *testing.T) {
	k := newKoeRig(t)
	pause := func(on bool) {
		if _, err := k.store.SetPaused(on); err != nil {
			t.Fatal(err)
		}
	}
	toKoe := func() *koewire.McpCallResult {
		return k.tools.Run(Call{Ctx: context.Background(), Session: msgCaller}, "send_message", Args{"to": "Koe", "message": "hola"})
	}
	pause(true)
	if res := k.koeSend("Web/worker", "sigue", "the plan says go on"); !isError(res) || !strings.Contains(text(res), autonomy.KoePausedRefusal) {
		t.Fatalf("Koe's send while paused: %s", text(res))
	}
	if res := toKoe(); !isError(res) || !strings.Contains(text(res), KoePausedForSessions) {
		t.Fatalf("a message to Koe while paused: %s", text(res))
	}
	k.mu.Lock()
	n := len(k.delivered)
	k.mu.Unlock()
	if n != 0 {
		t.Fatalf("delivered while paused: %v", k.delivered)
	}
	if steps := k.steps(t); len(steps) != 1 || steps[0].Outcome != autonomy.OutcomeRefused {
		t.Fatalf("log %+v", steps)
	}
	pause(false)
	if res := k.koeSend("Web/worker", "sigue", "the plan says go on"); isError(res) {
		t.Fatalf("Koe's send once resumed: %s", text(res))
	}
	if res := toKoe(); isError(res) {
		t.Fatalf("a message to Koe once resumed: %s", text(res))
	}
}

// Koe's reply after a send says how the reply comes: the session has
// Koe's footprint, so its questions, blocks and the end of its turn reach
// Koe, until release_session. It never promises a follow nor names
// `handoff`.
func TestKoeSendReplyTellsHowTheReplyComes(t *testing.T) {
	k := newKoeRig(t)
	k.clockMu.Lock()
	k.byUser = true
	k.clockMu.Unlock()
	for _, to := range []string{"@GEM", "Web/worker"} {
		res := k.koeSend(to, "¿cómo va?", "")
		if isError(res) || !strings.Contains(text(res), "The session has your footprint") || !strings.Contains(text(res), "release_session") ||
			strings.Contains(text(res), "follow") || strings.Contains(text(res), "handoff") {
			t.Fatalf("%s: %s", to, text(res))
		}
	}
}

// Koe takes back a message still waiting for a busy session: the session
// never gets it, and the user's log records it as discarded by Koe.
func TestKoeWithdrawsAQueuedMessage(t *testing.T) {
	k := newKoeRig(t)
	k.setNotNow(msgCodex, session.NotNowBusy)
	if res := k.koeSend("Web/worker", "an order that changed", "queued work"); isError(res) {
		t.Fatal(text(res))
	}
	view := k.svc.View(msgCodex)
	if len(view) != 1 {
		t.Fatalf("queue %+v", view)
	}
	res := k.tools.Run(Call{Ctx: context.Background(), Session: msgKoe, Role: catalog.RoleOrchestrator}, "withdraw_message", Args{"message_id": view[0].ID})
	if isError(res) || !strings.Contains(text(res), "Withdrawn") {
		t.Fatalf("withdraw: %s", text(res))
	}
	s := k.steps(t)
	if len(s) != 2 || s[0].Outcome != autonomy.OutcomeQueued || s[1].Outcome != autonomy.OutcomeDiscarded ||
		s[1].Refusal != autonomy.WithdrawnRefusal || s[1].SessionID != msgCodex {
		t.Fatalf("log %+v", s)
	}
	k.setNotNow(msgCodex, "")
	k.svc.Settle()
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.delivered) != 0 {
		t.Fatalf("delivered %v", k.delivered)
	}
}
