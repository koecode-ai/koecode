import type { ReadonlyState } from "../observable";
import { toHex } from "../Spki";
import { ConnectionError } from "../ConnectionError";
import { type ConnectionLogger, NO_LOGGER } from "../ConnectionLogger";
import type { TransportDialer } from "../FrameChannel";
import { connectRound } from "./ConnectionRound";
import { directSnapshot } from "./EngineRoutes";
import type { PairingForwards } from "./RemoteForwards";
import { PairingClaim } from "../PairingClaim";
import { type ClientDescription, type ProtocolTimeouts, SessionContinuity } from "../SessionContext";
import type { EngineEntry, EngineRegistry } from "./EngineRegistry";
import { PairingLink } from "./PairingLink";

export interface PairingCoordinatorOptions {
  readonly paths?: ReadonlyState<number>;
  readonly forwards?: PairingForwards;
  readonly registry: EngineRegistry;
  readonly dialer: TransportDialer;
  /** What the app tells the engine (`pairing.claim.client`, and the device name it lists). */
  readonly client: () => ClientDescription;
  readonly timeouts?: ProtocolTimeouts;
  /** Milliseconds since 1970, for the registry's `addedAt`. */
  readonly wallClock?: () => number;
  readonly logger?: ConnectionLogger;
}

let pairings = 0;
// Remember only digests for the lifetime of this registry. Reserve before
// sending, even if the answer or the subsequent store write is lost.
const claimed = new WeakMap<EngineRegistry, Set<string>>();

/**
 * Pairs remote engines by link, without any screen (the token part of Android's `PairingCoordinator`), for the tests.
 * The app pairs with `EnginePairing` of @koe/engines, which also does the PIN.
 */
export class PairingCoordinator {
  private readonly paths: ReadonlyState<number> | undefined;
  private readonly forwards: PairingForwards | undefined;
  private readonly registry: EngineRegistry;
  private readonly dialer: TransportDialer;
  private readonly client: () => ClientDescription;
  private readonly timeouts: ProtocolTimeouts | undefined;
  private readonly wallClock: () => number;
  private readonly logger: ConnectionLogger;

  constructor(o: PairingCoordinatorOptions) {
    this.paths = o.paths;
    this.forwards = o.forwards;
    this.registry = o.registry;
    this.dialer = o.dialer;
    this.client = o.client;
    this.timeouts = o.timeouts;
    this.wallClock = o.wallClock ?? Date.now;
    this.logger = o.logger ?? NO_LOGGER;
  }

  /**
   * Pairs with the engine of a pairing link (`koecode://pair…`, as text or parsed): connects to its hosts
   * in order, pinned to the link's fingerprint from the first byte, claims with its token
   * (`pairing.claim`), and stores the engine, which the registry's followers then connect. Rejects with
   * a `PairingLinkError` for a text that is not a link, or a {@link ConnectionError}: `pin_rejected` when
   * the server is not the one of the link, `invalid_credentials` (a used or wrong token),
   * `pairing_closed`… Returns what was stored: the own engine when the link is its own.
   */
  async pair(link: PairingLink | string, signal?: AbortSignal): Promise<EngineEntry> {
    return (await this.pairWithStatus(link, signal)).engine;
  }

  async pairWithStatus(link: PairingLink | string, signal?: AbortSignal): Promise<{ engine: EngineEntry; known: boolean }> {
    const parsed = typeof link === "string" ? PairingLink.parse(link) : link;
    const digest = crypto.subtle.digest("SHA-256", new TextEncoder().encode(parsed.token));
    const engineId = `pairing:${++pairings}`;
    let round = 0;
    for (;;) {
      const generation = new AbortController();
      const cancel = () => generation.abort();
      const stop = this.paths?.subscribe(cancel);
      signal?.addEventListener("abort", cancel, { once: true });
      try {
        if (signal?.aborted) throw ConnectionError.connectionLost("Cancelled");
        return await this.attempt(parsed, engineId, ++round, generation.signal, digest);
      } catch (e) {
        if (!generation.signal.aborted || signal?.aborted || claimed.get(this.registry)?.has(toHex(new Uint8Array(await digest)))) throw e;
      } finally {
        stop?.();
        signal?.removeEventListener("abort", cancel);
      }
    }
  }

  private async attempt(parsed: PairingLink, engineId: string, round: number, signal: AbortSignal, digest: Promise<ArrayBuffer>) {
    const client = this.client();
    const { session } = await connectRound({
      engineId, round, signal, dialer: this.dialer,
      direct: directSnapshot({ version: 1, source: "link", rows: parsed.hosts.map(host => ({ host, port: parsed.port })) }),
      forward: parsed.tailcat ? this.forwards?.pairingForward(parsed.tailcat) ?? null : null,
      pin: parsed.spkiPin,
      context: {
        client, mode: "pairing", continuity: new SessionContinuity(), logger: this.logger,
        ...(this.timeouts === undefined ? {} : { timeouts: this.timeouts }),
      },
    });
    const close = () => session.close();
    signal.addEventListener("abort", close, { once: true });
    try {
      const info = session.host;
      const key = toHex(new Uint8Array(await digest));
      if (signal.aborted) throw ConnectionError.connectionLost("Cancelled");
      const used = claimed.get(this.registry) ?? new Set<string>();
      if (used.has(key)) throw ConnectionError.invalidCredentials("Claim already sent");
      used.add(key);
      claimed.set(this.registry, used);
      const outcome = await PairingClaim.claim(session, { kind: "token", token: parsed.token }, client, parsed.spkiSha256, this.logger);
      if (signal.aborted) throw ConnectionError.connectionLost("Cancelled");
      if (outcome.engine.engineId !== info.engine.engineId) {
        throw ConnectionError.protocolViolation("pairing.claim: the engine claimed is not the one of the welcome");
      }
      const deviceId = outcome.deviceId || info.deviceId;
      const now = this.wallClock();
      const name = info.engine.engineName.trim() !== "" ? info.engine.engineName : (parsed.name ?? info.hostName ?? parsed.hosts[0] ?? info.engine.engineId);
      const known = info.authenticated && !!this.registry.get(info.engine.engineId);
      const engine = await this.registry.upsert({
        id: info.engine.engineId,
        name,
        hosts: parsed.hosts,
        ...(parsed.tailcat === undefined ? {} : { tailcat: parsed.tailcat }),
        port: parsed.port,
        spkiPin: parsed.spkiPin,
        addedAt: now,
        lastConnectedAt: now,
        ...(deviceId === undefined ? {} : { deviceId }),
      });
      return { engine, known: known || engine.kind === "own" };
    } finally {
      signal.removeEventListener("abort", close);
      session.close();
    }
  }
}
