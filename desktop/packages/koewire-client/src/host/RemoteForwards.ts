import { type RemoteForwardParams, RpcMethods } from "@koecode/koewire";
import { type ConnectionLogger, NO_LOGGER } from "../ConnectionLogger";
import { type ProtocolSession, call, isOpen } from "../ProtocolSession";
import { type EngineId, OWN_ENGINE_ID } from "../transport";
import type { EngineRegistry } from "./EngineRegistry";
import { PairingLink } from "./PairingLink";
import { LOCALHOST_TUNNEL } from "../tunnels";

/** Where a remote engine's connection gets the local port of a forward to it (and gives it back). */
export interface ForwardSource {
  /** Registration must use the same local identity as remote.forward. */
  forwardKey(): Promise<string | null>;
  onOwnChanged(listener: () => void): () => void;
  lease(engineId: EngineId): PairingForward | null;
  /** Whether a forward to `engineId` can be asked for now (the own engine can give one, the engine has an address). */
  available(engineId: EngineId): boolean;
  /** The local port of a forward to `engineId`: the open one if any, else a new one; null when none can be had. */
  port(engineId: EngineId): Promise<number | null>;
  /** `engineId` no longer needs its forward: it is closed. */
  release(engineId: EngineId): void;
}

/**
 * A forward for one connection: the pairing of a link with a remote access address (its engine is not in the registry
 * yet). Asked for only when the connection wants it, at most once, and closed when released.
 */
export interface PairingForward {
  peer?(): Promise<"direct" | "relay" | null>;
  onLost?(listener: () => void): () => void;
  /** The local port of the forward (asked for on the first call); null when the own engine gives none. */
  port(): Promise<number | null>;
  /** The connection no longer needs it: it is closed. */
  release(): void;
}

/** Where a pairing gets a forward to the remote access address of its link. */
export interface PairingForwards {
  /** A forward to `address` for one pairing connection; null when none can be asked for now. */
  pairingForward(address: string): PairingForward | null;
}

export interface RemoteForwardsOptions {
  readonly registry: EngineRegistry;
  /** The open session to the own engine, null while there is none. */
  readonly ownSession: () => ProtocolSession | null;
  readonly logger?: ConnectionLogger;
  /** How long `remote.forward` may take. */
  readonly timeoutMs?: number;
  /**
   * This client's identity for the forwards: each forward dials with its own Tailcat key.
   * Null, or none: the engine's key.
   */
  readonly identity?: () => Promise<string | null>;
  /**
   * Forwards of loopback tunnels (`remote.forward` with `tunnels`, capability `localhost_tunnel`): asked of an own engine
   * that announces it only, apart from the KoeWire connections' forwards (another instance), never used for KoeWire.
   */
  readonly tunnels?: boolean;
}

/** A forward asked of the own engine for one remote engine. */
interface Forward {
  /** The own engine's session that asked: the engine closes the forward when that connection ends. */
  readonly session: ProtocolSession;
  readonly address: string;
  readonly port: Promise<number | null>;
  /** Known once the engine answered. */
  forwardId: string | null;
  /** Released before the engine answered: closed as soon as it does. */
  released: boolean;
}

export const BRIDGE_SETUP_MS = 12_000;

/**
 * The local forwards the own engine keeps to remote engines' remote access addresses (`remote.forward`), for the
 * Rust core to dial with the same TLS and pin as by TCP. Each session candidate owns an independent
 * lease. Only loopback tunnels share a forward by engine id. A late reply to a released lease closes
 * exactly the returned forward. Losing the own session invalidates all its forwards.
 *
 * Each forward names this client (`identity`, the SHA-256 of its certificate), so the own engine dials with this
 * client's Tailcat key, the one RouteLearning registers; without an identity, the engine's own key.
 *
 * Addresses go to the engine only when they are valid (`PairingLink.isTailcatAddress`, at most 1 KiB), and are
 * never logged.
 */
export class RemoteForwards implements ForwardSource, PairingForwards {
  // Allow the result of a late RPC to be closed even after the setup budget expired.
  static readonly DEFAULT_TIMEOUT_MS = 15_000;

  private readonly registry: EngineRegistry;
  private readonly ownSession: () => ProtocolSession | null;
  private readonly logger: ConnectionLogger;
  private readonly timeoutMs: number;
  private readonly identity: () => Promise<string | null>;
  private readonly tunnels: boolean;
  private readonly ownListeners = new Set<() => void>();
  private readonly leases = new Set<PairingForward>();
  private readonly forwards = new Map<EngineId, Forward>();

  constructor(o: RemoteForwardsOptions) {
    this.registry = o.registry;
    this.ownSession = o.ownSession;
    this.logger = o.logger ?? NO_LOGGER;
    this.timeoutMs = o.timeoutMs ?? RemoteForwards.DEFAULT_TIMEOUT_MS;
    this.identity = o.identity ?? (() => Promise.resolve(null));
    this.tunnels = o.tunnels === true;
  }

  /** How many forwards are open or being asked for (the tests' count). */
  get size(): number {
    return this.forwards.size + this.leases.size;
  }

  available(engineId: EngineId): boolean {
    return this.request(engineId) !== null;
  }

  port(engineId: EngineId): Promise<number | null> {
    const request = this.request(engineId);
    const existing = this.forwards.get(engineId);
    if (request === null) {
      if (existing !== undefined) this.release(engineId);
      return Promise.resolve(null);
    }
    if (existing !== undefined) {
      if (existing.session === request.session && existing.address === request.address) return existing.port;
      // The own engine restarted (its forwards are gone), or the engine's address changed.
      this.release(engineId);
    }
    return this.open(engineId, request.session, request.address);
  }

  release(engineId: EngineId): void {
    const forward = this.forwards.get(engineId);
    if (forward === undefined) return;
    this.forwards.delete(engineId);
    forward.released = true;
    if (forward.forwardId !== null) this.close(forward, forward.forwardId);
  }

  /** Closes every forward (the app stops). */
  releaseAll(): void {
    for (const lease of this.leases) lease.release();
    for (const engineId of [...this.forwards.keys()]) this.release(engineId);
  }

  lease(engineId: EngineId): PairingForward | null {
    const request = this.request(engineId);
    return request && this.oneConnection(request.session, request.address, engineId);
  }

  pairingForward(address: string): PairingForward | null {
    const session = this.ownSessionFor(address);
    return session === null ? null : this.oneConnection(session, address, "pairing");
  }

  /** A forward to `address` for one connection, asked of `session` when the connection wants it (`logId` in the log only). */
  private oneConnection(session: ProtocolSession, address: string, logId: string): PairingForward {
    let forward: Forward | null = null;
    let released = false;
    const lease: PairingForward = {
      peer: async () => {
        const forwardId = forward?.forwardId;
        if (released || !forwardId || session !== this.ownSession() || !isOpen(session)) return null;
        const { route } = await call(session, RpcMethods.RemoteForwardRoute, { forwardId }, this.timeoutMs);
        if (released || session !== this.ownSession()) return null;
        return route === "direct" ? "direct" : route === "relay" ? "relay" : null;
      },
      onLost: listener => session.state.subscribe(s => {
        if (s.kind === "closed") listener();
      }),
      port: () => {
        if (!isOpen(session)) return Promise.resolve(null);
        if (released) return Promise.resolve(null);
        this.leases.add(lease);
        forward ??= this.ask(session, address, logId, () => {});
        return forward.port;
      },
      release: () => {
        if (released) return;
        released = true;
        this.leases.delete(lease);
        if (forward === null) return;
        forward.released = true;
        if (forward.forwardId !== null) this.close(forward, forward.forwardId);
      },
    };
    return lease;
  }

  /**
   * The own engine has a new session (or none): the forwards of the old one are gone with it, so they are only
   * forgotten.
   */
  ownSessionChanged(session: ProtocolSession | null): void {
    for (const listener of [...this.ownListeners]) listener();
    for (const [engineId, forward] of [...this.forwards]) {
      if (forward.session === session) continue;
      this.forwards.delete(engineId);
      forward.released = true;
    }
  }

  onOwnChanged(listener: () => void): () => void {
    this.ownListeners.add(listener);
    return () => this.ownListeners.delete(listener);
  }

  async forwardKey(): Promise<string | null> {
    const own = this.ownSession();
    if (own === null || !isOpen(own)) return null;
    const identity = await this.forwardIdentity();
    if (own !== this.ownSession()) return null;
    if (identity) return (await call(own, RpcMethods.RemoteForwardKey, { identity }, this.timeoutMs)).nodeKey;
    const key = await own.legacyForwardKey;
    if (key) return key;
    return (await call(own, RpcMethods.RemoteStatus, {}, this.timeoutMs)).status.forwardNodeKey;
  }

  /** The own engine's session and the engine's address, when a forward to `engineId` may be asked for. */
  private request(engineId: EngineId): { session: ProtocolSession; address: string } | null {
    if (engineId === OWN_ENGINE_ID) return null;
    const entry = this.registry.get(engineId);
    if (entry === undefined || entry.kind !== "remote") return null;
    const address = entry.tailcat;
    if (address === undefined) return null;
    const session = this.ownSessionFor(address);
    // Never a forward to the own engine itself.
    if (session === null || session.host.engine.engineId === engineId) return null;
    return { session, address };
  }

  /** The own engine's session, when it can give a forward to `address`. */
  private ownSessionFor(address: string): ProtocolSession | null {
    // Never more than the protocol allows, nor anything else, to the engine.
    if (!PairingLink.isTailcatAddress(address)) return null;
    const session = this.ownSession();
    if (session === null || !isOpen(session)) return null;
    return this.tunnels && !session.host.capabilities.has(LOCALHOST_TUNNEL) ? null : session;
  }

  private open(engineId: EngineId, session: ProtocolSession, address: string): Promise<number | null> {
    const forward = this.ask(session, address, engineId, () => {
      // The next attempt asks again.
      if (this.forwards.get(engineId) === forward) this.forwards.delete(engineId);
    });
    this.forwards.set(engineId, forward);
    return forward.port;
  }

  /** Asks `session` for a forward to `address`, for `engineId` (in the log only); `failed` when the engine says no. */
  private ask(session: ProtocolSession, address: string, engineId: string, failed: () => void): Forward {
    let forward: Forward;
    const port = this.params(address)
      .then((params) => {
        if (forward.released) return null;
        return call(session, RpcMethods.RemoteForward, params, this.timeoutMs);
      })
      .then(
        (result) => {
          if (!result) return null;
          forward.forwardId = result.forwardId;
          if (forward.released) {
            this.close(forward, result.forwardId);
            return null;
          }
          this.logger(this.tunnels ? "tunnel_forward_opened" : "forward_opened", { engine_id: engineId });
          return result.port;
        },
        () => {
          failed();
          // The engine's message is not logged: it may name the address.
          this.logger(this.tunnels ? "tunnel_forward_failed" : "forward_failed", { engine_id: engineId });
          return null;
        },
      );
    forward = { session, address, port, forwardId: null, released: false };
    return forward;
  }

  /** `remote.forward`'s params: with this client's identity when it is known. */
  private async params(address: string): Promise<RemoteForwardParams> {
    const base: RemoteForwardParams = this.tunnels ? { address, tunnels: true } : { address };
    const identity = await this.forwardIdentity();
    return identity === null ? base : { ...base, identity };
  }

  private forwardIdentity(): Promise<string | null> {
    return this.identity().catch(() => null);
  }

  private close(forward: Forward, forwardId: string): void {
    // A session that ended took its forwards with it.
    if (!isOpen(forward.session)) return;
    call(forward.session, RpcMethods.RemoteForwardClose, { forwardId }, this.timeoutMs).catch(() => {});
  }
}
