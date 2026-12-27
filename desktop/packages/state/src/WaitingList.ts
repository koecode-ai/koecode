/*
 * «Lo que te espera»: what waits for the user, as each engine says it (`waiting.list`, then the whole new list with
 * every `waiting.changed`). The engine decides every item: the sessions and plans stopped by the user (a permission,
 * a question, a block) and Koe's open escalations. The app adds none, filters none and works none out: it only joins
 * the lists of the engines it is connected to. The sidebar's list and its count, the tray's menu, the Window menu's
 * «next session» and the bells of the sidebar's rows (`SessionBell.ts`) all read this one list.
 */
import type { EngineId } from "@koe/koewire-client";
import { type Alert, RpcMethods, type WaitingListParams, type WaitingListResult } from "@koecode/koewire";
import type { ClientState } from "./ClientState";
import type { HeldListKind } from "./HeldList";
import { type SessionRef, refKey, sessionRef } from "./SessionRef";

/** An engine's «Lo que te espera», newest first, as the engine gives it. */
export interface WaitingAlerts {
  readonly alerts: readonly Alert[];
}

/** The engine's «Lo que te espera»: `waiting.list`, replaced whole by each `waiting.changed`. */
export const WAITING_LIST: HeldListKind<null, WaitingListParams, WaitingListResult, WaitingAlerts> = {
  id: "alerts.waiting",
  method: RpcMethods.WaitingList,
  keyOf: () => "",
  params: () => ({}),
  fromResult: (result) => ({ alerts: result.alerts }),
  reduce: (_list, frame) => (frame.message.type === "waiting.changed" ? { alerts: frame.message.alerts } : null),
};

/** One thing that waits for the user, with the engine it is on. */
export interface WaitingItem {
  readonly engineId: EngineId;
  readonly alert: Alert;
}

/** Whether `alert` is about a plan, which it then opens rather than a session. */
export function isPlanAlert(alert: Alert): boolean {
  return alert.reason === "plan_needs_you" || alert.reason === "plan_finished";
}

/**
 * The session `item` opens, when it opens one: it names a session and neither an escalation nor a plan (those open
 * their own place). The sessions of the list are these.
 */
export function waitingSession(item: WaitingItem): SessionRef | undefined {
  const { alert } = item;
  if (alert.sessionId === undefined || alert.decisionId !== undefined) return undefined;
  if (isPlanAlert(alert) && alert.planId !== undefined) return undefined;
  return sessionRef(item.engineId, alert.sessionId);
}

/**
 * Everything that waits for the user on the engines connected now, newest first: each engine's list as it gives it,
 * joined by `since` (the sort is stable, so items of the same moment keep their engine's order and the registry's).
 * An engine without connection, or whose list is not loaded, has nothing here.
 */
export function waitingItems(state: ClientState): WaitingItem[] {
  const items: WaitingItem[] = [];
  for (const engine of state.engines) {
    if (!engine.isConnected) continue;
    const list = engine.state.heldList(WAITING_LIST, null);
    if (list === undefined) continue;
    for (const alert of list.alerts) items.push({ engineId: engine.engineId, alert });
  }
  return items.sort((a, b) => b.alert.since - a.alert.since);
}

/** How many things wait for the user: the sum of the lists of the engines connected. */
export function waitingCount(state: ClientState): number {
  return waitingItems(state).length;
}

/** The sessions of «Lo que te espera», in its order, each once. */
export function waitingSessions(state: ClientState): SessionRef[] {
  const seen = new Set<string>();
  const refs: SessionRef[] = [];
  for (const item of waitingItems(state)) {
    const ref = waitingSession(item);
    if (ref === undefined || seen.has(refKey(ref))) continue;
    seen.add(refKey(ref));
    refs.push(ref);
  }
  return refs;
}
