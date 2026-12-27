/*
 * The engine's alerts in the window: two fake engines that publish, withdraw and give the alerts in force
 * (`alert.upsert`, `alert.removed`, `alert.list`), the app's notifications service and the double of the system's
 * (`FakeNotificationSystem`), as the app's entry builds them. The app shows and withdraws what the engine says and
 * decides nothing.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { FakeNotificationSystem, NotificationService } from "@koe/platform";
import { type FeatureStore, NOTIFICATION_DEFAULTS, NotificationPreferences, PLAN_TARGET_ID, type StoredValue, inSettings } from "@koe/shell";
import { sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type Alert, type AlertReason, type AlertReply, type AlertReplyKind, KoeValue, RpcMethods } from "@koecode/koewire";
import { act, cleanup } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_WEB, REMOTE, SHARED, S_WEB, feature, mount, twoEngines } from "../../shell/test/support";
import { WindowForeground, engineAlertButtons, engineAlertId, engineAlertReplyFailedId, escalationFocusOf, sessionsFeature, setForeground } from "../src/index";
import { type KoeEngineDouble, decision, koeSession } from "../src/testing";
import { OWN_KOE, installKoe } from "./koeRig";

const es = createTexts("es").t;
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const A1 = "QUxFUlQtMDAwMDAwMDAwMQ";
const A2 = "QUxFUlQtMDAwMDAwMDAwMg";
const A3 = "QUxFUlQtMDAwMDAwMDAwMw";
const D1 = "d1d1d1d1-0000-4000-8000-000000000001";
const PLAN = "eeeeeeee-0000-4000-8000-00000000000e";
const GONE = "ffffffff-0000-4000-8000-00000000000f";

const stops: (() => void)[] = [];

afterEach(() => {
  for (const stop of stops.splice(0)) stop();
  cleanup();
});

interface Rig {
  readonly m: Mounted;
  readonly system: FakeNotificationSystem;
  readonly own: KoeEngineDouble;
  /** What the destination «plan» was asked to open. */
  readonly plans: unknown[];
}

async function rig(o: { inFront?: boolean; prepare?: (m: { own: KoeEngineDouble }) => void } = {}): Promise<Rig> {
  const engines = await twoEngines({ os: "linux" });
  const own = installKoe(engines.own);
  o.prepare?.({ own });
  const plans: unknown[] = [];
  const planProbe = feature("plan-probe", {
    notificationTargets: [
      {
        id: PLAN_TARGET_ID,
        open: (data) => {
          plans.push(data);
          return true;
        },
      },
    ],
  });
  const system = new FakeNotificationSystem();
  const service = new NotificationService(system);
  const m = await mount({ features: [sessionsFeature, planProbe], engines, notifications: service, language: "es" });
  setForeground(m.app.client, new WindowForeground(o.inFront ?? false));
  stops.push(service.attach((target) => m.app.navigate(target), { sound: (other) => other ? "complete" : "bell" }), () => service.close(), m.app.start());
  await m.settle();
  return { m, system, own, plans };
}

/** The engine `which` publishes `alert` (in force from now on, and told). */
async function publish(m: Mounted, alert: Alert, which: "own" | "remote" = "own"): Promise<void> {
  const engine = m.engines[which];
  engine.host.alerts = [alert, ...engine.host.alerts.filter((each) => each.id !== alert.id)];
  act(() => engine.link.current.emit(KoeWire.alertUpsert(alert)));
  await m.settle();
}

/** The engine `which` withdraws `alertId`. */
async function withdraw(m: Mounted, alertId: string, which: "own" | "remote" = "own"): Promise<void> {
  const engine = m.engines[which];
  engine.host.alerts = engine.host.alerts.filter((each) => each.id !== alertId);
  act(() => engine.link.current.emit(KoeWire.alertRemoved(alertId)));
  await m.settle();
}

const OWN = (id: string) => engineAlertId(OWN_ENGINE_ID, id);
const titleOn = (title: string, engine: string) => es("engine_alert_title", title, engine);
const permission = (id: string, o: Parameters<typeof KoeWireFixtures.alert>[1] = {}) => KoeWireFixtures.alert(id, { sessionId: S_WEB, projectId: P_WEB, ...o });

describe("EngineAlertsTest", () => {
  it("an alert the engine publishes shows once, in the app's language, named by the engine's id and the alert's", async () => {
    const r = await rig();
    await publish(r.m, permission(A1));
    expect(r.system.shown).toEqual([{ id: OWN(A1), title: titleOn("web main", es("engines_this_computer")), body: "Pide permiso: Bash: rm -rf build/", sound: "bell" }]);
    expect(OWN(A1)).toBe(`alerts/${OWN_ENGINE_ID}/${A1}`);

    // The other engine with the same alert id: its own notification, with its name.
    await publish(r.m, KoeWireFixtures.alert(A1, { title: "remote api", sessionId: SHARED }), "remote");
    expect(r.system.shown.map((n) => [n.id, n.title])).toEqual([
      [OWN(A1), titleOn("web main", es("engines_this_computer"))],
      [engineAlertId(REMOTE, A1), titleOn("remote api", "Servidor")],
    ]);
    // The list was asked for once per engine, on connecting.
    expect(r.m.engines.own.host.callsOf(RpcMethods.AlertList)).toHaveLength(1);
    expect(r.m.engines.remote.host.callsOf(RpcMethods.AlertList)).toHaveLength(1);
  });

  it("withdrawn by the engine, it goes; published again with other content, it updates without sounding", async () => {
    const r = await rig();
    await publish(r.m, permission(A1));
    await publish(r.m, permission(A1));
    expect(r.system.history).toHaveLength(1);

    const changed = permission(A1, { body: { code: "alert_question", args: new Map([["question", KoeValue.str("¿Qué base de datos?")]]), text: "Asks: ¿Qué base de datos?" } });
    await publish(r.m, changed);
    expect(r.system.history).toHaveLength(2);
    expect(r.system.shown).toEqual([{ id: OWN(A1), title: titleOn("web main", es("engines_this_computer")), body: "Pregunta: ¿Qué base de datos?", sound: "none" }]);

    await withdraw(r.m, A1);
    expect(r.system.withdrawn).toEqual([OWN(A1)]);
    expect(r.system.shown).toEqual([]);
  });

  it("on a reconnection the set in force shows what is missing, sounds for nothing shown already and withdraws what is not in it", async () => {
    const r = await rig();
    await publish(r.m, permission(A1));
    await publish(r.m, permission(A2, { reason: "turn_ended", body: { code: "alert_turn_ended", text: "Finished its turn." } }));
    expect(r.system.shown.map((n) => n.id)).toEqual([OWN(A1), OWN(A2)]);
    expect(r.system.shown.map((n) => n.sound)).toEqual(["bell", "complete"]);

    // While the connection is down they stay; it comes back with A1 still in force, A2 gone and A3 new.
    act(() => r.m.engines.own.link.drop());
    await r.m.settle();
    expect(r.system.withdrawn).toEqual([]);
    r.m.engines.own.host.alerts = [permission(A3, { reason: "question", body: { code: "alert_question", args: new Map([["question", KoeValue.str("¿Sigo?")]]), text: "Asks: ¿Sigo?" } }), permission(A1)];
    act(() => r.m.engines.own.link.connect());
    await r.m.settle();

    expect(r.system.withdrawn).toEqual([OWN(A2)]);
    expect(r.system.shown.map((n) => n.id)).toEqual([OWN(A1), OWN(A3)]);
    // A1 was not shown again; A3 sounded.
    expect(r.system.history.map((n) => n.id)).toEqual([OWN(A1), OWN(A2), OWN(A3)]);
    expect(r.system.history.at(-1)?.sound).toBe("bell");
    expect(r.m.engines.own.host.callsOf(RpcMethods.AlertList)).toHaveLength(2);
  });

  it("the app's first connection shows every alert in force without sounding; a new one after it sounds", async () => {
    const engines = await twoEngines({ os: "linux", connectRemote: false });
    engines.own.host.alerts = [permission(A2), permission(A1)];
    await reconnectAll(engines);
    const system = new FakeNotificationSystem();
    const service = new NotificationService(system);
    const m = await mount({ features: [sessionsFeature], engines, notifications: service, language: "es" });
    stops.push(service.attach((target) => m.app.navigate(target), { sound: () => "bell" }), () => service.close(), m.app.start());
    await m.settle();
    // The oldest first: the newest ends on top. Both were waiting already: neither sounds.
    expect(system.shown.map((n) => n.id)).toEqual([OWN(A1), OWN(A2)]);
    expect(system.history.map((n) => n.sound)).toEqual(["none", "none"]);

    // One published after the first list sounds.
    await publish(m, permission(A3));
    expect(system.history.at(-1)).toMatchObject({ id: OWN(A3), sound: "bell" });
  });

  it("the session on screen with the window in front alerts the same", async () => {
    const r = await rig({ inFront: true });
    act(() => void r.m.app.navigate({ kind: "session", ref: WEB }));
    await r.m.settle();
    await publish(r.m, permission(A1));
    expect(r.system.shown.map((n) => n.id)).toEqual([OWN(A1)]);
  });

  it("a click opens the session, the plan, the escalation or Koe's chat; something gone only brings the window up", async () => {
    const r = await rig({
      prepare: ({ own }) => {
        own.decisions = [decision(D1, { title: "¿MQTT o HTTP?" })];
      },
    });
    act(() => r.own.upsertSession(koeSession(OWN_KOE)));
    await r.m.settle();

    await publish(r.m, permission(A1));
    await act(async () => r.system.click(OWN(A1)));
    await r.m.settle();
    expect(r.m.app.context.selectedSession()).toEqual(WEB);

    await publish(r.m, KoeWireFixtures.alert(A2, { reason: "plan_needs_you", title: "Plan web", planId: PLAN, projectId: P_WEB, sessionId: S_WEB }));
    await act(async () => r.system.click(OWN(A2)));
    expect(r.plans).toEqual([{ engineId: OWN_ENGINE_ID, projectId: P_WEB, planId: PLAN }]);

    act(() => r.m.app.navigation.openSettings());
    await publish(r.m, KoeWireFixtures.alert(A3, { reason: "escalation", title: "Koe", decisionId: D1 }));
    await act(async () => r.system.click(OWN(A3)));
    await r.m.settle();
    expect(inSettings(r.m.app.navigation.state.value)).toBe(false);
    expect(r.m.app.navigation.state.value.sidebarList).toBe("inbox");
    expect(document.body.querySelector(".koe-decision")?.textContent).toContain("¿MQTT o HTTP?");
    expect(escalationFocusOf(r.m.app.client).value).toBeNull();

    const koeMessage = "QUxFUlQtMDAwMDAwMDAwNA";
    await publish(r.m, KoeWireFixtures.alert(koeMessage, { reason: "koe_message", title: "Koe", sessionId: OWN_KOE, body: { code: "alert_koe_message", args: new Map([["text", KoeValue.str("Listo")]]), text: "Listo" } }));
    await act(async () => r.system.click(OWN(koeMessage)));
    await r.m.settle();
    expect(r.m.app.context.selectedSession()).toEqual(sessionRef(OWN_ENGINE_ID, OWN_KOE));

    // A session the app does not have: only the window.
    const focused = r.system.focused;
    const gone = "QUxFUlQtMDAwMDAwMDAwNQ";
    await publish(r.m, permission(gone, { sessionId: GONE }));
    await act(async () => r.system.click(OWN(gone)));
    await r.m.settle();
    expect(r.system.focused).toBe(focused + 1);
    expect(r.m.app.context.selectedSession()).toEqual(sessionRef(OWN_ENGINE_ID, OWN_KOE));
  });

  it("an alert of a reason and code the app does not know shows the engine's English text and only brings the window up", async () => {
    const r = await rig();
    const future = KoeWireFixtures.alert(A1, { reason: "future_reason" as AlertReason, title: "web main", body: { code: "alert_future", text: "Something new happened." } });
    await publish(r.m, future);
    expect(r.system.shown).toEqual([{ id: OWN(A1), title: titleOn("web main", es("engines_this_computer")), body: "Something new happened.", sound: "bell" }]);
    const before = r.m.app.context.selectedSession();
    await act(async () => r.system.click(OWN(A1)));
    expect(r.system.focused).toBe(1);
    expect(r.m.app.context.selectedSession()).toEqual(before);
  });

  it("an engine that leaves the registry takes its notifications with it", async () => {
    const r = await rig();
    await publish(r.m, permission(A1));
    await publish(r.m, KoeWireFixtures.alert(A1, { title: "remote api", sessionId: SHARED }), "remote");
    await publish(r.m, KoeWireFixtures.alert(A2, { title: "remote api", sessionId: SHARED }), "remote");
    act(() => r.m.engines.entries.set(r.m.engines.entries.value.filter((entry) => entry.engineId !== REMOTE)));
    await r.m.settle();
    expect([...r.system.withdrawn].sort()).toEqual([engineAlertId(REMOTE, A1), engineAlertId(REMOTE, A2)].sort());
    expect(r.system.shown.map((n) => n.id)).toEqual([OWN(A1)]);
    // Alone now, the own engine's titles no longer name it.
    await publish(r.m, permission(A3));
    expect(r.system.shown.at(-1)?.title).toBe("web main");
  });
});

const REQUEST = "r-0001";
const QUESTION = "q-0001";
const D2 = "d2d2d2d2-0000-4000-8000-000000000002";
const askPermission = (id: string) => permission(id, { reply: { kind: "permission", requestId: REQUEST } });
const question = (id: string, options: readonly string[]) =>
  permission(id, {
    reason: "question",
    body: { code: "alert_question", args: new Map([["question", KoeValue.str("¿Qué base de datos?")]]), text: "Asks: ¿Qué base de datos?" },
    reply: { kind: "question", requestId: QUESTION, options: options.map((label) => ({ label })) },
  });
const escalation = (id: string, decisionId: string, reply: AlertReply) => KoeWireFixtures.alert(id, { reason: "escalation", title: "Koe", decisionId, reply });
const buttonsOf = (r: Rig, id: string) => r.system.shown.find((n) => n.id === id)?.actions;

describe("EngineAlertsTest: answering from the notification", () => {
  it("a permission carries «Permitir» and «Denegar», which answer it with permission.answer and do nothing else", async () => {
    const r = await rig();
    await publish(r.m, askPermission(A1));
    expect(buttonsOf(r, OWN(A1))).toEqual([
      { id: "allow", label: "Permitir" },
      { id: "deny", label: es("deny") },
    ]);

    await act(async () => r.system.press(OWN(A1), "deny"));
    await r.m.settle();
    const calls = r.m.engines.own.host.callsOf(RpcMethods.PermissionAnswer);
    expect(calls.map((call) => call.paramsOf(RpcMethods.PermissionAnswer))).toEqual([{ sessionId: S_WEB, requestId: REQUEST, decision: "deny" }]);
    // Done: no window, no destination, no other notification; the engine's withdrawal takes it away.
    expect(r.system.focused).toBe(0);
    expect(r.m.app.context.selectedSession()).toBeNull();
    expect(r.system.history.map((n) => n.id)).toEqual([OWN(A1)]);
    await withdraw(r.m, A1);
    expect(r.system.withdrawn).toEqual([OWN(A1)]);
  });

  it("«Permitir» answers allow on the alert's own engine", async () => {
    const r = await rig();
    await publish(r.m, KoeWireFixtures.alert(A1, { title: "remote api", sessionId: SHARED, reply: { kind: "permission", requestId: REQUEST } }), "remote");
    await act(async () => r.system.press(engineAlertId(REMOTE, A1), "allow"));
    await r.m.settle();
    expect(r.m.engines.own.host.callsOf(RpcMethods.PermissionAnswer)).toEqual([]);
    expect(r.m.engines.remote.host.callsOf(RpcMethods.PermissionAnswer).map((call) => call.paramsOf(RpcMethods.PermissionAnswer))).toEqual([
      { sessionId: SHARED, requestId: REQUEST, decision: "allow" },
    ]);
  });

  it("a question carries one button per option, 4 at most, and answers question.answer with its question", async () => {
    const r = await rig();
    await publish(r.m, question(A1, ["Postgres", "SQLite", "Ninguna"]));
    expect(buttonsOf(r, OWN(A1))).toEqual([
      { id: "option-0", label: "Postgres" },
      { id: "option-1", label: "SQLite" },
      { id: "option-2", label: "Ninguna" },
    ]);
    await act(async () => r.system.press(OWN(A1), "option-1"));
    await r.m.settle();
    expect(r.m.engines.own.host.callsOf(RpcMethods.QuestionAnswer).map((call) => call.paramsOf(RpcMethods.QuestionAnswer))).toEqual([
      { sessionId: S_WEB, requestId: QUESTION, questionIndex: 0, optionIndex: 1 },
    ]);

    await publish(r.m, question(A2, ["1", "2", "3", "4", "5"]));
    expect(buttonsOf(r, OWN(A2))?.map((b) => b.label)).toEqual(["1", "2", "3", "4"]);
  });

  it("an escalation's options answer decision.answer, the engine's own options in the app's language; «Te toca» answers «Hecho»", async () => {
    const r = await rig({
      prepare: ({ own }) => {
        own.decisions = [
          decision(D1, { title: "¿Apruebo la serie?", options: [{ id: "approve_series", label: "Approve the series" }, { id: "not_yet", label: "Not yet" }, { label: "Solo el primero" }] }),
          decision(D2, { kind: "action", title: "Firma el contrato", options: [] }),
        ];
      },
    });
    await publish(r.m, escalation(A1, D1, { kind: "decision", options: [{ id: "approve_series", label: "Approve the series" }, { id: "not_yet", label: "Not yet" }, { label: "Solo el primero" }] }));
    expect(buttonsOf(r, OWN(A1))).toEqual([
      { id: "option-0", label: "Aprobar la serie" },
      { id: "option-1", label: "Todavía no" },
      { id: "option-2", label: "Solo el primero" },
    ]);
    await act(async () => r.system.press(OWN(A1), "option-0"));
    await r.m.settle();

    await publish(r.m, escalation(A2, D2, { kind: "action" }));
    expect(buttonsOf(r, OWN(A2))).toEqual([{ id: "done", label: "Hecho" }]);
    await act(async () => r.system.press(OWN(A2), "done"));
    await r.m.settle();

    expect(r.own.answers).toEqual([{ decisionId: D1, optionIndex: 0 }, { decisionId: D2 }]);
    expect(r.m.engines.own.host.callsOf(RpcMethods.DecisionAnswer).map((call) => call.paramsOf(RpcMethods.DecisionAnswer))).toEqual([
      { decisionId: D1, optionIndex: 0 },
      { decisionId: D2 },
    ]);
    expect(r.system.history.map((n) => n.id)).toEqual([OWN(A1), OWN(A2)]);
  });

  it("an answer the engine refuses (already answered) says so in a notification that opens what the alert names", async () => {
    const r = await rig({
      prepare: ({ own }) => {
        own.decisions = [decision(D1, { status: "answered" })];
      },
    });
    r.m.engines.own.host.failing.set(RpcMethods.PermissionAnswer.name, "conflict");
    await publish(r.m, askPermission(A1));
    await act(async () => r.system.press(OWN(A1), "allow"));
    await r.m.settle();
    const failed = engineAlertReplyFailedId(OWN_ENGINE_ID, A1);
    expect(r.system.shown).toEqual([{ id: failed, title: titleOn("web main", es("engines_this_computer")), body: es("alert_reply_failed", "Permitir", es("alert_reply_settled")), sound: "bell" }]);
    expect(r.system.focused).toBe(0);
    await act(async () => r.system.click(failed));
    await r.m.settle();
    expect(r.system.focused).toBe(1);
    expect(r.m.app.context.selectedSession()).toEqual(WEB);

    // The escalation answered elsewhere already: the engine says `conflict` too.
    act(() => r.m.app.navigation.openSettings());
    await publish(r.m, escalation(A2, D1, { kind: "decision", options: [{ label: "Yes" }, { label: "No" }] }));
    await act(async () => r.system.press(OWN(A2), "option-1"));
    await r.m.settle();
    const failedEscalation = engineAlertReplyFailedId(OWN_ENGINE_ID, A2);
    expect(r.system.shown.find((n) => n.id === failedEscalation)?.body).toBe(es("alert_reply_failed", "No", es("alert_reply_settled")));
    // It opens the escalation; closed already, that only brings the window up.
    await act(async () => r.system.click(failedEscalation));
    await r.m.settle();
    expect(r.system.focused).toBe(2);
    expect(inSettings(r.m.app.navigation.state.value)).toBe(true);
  });

  it("without a connection nothing is sent and a notification says so", async () => {
    const r = await rig();
    await publish(r.m, question(A1, ["Sí", "No"]));
    act(() => r.m.engines.own.link.drop());
    await r.m.settle();
    await act(async () => r.system.press(OWN(A1), "option-0"));
    await r.m.settle();
    expect(r.m.engines.own.host.callsOf(RpcMethods.QuestionAnswer)).toEqual([]);
    const failed = r.system.shown.find((n) => n.id === engineAlertReplyFailedId(OWN_ENGINE_ID, A1));
    expect(failed?.body).toBe(es("alert_reply_failed", "Sí", es("engine_action_not_connected")));
    await act(async () => r.system.click(engineAlertReplyFailedId(OWN_ENGINE_ID, A1)));
    await r.m.settle();
    expect(r.m.app.context.selectedSession()).toEqual(WEB);
  });

  it("the notification of a failed answer goes with its alert, withdrawn or gone from the list in force", async () => {
    const r = await rig();
    r.m.engines.own.host.failing.set(RpcMethods.PermissionAnswer.name, "conflict");
    await publish(r.m, askPermission(A1));
    await act(async () => r.system.press(OWN(A1), "allow"));
    await r.m.settle();
    const failed = engineAlertReplyFailedId(OWN_ENGINE_ID, A1);
    expect(r.system.shown.map((n) => n.id)).toEqual([failed]);
    // The engine withdraws the alert: neither notification is left.
    await withdraw(r.m, A1);
    expect(r.system.withdrawn).toEqual([OWN(A1), failed]);
    expect(r.system.shown).toEqual([]);

    // Pressed without a connection; it comes back with the alert no longer in force.
    await publish(r.m, question(A2, ["Sí", "No"]));
    act(() => r.m.engines.own.link.drop());
    await r.m.settle();
    await act(async () => r.system.press(OWN(A2), "option-0"));
    await r.m.settle();
    const failedQuestion = engineAlertReplyFailedId(OWN_ENGINE_ID, A2);
    expect(r.system.shown.map((n) => n.id)).toEqual([failedQuestion]);
    r.m.engines.own.host.alerts = [];
    act(() => r.m.engines.own.link.connect());
    await r.m.settle();
    expect(r.system.withdrawn).toEqual([OWN(A1), failed, OWN(A2), failedQuestion]);
    expect(r.system.shown).toEqual([]);
  });

  it("an answer that fails after its alert is gone says nothing", async () => {
    const r = await rig();
    r.m.engines.own.host.failing.set(RpcMethods.PermissionAnswer.name, "conflict");
    await publish(r.m, askPermission(A1));
    // Answered elsewhere: the engine withdraws the alert while this answer is on its way, and then refuses it.
    act(() => {
      r.system.press(OWN(A1), "allow");
      r.m.engines.own.host.alerts = [];
      r.m.engines.own.link.current.emit(KoeWire.alertRemoved(A1));
    });
    await r.m.settle();
    expect(r.m.engines.own.host.callsOf(RpcMethods.PermissionAnswer)).toHaveLength(1);
    expect(r.system.history.map((n) => n.id)).toEqual([OWN(A1)]);
    expect(r.system.shown).toEqual([]);
  });

  it("a notification server without buttons gets none: the notification only opens", async () => {
    const r = await rig();
    r.system.actionsSupported = false;
    await publish(r.m, askPermission(A1));
    expect(r.system.shown).toEqual([{ id: OWN(A1), title: titleOn("web main", es("engines_this_computer")), body: "Pide permiso: Bash: rm -rf build/", sound: "bell" }]);
    expect(() => r.system.press(OWN(A1), "allow")).toThrow();
    await act(async () => r.system.click(OWN(A1)));
    await r.m.settle();
    expect(r.m.app.context.selectedSession()).toEqual(WEB);
    expect(r.m.engines.own.host.callsOf(RpcMethods.PermissionAnswer)).toEqual([]);
  });

  it("the buttons come only from the alert's reply: none without one, for a kind the app does not know, or without what the method needs", () => {
    const t = es;
    expect(engineAlertButtons(t, permission(A1))).toEqual([]);
    expect(engineAlertButtons(t, permission(A1, { reply: { kind: "future_kind" as AlertReplyKind } }))).toEqual([]);
    expect(engineAlertButtons(t, permission(A1, { reply: { kind: "permission" } }))).toEqual([]);
    expect(engineAlertButtons(t, permission(A1, { reply: { kind: "question", options: [{ label: "Sí" }] } }))).toEqual([]);
    expect(engineAlertButtons(t, permission(A1, { reply: { kind: "question", requestId: QUESTION } }))).toEqual([]);
    expect(engineAlertButtons(t, KoeWireFixtures.alert(A1, { reason: "escalation", reply: { kind: "action" } }))).toEqual([]);
    expect(engineAlertButtons(t, KoeWireFixtures.alert(A1, { reason: "turn_ended", sessionId: S_WEB }))).toEqual([]);
    expect(engineAlertButtons(t, askPermission(A1)).map((b) => b.answer)).toEqual([
      { method: "permission.answer", params: { sessionId: S_WEB, requestId: REQUEST, decision: "allow" } },
      { method: "permission.answer", params: { sessionId: S_WEB, requestId: REQUEST, decision: "deny" } },
    ]);
  });
});

async function reconnectAll(engines: Awaited<ReturnType<typeof twoEngines>>): Promise<void> {
  engines.own.link.drop();
  engines.own.link.connect();
  await Promise.resolve();
}

/** A feature store in memory. */
function memoryStore(): FeatureStore & { readonly values: Map<string, StoredValue> } {
  const values = new Map<string, StoredValue>();
  return {
    values,
    get: <T extends StoredValue>(key: string) => values.get(key) as T | undefined,
    set: (key, value) => void values.set(key, value),
    delete: (key) => void values.delete(key),
  };
}

describe("NotificationPreferences", () => {
  it("a fresh install has two distinct sounds and the other session's tone on; what alerts is the engine's", () => {
    const preferences = new NotificationPreferences(memoryStore());
    expect(preferences.value).toEqual({ sound: "bell", otherSound: "complete", otherSessionTone: true });
    expect(preferences.value).toEqual(NOTIFICATION_DEFAULTS);
  });

  it("keeps a change, reads it back and ignores the switches an older version kept", () => {
    const store = memoryStore();
    store.set("needsYou", false);
    store.set("finished", true);
    new NotificationPreferences(store).update({ sound: "none", otherSessionTone: false });
    const again = new NotificationPreferences(store);
    expect(again.value).toEqual({ sound: "none", otherSound: "complete", otherSessionTone: false });
  });
});
