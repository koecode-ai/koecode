/*
 * The state of the «Añadir motor» flow (Android's `PairingViewModel`, without the camera): a pasted
 * link, shown before anything is sent, or an address and its PIN. Each failure becomes a localized text whose action
 * `act` carries out.
 */
import { ConnectionError, type ConnectionLogger, NO_LOGGER, type PairingLink, type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { EnginePairing, LinkPreview, PairingResult } from "./EnginePairing";
import { type PairingErrorAction, type PairingErrorText, isWrongPin, pairingErrorText } from "./pairingErrors";

/** Where the flow is. */
export type PairingStep =
  /** The ways to pair: paste a link, or type an address for the PIN. */
  | { readonly kind: "choose" }
  /** Who a pasted link pairs with, shown before anything is sent: it pairs only on {@link PairingViewModel.confirmLink}. */
  | {
      readonly kind: "confirm_link";
      /** The link's name or first address; null when it has neither (only remote access). */
      readonly name: string | null;
      /** The first address; null when the link has none: it pairs by remote access only. */
      readonly host: string | null;
      readonly port: number;
      /** The link carries a remote access address (never shown). */
      readonly remoteAccess: boolean;
      readonly fingerprint: string;
      /** The engine is already in the registry. */
      readonly known: boolean;
    }
  /** Pairing with the engine of a link (`name` from the link, when it has one). */
  | { readonly kind: "linking"; readonly name: string | null }
  /** Connecting to `host`:`port` for the PIN. */
  | { readonly kind: "connecting"; readonly host: string; readonly port: number }
  /**
   * Connected (trust on first use): the `fingerprint` to compare, and the PIN to type. `claiming` while the PIN is
   * checked; `wrongPin` after the engine refused it (it allows another try).
   */
  | {
      readonly kind: "enter_pin";
      readonly host: string;
      readonly port: number;
      readonly engineName: string;
      readonly fingerprint: string;
      readonly alreadyPaired: boolean;
      readonly claiming: boolean;
      readonly wrongPin: boolean;
    }
  /** Done: the engine is in the registry and its connection starts. `known` when it was there already (or is the own one). */
  | { readonly kind: "paired"; readonly name: string | null; readonly engineId: string; readonly known: boolean; readonly own: boolean }
  /** It failed: the localized text and its action. */
  | { readonly kind: "failed"; readonly error: PairingErrorText };

/** A PIN pairing open on an engine, waiting for the PIN (`PinPairing`). */
export interface PinSession {
  readonly host: string;
  readonly port: number;
  /** The short fingerprint of the certificate seen on first use (`1A2B 3C4D 5E6F 7A8B`). */
  readonly fingerprint: string;
  readonly engineName: string;
  /** The engine already knows this computer: no PIN needed. */
  readonly alreadyPaired: boolean;
  claim(pin: string): Promise<PairingResult>;
  close(): void;
}

/** What the flow asks of the pairing logic ({@link EnginePairing}), as an interface for its tests. */
export interface Pairer {
  /** What a link says, without connecting. Throws a `PairingLinkError`. */
  preview(text: string): LinkPreview;
  /** Pairs with the engine of `link`. Rejects with a `ConnectionError`. */
  pair(link: PairingLink, signal?: AbortSignal): Promise<PairingResult>;
  /** Opens a PIN pairing with `host`:`port`, trusting its certificate on first use. Rejects with a `ConnectionError`. */
  startPin(host: string, port: number): Promise<PinSession>;
}

/** The app's {@link Pairer}: {@link EnginePairing}. */
export function enginePairer(pairing: EnginePairing): Pairer {
  return {
    preview: (text) => pairing.preview(text),
    pair: (link, signal) => pairing.pairLink(link, signal),
    startPin: (host, port) => pairing.startPin(host, port),
  };
}

type Request = { readonly kind: "link"; readonly link: PairingLink } | { readonly kind: "pin"; readonly hosts: readonly string[]; readonly port: number };

/** The ports an engine can listen on. */
export const PAIRING_PORTS = { min: 1, max: 65_535 } as const;

/** The port `koecode pair` uses when the link has none, and the field's first value. */
export const DEFAULT_ENGINE_PORT = 8765;

export class PairingViewModel {
  private readonly pairer: Pairer;
  private readonly logger: ConnectionLogger;
  private readonly mutableStep = new StateValue<PairingStep>({ kind: "choose" });
  /** Each run's number: what a run left behind when another started (or the flow was reset) is ignored. */
  private generation = 0;
  private linkAttempt: AbortController | null = null;
  private pin: PinSession | null = null;
  private last: Request | null = null;
  /** The link of `confirm_link`, waiting for the user's yes. */
  private linkToConfirm: PairingLink | null = null;

  constructor(pairer: Pairer, logger: ConnectionLogger = NO_LOGGER) {
    this.pairer = pairer;
    this.logger = logger;
  }

  get step(): ReadonlyState<PairingStep> {
    return this.mutableStep;
  }

  /**
   * A link the user pasted: who it pairs with is shown first (`confirm_link`), and it pairs only on
   * {@link confirmLink}. A text that is no pairing link fails at once, without dialling.
   */
  pasteLink(text: string): void {
    let preview: LinkPreview;
    try {
      preview = this.pairer.preview(text.trim());
    } catch (e) {
      // Never the message: it may repeat the link, and with it its token.
      this.logger("pairing_link_invalid", { error: e instanceof Error ? e.name : typeof e });
      this.reset();
      this.fail(e, true);
      return;
    }
    this.reset();
    this.linkToConfirm = preview.link;
    this.mutableStep.set({
      kind: "confirm_link",
      name: preview.name,
      host: preview.host,
      port: preview.port,
      remoteAccess: preview.remoteAccess,
      fingerprint: preview.fingerprint,
      known: preview.known !== null,
    });
  }

  /** The user said yes to the link of `confirm_link`. */
  confirmLink(): void {
    const link = this.linkToConfirm;
    if (link === null) return;
    this.linkToConfirm = null;
    this.run({ kind: "link", link });
  }

  /** A manually entered address or all the addresses of one advertised service. */
  connectForPin(input: string | readonly string[], port: number): void {
    const hosts = (typeof input === "string" ? [input] : input).map((host) => host.trim()).filter(Boolean);
    if (!hosts.length || !Number.isInteger(port) || port < PAIRING_PORTS.min || port > PAIRING_PORTS.max) return;
    this.run({ kind: "pin", hosts, port });
  }

  /** Claims with `pin` on the open PIN pairing. */
  claim(pin: string): void {
    const session = this.pin;
    const current = this.mutableStep.value;
    if (session === null || current.kind !== "enter_pin" || current.claiming) return;
    const generation = this.generation;
    this.mutableStep.set({ ...current, claiming: true, wrongPin: false });
    session.claim(pin).then(
      (result) => {
        if (generation !== this.generation) return;
        this.pin = null;
        this.paired(result);
      },
      (e: unknown) => {
        if (generation !== this.generation) return;
        this.logFailure("pairing_claim_failed", e);
        if (isWrongPin(e)) {
          // The engine allows another try on the same pairing.
          this.mutableStep.set({ ...current, claiming: false, wrongPin: true });
        } else {
          this.closePin();
          this.fail(e, false);
        }
      },
    );
  }

  /** The button next to a failure. */
  act(action: PairingErrorAction): void {
    switch (action) {
      case "retry":
      case "new_code":
        // A new code for the PIN is another window on the same engine: the address is not typed again.
        if (this.last !== null && (action === "retry" || this.last.kind === "pin")) this.run(this.last);
        else this.reset();
        return;
      case "use_link":
      case "start_over":
      case "dismiss":
        this.reset();
        return;
    }
  }

  /** Abandons what is under way and goes back to the ways to pair. */
  reset(): void {
    this.generation++;
    this.linkAttempt?.abort();
    this.linkAttempt = null;
    this.last = null;
    this.linkToConfirm = null;
    this.closePin();
    this.mutableStep.set({ kind: "choose" });
  }

  /** The flow is gone (its dialog closed): what is under way is dropped and an open PIN pairing closes. */
  dispose(): void {
    this.generation++;
    this.linkAttempt?.abort();
    this.linkAttempt = null;
    this.last = null;
    this.linkToConfirm = null;
    this.closePin();
  }

  private run(request: Request): void {
    const generation = ++this.generation;
    this.linkAttempt?.abort();
    this.closePin();
    this.last = request;
    if (request.kind === "link") {
      this.mutableStep.set({ kind: "linking", name: request.link.name ?? null });
      this.linkAttempt = new AbortController();
      this.pairer.pair(request.link, this.linkAttempt.signal).then(
        (result) => {
          if (generation === this.generation) this.paired(result);
        },
        (e: unknown) => {
          if (generation !== this.generation) return;
          this.logFailure("pairing_link_failed", e);
          this.fail(e, true);
        },
      );
      return;
    }
    this.tryPin(request.hosts, request.port, generation);
  }

  // Unlike a link, discovery has no pinned key. Probe each address until a peer answers,
  // then show only that peer's fingerprint and keep the PIN exchange on its connection.
  private tryPin(hosts: readonly string[], port: number, generation: number): void {
    const host = hosts[0]!;
    this.mutableStep.set({ kind: "connecting", host, port });
    this.pairer.startPin(host, port).then(
      (session) => {
        // Abandoned while connecting: a pairing that opened anyway is closed.
        if (generation !== this.generation) {
          session.close();
          return;
        }
        this.pin = session;
        this.mutableStep.set({
          kind: "enter_pin",
          host: session.host,
          port: session.port,
          engineName: session.engineName,
          fingerprint: session.fingerprint,
          alreadyPaired: session.alreadyPaired,
          claiming: false,
          wrongPin: false,
        });
      },
      (e: unknown) => {
        if (generation !== this.generation) return;
        if (hosts.length > 1 && e instanceof ConnectionError && e.kind === "unreachable") {
          this.tryPin(hosts.slice(1), port, generation);
          return;
        }
        this.logFailure("pairing_pin_failed", e);
        this.fail(e, false);
      },
    );
  }

  private paired(result: PairingResult): void {
    const engine = result.engine;
    this.mutableStep.set({
      kind: "paired",
      name: engine.name ?? null,
      engineId: engine.id,
      known: result.kind === "known",
      own: engine.kind === "own",
    });
  }

  private fail(error: unknown, viaLink: boolean): void {
    this.mutableStep.set({ kind: "failed", error: pairingErrorText(error, viaLink) });
  }

  /** Only structured failures. A peer message can repeat the PIN or token. */
  private logFailure(event: string, e: unknown): void {
    const kind = typeof e === "object" && e !== null && "kind" in e ? String((e as { kind: unknown }).kind) : e instanceof Error ? e.name : typeof e;
    this.logger(event, { error: kind });
  }

  private closePin(): void {
    const session = this.pin;
    if (session === null) return;
    this.pin = null;
    try {
      session.close();
    } catch {
      // Closing is best effort: the connection may be gone already.
    }
  }
}
