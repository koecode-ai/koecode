/*
 * Pairing a remote engine, by link or by PIN (Android's `PairingCoordinator`): it leaves the
 * engine in the app's registry of engines, pinned by its SPKI, and the registry's followers then connect it.
 *
 * - Link: a preview first (the engine's name, first address or remote access, and the short fingerprint of `fp`),
 *   without sending anything. Then the link's hosts in order, `fp` pinned from the first byte, and `pairing.claim` with
 *   the token (`PairingClaim` of @koe/koewire-client). A link with a remote access address (`tc`) races its hosts against
 *   a forward of the own engine to it, as every connection to a remote engine does, and the address is stored.
 * - PIN: the engine's certificate is read on first use (CertificateProbe) and its short fingerprint shown; the pairing
 *   connection is then pinned to that certificate's SPKI, and the PIN exchange (PinClaim) binds the PIN to that
 *   connection's two certificates. After a wrong PIN the same connection serves the next attempt, unless the engine
 *   may still hold an exchange of it (one pending exchange per connection): then a new connection is opened.
 *
 * Without Pro no other engine is paired: both ways refuse before anything is
 * sent, as the registry says ({@link EngineRegistry.allowsPairing}).
 *
 * With PIN, an already authenticated device needs no claim: it is stored as it is,
 * or, when it is already in the registry or is the own engine, nothing changes and the caller is told so.
 */
import {
  type ClientDescription,
  ConnectionError,
  type ConnectionLogger,
  type EngineEntry,
  type EngineRegistry,
  type FrameChannel,
  NO_LOGGER,
  KoeWireSession,
  PairingCoordinator,
  PairingLink,
  type PairingForwards,
  type PairingOutcome,
  type PeerCertificates,
  type ReadonlyState,
  type ProtocolSession,
  type ProtocolTimeouts,
  SessionContinuity,
  Spki,
  type TransportDialer,
  type TransportKind,
  toHex,
} from "@koe/koewire-client";
import { bytesEqual } from "@koecode/koewire";
import type { CertificateProbe } from "./CertificateProbe";
import { SeveralEnginesArePro } from "./pairingErrors";
import { PinClaim, type PinExchangeFactory } from "./PinClaim";

export interface EnginePairingOptions {
  readonly registry: EngineRegistry;
  readonly dialer: TransportDialer;
  /** Reads an engine's certificate on first use, for the PIN. */
  readonly probe: CertificateProbe;
  /** What the app tells the engine: the machine's name as `device_name`, and `client` `desktop_app`. */
  readonly client: () => ClientDescription;
  readonly timeouts?: ProtocolTimeouts;
  /** Milliseconds since 1970, for the registry's dates. */
  readonly wallClock?: () => number;
  readonly logger?: ConnectionLogger;
  /** The PIN exchange of each claim (the tests watch it be wiped). */
  readonly exchangeOf?: PinExchangeFactory;
  /** The own engine's forwards, for a link with a remote access address (none: only the link's hosts). */
  readonly paths?: ReadonlyState<number>;
  readonly forwards?: PairingForwards;
}

/** What a pairing did: `paired`, the engine stored (claimed, or already trusting this client); `known`, nothing to do. */
export type PairingResult =
  | { readonly kind: "paired"; readonly engine: EngineEntry }
  /** The engine is the own one or already in the registry and trusts this client: the app goes to it. */
  | { readonly kind: "known"; readonly engine: EngineEntry };

/** What a link says, shown before anything is sent. */
export interface LinkPreview {
  readonly link: PairingLink;
  /** The engine's name in the link (`n`), or its first address; null when the link has neither. */
  readonly name: string | null;
  /** The first address, the one tried first; null when the link has none (it pairs by remote access only). */
  readonly host: string | null;
  /** The link carries a remote access address (never shown: it is a secret). */
  readonly remoteAccess: boolean;
  readonly port: number;
  /** The short fingerprint of `fp` (`1A2B 3C4D 5E6F 7A8B`). */
  readonly fingerprint: string;
  /** The engine of the registry with that fingerprint, if any. */
  readonly known: EngineEntry | null;
}

let pairings = 0;

/** A connection id of its own in the core: the engine may be connected already under its engine id. */
function pairingConnectionId(): string {
  return `pairing:${++pairings}`;
}

export class EnginePairing {
  private readonly registry: EngineRegistry;
  private readonly dialer: TransportDialer;
  private readonly probe: CertificateProbe;
  private readonly client: () => ClientDescription;
  private readonly timeouts: ProtocolTimeouts | undefined;
  private readonly wallClock: () => number;
  private readonly logger: ConnectionLogger;
  private readonly exchangeOf: PinExchangeFactory | undefined;
  private readonly paths: ReadonlyState<number> | undefined;
  private readonly forwards: PairingForwards | undefined;

  constructor(o: EnginePairingOptions) {
    this.registry = o.registry;
    this.dialer = o.dialer;
    this.probe = o.probe;
    this.client = o.client;
    this.timeouts = o.timeouts;
    this.wallClock = o.wallClock ?? Date.now;
    this.logger = o.logger ?? NO_LOGGER;
    this.exchangeOf = o.exchangeOf;
    this.paths = o.paths;
    this.forwards = o.forwards;
  }

  /** Refuses before anything is sent while the registry does not allow pairing another engine (no Pro). */
  private admit(): void {
    if (!this.registry.allowsPairing()) {
      this.logger("pairing_refused_several_engines");
      throw new SeveralEnginesArePro();
    }
  }

  // --- Link ---------------------------------------------------------------------------------------------

  /**
   * What `text` (a `koecode://pair…` link) says, without connecting. Throws a `PairingLinkError` for a text that is
   * not a pairing link.
   */
  preview(text: string): LinkPreview {
    const link = PairingLink.parse(text);
    const host = link.hosts[0] ?? null;
    return {
      link,
      name: link.name ?? host,
      host,
      remoteAccess: link.tailcat !== undefined,
      port: link.port,
      fingerprint: Spki.shortFingerprint(link.spkiSha256),
      known: this.registry.engines.find((e) => e.spkiPin === link.spkiPin) ?? null,
    };
  }

  /**
   * Pairs with the engine of `link`: its hosts in order (and, with a remote access address, the own engine's forward
   * to it when they do not answer in time), pinned to its `fp` from the first byte, then the token claim. Rejects with a {@link ConnectionError}: `pin_rejected` when the server is not the one of the link (the token is
   * never sent then), `invalid_credentials` (a used or wrong token), `pairing_closed`, `too_many_attempts`,
   * `unreachable`…
   */
  async pairLink(link: PairingLink, signal?: AbortSignal): Promise<PairingResult> {
    this.admit();
    const generation = new AbortController();
    const cancel = () => generation.abort();
    signal?.addEventListener("abort", cancel, { once: true });
    if (signal?.aborted) cancel();
    const stop = this.registry.several.subscribe(allowed => { if (!allowed) cancel(); });
    try {
      const { engine, known } = await new PairingCoordinator({
        registry: this.registry, dialer: this.dialer, client: this.client, logger: this.logger, wallClock: this.wallClock,
        ...(this.paths && { paths: this.paths }),
        ...(this.timeouts && { timeouts: this.timeouts }),
        ...(this.forwards && { forwards: this.forwards }),
      }).pairWithStatus(link, generation.signal);
      return { kind: known ? "known" : "paired", engine };
    } finally {
      signal?.removeEventListener("abort", cancel);
      stop();
    }
  }

  // --- PIN ----------------------------------------------------------------------------------------------

  /**
   * Reads the certificate of the engine at `host`:`port` (trust on first use) and opens the pairing connection pinned
   * to it. Returns the pairing, with the fingerprint to show; close it when abandoned. Rejects with a
   * {@link ConnectionError} (`unreachable`, `handshake_failed`…).
   */
  async startPin(host: string, port: number): Promise<PinPairing> {
    this.admit();
    const address = host.trim();
    const certificate = await this.probe.probe(address, port);
    let spkiSha256: Uint8Array;
    try {
      spkiSha256 = await Spki.sha256(certificate);
    } catch (e) {
      throw ConnectionError.handshakeFailed(`the engine's certificate does not read (${e instanceof Error ? e.message : String(e)})`);
    }
    const pairing = await this.open({ hosts: [address], port, spkiSha256 });
    this.logger("pairing_pin_open");
    return new PinPairing(this, pairing, address, port, spkiSha256);
  }

  // --- Shared (for PinPairing) --------------------------------------------------------------------------

  /** @internal PIN exchanges bind to both certificates of this exact TLS connection. */
  async open(target: { hosts: readonly string[]; port: number; spkiSha256: Uint8Array }): Promise<OpenPairing> {
    const channel: FrameChannel = await this.dialer.dialCandidate(
      pairingConnectionId(),
      { kind: "direct", host: target.hosts[0]!, port: target.port },
      toHex(target.spkiSha256),
    ).opened;
    // A new pairing starts a new continuity; the engine's own connection keeps its own.
    const session = await KoeWireSession.open(channel, {
      client: this.client(),
      mode: "pairing",
      continuity: new SessionContinuity(),
      logger: this.logger,
      ...(this.timeouts === undefined ? {} : { timeouts: this.timeouts }),
    });
    let certificates: PeerCertificates | null = null;
    try {
      certificates = await channel.peerCertificates();
    } catch {
      // Without them the PIN cannot be exchanged: the claim says handshake_failed and sends nothing.
    }
    if (certificates !== null && !(await sameKey(certificates.server, target.spkiSha256))) {
      session.close();
      throw ConnectionError.pinRejected(null);
    }
    return { session, certificates, transport: channel.transport };
  }

  /** @internal The engine of the session when nothing is to be done: the own one, or a registered one that trusts us. */
  knownAs(session: ProtocolSession, spkiPin: string): PairingResult | null {
    const info = session.host;
    const own = this.registry.own;
    if (own.engineId !== undefined && own.engineId === info.engine.engineId) {
      this.logger("pairing_own_engine", { engine_id: info.engine.engineId });
      return { kind: "known", engine: own };
    }
    if (!info.authenticated) return null;
    const registered = this.registry.engines.find((e) => e.id === info.engine.engineId || e.spkiPin === spkiPin);
    if (registered === undefined) return null;
    this.logger("pairing_already_registered", { engine_id: registered.id });
    return { kind: "known", engine: registered };
  }

  /** @internal Stores the engine of `session`: claimed (`outcome`), or already trusting this client. */
  async store(
    session: ProtocolSession,
    outcome: PairingOutcome | null,
    hosts: readonly string[],
    port: number,
    spkiPin: string,
    nameInLink?: string,
    tailcat?: string,
  ): Promise<PairingResult> {
    const info = session.host;
    if (outcome === null) this.logger("pairing_already_paired", { engine_id: info.engine.engineId });
    const engine = outcome?.engine ?? info.engine;
    const deviceId = outcome === null ? info.deviceId : outcome.deviceId === "" ? undefined : outcome.deviceId;
    const now = this.wallClock();
    const name = [engine.engineName, nameInLink, info.hostName, hosts[0], engine.engineId].find((n) => n !== undefined && n.trim() !== "")!;
    const stored = await this.registry.upsert({
      id: engine.engineId,
      name,
      hosts,
      port,
      spkiPin,
      addedAt: now,
      lastConnectedAt: now,
      ...(deviceId === undefined ? {} : { deviceId }),
      ...(tailcat === undefined ? {} : { tailcat }),
    });
    return stored.kind === "own" ? { kind: "known", engine: stored } : { kind: "paired", engine: stored };
  }

  /** @internal */
  claimPin(session: ProtocolSession, pin: string, certificates: PeerCertificates | null, spkiSha256: Uint8Array, onPending: (pending: boolean) => void) {
    return PinClaim.claim(session, pin, this.client(), certificates, spkiSha256, {
      logger: this.logger,
      onPending,
      ...(this.exchangeOf === undefined ? {} : { exchangeOf: this.exchangeOf }),
    });
  }
}

/** @internal An open pairing connection. */
export interface OpenPairing {
  readonly session: ProtocolSession;
  /** The certificates of its TLS; null when the core gave none. */
  readonly certificates: PeerCertificates | null;
  /** How it is carried: TCP to one of the hosts, or the own engine's forward. */
  readonly transport: TransportKind;
}

async function sameKey(certificate: Uint8Array, spkiSha256: Uint8Array): Promise<boolean> {
  try {
    return bytesEqual(await Spki.sha256(certificate), spkiSha256);
  } catch {
    return false;
  }
}

/**
 * A PIN pairing under way: the connection is open, pinned to the certificate seen on first use, and waits for the PIN.
 * The engine allows a few attempts on the same window (five failures close it, `pairing_closed`; too many from one
 * address are `too_many_attempts`).
 */
export class PinPairing {
  readonly host: string;
  readonly port: number;
  /** The SHA-256 of the engine's SPKI, as seen in TLS: what is pinned when it pairs. */
  readonly spkiSha256: Uint8Array;
  /** The short fingerprint to compare with the one the engine shows (`1A2B 3C4D 5E6F 7A8B`). */
  readonly fingerprint: string;

  private readonly owner: EnginePairing;
  private pairing: OpenPairing;
  /** Whether the engine may hold an exchange of the current connection: the next claim then opens another one. */
  private pending = false;
  private closed = false;

  /** @internal */
  constructor(owner: EnginePairing, pairing: OpenPairing, host: string, port: number, spkiSha256: Uint8Array) {
    this.owner = owner;
    this.pairing = pairing;
    this.host = host;
    this.port = port;
    this.spkiSha256 = spkiSha256;
    this.fingerprint = Spki.shortFingerprint(spkiSha256);
  }

  /** The engine's name (`engine_name`, or its machine's). */
  get engineName(): string {
    const info = this.pairing.session.host;
    return info.engine.engineName.trim() !== "" ? info.engine.engineName : (info.hostName ?? this.host);
  }

  /** Whether the engine already trusts this client: {@link claim} then stores it without using the PIN. */
  get alreadyPaired(): boolean {
    return this.pairing.session.host.authenticated;
  }

  /**
   * Claims with `pin`; stores the engine (with the SPKI seen in TLS pinned) only when the engine's confirmation and
   * certificate check, then closes the pairing. On failure it stays open for another attempt and rejects with the
   * {@link ConnectionError}.
   */
  async claim(pin: string): Promise<PairingResult> {
    if (this.closed) throw ConnectionError.connectionLost("the PIN pairing was closed");
    const spkiPin = toHex(this.spkiSha256);
    let known = this.owner.knownAs(this.pairing.session, spkiPin);
    if (known !== null) {
      this.close();
      return known;
    }
    if (this.alreadyPaired) {
      const stored = this.owner.store(this.pairing.session, null, [this.host], this.port, spkiPin);
      this.close();
      return stored;
    }
    if (this.pending || this.pairing.session.state.value.kind !== "open") await this.reopen();
    known = this.owner.knownAs(this.pairing.session, spkiPin);
    if (known !== null) {
      this.close();
      return known;
    }
    const { session, certificates } = this.pairing;
    const outcome = await this.owner.claimPin(session, pin.trim(), certificates, this.spkiSha256, (pending) => {
      this.pending = pending;
    });
    const stored = this.owner.store(session, outcome, [this.host], this.port, spkiPin);
    this.close();
    return stored;
  }

  /** Abandons the pairing: its connection closes. */
  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.pairing.session.close();
  }

  /** A new pairing connection to the same engine, pinned to the same SPKI. */
  private async reopen(): Promise<void> {
    this.pairing.session.close();
    this.pending = false;
    this.pairing = await this.owner.open({ hosts: [this.host], port: this.port, spkiSha256: this.spkiSha256 });
  }
}
