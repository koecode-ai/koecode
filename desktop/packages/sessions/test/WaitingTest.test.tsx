/*
 * «Lo que te espera»: the engines' lists joined, newest first, and their count; only the engines
 * connected; each change of an engine replaces its part; a row opens its session or its plan, a permission is
 * answered from it, a block says its reason; an escalation opens in a dialog with Koe's pick marked and is answered
 * with `decision.answer`, also when a notification's click asks for it. Over the app's window with two fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { PLAN_TARGET_ID } from "@koe/shell";
import { WAITING_LIST, refKey, sessionRef, waitingCount, waitingItems, waitingSessions } from "@koe/state";
import { Gate, KoeWire, KoeWireFixtures } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type Alert, KoeValue, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type Mounted, P_APP, P_REMOTE, P_WEB, REMOTE, SHARED, S_WEB, all, feature, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { escalationFocusOf, relativeAge, sessionsFeature } from "../src/index";
import { type KoeEngineDouble, decision } from "../src/testing";
import { click, installKoe } from "./koeRig";

const es = createTexts("es").t;
const Q1 = "UVVFU1RJT04tMDAwMDAwMQ";
const E1 = "RVNDQUxBVElPTi0wMDAwMQ";
const P1 = "UEVSTUlTU0lPTi0wMDAwMQ";
const B1 = "QkxPQ0tFRC0wMDAwMDAwMQ";
const PL1 = "UExBTi0wMDAwMDAwMDAwMQ";
const D1 = "d1d1d1d1-0000-4000-8000-000000000001";
const PLAN = "a1a1a1a1-0000-4000-8000-0000000000a1";
const MINUTE = 60_000;

const stops: (() => void)[] = [];
afterEach(() => {
  for (const stop of stops.splice(0)) stop();
  cleanup();
  vi.restoreAllMocks();
});

interface Rig {
  readonly m: Mounted;
  readonly own: KoeEngineDouble;
  readonly plans: unknown[];
}

/** Two engines with the engine's alerts; `own` and `remote` are what each one's `waiting.list` answers. */
async function rig(lists: { own?: readonly Alert[]; remote?: readonly Alert[] }, prepare: (own: KoeEngineDouble) => void = () => {}): Promise<Rig> {
  const engines = await twoEngines({ os: "linux" });
  const own = installKoe(engines.own);
  prepare(own);
  engines.own.host.waiting = lists.own ?? [];
  engines.remote.host.waiting = lists.remote ?? [];
  const plans: unknown[] = [];
  const planProbe = feature("plan-probe", { notificationTargets: [{ id: PLAN_TARGET_ID, open: (data) => plans.push(data) > 0 }] });
  const m = await mount({ features: [sessionsFeature, planProbe], engines, language: "es" });
  stops.push(m.app.start());
  await m.settle();
  act(() => m.app.navigation.setSidebarList("inbox"));
  await m.settle();
  return { m, own, plans };
}

/** Engine `which` says its whole new list. */
async function changed(m: Mounted, which: "own" | "remote", alerts: readonly Alert[]): Promise<void> {
  m.engines[which].host.waiting = alerts;
  act(() => m.engines[which].link.current.emit(KoeWire.waitingChanged(alerts)));
  await m.settle();
}

const now = Date.now();
const question = KoeWireFixtures.alert(Q1, { reason: "question", sessionId: S_WEB, projectId: P_WEB, since: now - 10 * MINUTE, title: "web main" });
// As the engine words it: its topic as the title, «Decide: …» with the question as the body.
const escalation = KoeWireFixtures.alert(E1, {
  reason: "escalation",
  decisionId: D1,
  since: now - 2 * MINUTE,
  title: "Plan 3",
  body: { code: "alert_decision", args: new Map([["title", KoeValue.str("¿Lo integro?")]]), text: "Decide: ¿Lo integro?" },
});
const permission = KoeWireFixtures.alert(P1, { reason: "permission", sessionId: SHARED, projectId: P_REMOTE, since: now - 5 * MINUTE, title: "remote api" });

const rows = (m: Mounted): HTMLElement[] => all(m.container, ".koe-waiting .koe-inbox-item");
const ids = (m: Mounted): string[] => rows(m).map((row) => row.dataset["alertId"] ?? "");
const row = (m: Mounted, id: string): HTMLElement => one(m.container, `.koe-waiting [data-alert-id="${id}"]`);
const count = (m: Mounted): string | null => one(m.container, '.koe-sidebar-list-selector [data-list="inbox"]').getAttribute("data-count");

describe("WaitingTest", () => {
  it("joins the lists of two engines newest first, counts them and says reason, origin, age and engine", async () => {
    const { m } = await rig({ own: [escalation, question], remote: [permission] }, (own) => {
      own.decisions = [decision(D1, { title: "Plan 3: ¿Lo integro?", projectId: P_APP, createdAt: now - 2 * MINUTE })];
    });
    expect(count(m)).toBe("3");
    expect(waitingCount(m.app.client.state.value)).toBe(3);
    // The newest on top, whatever the engine: the escalation (2 min), the permission (5 min), the question (10 min).
    expect(ids(m)).toEqual([E1, P1, Q1]);
    expect(textsOf(row(m, Q1), ".koe-inbox-title")).toEqual(["web main"]);
    expect(textsOf(row(m, Q1), ".koe-inbox-reason")).toEqual([es("attention_question")]);
    expect(textsOf(row(m, Q1), ".koe-inbox-origin")).toEqual(["web"]);
    expect(textsOf(row(m, Q1), ".koe-inbox-age")).toEqual([relativeAge(now - 10 * MINUTE, Date.now(), "es")]);
    expect(textsOf(row(m, P1), ".koe-inbox-reason")).toEqual([es("attention_permission")]);
    expect(textsOf(row(m, P1), ".koe-inbox-engine")).toEqual(["Servidor"]);
    // An escalation is its alert as the engine words it: the topic, then «Decide: …» with the question.
    expect(textsOf(row(m, E1), ".koe-inbox-title")).toEqual(["Plan 3"]);
    expect(textsOf(row(m, E1), ".koe-inbox-reason")).toEqual(["Decide: ¿Lo integro?"]);
    // Its tooltip is its whole title.
    expect(one(row(m, E1), ".koe-inbox-row").getAttribute("title")).toBe("Plan 3: ¿Lo integro?");
    // Pressing the escalation opens it to be answered.
    await click(m, one(row(m, E1), ".koe-inbox-row"));
    expect(one(document.body, ".koe-decision").dataset["decisionId"]).toBe(D1);
  });

  it("follows each engine's change without reloading, and leaves out an engine without connection", async () => {
    const { m } = await rig({ own: [question], remote: [permission] });
    expect(ids(m)).toEqual([P1, Q1]);
    // Answered on another device: the engine's new list has it no more.
    await changed(m, "remote", []);
    expect(ids(m)).toEqual([Q1]);
    expect(count(m)).toBe("1");
    await changed(m, "remote", [permission]);
    expect(ids(m)).toEqual([P1, Q1]);
    act(() => m.engines.remote.link.drop());
    await m.settle();
    expect(ids(m)).toEqual([Q1]);
    expect(count(m)).toBe("1");
  });

  it("says the count as the Mac: a red badge on the tray's corner, 99+ above 99, nothing at zero, and in the segment's name", async () => {
    const { m } = await rig({ own: [question], remote: [permission] });
    const segment = () => one(m.container, '.koe-sidebar-list-selector [data-list="inbox"]');
    const badge = () => segment().querySelector<HTMLElement>(".koe-ui-badge");
    expect(badge()?.textContent).toBe("2");
    expect(badge()?.dataset["placement"]).toBe("corner");
    expect(badge()?.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-red)");
    expect(badge()?.getAttribute("aria-hidden")).toBe("true");
    expect(segment().getAttribute("aria-label")).toBe("Lo que te espera, 2");
    expect(segment().getAttribute("title")).toBe("Lo que te espera");
    // No count as loose text beside the symbol, whatever the count.
    expect(segment().querySelector(".koe-ui-segmented-count")).toBeNull();
    // Nothing waits: no badge, no «0», and just the list's name.
    await changed(m, "own", []);
    await changed(m, "remote", []);
    expect(badge()).toBeNull();
    expect(segment().textContent).toBe("Lo que te espera");
    expect(segment().getAttribute("aria-label")).toBe("Lo que te espera");
    // A hundred and twenty: «99+» on the badge, the whole count in the name.
    const many = Array.from({ length: 120 }, (_, index) => KoeWireFixtures.alert(`many-${index}`, { reason: "question", sessionId: S_WEB, projectId: P_WEB, since: now - index * MINUTE, title: "web main" }));
    await changed(m, "own", many);
    expect(badge()?.textContent).toBe("99+");
    expect(segment().getAttribute("aria-label")).toBe("Lo que te espera, 120");
  });

  it("shows only what the engine lists: a session waiting by the app's reckoning is not added", async () => {
    // The own engine's «app main» has an unread answer, which the app once listed; the engine lists nothing.
    const { m } = await rig({});
    expect(rows(m)).toEqual([]);
    expect(count(m)).toBe("0");
    expect(one(m.container, ".koe-waiting-empty")).toBeTruthy();
    expect(waitingSessions(m.app.client.state.value)).toEqual([]);
  });

  it("a session's row opens it, a plan's opens the plan, a block says its reason", async () => {
    const blocked = KoeWireFixtures.alert(B1, { reason: "blocked", blockReason: "usage_limit", sessionId: S_WEB, projectId: P_WEB, since: now - MINUTE });
    const plan = KoeWireFixtures.alert(PL1, { reason: "plan_needs_you", planId: PLAN, projectId: P_APP, since: now - 3 * MINUTE, title: "Plan 7" });
    const { m, plans } = await rig({ own: [blocked, plan] });
    expect(row(m, B1).dataset["block"]).toBe("usage_limit");
    expect(textsOf(row(m, B1), ".koe-inbox-reason")).toEqual([es("session_blocked_with_reason", es("block_reason_usage_limit"))]);
    await click(m, one(row(m, B1), ".koe-inbox-row"));
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, S_WEB));
    act(() => m.app.navigation.setSidebarList("inbox"));
    await m.settle();
    await click(m, one(row(m, PL1), ".koe-inbox-row"));
    expect(plans).toEqual([{ engineId: OWN_ENGINE_ID, projectId: P_APP, planId: PLAN }]);
  });

  it("a block says when the agent can be used again, from its session's `waiting_for`", async () => {
    const at = Date.UTC(2026, 11, 4, 15, 30);
    const blocked = KoeWireFixtures.alert(B1, { reason: "blocked", blockReason: "usage_limit", sessionId: S_WEB, projectId: P_WEB, since: now - MINUTE });
    const { m } = await rig({ own: [blocked] });
    const web = m.engines.own.host.sessions.find((session) => session.id === S_WEB);
    if (web === undefined) throw new Error("no web main");
    const waiting = { ...web, rev: web.rev + 1, state: "waiting_for_user" as const, waitingFor: { kind: "blocked" as const, signal: "protocol" as const, reason: "usage_limit" as const, retryAt: at } };
    m.engines.own.host.sessions = m.engines.own.host.sessions.map((session) => (session.id === S_WEB ? waiting : session));
    act(() => m.engines.own.link.current.emit(KoeWire.upsert(waiting)));
    await m.settle();
    const when = new Intl.DateTimeFormat("es", { dateStyle: "medium", timeStyle: "short" }).format(new Date(at));
    expect(textsOf(row(m, B1), ".koe-inbox-reason")).toEqual([es("session_blocked_retry", es("session_blocked_with_reason", es("block_reason_usage_limit")), when)]);
    // Its origin and its age stay on their own line.
    expect(textsOf(row(m, B1), ".koe-inbox-where .koe-inbox-age")).toHaveLength(1);
  });

  it("a permission is answered from its row", async () => {
    const { m } = await rig({ remote: [permission] });
    const waiting = KoeWireFixtures.session(SHARED, { rev: 5, name: "remote api", projectId: P_REMOTE, activity: "waiting_permission", pending: KoeWireFixtures.permission("Bash", "toolu_1", "ls", true) });
    m.engines.remote.host.sessions = [waiting];
    act(() => m.engines.remote.link.current.emit(KoeWire.upsert(waiting)));
    await m.settle();
    expect(row(m, P1).dataset["ref"]).toBe(refKey(sessionRef(REMOTE, SHARED)));
    await click(m, one(row(m, P1), '.koe-inbox-answer [data-decision="allow"]'));
    expect(m.engines.remote.host.callsOf(RpcMethods.PermissionAnswer).length).toBe(1);
  });

  it("a command that does not fit says so and unfolds before it is approved", async () => {
    vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(80);
    const { m } = await rig({ remote: [permission] });
    const long = `rm -rf ${"build/".repeat(60)}`;
    const waiting = KoeWireFixtures.session(SHARED, { rev: 5, name: "remote api", projectId: P_REMOTE, activity: "waiting_permission", pending: KoeWireFixtures.permission("Bash", "toolu_1", long, true) });
    m.engines.remote.host.sessions = [waiting];
    act(() => m.engines.remote.link.current.emit(KoeWire.upsert(waiting)));
    await m.settle();
    const toggle = () => one(row(m, P1), '[data-action="toggle-command"]');
    expect(toggle().textContent).toBe(es("peer_message_show_more"));
    await click(m, toggle());
    expect(one(row(m, P1), ".koe-inbox-answer-command").dataset["expanded"]).toBe("true");
    expect(textsOf(row(m, P1), ".koe-inbox-answer-command")).toEqual([long]);
    expect(toggle().textContent).toBe(es("peer_message_show_less"));
  });

  it("allows dismissal during delivery, shares the pending answer on reopen and reports failure after closing", async () => {
    const { m } = await rig({ own: [escalation] }, (engine) => {
      engine.decisions = [decision(D1)];
    });
    const host = m.engines.own.host;
    const method = RpcMethods.DecisionAnswer.name;
    const gate = new Gate();
    host.gates.set(method, gate);
    host.failing.set(method, "internal");
    const open = () => click(m, one(row(m, E1), ".koe-inbox-row"));
    const close = () => click(m, one(document.body, ".koe-decision .koe-ui-dialog-cancel"));
    const chosen = () => one(document.body, '.koe-decision [data-option="0"]');
    await open();
    await click(m, chosen());
    await close();
    expect(document.body.querySelector(".koe-decision")).toBeNull();
    await open();
    expect(chosen().textContent).toContain(es("delivery_sending"));
    expect(chosen().hasAttribute("disabled")).toBe(true);
    await click(m, chosen());
    expect(host.callsOf(method)).toHaveLength(1);
    await close();
    gate.open();
    await m.settle();
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([es("session_action_failed")]);
    await open();
    expect(chosen().hasAttribute("disabled")).toBe(false);
  });

  it.each(["refusal", "disconnect"])("keeps the chosen row visible through a %s", async (failure) => {
    const { m, own } = await rig({ own: [escalation] }, (engine) => {
      engine.decisions = [decision(D1)];
    });
    const { host, link } = m.engines.own;
    const method = RpcMethods.DecisionAnswer;
    const gate = new Gate();
    host.gates.set(method.name, gate);
    await click(m, one(row(m, E1), ".koe-inbox-row"));
    const chosen = () => one(document.body, '.koe-decision [data-option="1"]');
    await click(m, chosen());
    expect(chosen().textContent).toContain(es("delivery_sending"));
    expect(one(document.body, '.koe-decision [data-option="0"]').hasAttribute("disabled")).toBe(true);
    await click(m, chosen());
    expect(host.callsOf(method)).toHaveLength(1);
    if (failure === "disconnect") {
      act(() => link.drop());
      await m.settle();
      expect(chosen().textContent).toContain(es("delivery_sending"));
      // The fake link's drop leaves the pending RPC gated. Fail it before it can emit an upsert.
      host.failing.set(method.name, "internal");
      gate.open();
      await m.settle();
      expect(one(chosen(), '[role="alert"]').textContent).toBe(es("waiting_escalation_answer_failed"));
      expect(chosen().hasAttribute("disabled")).toBe(true);
      return;
    }
    host.failing.set(method.name, "internal");
    gate.open();
    await m.settle();
    expect(one(chosen(), '[role="alert"]').textContent).toBe(es("waiting_escalation_answer_failed"));
    host.failing.delete(method.name);
    await click(m, chosen());
    expect(own.answers.map((answer) => answer.optionIndex)).toEqual([1]);
    expect(document.body.querySelector(".koe-decision")).toBeNull();
  });

  it.each(["action", "decision"] as const)("shows progress and allows retry for a typed answer or Done (%s)", async (kind) => {
    const { m, own } = await rig({ own: [escalation] }, (engine) => {
      engine.decisions = [decision(D1, { kind, options: [] })];
    });
    const host = m.engines.own.host;
    const method = RpcMethods.DecisionAnswer.name;
    const gate = new Gate();
    host.gates.set(method, gate);
    host.failing.set(method, "internal");
    await click(m, one(row(m, E1), ".koe-inbox-row"));
    const dialog = one(document.body, ".koe-decision");
    if (kind === "decision") fireEvent.change(one(dialog, "textarea"), { target: { value: "  yes  " } });
    const send = one(dialog, kind === "decision" ? '[data-action="send"]' : '[data-action="done"]');
    await click(m, send);
    expect(send.hasAttribute("disabled")).toBe(true);
    expect(dialog.textContent).toContain(es("delivery_sending"));
    gate.open();
    await m.settle();
    expect(dialog.textContent).toContain(es("waiting_escalation_answer_failed"));
    host.failing.delete(method);
    await click(m, send);
    expect(own.answers).toEqual([kind === "decision" ? { decisionId: D1, text: "yes" } : { decisionId: D1 }]);
  });

  it("closes when a new waiting list no longer includes the decision", async () => {
    const { m } = await rig({ own: [escalation] }, (engine) => {
      engine.decisions = [decision(D1)];
    });
    await click(m, one(row(m, E1), ".koe-inbox-row"));
    expect(document.body.querySelector(".koe-decision")).not.toBeNull();
    await changed(m, "own", []);
    expect(document.body.querySelector(".koe-decision")).toBeNull();
  });

  it("an escalation opens in a dialog with Koe's pick marked and is answered with decision.answer; a notification's click opens it", async () => {
    const { m, own } = await rig({ own: [escalation] }, (own) => {
      own.decisions = [decision(D1, { title: "¿Integrar el plan?", projectId: P_APP, cause: { planId: PLAN } as never })];
    });
    // A notification's click asks for it: it opens here.
    act(() => escalationFocusOf(m.app.client).set({ engineId: OWN_ENGINE_ID, decisionId: D1 }));
    await m.settle();
    expect(document.body.querySelector(".koe-decision")).not.toBeNull();
    const dialog = one(document.body, ".koe-decision");
    expect(one(dialog, '[data-option="0"]').dataset["recommended"]).toBe("true");
    expect(dialog.querySelector('[data-action="view-plan"]')).not.toBeNull();
    await click(m, one(dialog, '[data-option="1"]'));
    expect(own.answers.map((answer) => answer.optionIndex)).toEqual([1]);
    // Closed by its engine: the dialog goes.
    expect(document.body.querySelector(".koe-decision")).toBeNull();
    expect(document.body.textContent).not.toContain("inbox_dismiss");
  });

  it("the model holds each engine's list only through the engine's own events", async () => {
    const { m } = await rig({ own: [question] });
    const state = m.app.client.state.value;
    expect(state.held(OWN_ENGINE_ID, WAITING_LIST, null)?.alerts.map((alert) => alert.id)).toEqual([Q1]);
    expect(waitingItems(state).map((item) => item.engineId)).toEqual([OWN_ENGINE_ID]);
    expect(waitingSessions(state)).toEqual([sessionRef(OWN_ENGINE_ID, S_WEB)]);
  });
});
