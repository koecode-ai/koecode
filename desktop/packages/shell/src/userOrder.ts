/*
 * The person's own order of the sidebar: the projects' order just dragged, shown at once while
 * `project.reorder` is in flight (the engine's order wins again when it answers), and each project's sessions'
 * order, which the engine has no call for, so this app keeps it in its own store: by engine and project, the
 * session ids in the person's order, the main session aside.
 *
 * One per app (`userOrdersOf`), read by the sidebar and by the Window menu's next and previous session.
 */
import { type ReadonlyState, type EngineId, StateValue } from "@koe/koewire-client";
import type { ManualOrder } from "@koe/state";
import type { AppContext, FeatureStore } from "./feature";
import { SHELL_STORE_ID } from "./navigation";
import { NOTIFICATIONS_STORE_ID } from "./notificationPreferences";

/** The id of the store the sessions' order is kept in (`store/session-order.json`). */
export const SESSION_ORDER_STORE_ID = "session-order";

/**
 * The stores the shell keeps beside the features' own, which the app opens (`FeatureStores.open`) when it starts:
 * a store not opened then starts empty, and what it held before a restart would be lost.
 */
export const SHELL_STORE_IDS: readonly string[] = [SHELL_STORE_ID, NOTIFICATIONS_STORE_ID, SESSION_ORDER_STORE_ID];

/** The store's key of project `projectId`'s order on engine `engineId`. */
function keyOf(engineId: EngineId, projectId: string): string {
  return `${engineId}/${projectId}`;
}

/** The sidebar's own order: changes bump {@link state}, which the sidebar listens to. */
export class ManualOrders {
  private readonly store: FeatureStore;
  private readonly pending = new Map<EngineId, readonly string[]>();
  private readonly version = new StateValue(0);

  constructor(store: FeatureStore) {
    this.store = store;
  }

  /** Changes each time an order changes. */
  get state(): ReadonlyState<number> {
    return this.version;
  }

  /** Engine `engineId`'s order, for `SessionOrder.of`. */
  orderOf(engineId: EngineId): ManualOrder {
    return { projects: this.pending.get(engineId), sessions: (projectId) => this.sessions(engineId, projectId) };
  }

  /** The saved order of project `projectId`'s sessions on `engineId`, if the person ever dragged one. */
  sessions(engineId: EngineId, projectId: string): readonly string[] | undefined {
    const saved = this.store.get(keyOf(engineId, projectId));
    return Array.isArray(saved) ? saved.filter((id): id is string => typeof id === "string") : undefined;
  }

  /** Keeps `ids` as project `projectId`'s sessions' order on `engineId` (its sessions but the main one). */
  saveSessions(engineId: EngineId, projectId: string, ids: readonly string[]): void {
    this.store.set(keyOf(engineId, projectId), [...ids]);
    this.changed();
  }

  /** Drops from the saved order of `projectId` the sessions that are no longer in `live`; nothing when none left. */
  prune(engineId: EngineId, projectId: string, live: ReadonlySet<string>): void {
    const saved = this.sessions(engineId, projectId);
    if (saved === undefined || saved.every((id) => live.has(id))) return;
    const kept = saved.filter((id) => live.has(id));
    if (kept.length === 0) this.store.delete(keyOf(engineId, projectId));
    else this.store.set(keyOf(engineId, projectId), kept);
    this.changed();
  }

  /** The projects' order just dragged on `engineId`, shown until {@link settleProjects}. */
  holdProjects(engineId: EngineId, ids: readonly string[]): void {
    this.pending.set(engineId, [...ids]);
    this.changed();
  }

  /** The engine answered `project.reorder` for `ids`: its order is the one shown again. A later drag stays. */
  settleProjects(engineId: EngineId, ids: readonly string[]): void {
    const held = this.pending.get(engineId);
    if (held === undefined || held.length !== ids.length || held.some((id, index) => id !== ids[index])) return;
    this.pending.delete(engineId);
    this.changed();
  }

  private changed(): void {
    this.version.set(this.version.value + 1);
  }
}

const byApp = new WeakMap<object, ManualOrders>();

/** The sidebar's own order of `app`: one per app, in its store {@link SESSION_ORDER_STORE_ID}. */
export function userOrdersOf(app: Pick<AppContext, "client" | "store">): ManualOrders {
  let orders = byApp.get(app.client);
  if (orders === undefined) {
    orders = new ManualOrders(app.store(SESSION_ORDER_STORE_ID));
    byApp.set(app.client, orders);
  }
  return orders;
}
