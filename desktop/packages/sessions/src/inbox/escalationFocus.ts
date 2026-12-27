/*
 * The escalation the sidebar's list opens next: a click on an engine's alert about an escalation of Koe's sets it
 * (`escalationTarget`), the list takes it once and opens it.
 */
import type { EngineId } from "@koe/koewire-client";
import { StateValue } from "@koe/koewire-client";
import type { AppContext, NotificationTarget } from "@koe/shell";
import type { ClientStore } from "@koe/state";
import { koeState } from "../koe/koeState";

/** One escalation of one engine. */
export interface EscalationFocus {
  readonly engineId: EngineId;
  readonly decisionId: string;
}

const focusByClient = new WeakMap<ClientStore, StateValue<EscalationFocus | null>>();

/** The escalation the list of the app whose state is `client` is asked to open (null: none). */
export function escalationFocusOf(client: ClientStore): StateValue<EscalationFocus | null> {
  let focus = focusByClient.get(client);
  if (focus === undefined) {
    focus = new StateValue<EscalationFocus | null>(null);
    focusByClient.set(client, focus);
  }
  return focus;
}

/** The registry id of the destination «an escalation in the sidebar's list». */
export const ESCALATION_TARGET_ID = "sessions.escalation";

function isEscalationFocus(data: unknown): data is EscalationFocus {
  const value = data as Partial<EscalationFocus> | null;
  return typeof value?.engineId === "string" && typeof value.decisionId === "string";
}

function isOpen(app: AppContext, focus: EscalationFocus): boolean {
  return koeState(app.client.state.value, focus.engineId)?.decisions.some((decision) => decision.id === focus.decisionId) === true;
}

/** Where a click on an alert about an escalation goes: the sidebar's list with it open, while it is open. */
export const escalationTarget: NotificationTarget = {
  id: ESCALATION_TARGET_ID,
  exists: (data, app) => isEscalationFocus(data) && isOpen(app, data),
  open: (data, app) => {
    if (!isEscalationFocus(data) || !isOpen(app, data)) return false;
    escalationFocusOf(app.client).set({ engineId: data.engineId, decisionId: data.decisionId });
    return app.navigate({ kind: "needs_you" });
  },
};
