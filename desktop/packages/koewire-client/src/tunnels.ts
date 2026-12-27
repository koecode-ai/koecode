/*
 * The loopback tunnels (protocol/schema/koewire/README.md «Loopback tunnel»): a byte stream to a port of an engine's loopback, opened by
 * the Rust core (`koe-connections`' tunnel dialer) by the path of that engine's KoeWire connection. What the TypeScript side
 * owns is generic: the capability, and who wants tunnels to which engine, so that a connection through the own engine's
 * forward gets its tunnels forward ({@link TunnelRoutes}). Nothing here knows what the tunnels carry.
 */
import type { Capability } from "@koecode/koewire";
import type { EngineId } from "./transport";

/**
 * The capability of the loopback tunnel: in `welcome`, the engine opens tunnels; in `hello`, this device wants them.
 * The app announces it in its one `hello`, to every engine: the own engine's Unix socket serves no tunnel, and it costs
 * nothing.
 */
export const LOCALHOST_TUNNEL = "localhost_tunnel" as const satisfies Capability;

/** Whether an engine's `welcome` capabilities say it opens loopback tunnels. */
export function opensTunnels(capabilities: ReadonlySet<Capability>): boolean {
  return capabilities.has(LOCALHOST_TUNNEL);
}

/** One user's want of tunnels to an engine, kept until released. */
export interface TunnelLease {
  /**
   * Settles once the tunnels have the route the engine's connection has now: at once by TCP (or with no connection), and
   * through the own engine's forward once the tunnels forward was asked for and given to the core, or could not be had.
   * It never rejects: a tunnel without a route fails on its own, with the engine's cause.
   */
  routed(): Promise<void>;
  /** No longer wanted (idempotent): with no lease left, the engine's tunnels forward closes. */
  release(): void;
}

/** Where a user of tunnels (a page of a remote engine) says it wants them. */
export interface TunnelDemand {
  want(engineId: EngineId): TunnelLease;
}

/** No tunnels to want (the tests' stores, an app without connections): every lease is routed and releases nothing. */
export const NO_TUNNELS: TunnelDemand = Object.freeze({
  want: (): TunnelLease => ({ routed: () => Promise.resolve(), release: () => {} }),
});
