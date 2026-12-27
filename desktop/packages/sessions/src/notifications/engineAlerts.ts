/*
 * The engine's alerts, shown and withdrawn: the app decides none. Each engine decides every alert for every client
 * and device alike and sends it over the connection: `alert.list` gives the ones in force,
 * `alert.upsert` and `alert.removed` keep them current. They are one held list per engine (`ENGINE_ALERTS`),
 * loaded on every connection and after a gap; this piece turns that list into the system's notifications through
 * the shell's `app.notifications`:
 *
 * - one notification per alert in force, named by the engine's id and the alert's (two engines never clash);
 * - an alert published again with the same id updates its notification without sounding again;
 * - the first set in force of each engine in this run (the app starting, or the engine joining it) shows without
 *   sounding: those were already waiting, and an old informational alert does not ring again on every start;
 * - a set in force after a reconnection or a resync shows what is missing (sounding only for the ones not shown in
 *   this run) and withdraws the engine's notifications that are not in it;
 * - an engine whose list is not loaded (not connected yet, or reconnecting) keeps its notifications as they are;
 * - an engine that leaves the registry takes its notifications with it.
 *
 * The title and body come from the alert's catalog codes in the app's language, with the engine's English text as
 * the fallback (the Mac's `PushAlertContentBuilder`); the engine's name, when the app has several, from the app. A
 * click opens what the alert names: its escalation in the sidebar's list, its plan, its session (Koe's chat for a
 * message of Koe's); something gone only brings the window up.
 *
 * An alert that carries what it takes to answer it (`Alert.reply`) gets its buttons where the notification server
 * has them: «Permitir»/«Denegar», its options, or «Hecho». A press answers by the usual method on the alert's engine,
 * as from the app; done, the engine withdraws the alert; not done, a notification says why and opens the alert's.
 * That notification lives only as long as its alert: withdrawn with it, and never shown for one already gone.
 */
import type { EngineId } from "@koe/koewire-client";
import { type AppContext, type NavTarget, PLAN_TARGET_ID, type TextKey, engineName, EngineTextRenderer } from "@koe/shell";
import { ActionResult, type ClientState, type HeldListKind } from "@koe/state";
import {
  type Alert,
  type AlertListParams,
  type AlertListResult,
  type AlertReplyOption,
  type DecisionAnswerParams,
  type Frame,
  type PermissionAnswerParams,
  type QuestionAnswerParams,
  RpcMethods,
} from "@koecode/koewire";
import { actionProblemText } from "../actionProblem";
import { WINDOW_TARGET_ID } from "../device/deviceCalls";
import { HeldListKeeper } from "../agents/agentSettingsKeeper";
import { ESCALATION_TARGET_ID } from "../inbox/escalationFocus";

/** The alerts in force of an engine, newest first, as the engine gives them. */
export interface EngineAlertList {
  readonly alerts: readonly Alert[];
}

/** `list` after `frame`; null when the frame is not about the alerts. */
export function reduceEngineAlerts(list: EngineAlertList, frame: Frame): EngineAlertList | null {
  const message = frame.message;
  switch (message.type) {
    case "alert.upsert": {
      const alert = message.alert;
      const others = list.alerts.filter((each) => each.id !== alert.id);
      // A new one goes first (the newest); a changed one keeps its place.
      const index = list.alerts.findIndex((each) => each.id === alert.id);
      if (index < 0) return { alerts: [alert, ...others] };
      return { alerts: list.alerts.map((each) => (each.id === alert.id ? alert : each)) };
    }
    case "alert.removed": {
      if (!list.alerts.some((each) => each.id === message.alertId)) return null;
      return { alerts: list.alerts.filter((each) => each.id !== message.alertId) };
    }
    default:
      return null;
  }
}

/** The engine's alerts in force: `alert.list`, kept by `alert.upsert` and `alert.removed`. */
export const ENGINE_ALERTS: HeldListKind<null, AlertListParams, AlertListResult, EngineAlertList> = {
  id: "alerts.engine",
  method: RpcMethods.AlertList,
  keyOf: () => "",
  params: () => ({}),
  fromResult: (result) => ({ alerts: result.alerts }),
  reduce: (list, frame) => reduceEngineAlerts(list, frame),
};

/** The id of the notification of alert `alertId` of `engineId`: only those two. */
export function engineAlertId(engineId: EngineId, alertId: string): string {
  return `alerts/${engineId}/${alertId}`;
}

export type EngineAlertChange =
  /** Show `alert`; `silent` when it only updates one already shown in this run, or came in the engine's first list. */
  | { readonly kind: "show"; readonly engineId: EngineId; readonly alert: Alert; readonly silent: boolean }
  | { readonly kind: "withdraw"; readonly engineId: EngineId; readonly alertId: string };

/** A stable form of `alert` to tell whether it changed (its texts' arguments are maps). */
function fingerprint(alert: Alert): string {
  return JSON.stringify(alert, (_key, value: unknown) => (value instanceof Map ? [...value.entries()] : value));
}

/**
 * What changes on screen from one state to the next: pure, each call to `next` gets the whole new `ClientState`.
 * It compares only the engines' alerts in force with what it showed, never the sessions.
 */
export class EngineAlerts {
  /** What is up now, per engine: the alerts shown, by id, with their fingerprint. */
  private readonly shown = new Map<EngineId, Map<string, string>>();
  /** The engines whose first list in force of this run was shown already. */
  private readonly synced = new Set<EngineId>();

  next(state: ClientState): EngineAlertChange[] {
    const changes: EngineAlertChange[] = [];
    const paired = new Set<EngineId>();
    for (const engine of state.engines) {
      paired.add(engine.engineId);
      const list = engine.state.heldList(ENGINE_ALERTS, null);
      // Not loaded (yet, or again): nothing is known, nothing changes.
      if (list === undefined) continue;
      // What came in this engine's first list of the run was waiting already: it shows without sounding.
      const first = !this.synced.has(engine.engineId);
      this.synced.add(engine.engineId);
      let up = this.shown.get(engine.engineId);
      if (up === undefined) {
        up = new Map();
        this.shown.set(engine.engineId, up);
      }
      const inForce = new Set<string>();
      // The oldest first, so the newest ends on top.
      for (const alert of [...list.alerts].reverse()) {
        inForce.add(alert.id);
        const print = fingerprint(alert);
        const before = up.get(alert.id);
        if (before === print) continue;
        up.set(alert.id, print);
        changes.push({ kind: "show", engineId: engine.engineId, alert, silent: first || before !== undefined });
      }
      for (const id of [...up.keys()]) {
        if (inForce.has(id)) continue;
        up.delete(id);
        changes.push({ kind: "withdraw", engineId: engine.engineId, alertId: id });
      }
    }
    // Engines gone from the registry take their notifications with them.
    for (const [engineId, up] of [...this.shown]) {
      if (paired.has(engineId)) continue;
      this.shown.delete(engineId);
      for (const id of up.keys()) changes.push({ kind: "withdraw", engineId, alertId: id });
    }
    return changes;
  }

  /** Whether alert `alertId` of `engineId` is up now. */
  isShown(engineId: EngineId, alertId: string): boolean {
    return this.shown.get(engineId)?.has(alertId) ?? false;
  }
}

const renderer = new EngineTextRenderer();

/**
 * The title and body of `alert` of `engineId` in the app's language: its catalog codes, or the engine's English
 * title and body when the body's code is unknown or its arguments do not fit (an alert of a reason the app does not
 * know included). With several engines in the app, the title names the engine.
 */
export function engineAlertTexts(app: Pick<AppContext, "t" | "language" | "client">, engineId: EngineId, alert: Alert): { title: string; body: string } {
  const body = renderer.renderTemplate(alert.body, app.language);
  const texts = body === undefined ? { title: alert.title.text, body: alert.body.text } : { title: renderer.render(alert.title, app.language), body };
  const state = app.client.state.value;
  const engine = state.engine(engineId);
  if (state.engines.length < 2 || engine === undefined) return texts;
  return { ...texts, title: app.t("engine_alert_title", texts.title, engineName(engine, app.t)) };
}

/** Whether `reason` is about a plan, which the alert then opens rather than a session. */
function isPlanReason(alert: Alert): boolean {
  return alert.reason === "plan_needs_you" || alert.reason === "plan_finished";
}

/**
 * Where a click on `alert` of `engineId` goes: its escalation in the sidebar's list, its plan (the Plan tab), its
 * session (Koe's chat for a message of Koe's), or only the window when it names none of them.
 */
export function engineAlertTarget(engineId: EngineId, alert: Alert): NavTarget {
  if (alert.decisionId !== undefined) return { kind: "target", targetId: ESCALATION_TARGET_ID, data: { engineId, decisionId: alert.decisionId } };
  const plan =
    alert.planId !== undefined && alert.projectId !== undefined
      ? ({ kind: "target", targetId: PLAN_TARGET_ID, data: { engineId, projectId: alert.projectId, planId: alert.planId } } as const)
      : undefined;
  if (plan !== undefined && (isPlanReason(alert) || alert.sessionId === undefined)) return plan;
  if (alert.sessionId !== undefined) return { kind: "session", ref: { engineId, sessionId: alert.sessionId } };
  return { kind: "target", targetId: WINDOW_TARGET_ID, data: null };
}

/** The most buttons a notification carries: the engine sends no more options than this (`AlertReply.options`). */
export const ALERT_REPLY_MAX_OPTIONS = 4;

/** The options the engine words itself (`AlertReplyOption.id`), with the key of their text in the app's language. */
const ENGINE_OPTION_TEXTS: Readonly<Record<string, TextKey>> = {
  approve_series: "alert_option_approve_series",
  not_yet: "alert_option_not_yet",
};

/** An answer of an alert, as it goes to the engine: one of the usual methods with its params. */
export type EngineAlertAnswer =
  | { readonly method: "permission.answer"; readonly params: PermissionAnswerParams }
  | { readonly method: "question.answer"; readonly params: QuestionAnswerParams }
  | { readonly method: "decision.answer"; readonly params: DecisionAnswerParams };

/** A button of an alert's notification: its id, its text in the app's language, and the answer it sends. */
export interface EngineAlertButton {
  readonly id: string;
  readonly label: string;
  readonly answer: EngineAlertAnswer;
}

/** The text of option `option`: the app's own for one the engine words and the app knows, else as it came. */
function optionLabel(t: AppContext["t"], option: AlertReplyOption): string {
  const key = option.id === undefined ? undefined : ENGINE_OPTION_TEXTS[option.id];
  return key === undefined ? option.label : t(key);
}

/** One button per option, the first {@link ALERT_REPLY_MAX_OPTIONS}, its index the one sent. */
function optionButtons(t: AppContext["t"], options: readonly AlertReplyOption[] | undefined, answer: (optionIndex: number) => EngineAlertAnswer): EngineAlertButton[] {
  return (options ?? []).slice(0, ALERT_REPLY_MAX_OPTIONS).map((option, optionIndex) => ({ id: `option-${optionIndex}`, label: optionLabel(t, option), answer: answer(optionIndex) }));
}

/**
 * The buttons of `alert`'s notification, only from its `reply`: «Permitir» and «Denegar» for a permission, one per
 * option for a question or an escalation, «Hecho» for an escalation of kind action. None for an alert without a
 * reply, of a kind this app does not know, or without what its method needs (the session and the
 * request, or the escalation): the notification then only opens.
 */
export function engineAlertButtons(t: AppContext["t"], alert: Alert): EngineAlertButton[] {
  const reply = alert.reply;
  if (reply === undefined) return [];
  const { sessionId, decisionId } = alert;
  switch (reply.kind) {
    case "permission": {
      const { requestId } = reply;
      if (sessionId === undefined || requestId === undefined) return [];
      const answer = (decision: PermissionAnswerParams["decision"]): EngineAlertAnswer => ({ method: "permission.answer", params: { sessionId, requestId, decision } });
      return [
        { id: "allow", label: t("allow"), answer: answer("allow") },
        { id: "deny", label: t("deny"), answer: answer("deny") },
      ];
    }
    case "question": {
      const { requestId } = reply;
      if (sessionId === undefined || requestId === undefined) return [];
      return optionButtons(t, reply.options, (optionIndex) => ({ method: "question.answer", params: { sessionId, requestId, questionIndex: 0, optionIndex } }));
    }
    case "decision":
      if (decisionId === undefined) return [];
      return optionButtons(t, reply.options, (optionIndex) => ({ method: "decision.answer", params: { decisionId, optionIndex } }));
    case "action":
      if (decisionId === undefined) return [];
      return [{ id: "done", label: t("waiting_escalation_done"), answer: { method: "decision.answer", params: { decisionId } } }];
    default:
      return [];
  }
}

/** The id of the notification that says an answer from alert `alertId`'s notification failed. */
export function engineAlertReplyFailedId(engineId: EngineId, alertId: string): string {
  return `alerts-reply/${engineId}/${alertId}`;
}

/** Sends `answer` to `engineId` by its usual method; what came back. */
function send(app: AppContext, engineId: EngineId, answer: EngineAlertAnswer): Promise<ActionResult<unknown>> {
  switch (answer.method) {
    case "permission.answer":
      return app.dispatcher.request(engineId, RpcMethods.PermissionAnswer, answer.params);
    case "question.answer":
      return app.dispatcher.request(engineId, RpcMethods.QuestionAnswer, answer.params);
    case "decision.answer":
      return app.dispatcher.request(engineId, RpcMethods.DecisionAnswer, answer.params);
  }
}

/** Why an answer failed, in the app's language: «ya estaba contestada» for one the engine says is settled. */
function failureText(app: AppContext, result: ActionResult<unknown>): string {
  if (result.kind === "failed" && result.error.code === "conflict" && result.error.error?.detail === undefined) return app.t("alert_reply_settled");
  return actionProblemText(app, result) ?? app.t("session_action_failed");
}

/**
 * What one run shows: the alerts' notifications, and those that say an answer from one failed, which go with their
 * alert.
 */
class EngineAlertNotifications {
  private readonly alerts = new EngineAlerts();
  /** The ids of the «no llegó» notifications up now. */
  private readonly replyFailures = new Set<string>();

  private readonly app: AppContext;

  constructor(app: AppContext) {
    this.app = app;
  }

  update(state: ClientState): void {
    for (const change of this.alerts.next(state)) this.apply(change);
  }

  /** Applies one change with the app's notifications. */
  private apply(change: EngineAlertChange): void {
    const app = this.app;
    if (change.kind === "withdraw") {
      app.notifications.withdraw(engineAlertId(change.engineId, change.alertId));
      const failed = engineAlertReplyFailedId(change.engineId, change.alertId);
      if (this.replyFailures.delete(failed)) app.notifications.withdraw(failed);
      return;
    }
    const { engineId, alert, silent } = change;
    const actions = engineAlertButtons(app.t, alert).map((button) => ({
      id: button.id,
      label: button.label,
      run: () => void this.answer(engineId, alert, button),
    }));
    app.notifications.show({
      id: engineAlertId(engineId, alert.id),
      ...engineAlertTexts(app, engineId, alert),
      ...(alert.family === "informs_you" ? { informational: true } : {}),
      target: engineAlertTarget(engineId, alert),
      ...(silent ? { silent: true } : {}),
      ...(actions.length === 0 ? {} : { actions }),
    });
  }

  /**
   * Answers `alert` of `engineId` with `button`, as from the app. Done, nothing else happens: the engine withdraws
   * the alert, and its notification with it. Not done (no connection, or the engine refused it, an answer already
   * given included), a notification says so and opens what the alert names, while the alert is up: gone already,
   * there is nothing left to answer and nothing to say.
   */
  private async answer(engineId: EngineId, alert: Alert, button: EngineAlertButton): Promise<void> {
    const app = this.app;
    let result: ActionResult<unknown>;
    try {
      result = await send(app, engineId, button.answer);
    } catch {
      result = ActionResult.notConnected;
    }
    if (result.kind === "done" || !this.alerts.isShown(engineId, alert.id)) return;
    const id = engineAlertReplyFailedId(engineId, alert.id);
    this.replyFailures.add(id);
    app.notifications.show({
      id,
      title: engineAlertTexts(app, engineId, alert).title,
      body: app.t("alert_reply_failed", button.label, failureText(app, result)),
      target: engineAlertTarget(engineId, alert),
    });
  }
}

/**
 * Shows the alerts of every engine of `app` from now on (the feature's start): keeps their lists loaded and follows
 * them. The function returned stops it; what is up stays up (the app is closing).
 */
export function showEngineAlerts(app: AppContext): () => void {
  const notifications = new EngineAlertNotifications(app);
  const update = (state: ClientState) => notifications.update(state);
  const stopKeeper = new HeldListKeeper(app.client, app.dispatcher, ENGINE_ALERTS, null).start();
  const stop = app.client.state.subscribe(update);
  update(app.client.state.value);
  return () => {
    stop();
    stopKeeper();
  };
}
