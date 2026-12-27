import { RpcMethods } from "@koecode/koewire";
import { type ReadonlyState, StateValue } from "../observable";
import { call } from "../ProtocolSession";
import type { ProtocolSession } from "../ProtocolSession";
import { type EngineId, OWN_ENGINE_ID } from "../transport";
import { type EngineEntry, type EngineRegistry, dialsDifferently } from "./EngineRegistry";
import { HostConnection, type HostConnectionOptions, type HostState } from "./HostConnection";
import { type ForwardSource, RemoteForwards } from "./RemoteForwards";
import { type TunnelCore, TunnelRoutes } from "./TunnelRoutes";

/** A forward identity as the engine takes it: 64 lower-case hex characters. */
const FORWARD_IDENTITY = /^[0-9a-f]{64}$/;

/**
 * One {@link HostConnection} per engine the registry shows ({@link EngineRegistry.shown}), all connected at once
 * (Android's `EngineConnections`): the own engine and, with Pro, every paired one. The sync only diffs: an engine
 * that leaves the view is closed and one that enters is opened, so no change of Pro ever closes the own engine. An engine added gets its connection
 * (connected when {@link start} was asked to), an engine removed loses it, an engine dialled differently
 * (pinned again, new addresses or port, another socket) starts over, but for one connected through the own
 * engine's forward with the same pin: it is not cut to move to the LAN (its next round uses the new addresses).
 *
 * The remote engines with a remote access address reach it through {@link forwards}: the own engine's local
 * forwards, at most one per engine. When the own engine has a new session (it restarted), its old forwards are
 * gone and the remote engines that are not connected try again now, asking for new ones.
 */
export class EngineConnections {
  /** How long the user's unpair waits for the engine to take it. */
  static readonly UNPAIR_NOTICE_MS = 3_000;

  private readonly state = new StateValue<ReadonlyMap<EngineId, HostConnection>>(new Map());
  private known = new Map<EngineId, EngineEntry>();
  private stopFollowing: (() => void) | null = null;
  private autoConnect = true;
  // Only the same registry entry can inherit a refusal. Re-pairing replaces it.
  private hiddenRefusals = new WeakMap<EngineEntry, Extract<HostState, { kind: "incompatible" }>>();

  /** The own engine's forwards to remote engines' remote access addresses. */
  readonly forwards: RemoteForwards;
  /** The own engine's forwards of loopback tunnels (`tunnels: true`), apart from {@link forwards}. */
  readonly tunnelForwards: RemoteForwards;
  /** Who wants loopback tunnels to which engine, and the tunnels forward each one gets through the own engine. */
  readonly tunnels: TunnelRoutes;

  private readonly registry: EngineRegistry;
  private readonly factory: (engine: EngineEntry, forwards: ForwardSource) => HostConnection;
  private stopWatchingOwn: (() => void) | null = null;

  private readonly identity: (() => Promise<string>) | undefined;

  /**
   * `options.forwardIdentity`: this client's identity for the own engine's forwards, the SHA-256 (hex) of the
   * certificate it presents to remote engines; without it, forwards use the engine's key.
   */
  constructor(
    registry: EngineRegistry,
    factory: (engine: EngineEntry, forwards: ForwardSource) => HostConnection,
    options: { readonly forwardTimeoutMs?: number; readonly forwardIdentity?: () => Promise<string>; readonly tunnelCore?: TunnelCore } = {},
  ) {
    this.registry = registry;
    this.factory = factory;
    this.identity = options.forwardIdentity;
    const forwardOptions = {
      registry,
      ownSession: () => this.get(OWN_ENGINE_ID)?.session.value ?? null,
      identity: () => this.forwardIdentity(),
      ...(options.forwardTimeoutMs === undefined ? {} : { timeoutMs: options.forwardTimeoutMs }),
    };
    this.forwards = new RemoteForwards(forwardOptions);
    this.tunnelForwards = new RemoteForwards({ ...forwardOptions, tunnels: true });
    this.tunnels = new TunnelRoutes({
      connections: this.state,
      forwards: this.tunnelForwards,
      core: options.tunnelCore ?? { tunnelForward: () => Promise.resolve() },
    });
  }

  /** The usual wiring: every engine's connection with the same dialer and client description. */
  static create(options: Omit<HostConnectionOptions, "engineId" | "forwards">): EngineConnections {
    return new EngineConnections(options.registry, (engine, forwards) => new HostConnection({ ...options, engineId: engine.id, forwards }), {
      forwardIdentity: () => options.dialer.clientCertificateSha256(),
      tunnelCore: options.dialer,
    });
  }

  /**
   * This client's identity for the own engine's forwards (`remote.forward`'s and `remote.forward_key`'s `identity`),
   * read again each time (a new certificate is a new identity); null when there is none or it cannot be read, and
   * then the engine's own key is used.
   */
  async forwardIdentity(): Promise<string | null> {
    if (this.identity === undefined) return null;
    try {
      const identity = await this.identity();
      return FORWARD_IDENTITY.test(identity) ? identity : null;
    } catch {
      return null;
    }
  }

  /** The connections by engine id, in the registry's order (the own engine first). */
  get connections(): ReadonlyState<ReadonlyMap<EngineId, HostConnection>> {
    return this.state;
  }

  get(engineId: EngineId): HostConnection | undefined {
    return this.state.value.get(engineId);
  }

  /**
   * Follows the registry from now on; with `connect` (true unless said), every engine (those paired later
   * too) is connected. Idempotent.
   */
  start(connect = true): void {
    this.autoConnect = connect;
    if (this.stopFollowing !== null) return;
    this.sync(this.registry.shown.value);
    this.stopFollowing = this.registry.shown.subscribe((entries) => this.sync(entries));
  }

  /** The network is back (the app hears the webview's `online` event): every connection waiting to retry tries now. */
  wakeUpAll(): void {
    for (const connection of this.state.value.values()) connection.wakeUp();
  }

  private readonly pathGeneration = new StateValue(0);
  get paths(): ReadonlyState<number> {
    return this.pathGeneration;
  }

  private suspended = false;

  suspend(): void {
    this.suspended = true;
    for (const connection of this.state.value.values()) connection.suspend();
  }

  resume(): void {
    this.suspended = false;
    for (const connection of this.state.value.values()) connection.resume();
  }

  networkChanged(affected?: (id: string) => boolean): void {
    if (this.suspended) return;
    this.pathGeneration.set(this.pathGeneration.value + 1);
    for (const [id, connection] of this.state.value) {
      if (!affected || affected(id)) connection.networkChanged();
    }
  }

  /** Unpairs engine `engineId` only, on this computer; the others stay as they are. */
  unpair(engineId: EngineId): Promise<boolean> {
    this.get(engineId)?.disconnect();
    return this.registry.remove(engineId);
  }

  /**
   * The user unpairs engine `engineId`: told first when connected (`device.unpair`), so it does not keep
   * this device paired; waiting at most {@link UNPAIR_NOTICE_MS}. Then {@link unpair}, told or not.
   */
  async unpairTellingHost(engineId: EngineId): Promise<boolean> {
    await this.get(engineId)?.leave((session) => call(session, RpcMethods.DeviceUnpair, {}, EngineConnections.UNPAIR_NOTICE_MS));
    return this.unpair(engineId);
  }

  /** Stops following the registry and closes every connection. */
  stop(): void {
    this.suspended = false;
    this.stopFollowing?.();
    this.stopFollowing = null;
    this.stopWatchingOwn?.();
    this.stopWatchingOwn = null;
    // While the own engine's session is still open to hear the closes.
    this.tunnels.stop();
    this.tunnelForwards.releaseAll();
    this.forwards.releaseAll();
    for (const connection of this.state.value.values()) connection.close();
    this.state.set(new Map());
    this.known = new Map();
    this.hiddenRefusals = new WeakMap();
  }

  private sync(engines: readonly EngineEntry[]): void {
    const current = this.state.value;
    const next = new Map<EngineId, HostConnection>();
    let changed = engines.length !== current.size;
    for (const engine of engines) {
      const existing = current.get(engine.id);
      const prior = this.known.get(engine.id);
      const replaced = prior?.kind === "remote" && engine.kind === "remote" &&
        (prior.spkiPin !== engine.spkiPin || prior.deviceId !== engine.deviceId);
      if (existing === undefined || replaced) {
        // A new pairing cannot inherit an open session, queued work or history from the old identity.
        const connect = existing?.isRunning ?? this.autoConnect;
        existing?.close();
        const created = this.factory(engine, this.forwards);
        if (engine.id === OWN_ENGINE_ID) this.watchOwn(created);
        next.set(engine.id, created);
        changed = true;
        if (this.suspended) created.suspend();
        const refusal = this.hiddenRefusals.get(engine);
        this.hiddenRefusals.delete(engine);
        if (refusal) created.restoreRefusal(refusal);
        else if (connect) created.connect();
      } else {
        next.set(engine.id, existing);
        const before = this.known.get(engine.id);
        // A replacement invalidates the old connection lease and its loopback route together.
        const tunnelChanged = before?.kind === "remote" && engine.kind === "remote" && before.tailcat !== engine.tailcat;
        const state = existing.state.value;
        // Disabling the tunnel can publish remote.changed before remote.set answers. Remove the route for
        // future attempts immediately, but let the engine finish the active stream after sending its reply.
        const obsolete = tunnelChanged && (state.kind !== "connected" || (state.transport === "forward" && engine.tailcat !== undefined));
        if (obsolete || (before !== undefined && dialsDifferently(before, engine) && !keepsForward(existing, before, engine))) {
          if (existing.isRunning || (engine.kind === "own" && this.autoConnect)) existing.restart();
        }
        if (engine.kind === "remote" && (engine.routes.rows.length || engine.routes.app || engine.tailcat)) {
          existing.routesAvailable();
        }
      }
    }
    for (const [id, connection] of current) {
      if (next.has(id)) continue;
      if (id === OWN_ENGINE_ID) {
        this.stopWatchingOwn?.();
        this.stopWatchingOwn = null;
      }
      const entry = this.known.get(id);
      const state = connection.state.value;
      if (entry?.kind === "remote" && state.kind === "incompatible") this.hiddenRefusals.set(entry, state);
      connection.close();
    }
    this.known = new Map(engines.map((engine) => [engine.id, engine]));
    if (changed || [...next.keys()].join("\n") !== [...current.keys()].join("\n")) this.state.set(next);
  }

  /** Follows the own engine's sessions: a new one renews the forwards. */
  private watchOwn(own: HostConnection): void {
    this.stopWatchingOwn?.();
    let last: ProtocolSession | null = own.session.value;
    this.stopWatchingOwn = own.session.subscribe((session) => {
      if (session === last) return;
      last = session;
      this.forwards.ownSessionChanged(session);
      this.tunnelForwards.ownSessionChanged(session);
      this.tunnels.ownSessionChanged(session);
      if (session === null) return;
      for (const [id, connection] of this.state.value) {
        if (id === OWN_ENGINE_ID || !connection.isRunning || connection.state.value.kind === "connected") continue;
        if (this.forwards.available(id)) connection.forwardsReady();
      }
    });
  }
}

/** Whether `connection`, open through the forward, stays as it is although its addresses or port changed. */
function keepsForward(connection: HostConnection, before: EngineEntry, after: EngineEntry): boolean {
  const state = connection.state.value;
  if (state.kind !== "connected" || state.transport !== "forward") return false;
  return before.kind === "remote" && after.kind === "remote" && before.spkiPin === after.spkiPin;
}
