// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

// A plan's events reach its owner on the real engine, with fakeclaude as
// every agent: a session that owns the plan gets a [KoeCode] message and
// its turn; only once that turn ends with the plan still needing something
// is the session blocked («its plan needs something»), and the engine's
// single alert point tells the user. Nothing goes to decision.list.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// askingSteps is the plan's agents: step 1's agent, after a pause (so the
// test can give the plan an owner first), stops it with a question for its
// owner; once answered with «Usa MQTT», the next agent does the step.
func askingSteps(out string) script.Script {
	return script.Script{PrintMode: &script.PrintScript{
		IsError: true, Result: "fakeclaude: no case for this brief", Exit: 1,
		Cases: []script.PrintCase{
			{When: []string{"Do step #1 «Uno»", "Usa MQTT"}, Script: stepDone(out, "uno.txt", "uno\n")},
			{When: []string{"Do step #1 «Uno»"}, Script: script.PrintScript{Steps: []script.PrintStep{
				{SleepMS: 1500}, stepAsks(out, "¿MQTT o HTTP?"),
			}}},
		},
	}}
}

// askingPlan makes the plan of one step «Uno» of askingSteps, in a new
// project «Proyecto».
func askingPlan(t *testing.T, r *serveRun, c *testclient.KoeWire, repo string) koewire.Plan {
	t.Helper()
	return stepPlanOf(t, r, c, repo, []plans.StepInput{{Title: "Uno", Brief: "Escribe uno.txt."}})
}

// answerStep answers the plan's first step from the app.
func answerStep(t *testing.T, c *testclient.KoeWire, planID, answer string) {
	t.Helper()
	step := planOf(t, c, planID).Steps[0]
	if res := c.Call(koewire.MethodPlanAnswerStep, &koewire.PlanAnswerStepParams{PlanID: planID, StepID: step.ID, Answer: &answer}); res.Error != nil {
		t.Fatalf("plan.answer_step: %+v", res.Error)
	}
}

// fifo makes a named pipe for a turn that waits (script.Step.AwaitPipe).
func fifo(t *testing.T, name string) string {
	t.Helper()
	pipe := filepath.Join(t.TempDir(), name)
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	return pipe
}

// sessionWait is what the engine publishes of session id's wait.
func sessionWait(t *testing.T, r *serveRun, id string) *koewire.SessionWait {
	t.Helper()
	s, ok := r.engine.mgr.Session(id)
	if !ok {
		t.Fatalf("no session %s", id)
	}
	return s.WaitingFor
}

// planBlocked reports whether session id is blocked by its plans planIDs
// (reason plan_needs_attention with exactly those plan_ids).
func planBlocked(t *testing.T, r *serveRun, id string, planIDs ...string) bool {
	t.Helper()
	w := sessionWait(t, r, id)
	return w != nil && w.Kind == koewire.SessionWaitKindBlocked && w.Reason != nil &&
		*w.Reason == koewire.SessionBlockReasonPlanNeedsAttention && slices.Equal(w.PlanIDs, planIDs)
}

// noPlanNeeds reports whether session id has no plan that needs it.
func noPlanNeeds(t *testing.T, r *serveRun, id string) bool {
	t.Helper()
	w := sessionWait(t, r, id)
	return w == nil || (len(w.PlanIDs) == 0 && (w.Reason == nil || *w.Reason != koewire.SessionBlockReasonPlanNeedsAttention))
}

// planMessages are the texts of the [KoeCode] messages the engine put
// in session id's chat, oldest first.
func planMessages(t *testing.T, c *testclient.KoeWire, sessionID string) []string {
	t.Helper()
	res := rpctest.Decode[koewire.ChatHistoryResult](t, c.Call(koewire.MethodChatHistory, &koewire.ChatHistoryParams{SessionID: sessionID}))
	var out []string
	for _, it := range res.Items {
		if it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindApp {
			out = append(out, it.Peer.Text)
		}
	}
	return out
}

// planOwnerEngine starts an engine whose plans run askingSteps, with
// the session agents playing sc, and a client on it.
func planOwnerEngine(t *testing.T, sc script.Script) (r *serveRun, c *testclient.KoeWire, repo string, log *frameLog) {
	t.Helper()
	dir := t.TempDir()
	repo = filepath.Join(dir, "repo")
	data := t.TempDir()
	planRepo(t, repo, "a")
	out := filepath.Join(dir, "agents.jsonl")
	env := planRunEnv(t, data, filepath.Join(dir, "worktrees"), askingSteps(out))
	logAgentCalls(t, out)
	testutil.SetHome(t, t.TempDir())
	r = startServeFlags(t, data, repo, sc, env, []string{serveTCP})
	log = &frameLog{}
	c = r.dialDeviceLogged(t, "iPhone", log)
	return r, c, repo, log
}

// launchOwnedBy starts plan, then gives it to its owner (sessionID for
// a session).
func launchOwnedBy(t *testing.T, r *serveRun, c *testclient.KoeWire, plan koewire.Plan, kind koewire.PlanOwnerKind, sessionID string) {
	t.Helper()
	rpctest.Decode[koewire.PlanStartResult](t, c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
	setOwner(t, r, plan.ID, kind, sessionID)
}

// setOwner gives the plan to its owner (sessionID for a session).
func setOwner(t *testing.T, r *serveRun, planID string, kind koewire.PlanOwnerKind, sessionID string) {
	t.Helper()
	if _, err := r.engine.runs.ReassignOwner(planID, plans.PlanOwner{Kind: kind, SessionID: sessionID}, plans.Actor{Kind: plans.ActorUser}); err != nil {
		t.Fatal(err)
	}
}

// A session «web» owns the plan and has no footprint: the stopped step
// reaches web as a [KoeCode] message, with nothing in decision.list and no
// alert, and web is not blocked while the turn that carries it runs. The turn
// ends with the step still stopped: web is blocked by its plan
// (plan_needs_attention, the plan's id) and the alert point tells the user
// «needs you». The step answered from the app, the block and its alert go at
// once. The plan then completes: web is told, and it is news, never a block.
func TestServePlanOwnerSessionBlocks(t *testing.T) {
	pipe := fifo(t, "web-turn")
	sc := script.Script{Turns: [][]script.Step{{{
		PromptContains: []script.PromptCase{{When: []string{"STOPPED"}, Steps: []script.Step{
			script.Say("Lo miro"), {AwaitPipe: pipe}, script.Say("Se lo cuento al usuario"), script.Stop(),
		}}},
		Default: []script.Step{script.Say("Hecho"), script.Stop()},
	}}}}
	r, c, repo, log := planOwnerEngine(t, sc)
	plan := askingPlan(t, r, c, repo)
	web := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "web", "--permission-mode", "default")
	launchOwnedBy(t, r, c, plan, koewire.PlanOwnerKindSession, web.ID)
	waitStopped(t, c, plan.ID, 30*time.Second)

	// The message, in web's turn; no decision, no alert, no block.
	testutil.Eventually(t, "the [KoeCode] message in web's chat", 20*time.Second, func() bool {
		m := planMessages(t, c, web.ID)
		return len(m) == 1 && strings.Contains(m[0], "#1 «Uno»: STOPPED")
	})
	time.Sleep(300 * time.Millisecond) // the reconciliations after the message
	if !noPlanNeeds(t, r, web.ID) {
		t.Fatalf("web blocked while its turn runs: %+v", sessionWait(t, r, web.ID))
	}
	if d := rpctest.Decode[koewire.DecisionListResult](t, c.Call(koewire.MethodDecisionList, &koewire.DecisionListParams{})).Decisions; len(d) != 0 {
		t.Fatalf("decision.list: %+v", d)
	}
	if got := listAlerts(t, c); len(got) != 0 {
		t.Fatalf("alerts while web has its chance: %+v", got)
	}

	// The turn ends with the step stopped.
	letGo(t, pipe)
	testutil.Eventually(t, "web blocked by its plan", 20*time.Second, func() bool { return planBlocked(t, r, web.ID, plan.ID) })
	var alert koewire.Alert
	testutil.Eventually(t, "the «needs you» alert of web", alertWithin, func() bool {
		var ok bool
		alert, ok = alertOf(listAlerts(t, c), web.ID, koewire.AlertReasonBlocked)
		return ok
	})
	if alert.Family != koewire.AlertFamilyNeedsYou {
		t.Fatalf("alert %+v", alert)
	}
	if w := listWaiting(t, c); len(w) != 1 || w[0].ID != alert.ID {
		t.Fatalf("waiting %+v", w)
	}
	for _, a := range listAlerts(t, c) {
		if a.PlanID != nil {
			t.Fatalf("a plan of a session alerts as a plan: %+v", a)
		}
	}

	// Answered from the app, the block and its alert go.
	answerStep(t, c, plan.ID, "Usa MQTT")
	testutil.Eventually(t, "web's block gone", alertWithin, func() bool {
		return noPlanNeeds(t, r, web.ID) && seenAlerts(t, log).removed[alert.ID] == 1
	})

	// Completed is news for web, never a block.
	waitPlanStatus(t, c, plan.ID, koewire.PlanStatusCompleted, 60*time.Second)
	testutil.Eventually(t, "the plan's end in web's chat", 20*time.Second, func() bool {
		return len(planMessages(t, c, web.ID)) == 2
	})
	if m := planMessages(t, c, web.ID)[1]; !strings.Contains(m, "Plan 1 «Motor»") || strings.Contains(m, "STOPPED") {
		t.Fatalf("the plan's end: %q", m)
	}
	waitState(t, r, web.ID, "ready")
	if !noPlanNeeds(t, r, web.ID) {
		t.Fatalf("web blocked by a completed plan: %+v", sessionWait(t, r, web.ID))
	}
	_ = os.Remove(pipe)
}

// The owner answers the stopped step with answer_step in the turn that
// carried it; that turn ends with nothing stopped, so the session is never
// blocked and nothing alerts.
func TestServePlanOwnerAnswersInItsTurn(t *testing.T) {
	out := filepath.Join(t.TempDir(), "web-mcp.jsonl")
	sc := script.Script{Turns: [][]script.Step{{{
		PromptContains: []script.PromptCase{{When: []string{"STOPPED"}, Steps: []script.Step{
			{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{
				{Name: "answer_step", Arguments: map[string]any{"plan": "1", "step": "1", "answer": "Usa MQTT"}},
			}}},
			script.Say("Contestada"), script.Stop(),
		}}},
		Default: []script.Step{script.Say("Hecho"), script.Stop()},
	}}}}
	r, c, repo, _ := planOwnerEngine(t, sc)
	plan := askingPlan(t, r, c, repo)
	web := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "web", "--permission-mode", "default")
	launchOwnedBy(t, r, c, plan, koewire.PlanOwnerKindSession, web.ID)
	waitStopped(t, c, plan.ID, 30*time.Second)
	// The plan completes only if web's answer_step reached it.
	testutil.Eventually(t, "the plan completed", 60*time.Second, func() bool {
		return planOf(t, c, plan.ID).Status == koewire.PlanStatusCompleted
	})
	testutil.Eventually(t, "the plan's end in web's chat", 20*time.Second, func() bool {
		return len(planMessages(t, c, web.ID)) == 2
	})
	waitState(t, r, web.ID, "ready")
	if !noPlanNeeds(t, r, web.ID) {
		t.Fatalf("web blocked: %+v", sessionWait(t, r, web.ID))
	}
	if got := listAlerts(t, c); len(got) != 0 {
		t.Fatalf("alerts: %+v", got)
	}
}

// web is blocked by its plan; given to the user, web's block and alert go and
// the plan is the user's «needs you»; given to «api», a session that is
// stopped, api is blocked at once with no turn, the plan's alert goes and
// api's comes; the plan aborted, api's block and alert go.
func TestServePlanOwnerChanges(t *testing.T) {
	// web's turn ends at once: its end may come before the queue reports the
	// message delivered, and web is blocked all the same.
	r, c, repo, log := planOwnerEngine(t, script.Script{Turns: [][]script.Step{{{
		PromptContains: []script.PromptCase{{When: []string{"STOPPED"}, Steps: []script.Step{
			script.Say("Visto"), script.Stop(),
		}}},
		Default: []script.Step{script.Say("Visto"), script.Stop()},
	}}}})
	plan := askingPlan(t, r, c, repo)
	web := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "web", "--permission-mode", "default")
	api := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "api", "--permission-mode", "default")
	waitState(t, r, api.ID, "ready")
	if res := c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: api.ID}); res.Error != nil {
		t.Fatalf("session.close: %+v", res.Error)
	}
	launchOwnedBy(t, r, c, plan, koewire.PlanOwnerKindSession, web.ID)
	waitStopped(t, c, plan.ID, 30*time.Second)
	testutil.Eventually(t, "the message in web's chat", 20*time.Second, func() bool { return len(planMessages(t, c, web.ID)) == 1 })
	testutil.Eventually(t, "web blocked by its plan", 20*time.Second, func() bool { return planBlocked(t, r, web.ID, plan.ID) })
	var webAlert koewire.Alert
	testutil.Eventually(t, "web's alert", alertWithin, func() bool {
		var ok bool
		webAlert, ok = alertOf(listAlerts(t, c), web.ID, koewire.AlertReasonBlocked)
		return ok
	})

	// To the user: the plan's own alert, web's gone.
	setOwner(t, r, plan.ID, koewire.PlanOwnerKindUser, "")
	var planAlert koewire.Alert
	testutil.Eventually(t, "the plan's alert, web's gone", alertWithin, func() bool {
		planAlert = koewire.Alert{}
		for _, a := range listAlerts(t, c) {
			if a.PlanID != nil && *a.PlanID == plan.ID && a.Reason == koewire.AlertReasonPlanNeedsYou {
				planAlert = a
			}
		}
		return planAlert.ID != "" && noPlanNeeds(t, r, web.ID) && seenAlerts(t, log).removed[webAlert.ID] == 1
	})
	if n := len(planMessages(t, c, web.ID)); n != 1 {
		t.Fatalf("web got %d plan messages", n)
	}

	// To api, stopped: blocked at once, without a turn.
	setOwner(t, r, plan.ID, koewire.PlanOwnerKindSession, api.ID)
	var apiAlert koewire.Alert
	testutil.Eventually(t, "api blocked, the plan's alert gone", alertWithin, func() bool {
		var ok bool
		apiAlert, ok = alertOf(listAlerts(t, c), api.ID, koewire.AlertReasonBlocked)
		return ok && planBlocked(t, r, api.ID, plan.ID) && seenAlerts(t, log).removed[planAlert.ID] == 1
	})

	// Aborted: api's block and alert go.
	rpctest.Decode[koewire.PlanAbortResult](t, c.Call(koewire.MethodPlanAbort, &koewire.PlanAbortParams{PlanID: plan.ID}))
	testutil.Eventually(t, "api's block gone", alertWithin, func() bool {
		return noPlanNeeds(t, r, api.ID) && seenAlerts(t, log).removed[apiAlert.ID] == 1
	})
}

// web is blocked by its plan and the user's phone was told once; across a
// restart of the engine with nothing of the plan in web's queue, web is
// blocked again by the same plan with the same alert, and the phone gets no
// second push (nor a withdrawal).
func TestServePlanOwnerBlockSurvivesRestart(t *testing.T) {
	// At the start the stopped step stays stopped: the plan stays
	// needs_attention, so no new end reaches web.
	sc := script.Script{Turns: [][]script.Step{{{
		PromptContains: []script.PromptCase{{When: []string{"STOPPED"}, Steps: []script.Step{script.Say("Visto"), script.Stop()}}},
		Default:        []script.Step{script.Say("Visto"), script.Stop()},
	}}}}
	e := newPushedPlanEngine(t, sc)
	r, c := e.r, e.c

	plan := askingPlan(t, r, c, e.repo)
	web := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "web", "--permission-mode", "default")
	launchOwnedBy(t, r, c, plan, koewire.PlanOwnerKindSession, web.ID)
	waitStopped(t, c, plan.ID, 30*time.Second)
	testutil.Eventually(t, "web blocked by its plan", 20*time.Second, func() bool { return planBlocked(t, r, web.ID, plan.ID) })
	var alert koewire.Alert
	testutil.Eventually(t, "web's alert, pushed once", alertWithin, func() bool {
		var ok bool
		alert, ok = alertOf(listAlerts(t, c), web.ID, koewire.AlertReasonBlocked)
		return ok && pushesAbout(t, e.fake, alert.ID)["alert"] == 1
	})

	if got := planMessages(t, c, web.ID); len(got) != 1 {
		t.Fatalf("web got %d plan messages before the restart, want 1", len(got))
	}

	r, c = e.restart(t)
	testutil.Eventually(t, "web blocked again by its plan, with the same alert", alertWithin, func() bool {
		a, ok := alertOf(listAlerts(t, c), web.ID, koewire.AlertReasonBlocked)
		return ok && a.ID == alert.ID && planBlocked(t, r, web.ID, plan.ID)
	})
	time.Sleep(time.Second) // the reconciliations after the start
	if got := pushesAbout(t, e.fake, alert.ID); got["alert"] != 1 || got["resolved"] != 0 {
		t.Fatalf("pushes about web's alert after the restart: %v", got)
	}
	// No message of the plan waits for web again (one would also lift
	// the block).
	if r.engine.notices.Waiting(web.ID, plan.ID) {
		t.Fatal("after the restart a message of the plan waits for web again")
	}
}

// A restart with the plan's message still in the owner's queue: web is busy
// in a long turn when its plan's step stops, so the message waits in its
// queue and web is not blocked, nor is anyone told. Across a restart of the
// engine the queued message is not lost: it gives web its turn, and only when
// that turn ends with the step still stopped is web blocked, with one alert
// and one push.
func TestServePlanOwnerQueuedMessageSurvivesRestart(t *testing.T) {
	pipe := fifo(t, "web-long-turn")
	sc := script.Script{Turns: [][]script.Step{{{
		PromptContains: []script.PromptCase{
			{When: []string{"STOPPED"}, Steps: []script.Step{script.Say("Visto"), script.Stop()}},
			{When: []string{"Trabaja"}, Steps: []script.Step{script.Say("Trabajando"), {AwaitPipe: pipe}, script.Stop()}},
		},
		Default: []script.Step{script.Say("Hecho"), script.Stop()},
	}}}}
	e := newPushedPlanEngine(t, sc)
	r, c := e.r, e.c

	plan := askingPlan(t, r, c, e.repo)
	web := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "web", "--permission-mode", "default")
	waitState(t, r, web.ID, "ready")
	if code, _, errOut := r.clientCLI(t, "send", web.ID, "Trabaja"); code != 0 {
		t.Fatalf("send: %s", errOut)
	}
	waitFor(t, 20*time.Second, "web's long turn", func() bool { return lastAssistant(r, web.ID) == "Trabajando" })
	launchOwnedBy(t, r, c, plan, koewire.PlanOwnerKindSession, web.ID)
	waitStopped(t, c, plan.ID, 30*time.Second)
	testutil.Eventually(t, "the plan's message in web's queue", 20*time.Second, func() bool {
		return r.engine.queueHoldsPlan(web.ID, plan.ID)
	})
	time.Sleep(500 * time.Millisecond) // the reconciliations after the message
	if !noPlanNeeds(t, r, web.ID) {
		t.Fatalf("web blocked with its plan's message in its queue: %+v", sessionWait(t, r, web.ID))
	}
	if got := listAlerts(t, c); len(got) != 0 {
		t.Fatalf("alerts while web's message waits: %+v", got)
	}

	r, c = e.restart(t)
	_ = os.Remove(pipe)
	var alert koewire.Alert
	testutil.Eventually(t, "web's turn with the message, then web blocked by its plan", 60*time.Second, func() bool {
		var ok bool
		alert, ok = alertOf(listAlerts(t, c), web.ID, koewire.AlertReasonBlocked)
		return ok && planBlocked(t, r, web.ID, plan.ID) && lastAssistant(r, web.ID) == "Visto"
	})
	time.Sleep(time.Second) // the reconciliations after the block
	if got := pushesAbout(t, e.fake, alert.ID); got["alert"] != 1 || got["resolved"] != 0 {
		t.Fatalf("pushes about web's alert: %v", got)
	}
	if r.engine.queueHoldsPlan(web.ID, plan.ID) {
		t.Fatal("the plan's message is still in web's queue")
	}
}

// pushedPlanEngine is planOwnerEngine with a fake push relay and an iPhone
// registered with it, which a restart keeps.
type pushedPlanEngine struct {
	r    *serveRun
	c    *testclient.KoeWire
	fake *pushrelaytest.Server
	repo string

	data string
	sc   script.Script
	env  func(*serveHooks)
}

func newPushedPlanEngine(t *testing.T, sc script.Script) *pushedPlanEngine {
	t.Helper()
	e := &pushedPlanEngine{fake: pushrelaytest.New(t), sc: sc}
	dir := t.TempDir()
	e.repo = filepath.Join(dir, "repo")
	e.data = t.TempDir()
	planRepo(t, e.repo, "a")
	out := filepath.Join(dir, "agents.jsonl")
	planEnv := planRunEnv(t, e.data, filepath.Join(dir, "worktrees"), askingSteps(out))
	logAgentCalls(t, out)
	testutil.SetHome(t, t.TempDir())
	e.env = func(h *serveHooks) {
		planEnv(h)
		h.pushRelay = func(o *pushrelay.Options) {
			o.Config, o.HTTP = pushrelay.Config{BaseURL: e.fake.URL(), Audience: pushrelaytest.Audience}, e.fake.Client()
			_, cert := o.Identity.Current()
			e.fake.SetEngine(pushrelaytest.EngineOf(cert))
		}
	}
	e.r = startServeFlags(t, e.data, e.repo, sc, e.env, []string{serveTCP})
	phone := pushrelaytest.NewPhone(t, iphoneToken)
	e.fake.AddPhone(phone)
	e.c = e.r.dialDeviceLogged(t, "iPhone", &frameLog{})
	registerAPNs(t, e.fake, e.c, phone, koewire.ApnsEnvironmentProduction)
	return e
}

// restart stops the engine and starts it again on the same data, with a
// new client.
func (e *pushedPlanEngine) restart(t *testing.T) (*serveRun, *testclient.KoeWire) {
	t.Helper()
	e.r.stopServe(t)
	e.r = startServeFlags(t, e.data, e.repo, e.sc, e.env, []string{serveTCP})
	e.c = e.r.dialDeviceLogged(t, "iPhone", &frameLog{})
	return e.r, e.c
}
