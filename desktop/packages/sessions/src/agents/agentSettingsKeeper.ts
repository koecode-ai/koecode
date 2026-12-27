/*
 * Lists the app holds for the whole run on every engine, whether any screen shows them or not: the agent settings
 * (what the sessions read of them, such as whether a plan asks before it starts, cannot wait for Settings › Agentes
 * to be on screen; Settings reads the same list and leaves it held when it goes), and the subscription meter (a
 * warning that comes while no session is on screen still highlights its window).
 */
import type { ClientDispatcher, ClientState, ClientStore, HeldListKind } from "@koe/state";
import { SUBSCRIPTION_USAGE, subscriptionUsageHeld } from "../chat/usage";
import { AGENT_SETTINGS, agentSettingsHeld } from "./agentSettings";

/**
 * Keeps one held list on every engine that lets this app read it. It loads the list once per connection; then the
 * store keeps it current with its events and loads it again by itself on the next connections. A load that fails is
 * tried again on the engine's next connection.
 */
export class HeldListKeeper<Key> {
  private readonly client: ClientStore;
  private readonly dispatcher: ClientDispatcher;
  private readonly kind: HeldListKind<Key>;
  private readonly key: Key;
  /** The connection (its host state) each engine was asked on. */
  private readonly asked = new Map<string, unknown>();

  constructor(client: ClientStore, dispatcher: ClientDispatcher, kind: HeldListKind<Key>, key: Key) {
    this.client = client;
    this.dispatcher = dispatcher;
    this.kind = kind;
    this.key = key;
  }

  /** Starts keeping the list; the function returned stops it. */
  start(): () => void {
    const unsubscribe = this.client.state.subscribe((state) => this.check(state));
    this.check(this.client.state.value);
    return unsubscribe;
  }

  private check(state: ClientState): void {
    for (const engine of state.engines) {
      if (!engine.isConnected) continue;
      if (!this.client.canCall(engine.engineId, this.kind.method)) continue;
      if (engine.state.heldList(this.kind, this.key) !== undefined) continue;
      if (this.asked.get(engine.engineId) === engine.host) continue;
      this.asked.set(engine.engineId, engine.host);
      void this.dispatcher.loadList(engine.engineId, this.kind, this.key);
    }
  }
}

/** Keeps {@link agentSettingsHeld} on every engine. */
export class AgentSettingsKeeper extends HeldListKeeper<typeof AGENT_SETTINGS> {
  constructor(client: ClientStore, dispatcher: ClientDispatcher) {
    super(client, dispatcher, agentSettingsHeld, AGENT_SETTINGS);
  }
}

/** Keeps {@link subscriptionUsageHeld} on every engine. */
export class SubscriptionUsageKeeper extends HeldListKeeper<typeof SUBSCRIPTION_USAGE> {
  constructor(client: ClientStore, dispatcher: ClientDispatcher) {
    super(client, dispatcher, subscriptionUsageHeld, SUBSCRIPTION_USAGE);
  }
}
