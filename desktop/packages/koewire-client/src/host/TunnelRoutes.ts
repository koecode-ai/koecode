import { type ConnectionLogger, NO_LOGGER } from "../ConnectionLogger";
import type { ReadonlyState } from "../observable";
import type { ProtocolSession } from "../ProtocolSession";
import type { EngineId } from "../transport";
import type { TunnelDemand, TunnelLease } from "../tunnels";
import type { HostConnection } from "./HostConnection";
import type { ForwardSource } from "./RemoteForwards";

/** Where the core takes an engine's tunnels forward (`TransportDialer.tunnelForward`). */
export interface TunnelCore {
  tunnelForward(engineId: EngineId, port: number | null): Promise<void>;
}

/** The tunnels to one engine: who wants them, and the forward the core was given. */
interface Route {
  leases: number;
  /** The connection followed, and what stops following it. */
  connection: HostConnection | undefined;
  stopWatching: (() => void) | null;
  /** A tunnels forward is held for it (asked for, or open). */
  holding: boolean;
  /** The port the core was last given; null when none (or it was taken back). */
  told: number | null;
  /** Each evaluation's number: an answer of an older one changes nothing. */
  round: number;
  /** Settles when the route the last evaluation asked for is in the core. */
  settled: Promise<void>;
}

/**
 * The routes of the loopback tunnels: the Rust core dials each tunnel by the path of the
 * engine's KoeWire connection, the host that answered it by TCP, or, through the own engine's forward, the local port of a
 * forward of tunnels apart from the KoeWire one (`remote.forward` with `tunnels`). This keeps that forward: asked of the own
 * engine when some user wants tunnels to an engine ({@link want}) and its connection goes through the forward, given to
 * the core (`tunnel_forward`), and closed and taken back from the core when no user wants them any more, the connection
 * drops, goes by TCP or leaves the registry. The own engine closes its forwards with its session, so a new own session
 * asks for new ones.
 */
export class TunnelRoutes implements TunnelDemand {
  private readonly routes = new Map<EngineId, Route>();
  private readonly connections: ReadonlyState<ReadonlyMap<EngineId, HostConnection>>;
  private readonly forwards: ForwardSource;
  private readonly core: TunnelCore;
  private readonly logger: ConnectionLogger;
  private stopFollowing: (() => void) | null = null;

  constructor(o: {
    readonly connections: ReadonlyState<ReadonlyMap<EngineId, HostConnection>>;
    /** The own engine's forwards of tunnels (a `RemoteForwards` with `tunnels`). */
    readonly forwards: ForwardSource;
    readonly core: TunnelCore;
    readonly logger?: ConnectionLogger;
  }) {
    this.connections = o.connections;
    this.forwards = o.forwards;
    this.core = o.core;
    this.logger = o.logger ?? NO_LOGGER;
  }

  /** How many engines have their tunnels wanted (the tests' count). */
  get size(): number {
    return this.routes.size;
  }

  want(engineId: EngineId): TunnelLease {
    let route = this.routes.get(engineId);
    if (route === undefined) {
      route = { leases: 0, connection: undefined, stopWatching: null, holding: false, told: null, round: 0, settled: Promise.resolve() };
      this.routes.set(engineId, route);
      this.follow();
    }
    const mine = route;
    mine.leases++;
    this.evaluate(engineId);
    let released = false;
    return {
      routed: () => (this.routes.get(engineId) === mine ? mine.settled : Promise.resolve()),
      release: () => {
        if (released) return;
        released = true;
        // A route stopped meanwhile (the app stops) is not this lease's any more.
        if (this.routes.get(engineId) !== mine) return;
        mine.leases--;
        this.evaluate(engineId);
      },
    };
  }

  /** The own engine has a new session (or none): its old forwards are gone, so every route asks again. */
  ownSessionChanged(_session: ProtocolSession | null): void {
    for (const engineId of [...this.routes.keys()]) this.evaluate(engineId);
  }

  /** Every route is taken back from the core and its forward released (the app stops). */
  stop(): void {
    this.stopFollowing?.();
    this.stopFollowing = null;
    for (const [engineId, route] of [...this.routes]) {
      route.leases = 0;
      this.evaluate(engineId);
    }
  }

  /** Follows the connections while some engine's tunnels are wanted: one replaced or gone moves its route. */
  private follow(): void {
    if (this.stopFollowing !== null) return;
    this.stopFollowing = this.connections.subscribe(() => {
      for (const engineId of [...this.routes.keys()]) this.evaluate(engineId);
    });
  }

  /** Puts `engineId`'s route where its leases and its connection say. */
  private evaluate(engineId: EngineId): void {
    const route = this.routes.get(engineId);
    if (route === undefined) return;
    const connection = route.leases > 0 ? this.connections.value.get(engineId) : undefined;
    if (connection !== route.connection) {
      route.stopWatching?.();
      route.connection = connection;
      route.stopWatching = connection === undefined ? null : connection.state.subscribe(() => this.evaluate(engineId));
    }
    const state = connection?.state.value;
    const round = ++route.round;
    if (state?.kind === "connected" && state.transport === "forward") {
      route.holding = true;
      route.settled = this.forwards
        .port(engineId)
        .catch(() => null)
        .then((port) => (route.round === round ? this.tell(engineId, route, port) : undefined));
      return;
    }
    if (route.holding) {
      route.holding = false;
      this.forwards.release(engineId);
    }
    route.settled = this.tell(engineId, route, null);
    if (route.leases > 0) return;
    route.stopWatching?.();
    this.routes.delete(engineId);
    if (this.routes.size === 0) {
      this.stopFollowing?.();
      this.stopFollowing = null;
    }
  }

  /** Gives the core `port` as `engineId`'s tunnels forward, when it is not what it has. */
  private async tell(engineId: EngineId, route: Route, port: number | null): Promise<void> {
    if (route.told === port) return;
    route.told = port;
    this.logger(port === null ? "tunnel_route_cleared" : "tunnel_route_set", { engine_id: engineId });
    // The core takes it whether or not the engine is connected; a failure of the pipe itself leaves no route.
    await this.core.tunnelForward(engineId, port).catch(() => {});
  }
}
